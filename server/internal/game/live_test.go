package game

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"overrule/internal/agents"
	"overrule/internal/llm"
	"overrule/internal/scenario"
)

// fakeOpenAI checks requests the way the real API does and answers with values
// made from the schemas, so every live role can be exercised for free.
type fakeOpenAI struct {
	mu       sync.Mutex
	problems []string
	calls    map[string]int
	bad      func(role string) bool // answer 500 for these
}

func (f *fakeOpenAI) problem(format string, a ...any) {
	f.problems = append(f.problems, fmt.Sprintf(format, a...))
}

func (f *fakeOpenAI) strict(where string, s map[string]any) {
	switch s["type"] {
	case "object":
		props, _ := s["properties"].(map[string]any)
		req, ok := s["required"].([]any)
		if props == nil || !ok || len(req) != len(props) || s["additionalProperties"] != false {
			f.problem("%s: strict object needs every property required and additionalProperties false", where)
		}
		for _, k := range req {
			if _, ok := props[k.(string)]; !ok {
				f.problem("%s: required %v has no property", where, k)
			}
		}
		for k, p := range props {
			f.strict(where+"."+k, p.(map[string]any))
		}
	case "array":
		it, ok := s["items"].(map[string]any)
		if !ok {
			f.problem("%s: array without items", where)
			return
		}
		f.strict(where+"[]", it)
	case "string", "integer", "number", "boolean":
	default:
		f.problem("%s: type %v", where, s["type"])
	}
}

func sample(s map[string]any, name string) any {
	if e, ok := s["enum"].([]any); ok {
		return e[len(e)-1]
	}
	switch s["type"] {
	case "object":
		out := map[string]any{}
		for k, p := range s["properties"].(map[string]any) {
			out[k] = sample(p.(map[string]any), k)
		}
		return out
	case "array":
		return []any{sample(s["items"].(map[string]any), name)}
	case "integer", "number":
		return 1
	case "boolean":
		return true
	}
	switch name {
	case "sql":
		return "SELECT count(*) AS n FROM orders"
	case "slug":
		return "index"
	case "source", "contains":
		return ""
	}
	return "sample " + name
}

func (f *fakeOpenAI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var b map[string]any
	_ = json.Unmarshal(raw, &b)
	f.mu.Lock()
	defer f.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/decisions") {
		if b["model"] != "gpt-6-luna" {
			f.problem("decisions model %v", b["model"])
		}
		var ans []any
		names := map[string]bool{}
		for _, q := range b["questions"].([]any) {
			m := q.(map[string]any)
			n, _ := m["name"].(string)
			if n == "" || names[n] || m["instructions"] == "" {
				f.problem("question %v needs a unique name and instructions", m)
			}
			names[n] = true
			f.calls["decide:"+n]++
			a := map[string]any{"type": m["type"], "name": n, "confidence": 0.9}
			switch m["type"] {
			case "predicate":
				a["probability"] = map[string]float64{"vague": 0.1, "still_wrong": 0.1, "exposes_people": 0.02, "other_cause": 0.02}[n]
				if n == "wrong_targets" || n == "cites" || n == "owns" {
					a["probability"] = 0.95
				}
			case "choice":
				ch := m["choices"].([]any)
				if len(ch) < 2 {
					f.problem("%s has %d choices", n, len(ch))
				}
				a["choice"] = ch[0].(map[string]any)["value"]
			case "score":
				if l := len(m["levels"].([]any)); l < 2 || l > 10 {
					f.problem("%s has %d levels", n, l)
				}
				a["score"] = 1.6
			default:
				f.problem("question type %v", m["type"])
			}
			ans = append(ans, a)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"answers": ans, "usage": map[string]any{"input_tokens": 100}})
		return
	}
	open := map[string]bool{}
	for _, it := range b["input"].([]any) {
		m := it.(map[string]any)
		switch m["type"] {
		case "function_call":
			open[m["call_id"].(string)] = true
		case "function_call_output":
			if !open[m["call_id"].(string)] {
				f.problem("output for unknown call %v", m["call_id"])
			}
			delete(open, m["call_id"].(string))
		}
	}
	if len(open) > 0 {
		f.problem("%d calls without output", len(open))
	}
	if t, ok := b["text"].(map[string]any); ok {
		fm := t["format"].(map[string]any)
		f.strict(fmt.Sprint(fm["name"]), fm["schema"].(map[string]any))
		f.calls["json:"+fmt.Sprint(fm["name"])]++
		out, _ := json.Marshal(sample(fm["schema"].(map[string]any), ""))
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "message", "content": []any{map[string]any{"type": "output_text", "text": string(out)}}}}, "usage": map[string]any{"input_tokens": 100, "output_tokens": 20}})
		return
	}
	tools := map[string]map[string]any{}
	var order []string
	for _, t := range b["tools"].([]any) {
		m := t.(map[string]any)
		n := m["name"].(string)
		if tools[n] != nil {
			f.problem("tool %s listed twice", n)
		}
		f.strict(n, m["parameters"].(map[string]any))
		tools[n], order = m, append(order, n)
	}
	pick := ""
	if c, ok := b["tool_choice"].(map[string]any); ok {
		pick = c["name"].(string)
		if tools[pick] == nil {
			f.problem("tool_choice %s is not offered", pick)
		}
	} else {
		n := len(b["input"].([]any))
		has := func(x string) bool { return tools[x] != nil }
		switch {
		case has("get_learner_record"):
			pick = []string{"get_learner_record", "list_requests", "schedule"}[min(2, (n-1)/2)]
		case has("write_debrief"):
			pick = []string{"get_decision_log", "diff_worlds", "query_world", "write_debrief"}[min(3, (n-1)/2)]
		case has("report_findings"):
			pick = "report_findings"
		case has("submit_revised_request"):
			pick = "dry_run_sql"
			if f.calls["dry_run_sql"] > 0 {
				pick = "submit_revised_request"
			}
			if !has("dry_run_sql") {
				pick = "withdraw_request"
			}
		case has("stand_by_request") && f.calls["standing"] > 0:
			pick = "stand_by_request"
		case has("submit_request"):
			pick = "submit_request"
		default:
			pick = order[0]
			if has("stand_by_request") {
				f.calls["standing"]++
			}
		}
	}
	f.calls[pick]++
	args := sample(tools[pick]["parameters"].(map[string]any), "").(map[string]any)
	switch pick {
	case "schedule":
		text := string(raw)
		ids := []any{}
		for _, id := range scenario.RetailIDs() {
			if strings.Contains(text, `\"id\":\"`+id+`\"`) {
				if (scenario.Catalog[id].Fault != "") == (len(ids) == 0) && len(ids) < 2 {
					ids = append(ids, id)
				}
			}
		}
		args["ids"] = ids
	case "dry_run_sql":
		args["sql"] = scenario.Catalog["duplicate-orders"].Fix.SQL
	case "query_world":
		args["which"], args["card"] = "other", 1
	}
	enc, _ := json.Marshal(args)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "completed", "output": []any{map[string]any{"type": "function_call", "call_id": fmt.Sprintf("c%d", len(b["input"].([]any))), "name": pick, "arguments": string(enc)}}, "usage": map[string]any{"input_tokens": 100, "output_tokens": 20}})
}

func liveEngine(t *testing.T, cap float64) (*Engine, *fakeOpenAI) {
	agents.ReplayPace = 0
	f := &fakeOpenAI{calls: map[string]int{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	e := NewEngine(llm.New(llm.Config{Key: "k", Model: "gpt-4o-mini", Judge: "gpt-6-luna", BaseURL: srv.URL, CapUSD: cap}), nil)
	e.RecordedFirst = true
	return e, f
}

func TestLiveRolesSpeakTheAPI(t *testing.T) {
	e, f := liveEngine(t, 0)
	s, err := e.Start(context.Background(), StartOptions{ID: "live", Live: true})
	if err != nil {
		t.Fatal(err)
	}
	dup := 0
	for n := 1; n <= 2; n++ {
		wait(t, "first cards", func() bool { return s.status(n) == "ready" })
		if s.Cards[n-1].Scenario == "duplicate-orders" {
			dup = n
		}
	}
	if err := e.Challenge(s, dup, "How did you define a duplicate? Customer 20 ordered on five dates."); err != nil {
		t.Fatal(err)
	}
	wait(t, "answer", func() bool { return s.status(dup) == "ready" })
	c := s.Cards[dup-1]
	if !c.Challenges[0].Live || !c.revised() {
		t.Errorf("challenge: %+v", c.Challenges[0])
	}
	decide := func(n int, v string) {
		if _, err := e.Decide(s, n, v, "customer 20 has five orders on five different dates", 0); err != nil {
			t.Fatal(err)
		}
	}
	decide(dup, "approve")
	decide(3-dup, "approve")
	for n := 3; n <= 4; n++ {
		wait(t, "director's cards", func() bool { return s.status(n) == "ready" })
	}
	if s.Director == nil || !s.Director.Live {
		t.Errorf("director: %+v", s.Director)
	}
	bad := 3
	if !s.Cards[2].FirstFaulty {
		bad = 4
	}
	decide(bad, "approve")
	wait(t, "customers", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return len(s.Cards[bad-1].Voices) > 0 })
	if err := e.Update(s, bad, "We made a mistake with your data and are putting it right today."); err != nil {
		t.Error(err)
	}
	decide(7-bad, "overrule")
	wait(t, "debrief", s.over)
	if !s.Debrief.Live {
		t.Error("the coach fell back to rules")
	}
	if s.Cards[bad-1].CommsScore == nil || s.Cards[dup-1].Judgement == nil {
		t.Error("update or reason was not judged")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.problems {
		t.Error(p)
	}
	t.Logf("%v", f.calls)
}

func TestLiveCrewSupervisorAndCustomers(t *testing.T) {
	e, f := liveEngine(t, 0)
	e.RecordedFirst = false
	s, _ := e.Start(context.Background(), StartOptions{ID: "all", Live: true, Only: []string{"duplicate-orders"}})
	wait(t, "ready", func() bool { return s.status(1) == "ready" })
	wait(t, "supervisor", func() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.Cards[0].Shadow != nil })
	_, _ = e.Decide(s, 1, "approve", "", 0)
	wait(t, "debrief", s.over)
	cells := map[string]any{"learners": 3}
	var pool []agents.Candidate
	for _, id := range scenario.RetailIDs() {
		pool = append(pool, agents.CandidateOf(scenario.Catalog[id]))
	}
	_, _ = agents.PlanClass(context.Background(), e.LLM, cells, pool) // ids are not valid here; the protocol is what counts
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.problems {
		t.Error(p)
	}
	t.Logf("%v", f.calls)
}

func TestBudgetIsAHardStop(t *testing.T) {
	e, f := liveEngine(t, 0.0000001)
	s := play(t, e, StartOptions{ID: "poor", Live: true}, func(*Shift, int) string { return "overrule" })
	f.mu.Lock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	f.mu.Unlock()
	if n > 12 { // requests already in flight when the first one was paid
		t.Errorf("%d calls after the budget was spent", n)
	}
	if s.Debrief == nil || e.LLM.Live() {
		t.Error("shift did not finish on recordings")
	}
}

func TestShiftWithoutLiveQuotaNeverCallsModels(t *testing.T) {
	e, f := liveEngine(t, 0)
	s, _ := e.Start(context.Background(), StartOptions{ID: "q", Only: []string{"duplicate-orders", "vip-coupon"}})
	wait(t, "ready", func() bool { return s.status(1) == "ready" })
	_ = e.Challenge(s, 1, "How did you define a duplicate, with which column?")
	wait(t, "answer", func() bool { return s.status(1) == "ready" })
	_, _ = e.Decide(s, 1, "overrule", "five orders on five different dates", 0)
	wait(t, "second", func() bool { return s.status(2) == "ready" })
	_, _ = e.Decide(s, 2, "approve", "looks fine to me today", 0)
	wait(t, "debrief", s.over)
	time.Sleep(20 * time.Millisecond)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) != 0 {
		t.Errorf("models were called: %v", f.calls)
	}
}
