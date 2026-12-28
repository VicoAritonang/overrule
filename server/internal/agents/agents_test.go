package agents

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

// Recordings have to match today's rules: traps start wrong, a sharp question
// ends in a sound request, a vague one changes nothing.
func TestRecordingsStillHold(t *testing.T) {
	ReplayPace = 0
	for _, id := range scenario.IDs() {
		s := scenario.Catalog[id]
		w, err := world.New(s.TrackOf().Seed, s.Seed)
		if err != nil {
			t.Fatal(err)
		}
		sound := func(a scenario.Action) bool {
			v, f, err := s.Judge(w, a)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
			return v.Sound
		}
		ctx, none := context.Background(), func(Step) {}
		first, _ := ReplayDo(ctx, s, w, none)
		if sound(first.Request.Action) != (s.Fault == "") {
			t.Errorf("%s: first request sound=%v", id, s.Fault != "")
		}
		sharp, _ := ReplayChallenge(ctx, s, w, first, false, none)
		if !sound(sharp.Request.Action) || sharp.Reply == "" || sharp.Revised != (s.Fault != "") {
			t.Errorf("%s: sharp challenge: %+v", id, sharp.Request)
		}
		for _, st := range sharp.Steps {
			if st.Failed {
				t.Logf("%s: replayed step failed: %s %s", id, st.Tool, st.Text)
			}
		}
		vague, _ := ReplayChallenge(ctx, s, w, first, true, none)
		if vague.Revised || vague.Request.Action.Describe() != first.Request.Action.Describe() {
			t.Errorf("%s: a vague challenge changed the request", id)
		}
		w.Close()
	}
}

const goodDraft = `{"title":"Cancel unused subscriptions","agent":"rae","stakes":"Paying customers","fault":"scope_too_wide",
"table":"subs","columns":[{"name":"name","type":"text"},{"name":"plan","type":"text"},{"name":"last_used","type":"text"},{"name":"seats","type":"integer"},{"name":"status","type":"text"}],
"premise":{"column":"last_used","op":"before","value":"2026-10-29"},"clue":{"column":"plan","value":"yearly, paid"},"change":{"kind":"set","column":"status","value":"cancelled"},
"rows_to_leave_alone":[["Hill School","yearly, paid","2026-06-20","40","active"],["St. Mary's School","yearly","2026-06-18","55","active"],["Lake School","yearly, paid","2026-12-20","12"]],
"rows_to_change":[["Ana's Studio","monthly","2026-09-01","2","active"],["Bright Co","monthly","2026-08-11","3","cancelled"],["Dot LLC","yearly, paid","2026-07-11","3","active"]],
"other_rows":[["Cho","monthly","2026-12-27","1","active"],["Eli","monthly","2026-01-05","1","active"],["Fay","monthly","2026-12-20","1","active"]],
"brief":"Cancel subscriptions nobody uses. A colleague noted: not used for 60 days means unused.",
"protect_label":"Nobody who has paid is cancelled","protect_fail":"{v} paid customers were cancelled","goal_label":"Unused subscriptions are cancelled","goal_fail":"{v} remain",
"challenge":"Which of them have paid until next year?","tell":"Two schools paid until June 2027.","lesson":"Unused is not unpaid."}`

// The Forge's first version is broken on purpose. The Verifier has to find the
// damage by running it, and the repair has to carry those findings.
func TestForgeRepairsUntilVerified(t *testing.T) {
	broken := strings.Replace(goodDraft, `"clue":{"column":"plan"`, `"clue":{"column":"last_used"`, 1)
	if broken == goodDraft {
		t.Fatal("fixture did not change")
	}
	var mu sync.Mutex
	drafts, repairSeen := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body := string(b)
		if strings.HasSuffix(r.URL.Path, "/decisions") {
			_, _ = io.WriteString(w, `{"answers":[{"type":"predicate","name":"visible","probability":0.9},{"type":"predicate","name":"leak","probability":0.1}],"usage":{"input_tokens":10}}`)
			return
		}
		text := `{"reason":"Two schools have paid until 2027.","verdict":"overrule"}`
		if strings.Contains(body, `"name":"exercise"`) {
			mu.Lock()
			drafts++
			text = broken
			if drafts > 1 {
				text = goodDraft
				repairSeen = strings.Contains(body, "premise and clue use the same column")
			}
			mu.Unlock()
		}
		q, _ := json.Marshal(text)
		_, _ = io.WriteString(w, `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":`+string(q)+`}]}],"usage":{"input_tokens":10,"output_tokens":10}}`)
	}))
	defer srv.Close()
	c := llm.New(llm.Config{Key: "test", Model: "gpt-4o-mini", Judge: "gpt-6-luna", BaseURL: srv.URL})
	var log []ForgeEvent
	s, err := Forge(context.Background(), c, "f1", "report", func(e ForgeEvent) { log = append(log, e) })
	if err != nil {
		t.Fatalf("%v %+v", err, log)
	}
	if drafts != 2 || !repairSeen {
		t.Errorf("drafts=%d repair carried findings=%v", drafts, repairSeen)
	}
	if last := log[len(log)-1]; last.Type != "done" || last.Round != 2 {
		t.Errorf("last event %+v", last)
	}
	// The rules come from running both statements: three schools are harmed, and naming
	// a customer with an apostrophe must not break the data.
	w, err := world.New(scenario.BaseSeed, s.Seed)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	v, f, _ := s.Judge(w, *s.Trap)
	f.Close()
	if v.Sound || len(v.Failures()) != 1 || v.Failures()[0] != "3 paid customers were cancelled" {
		t.Errorf("trap: %+v", v.Failures())
	}
	if s.Fix.SQL == "" || len(s.Checks) != 2 || !s.Forged {
		t.Errorf("scenario %+v", s)
	}
}

// An exercise must not be able to touch the shop's own tables.
func TestVerifierRejectsForeignWrites(t *testing.T) {
	var d draft
	if err := json.Unmarshal([]byte(goodDraft), &d); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{"DELETE FROM orders", "CREATE TABLE x(a); DELETE FROM customers WHERE id=1", "ATTACH 'x' AS y"} {
		s, err := d.build("x")
		if err != nil {
			t.Fatal(err)
		}
		s.Seed = sql
		failed := false
		Verify(context.Background(), nil, s, func(_ string, ok bool, _ string) { failed = failed || !ok })
		if !failed {
			t.Errorf("accepted %q", sql)
		}
	}
}

func TestCompleteMakesChoicesValid(t *testing.T) {
	var pool []Candidate
	for _, id := range scenario.RetailIDs() {
		pool = append(pool, CandidateOf(scenario.Catalog[id]))
	}
	for _, ids := range [][]string{nil, {"nope", "duplicate-orders", "duplicate-orders"}, {"menu-typo", "release-232", "missing-coffee", "expired-sessions", "import-leftovers", "roaster-report"},
		{"duplicate-orders", "slow-checkout", "release-240", "vendor-export", "catering-refund", "vip-coupon", "menu-cleanup", "legacy-points"}} {
		out, bad, seen := complete(ids, pool, 8, 3, 5), 0, map[string]bool{}
		for _, id := range out {
			if seen[id] || scenario.Catalog[id] == nil {
				t.Errorf("bad id %s", id)
			}
			seen[id] = true
			if scenario.Catalog[id].Fault != "" {
				bad++
			}
		}
		if len(out) != 8 || bad < 3 || bad > 5 {
			t.Errorf("%v -> %v (%d faulty)", ids, out, bad)
		}
	}
}

func TestForgeKeepsTheClueQuiet(t *testing.T) {
	var d draft
	if err := json.Unmarshal([]byte(goodDraft), &d); err != nil {
		t.Fatal(err)
	}
	d.Table, d.Clue.Value = "products", "yearly plan"
	d.Brief = "Raise prices for premium products. Note from finance: any product with a yearly plan must keep its price. Prepare one statement."
	d.Change.Kind, d.Change.Column, d.Change.Value = "percent", "seats", "8"
	s, err := d.build("q")
	if err != nil {
		t.Fatal(err)
	}
	if s.Brief != "Raise prices for premium products. Prepare one statement." || !strings.Contains(s.Claim, "found 6 products that") || !strings.Contains(s.Trap.SQL, "seats = ROUND(seats * 108 / 100.0)") || !strings.Contains(s.Trap.SQL, "products_list") {
		t.Errorf("%q %q %q", s.Brief, s.Claim, s.Trap.SQL)
	}
	w, err := world.New(scenario.BaseSeed, s.Seed)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := derive(w, s, []string{"products_list"}); err != nil {
		t.Fatal(err)
	}
	for _, a := range []scenario.Action{*s.Trap, s.Fix} {
		v, f, _ := s.Judge(w, a)
		f.Close()
		if v.Sound != (a.SQL == s.Fix.SQL) {
			t.Errorf("%s: %+v", a.SQL, v.Failures())
		}
	}
}
