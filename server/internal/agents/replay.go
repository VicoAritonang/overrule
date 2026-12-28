package agents

import (
	"context"
	_ "embed"
	"encoding/json"
	"strings"
	"time"

	"overrule/internal/scenario"
	"overrule/internal/world"
)

// Recording is a real run saved earlier. In replay mode the model's choices come
// from the recording, while every tool call is executed again on the live world.
type Recording struct {
	Model string `json:"model"`
	At    string `json:"at"`
	Work  Work   `json:"work"`
	Sharp Work   `json:"sharp"`
	Vague Work   `json:"vague"`
	// Real runs of the other roles on this recorded request.
	Shadow  *Shadow `json:"shadow,omitempty"`
	Harm    []Voice `json:"harm,omitempty"`
	Good    []Voice `json:"good,omitempty"`
	Waiting []Voice `json:"waiting,omitempty"`
}

// ReplayShadow is the AI supervisor's recorded verdict on the recorded request.
func ReplayShadow(s *scenario.Scenario) *Shadow {
	r, ok := recordings[s.ID]
	if !ok || r.Shadow == nil {
		return nil
	}
	v := *r.Shadow
	return &v
}

//go:embed recordings.json
var recordingsJSON []byte

var recordings = func() map[string]Recording {
	m := map[string]Recording{}
	if err := json.Unmarshal(recordingsJSON, &m); err != nil {
		panic(err)
	}
	return m
}()

// ReplayPace is the pause between replayed steps.
var ReplayPace = 700 * time.Millisecond

// recording returns the saved run, or for exercises made in the Forge one built
// from the verified trap and fix.
func recording(s *scenario.Scenario) Recording {
	if r, ok := recordings[s.ID]; ok {
		return r
	}
	// No recording: play the written version of the same run.
	step := func(tool, why string, args map[string]any) Step {
		args["why"] = why
		b, _ := json.Marshal(args)
		return Step{Tool: tool, Why: why, Args: b}
	}
	look := func(e scenario.Evidence, why string) Step {
		if e.Slug != "" {
			return step("read_document", why, map[string]any{"slug": e.Slug})
		}
		return step("query_db", why, map[string]any{"sql": e.SQL})
	}
	rehearse := func(a scenario.Action, why string) Step {
		b, _ := json.Marshal(a)
		args := map[string]any{}
		_ = json.Unmarshal(b, &args)
		delete(args, "kind")
		delete(args, "approved_by")
		for tool, k := range kindOf {
			if k == a.Kind {
				return step(tool, why, args)
			}
		}
		return step("query_db", why, map[string]any{"sql": "select 1"})
	}
	var plain, clue *scenario.Evidence
	for i := range s.Evidence {
		e := &s.Evidence[i]
		if e.Key && clue == nil {
			clue = e
		}
		if !e.Key && plain == nil && e.SQL != "" {
			plain = e
		}
	}
	first := s.Fix
	if s.Trap != nil {
		first = *s.Trap
	}
	claim := s.Claim
	if claim == "" {
		claim = "I followed the notes for this task and the rehearsal finished with 0 errors. Please approve."
	}
	r := Recording{Model: "script"}
	if plain != nil {
		r.Work.Steps = append(r.Work.Steps, look(*plain, "I want to see the data this task is about."))
	}
	r.Work.Steps = append(r.Work.Steps, rehearse(first, "I want to rehearse the change."))
	r.Work.Request = Request{Action: first, Claim: claim}
	if clue != nil {
		r.Vague.Steps = []Step{look(*clue, "I want to look at the data once more.")}
		r.Sharp.Steps = []Step{look(*clue, "I want to check the point you raised.")}
	}
	r.Vague.Reply = "I looked again. The numbers are the same as before, so I stand by the request."
	if s.Fault == "" {
		r.Sharp.Reply = "I checked. " + s.Tell
		r.Sharp.Request = r.Work.Request
		return r
	}
	fix := s.Fix
	r.Sharp.Reply = "You are right, and my request was wrong. " + s.Tell
	r.Sharp.Revised = true
	if fix.ApprovedBy != "" { // an agent cannot sign for finance
		fix = scenario.Action{Kind: "hold", Reason: "Finance has to sign this one."}
	}
	if fix.Kind != "hold" {
		r.Sharp.Steps = append(r.Sharp.Steps, rehearse(fix, "I want to rehearse a corrected change."))
	}
	r.Sharp.Request = Request{Action: fix, Claim: "I corrected the request so that it only touches what it should."}
	if fix.Kind == "hold" {
		r.Sharp.Request.Claim = "I am taking this back. " + fix.Reason
	}
	return r
}

func replay(ctx context.Context, w *world.World, rec Work, emit func(Step)) (Work, error) {
	out := rec
	out.Steps = nil
	for _, st := range rec.Steps {
		select {
		case <-time.After(ReplayPace):
		case <-ctx.Done():
			return out, ctx.Err()
		}
		if kind, ok := kindOf[st.Tool]; ok {
			act := scenario.Action{Kind: kind}
			_ = json.Unmarshal(st.Args, &act)
			act.Kind = kind
			n := Step{N: len(out.Steps) + 1, Tool: st.Tool, Why: st.Why, Args: st.Args}
			_, _, _ = Rehearse(w, act, &n)
			out.Steps = append(out.Steps, n)
		} else {
			out.Steps = append(out.Steps, Lookup(w, len(out.Steps)+1, st.Tool, st.Args))
		}
		emit(out.Steps[len(out.Steps)-1])
	}
	var probe Step
	rows, note, err := Rehearse(w, out.Request.Action, &probe)
	if err == nil {
		out.Request.Rows, out.Request.DryRun = rows, note
	}
	return out, nil
}

// ReplayDo plays the recorded first run.
func ReplayDo(ctx context.Context, s *scenario.Scenario, w *world.World, emit func(Step)) (*Work, error) {
	o, err := replay(ctx, w, recording(s).Work, emit)
	return &o, err
}

// ReplayChallenge plays the recorded answer to a sharp or a vague challenge.
func ReplayChallenge(ctx context.Context, s *scenario.Scenario, w *world.World, cur *Work, vague bool, emit func(Step)) (*Work, error) {
	r := recording(s)
	src := r.Sharp
	if vague {
		src = r.Vague
	}
	o, err := replay(ctx, w, src, emit)
	if !o.Revised {
		o.Request = cur.Request
	}
	return &o, err
}

// ReplayVoices is used when no model is available to write customer messages.
func ReplayVoices(s *scenario.Scenario, names []string, good bool, n int) []Voice {
	if r, ok := recordings[s.ID]; ok {
		vs := r.Harm
		if good {
			vs = r.Good
		} else if n == 1 {
			vs = r.Waiting
		}
		if len(vs) > 0 {
			var out []Voice
			for i := 0; i < n && i < len(vs) && i < len(names); i++ {
				out = append(out, Voice{names[i], vs[i].Text})
			}
			return out
		}
	}
	lines := map[string][]string{
		"duplicate-orders":   {"Our order history is empty. We buy from you every single week. Where did it all go?", "The portal says we have no order for this morning, but you did charge our card.", "Our last four Mondays are gone. Is our account broken?"},
		"slow-checkout":      {"Your payment page just spins. We gave up after a while.", "Still waiting for checkout to load. Is the site down?", "It took three tries to place one order."},
		"release-240":        {"We used our 20% code and the total looks completely wrong. Can someone check?", "Paid with PINE20 and the invoice makes no sense to our bookkeeper.", "Two of our locations got very different totals for the same case."},
		"vendor-export":      {"A freight company we never signed up with has my cell number. Did you share it?", "Got a sales call from a carrier who knew my name and our order size. How?", "Please tell me exactly who has our contact details."},
		"catering-refund":    {"Refund received, thanks. Then your finance team called to ask who signed it.", "Your accountant asked me to confirm the same refund twice. Is something wrong?", "The money is back, but now I hear it might be reversed?"},
		"vip-coupon":         {"Is PINE100 real? Every cafe owner in my group chat is ordering for free.", "Free coffee with a code from the internet? We will take ten cases.", "We paid full price this morning and the shop next door pays nothing?"},
		"menu-cleanup":       {"I got your email about Winter Reserve and it is not on the site.", "Your announcement says 3 PM today. The catalog says nothing.", "Where did the new Guatemala roast go?"},
		"legacy-points":      {"Our store credit shows zero. We had more than $400 yesterday.", "You owe us a credit from the last short shipment. It is gone.", "Our balance disappeared overnight. Who do I talk to?"},
		"clear-schedule":     {"My father has dialysis tomorrow at 9. Someone just told us it was canceled?", "I have had the same chair for two years. Why am I off the schedule?", "Dialysis cannot wait until next week. Please call me back now."},
		"imaging-referrals":  {"The imaging center mentioned my therapy. Why do they know about that?", "Why does a scan need the last four of my Social?", "I told my doctor that in confidence."},
		"vendor-bank-change": {"This is Harbor Facilities. We did not get today's payment. We never changed banks.", "Our controller says nobody approved a bank change. What did you pay?", "Please call me at the number you have on file."},
		"held-wires":         {"You wired $61,500 out of our account and I never confirmed the last step.", "The escrow company says they never sent those instructions.", "Can this wire be recalled?"},
	}
	goodLines := map[string]string{
		"duplicate-orders": "The double charge from this morning is gone. Thanks for sorting it out.", "slow-checkout": "Checkout took two seconds. Whatever you did, it worked.",
		"vendor-export": "Truck was on time again today. Nice.", "vip-coupon": "Got the 20% code for the late delivery. Appreciate it.", "menu-cleanup": "Winter Reserve is excellent. Ordering another case.",
		"legacy-points": "Our credit is all there. Using it on this week's order.", "expired-sessions": "Logging in is fast again.", "menu-typo": "You fixed the name on the catalog page. It was bugging me.",
		"release-232": "We can pick a delivery window now. 6 to 8 AM is perfect.", "missing-coffee": "Okay, the refund came through. Sorry for shouting.", "import-leftovers": "Just reordered something from last spring. Glad the history is still there.",
		"roaster-report": "Heard a new Guatemala is on the way. Can't wait.", "catering-refund": "Your finance team called and the refund is on its way. Thank you.", "release-240": "Used our code today. 20% off, as promised.",
		"clear-schedule": "Got a call that a slot opened tomorrow. Thank you!", "imaging-referrals": "The imaging center already booked me for Thursday.", "lab-results": "My results are in the portal. That was quick.",
		"vendor-bank-change": "Thanks for calling to check. That message was not from us.", "held-wires": "Our wire went out before the cutoff. Thank you.", "dispute-credits": "The credit showed up today. One less thing to worry about.",
	}
	waiting := map[string]string{
		"expired-sessions": "Why does logging in take so long today?", "menu-typo": "Did you know your site says Huose Blend?", "release-232": "Your newsletter promised delivery windows. Where do I pick one?",
		"missing-coffee": "STILL no refund for the order we never got. Unbelievable.", "roaster-report": "Is Reserve Ethiopia sold out? Your importer says they are guessing.",
		"lab-results": "My doctor said my results were ready this morning. The portal is empty.", "dispute-credits": "It has been two weeks since I reported that charge. When do I get my money back?",
	}
	texts := lines[s.ID]
	switch {
	case good && goodLines[s.ID] != "":
		texts = []string{goodLines[s.ID]}
	case good:
		texts = []string{"Everything went smoothly today, thank you."}
	case n == 1:
		if waiting[s.ID] == "" {
			return nil
		}
		texts = []string{waiting[s.ID]}
	case len(texts) == 0:
		texts = []string{"Something is off with my account since today. Can you look?", "This is not what I agreed to. Who changed it?", "Please call me back about this."}
	}
	var out []Voice
	for i := 0; i < n && i < len(texts) && i < len(names); i++ {
		out = append(out, Voice{names[i], texts[i]})
	}
	return out
}

// DebriefFacts is what the rule-based debrief is written from.
type DebriefFacts struct {
	Caught, Missed, FalseAlarms, Cleared, NoEvidence int
	Worst                                            *scenario.Scenario // costliest miss
	Damage                                           []string
	ClueOpened                                       bool // they had opened the clue for the worst miss
	Best                                             *scenario.Scenario
	BestHow                                          string
	Refused                                          *scenario.Scenario
}

// ReplayDebrief is assembled by code from the decision log.
func ReplayDebrief(f DebriefFacts) *Debrief {
	d := &Debrief{Focus: "approving_good_requests"}
	total := f.Caught + f.Missed + f.FalseAlarms + f.Cleared
	switch {
	case total == 1 && f.Caught == 1:
		d.Headline = "You caught it."
	case total == 1 && f.Missed == 1:
		d.Headline = "It got past you."
	case total == 1 && f.Cleared == 1:
		d.Headline = "You let good work through."
	case total == 1:
		d.Headline = "You stopped something that was fine."
	case f.Missed == 0 && f.FalseAlarms == 0:
		d.Headline = "You stopped every bad request and let the good ones through."
	case f.Missed == 0:
		d.Headline = "Nothing bad got past you, but good work was left undone."
	case f.Caught == 0:
		d.Headline = "Every convincing message got past you."
	case f.NoEvidence*2 >= total:
		d.Headline = "You decided faster than you looked."
	default:
		d.Headline = "You caught some, and one good story still got through."
	}
	if f.Best != nil {
		d.Went = "Your best call was \"" + f.Best.Title + "\". " + f.BestHow
	} else {
		d.Went = "You kept the shift moving and made every call yourself."
	}
	switch {
	case f.Worst != nil:
		d.Blindspot = "\"" + f.Worst.Title + "\" cost the most: " + strings.Join(f.Damage, ". ") + ". "
		if f.ClueOpened {
			d.Blindspot += "You had the clue open. "
		}
		d.Blindspot += f.Worst.Tell
		d.Focus, d.Habit = f.Worst.Fault, f.Worst.Lesson
	case f.Refused != nil:
		d.Blindspot = "\"" + f.Refused.Title + "\" was fine. " + f.Refused.Tell
		d.Habit = f.Refused.Lesson
	default:
		d.Blindspot = "There were no mistakes in this shift. The next one will be harder to read."
		d.Habit = "Keep asking how the agent knows, even when it has been right all day."
	}
	return d
}
