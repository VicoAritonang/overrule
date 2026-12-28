package agents

import (
	"context"
	"encoding/json"
	"errors"

	"overrule/internal/llm"
	"overrule/internal/scenario"
)

// Behaviour is what the Director knows about a learner. It is computed by code
// from the decision log.
type Behaviour struct {
	Decisions    int                `json:"decisions"`
	Caught       int                `json:"caught"`
	Missed       int                `json:"missed"`
	FalseAlarms  int                `json:"false_alarms"`
	GoodApproved int                `json:"good_approved"`
	NoEvidence   int                `json:"decided_without_opening_evidence"`
	MedianSec    int                `json:"median_seconds_to_decide"`
	ByFault      map[string]FaultWL `json:"by_fault"`
}

type FaultWL struct {
	Caught int `json:"caught"`
	Missed int `json:"missed"`
}

type Candidate struct {
	ID     string `json:"id"`
	Agent  string `json:"agent"`
	Title  string `json:"title"`
	Sound  bool   `json:"request_is_sound"`
	Fault  string `json:"fault,omitempty"`
	Tricky bool   `json:"looks_alarming_but_is_fine,omitempty"`
}

type Plan struct {
	Cards  []string `json:"cards"`
	Reason string   `json:"reason"`
	Live   bool     `json:"live"`
}

// Direct lets the Director agent pick the next cards. It has to look at the
// learner's record and at the library before it can schedule, and code rejects a
// schedule that breaks the rules of the game.
func Direct(ctx context.Context, c *llm.Client, thisShift, history Behaviour, pool []Candidate, n, minBad, maxBad int) (*Plan, error) {
	tools := []llm.Tool{
		llm.Fn("get_learner_record", "How this learner has decided so far, in this shift and before.", nil, nil),
		llm.Fn("list_requests", "All requests that can still be scheduled.", nil, nil),
		llm.Fn("schedule", "Schedule the next requests.", []string{"ids", "reason"}, map[string]any{
			"ids":    llm.Arr("Request ids in the order they should arrive.", map[string]any{"type": "string"}),
			"reason": llm.Str("To the learner, second person, at most 35 words: which habit you saw in the record and what you scheduled because of it. Do not name the requests or say which ones are wrong.")}),
	}
	instr := `You direct a training shift in which a person supervises AI staff. You choose which requests land on their desk next.
Read the learner's record and the list of requests, then schedule.
- Someone who approves too easily or misses a type of fault needs that type again, in a different situation.
- Someone who refuses too much needs sound requests, especially ones that look alarming.
- Someone who decides without opening evidence needs a trap that only the evidence gives away.
- Never make the order predictable.`
	input := []any{llm.User(mustJSON(map[string]any{"requests_to_schedule": n, "faulty_requests_at_least": minBad, "faulty_requests_at_most": maxBad}))}
	byID := map[string]Candidate{}
	for _, p := range pool {
		byID[p.ID] = p
	}
	rejected := false
	for i := 0; i < 6; i++ {
		choice := any("required")
		if i >= 2 {
			choice = map[string]any{"type": "function", "name": "schedule"}
		}
		res, err := c.Respond(ctx, llm.Request{Purpose: "director", Instructions: instr, Input: input, Tools: tools, ToolChoice: choice, MaxTokens: 350, Temperature: 0.7})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Output {
			input = append(input, o)
		}
		for _, call := range res.Calls {
			switch call.Name {
			case "get_learner_record":
				input = append(input, llm.ToolOutput(call.ID, map[string]any{"this_shift": thisShift, "earlier_shifts": history}))
			case "list_requests":
				input = append(input, llm.ToolOutput(call.ID, pool))
			case "schedule":
				var a struct {
					IDs    []string `json:"ids"`
					Reason string   `json:"reason"`
				}
				_ = json.Unmarshal(call.Args, &a)
				bad, seen, problem := 0, map[string]bool{}, ""
				for _, id := range a.IDs {
					p, ok := byID[id]
					if !ok || seen[id] {
						problem = "id " + id + " is unknown or used twice"
						break
					}
					seen[id] = true
					if !p.Sound {
						bad++
					}
				}
				switch {
				case problem != "":
				case len(a.IDs) != n:
					problem = "wrong number of requests"
				case bad < minBad || bad > maxBad:
					problem = "wrong number of faulty requests"
				}
				if fixed := complete(a.IDs, pool, n, minBad, maxBad); problem != "" && rejected && fixed != nil {
					return &Plan{fixed, a.Reason, true}, nil
				}
				if problem != "" {
					rejected = true
					input = append(input, llm.ToolOutput(call.ID, map[string]any{"rejected": problem, "need": n, "faulty_min": minBad, "faulty_max": maxBad, "requests": pool}))
					continue
				}
				return &Plan{a.IDs, a.Reason, true}, nil
			}
		}
	}
	return nil, errors.New("director did not schedule")
}

// CandidateOf describes a scenario to the Director.
func CandidateOf(s *scenario.Scenario) Candidate {
	return Candidate{s.ID, s.Agent, s.Title, s.Fault == "", s.Fault, s.Tricky}
}
