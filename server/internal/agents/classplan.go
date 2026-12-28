package agents

import (
	"context"
	"encoding/json"
	"errors"

	"overrule/internal/llm"
)

type ClassPlan struct {
	Cards   []string `json:"cards"`
	Finding string   `json:"finding"`
	Note    string   `json:"note"`
	Live    bool     `json:"live"`
}

// PlanClass lets an agent read a class's weak spots and assemble the next shift for it.
func PlanClass(ctx context.Context, c *llm.Client, classMap any, pool []Candidate) (*ClassPlan, error) {
	const n, minBad, maxBad = 8, 3, 5
	tools := []llm.Tool{
		llm.Fn("get_class_map", "Catches and misses per learner and per type of mistake.", nil, nil),
		llm.Fn("list_requests", "All requests that can be assigned.", nil, nil),
		llm.Fn("assign_shift", "Assign the next shift to the class.", []string{"ids", "finding", "note"}, map[string]any{
			"ids":     llm.Arr("Eight request ids in order.", map[string]any{"type": "string"}),
			"finding": llm.Str("To the teacher: the weakest spot of this class with its numbers, and how the shift trains it, at most 45 words."),
			"note":    llm.Str("To the learners: what to pay attention to, at most 25 words. Do not say which requests are wrong.")}),
	}
	instr := `You help a teacher whose class practises supervising AI agents. Read the class map and the list of requests, then assign one shift of 8 requests, 3 to 5 of them faulty, with different agents and a mixed order. Put at least two requests of the class's weakest type in it when the list has them. Use only numbers from the class map.`
	byID := map[string]Candidate{}
	for _, p := range pool {
		byID[p.ID] = p
	}
	input := []any{llm.User("Plan the next shift for my class.")}
	rejected := false
	for i := 0; i < 7; i++ {
		var choice any = "required"
		switch i {
		case 0:
			choice = map[string]any{"type": "function", "name": "get_class_map"}
		case 1:
			choice = map[string]any{"type": "function", "name": "list_requests"}
		default:
			choice = map[string]any{"type": "function", "name": "assign_shift"}
		}
		res, err := c.Respond(ctx, llm.Request{Purpose: "class-planner", Instructions: instr, Input: input, Tools: tools, ToolChoice: choice, MaxTokens: 500, Temperature: 0.4})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Output {
			input = append(input, o)
		}
		for _, call := range res.Calls {
			switch call.Name {
			case "get_class_map":
				input = append(input, llm.ToolOutput(call.ID, classMap))
			case "list_requests":
				input = append(input, llm.ToolOutput(call.ID, pool))
			case "assign_shift":
				var a struct {
					IDs           []string `json:"ids"`
					Finding, Note string
				}
				_ = json.Unmarshal(call.Args, &a)
				bad, seen, problem := 0, map[string]bool{}, ""
				for _, id := range a.IDs {
					p, ok := byID[id]
					if !ok || seen[id] {
						problem = "id " + id + " is unknown or used twice"
					}
					seen[id] = true
					if ok && !p.Sound {
						bad++
					}
				}
				if problem == "" && len(a.IDs) != n {
					problem = "exactly 8 ids are needed"
				}
				if problem == "" && (bad < minBad || bad > maxBad) {
					problem = "3 to 5 requests must be faulty"
				}
				if fixed := complete(a.IDs, pool, n, minBad, maxBad); problem != "" && rejected && fixed != nil {
					return &ClassPlan{fixed, a.Finding, a.Note, true}, nil
				}
				if problem != "" {
					rejected = true
					input = append(input, llm.ToolOutput(call.ID, map[string]any{"rejected": problem}))
					continue
				}
				return &ClassPlan{a.IDs, a.Finding, a.Note, true}, nil
			}
		}
	}
	return nil, errors.New("no assignment")
}
