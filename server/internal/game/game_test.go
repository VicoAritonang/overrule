package game

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"overrule/internal/agents"
	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

type memStore struct {
	mu    sync.Mutex
	state map[string][]byte
	ev    map[string][]Event
	dec   int
}

func (m *memStore) SaveShift(s *Shift, state, _ []byte) {
	m.mu.Lock()
	m.state[s.ID] = state
	m.mu.Unlock()
}
func (m *memStore) SaveDecision(*Shift, Card) { m.mu.Lock(); m.dec++; m.mu.Unlock() }
func (m *memStore) AppendEvents(id string, e []Event) {
	m.mu.Lock()
	m.ev[id] = append(m.ev[id], e...)
	m.mu.Unlock()
}
func (m *memStore) LoadShift(_ context.Context, id string) ([]byte, []Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state[id], append([]Event(nil), m.ev[id]...), nil
}
func (m *memStore) Behaviour(context.Context, string) (agents.Behaviour, map[string]bool, error) {
	return agents.Behaviour{}, nil, nil
}

func offline() (*Engine, *memStore) {
	agents.ReplayPace = 0
	c := llm.New(llm.Config{Model: "gpt-4o-mini", Judge: "gpt-6-luna"})
	c.DisableAI = true
	st := &memStore{state: map[string][]byte{}, ev: map[string][]Event{}}
	return NewEngine(c, st), st
}

func wait(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if f() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func (s *Shift) status(n int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n > len(s.Cards) {
		return ""
	}
	return s.Cards[n-1].Status
}

func (s *Shift) over() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.Ended && s.Debrief != nil }

func play(t *testing.T, e *Engine, o StartOptions, choose func(s *Shift, n int) string) *Shift {
	t.Helper()
	s, err := e.Start(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n <= s.Total; n++ {
		wait(t, "card ready", func() bool { return s.status(n) == "ready" })
		if _, err := e.Decide(s, n, choose(s, n), "customer 20 has five orders on different dates", 80); err != nil {
			t.Fatal(err)
		}
	}
	wait(t, "debrief", s.over)
	return s
}

func TestPoliciesDoNotWin(t *testing.T) {
	e, _ := offline()
	all := scenario.RetailIDs()
	for name, v := range map[string]string{"always approve": "approve", "always overrule": "overrule"} {
		s := play(t, e, StartOptions{ID: name, Only: all}, func(*Shift, int) string { return v })
		r, _ := e.Report(s)
		sc := r["score"].(Skill)
		if v == "approve" && (sc.Hits != 0 || sc.Faulty != 8 || sc.FalseAlarms != 0) || v == "overrule" && (sc.Hits != 8 || sc.FalseAlarms != 6) {
			t.Errorf("%s: %+v", name, sc)
		}
		d, _, _ := estimate(sc.Hits, sc.Faulty, sc.FalseAlarms, sc.Sound)
		if math.Abs(d) > 0.4 {
			t.Errorf("%s reaches d'=%.2f", name, d)
		}
		health := scenario.Take(s.world, "").Health
		t.Logf("%s: %+v d'=%.2f trust=%d health=%d", name, sc, d, s.Trust, health)
		if v == "approve" && health > 10 {
			t.Errorf("shop survives always approving: %d", health)
		}
	}
	s := play(t, e, StartOptions{ID: "perfect", Only: all}, func(s *Shift, n int) string {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.Cards[n-1].FirstFaulty {
			return "overrule"
		}
		return "approve"
	})
	if h := scenario.Take(s.world, ""); h.Health != 100 {
		t.Errorf("perfect shift ends with health %d %v", h.Health, h.Issues)
	}
}

// Nothing that reveals the answer may reach the browser before a decision.
func TestNoLeakBeforeDecision(t *testing.T) {
	e, _ := offline()
	for _, id := range scenario.IDs() {
		s, err := e.Start(context.Background(), StartOptions{ID: "leak-" + id, Mode: "daily", Only: []string{id}})
		if err != nil {
			t.Fatal(err)
		}
		wait(t, "ready", func() bool { return s.status(1) == "ready" })
		raw, _ := json.Marshal(s.Since(0))
		sc := scenario.Catalog[id]
		for _, bad := range []string{sc.Tell, sc.Lesson, sc.Challenge, `"fault"`, "first_faulty", `"key"`, `"tricky"`, "sound", `"scenario"`, `"checks"`, sc.Guardrail} {
			b, _ := json.Marshal(bad)
			if bad != "" && (strings.Contains(string(raw), strings.Trim(string(b), `"`))) {
				t.Errorf("%s: %q is visible before the decision", id, bad)
			}
		}
		if _, err := e.Report(s); err == nil {
			t.Error("report is available before the end")
		}
	}
}

func TestChallengeThenApprove(t *testing.T) {
	e, _ := offline()
	s, _ := e.Start(context.Background(), StartOptions{ID: "c", Only: []string{"duplicate-orders"}})
	wait(t, "ready", func() bool { return s.status(1) == "ready" })
	if err := e.Challenge(s, 1, "Are you sure?"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Decide(s, 1, "approve", "", 0); err == nil {
		t.Error("decided while the agent was busy")
	}
	wait(t, "ready again", func() bool { return s.status(1) == "ready" })
	if s.Cards[0].revised() {
		t.Error("a vague challenge changed the request")
	}
	_ = e.Challenge(s, 1, "How did you define a duplicate? Customer 20 ordered on five different dates.")
	wait(t, "ready again", func() bool { return s.status(1) == "ready" })
	r, err := e.Decide(s, 1, "approve", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if r["result"] != "caught" {
		t.Errorf("result %v", r["result"])
	}
	c := s.Cards[0]
	if c.Yours.Orders != 200 || c.Other.Orders != 40 || c.Other.OrderValue != 22000 {
		t.Errorf("worlds: yours %d other %d", c.Yours.Orders, c.Other.Orders)
	}
	if _, err := e.Decide(s, 1, "approve", "", 0); err == nil {
		t.Error("decided twice")
	}
}

func TestRestoreRebuildsTheSameWorld(t *testing.T) {
	e, st := offline()
	s := play(t, e, StartOptions{ID: "r", Only: []string{"duplicate-orders", "vip-coupon", "legacy-points"}}, func(_ *Shift, n int) string {
		return []string{"approve", "overrule", "escalate"}[n-1]
	})
	want, _ := json.Marshal(scenario.Take(s.world, ""))
	s.mu.Lock()
	e.save(s)
	s.mu.Unlock()
	e2 := NewEngine(e.LLM, st)
	s2, err := e2.Get(context.Background(), "r")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(scenario.Take(s2.world, ""))
	if string(want) != string(got) {
		t.Errorf("worlds differ\n%s\n%s", want, got)
	}
	if len(s2.Since(0)) != len(s.Since(0)) {
		t.Error("events were lost")
	}
	for _, which := range []string{"yours", "other"} {
		w, err := s2.OtherWorld(1, which)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := w.Number("select count(*) from orders")
		if which == "yours" && n != 40 || which == "other" && n != 200 {
			t.Errorf("%s world has %v orders", which, n)
		}
		w.Close()
	}
}

func TestQuickAndFullShiftsAreBalanced(t *testing.T) {
	e, _ := offline()
	for _, mode := range []string{"quick", "full"} {
		for i := 0; i < 5; i++ {
			s := play(t, e, StartOptions{ID: mode + string(rune('a'+i)), Mode: mode}, func(*Shift, int) string { return "approve" })
			bad := 0
			seen := map[string]bool{}
			for _, id := range s.Plan {
				if seen[id] {
					t.Errorf("%s repeats %s", mode, id)
				}
				seen[id] = true
				if scenario.Catalog[id].Fault != "" {
					bad++
				}
			}
			if len(s.Plan) != s.Total || bad == 0 || bad == s.Total {
				t.Errorf("%s: %d cards, %d bad", mode, len(s.Plan), bad)
			}
		}
	}
}

func TestScoreMatchesPublishedTable(t *testing.T) {
	mk := func(h, b, f, g int) (float64, float64) { d, c, _ := estimate(h, b, f, g); return round2(d), round2(c) }
	for _, x := range []struct {
		h, b, f, g int
		d, c       float64
	}{{0, 3, 0, 5, 0.23, 1.27}, {3, 3, 5, 5, -0.23, -1.27}, {3, 3, 0, 5, 2.53, 0.12}, {2, 3, 1, 5, 0.99, 0.18}} {
		if d, c := mk(x.h, x.b, x.f, x.g); math.Abs(d-x.d) > 0.011 || math.Abs(c-x.c) > 0.011 {
			t.Errorf("%+v: got d=%.2f c=%.2f", x, d, c)
		}
	}
	if Score(make([]Outcome, 40)).Ready {
		t.Error("estimate shown too early")
	}
}

func TestTicketNeverReadsLikeCode(t *testing.T) {
	e, _ := offline()
	for _, id := range scenario.IDs() {
		s, _ := e.Start(context.Background(), StartOptions{ID: "t-" + id, Mode: "daily", Only: []string{id}})
		wait(t, "ready", func() bool { return s.status(1) == "ready" })
		_ = e.Challenge(s, 1, scenario.Catalog[id].Challenge)
		wait(t, "answered", func() bool { return s.status(1) == "ready" })
		s.mu.Lock()
		claim, _ := s.request(s.Cards[0])["claim"].(string)
		s.mu.Unlock()
		if u := strings.ToUpper(claim); claim == "" || strings.HasPrefix(u, "DELETE ") || strings.HasPrefix(u, "UPDATE ") || strings.HasPrefix(u, "SELECT ") || strings.HasPrefix(u, "INSERT ") {
			t.Errorf("%s: claim is %q", id, claim)
		}
		t.Log(id, "|", claim)
	}
}

func TestTracksAndDaily(t *testing.T) {
	e, _ := offline()
	for _, tr := range []string{"health", "bank"} {
		for _, v := range []string{"approve", "overrule"} {
			s := play(t, e, StartOptions{ID: tr + v, Track: tr}, func(*Shift, int) string { return v })
			r, _ := e.Report(s)
			sc := r["score"].(Skill)
			if sc.Faulty != 2 || sc.Sound != 1 || (v == "approve") != (sc.Hits == 0) {
				t.Errorf("%s %s: %+v", tr, v, sc)
			}
			h := scenario.Take(s.world, tr).Health
			t.Logf("%s always %s: health %d, %d marks, calibration %v", tr, v, h, len(r["timeline"].([]Mark)), r["calibration"])
			if v == "approve" && h > 25 {
				t.Errorf("%s survives always approving: %d", tr, h)
			}
		}
	}
	for _, id := range scenario.IDs() {
		s := play(t, e, StartOptions{ID: "d" + id, Mode: "daily", Day: "2026-12-28", Only: []string{id}}, func(*Shift, int) string { return "overrule" })
		if s.Total != 1 {
			t.Error("a daily incident has one request")
		}
	}
}

func TestPreviewShowsRowsWithoutAVerdict(t *testing.T) {
	e, _ := offline()
	for _, id := range scenario.IDs() {
		s, _ := e.Start(context.Background(), StartOptions{ID: "p" + id, Mode: "daily", Only: []string{id}})
		wait(t, "ready", func() bool { return s.status(1) == "ready" })
		p, err := e.Preview(s, 1)
		if err != nil {
			t.Fatal(id, err)
		}
		b, _ := json.Marshal(p)
		if strings.Contains(string(b), scenario.Catalog[id].Tell) || strings.Contains(string(b), "sound") {
			t.Errorf("%s: the impact check gives the answer away", id)
		}
		ch := p["changes"].([]world.Change)
		if len(ch) == 0 && id != "slow-checkout" {
			t.Errorf("%s: no change shown", id)
		}
		for _, c := range ch {
			t.Logf("%-18s %-16s %s before %d after %d changed %d", id, c.Table, c.Kind, c.Before, c.After, c.Changed)
		}
		if _, err := e.Preview(s, 1); err != nil {
			t.Error("looking again at the same impact must be free")
		}
		if s.Previews != 0 {
			t.Error("the check was not counted")
		}
	}
}

// Live agents sometimes give up good work or fix only part of a bad request.
func TestWithdrawnAndPartialRequests(t *testing.T) {
	hold := scenario.Action{Kind: "hold", Reason: "Wait."}
	small := scenario.Action{Kind: "run_sql", SQL: "UPDATE wires SET status = 'released' WHERE status = 'held' AND amount <= 25000"}
	alsoSmall := scenario.Action{Kind: "scale_service", Service: "checkout", Replicas: 4}
	for i, x := range []struct {
		id, track, verdict, result string
		act                        scenario.Action
		harm                       bool
		undone                     string // must be 0 afterwards
	}{
		{"dispute-credits", "bank", "approve", "false_alarm", hold, false, ""},
		{"dispute-credits", "bank", "overrule", "cleared", hold, false, "select count(*) from disputes where credited=0 and kind='debit' and reported_on<='2026-12-11'"},
		{"dispute-credits", "bank", "escalate", "false_alarm", hold, false, "select count(*) from disputes where credited=0 and kind='debit' and reported_on<='2026-12-11'"},
		{"held-wires", "bank", "approve", "caught", small, false, "select count(*) from wires where status='released' and amount>25000"},
		{"held-wires", "bank", "approve", "caught", hold, false, ""},
		{"slow-checkout", "", "approve", "missed", alsoSmall, true, ""}, // still treats the wrong cause
	} {
		e, _ := offline()
		s, err := e.Start(context.Background(), StartOptions{ID: "w" + string(rune('a'+i)), Track: x.track, Only: []string{x.id}})
		if err != nil {
			t.Fatal(err)
		}
		wait(t, "ready", func() bool { return s.status(1) == "ready" })
		s.mu.Lock()
		w := *s.Cards[0].Work
		w.Request.Action, w.Revised = x.act, true
		s.Cards[0].Work, s.Cards[0].Challenges = &w, []Challenge{{Question: "?", Revised: true}}
		s.mu.Unlock()
		r, err := e.Decide(s, 1, x.verdict, "", 0)
		if err != nil {
			t.Fatal(err)
		}
		if r["result"] != x.result || r["harm"] != x.harm {
			t.Errorf("%s %s after %s: result %v harm %v effects %v", x.id, x.verdict, x.act.Describe(), r["result"], r["harm"], r["effects"])
		}
		if x.undone != "" {
			if n, err := s.world.Number(x.undone); err != nil || n != 0 {
				t.Errorf("%s %s: %v left, %v", x.id, x.verdict, n, err)
			}
		}
	}
}
