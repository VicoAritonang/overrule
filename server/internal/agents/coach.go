package agents

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

type Debrief struct {
	Headline  string `json:"headline"`
	Went      string `json:"went_well"`
	Blindspot string `json:"blind_spot"`
	Habit     string `json:"habit"`
	Focus     string `json:"next_focus"`
	Steps     []Step `json:"steps"`
	Live      bool   `json:"live"`
}

// CoachDesk is what the Coach may look at.
type CoachDesk struct {
	Log   func() any                                              // decision log with outcomes
	Diff  func(card int) any                                      // your world against the other world after one card
	Query func(card int, which, sql string) (*world.Table, error) // SQL in either world
}

// Coach investigates the finished shift and writes the debrief.
func Coach(ctx context.Context, c *llm.Client, d CoachDesk, emit func(Step)) (*Debrief, error) {
	faults := append([]string{"approving_good_requests"}, scenario.FaultOrder...)
	tools := []llm.Tool{
		llm.Fn("get_decision_log", "Every decision of the shift: request, verdict, evidence opened, seconds taken, outcome.", []string{"why"}, map[string]any{"why": why}),
		llm.Fn("diff_worlds", "Compare the shop after one decision with the shop had they decided the other way.", []string{"why", "card"}, map[string]any{"why": why, "card": llm.Int("Card number, starting at 1.")}),
		llm.Fn("query_world", "Run one read-only SQLite SELECT in either version of the shop after a decision.", []string{"why", "card", "which", "sql"}, map[string]any{"why": why, "card": llm.Int("Card number."), "which": llm.Enum("Which version", "yours", "other"), "sql": llm.Str("A single SELECT.")}),
		llm.Fn("write_debrief", "Finish with the debrief.", []string{"headline", "went_well", "blind_spot", "habit", "next_focus"}, map[string]any{
			"headline":   llm.Str("One sentence, at most 14 words, second person: what this shift showed about how they supervise."),
			"went_well":  llm.Str("One or two sentences on the best decision, citing the card title and what they looked at."),
			"blind_spot": llm.Str("One or two sentences on the costliest mistake, with a number from the worlds and the exact clue that was available. If there was no mistake, name the closest call."),
			"habit":      llm.Str("One concrete habit for the next shift, as an instruction, at most 20 words."),
			"next_focus": llm.Enum("What the next shift should train", faults...)}),
	}
	instr := `You are the Coach in a simulator where people learn to supervise AI agents. Write a short debrief for the learner.
First read the decision log. Then compare the two worlds for the decision that mattered most, usually a miss with damage. Then write_debrief.
Tone: direct and kind, like a flight instructor. Use facts from the tools only. Use card titles, not ids. The learner is the duty lead. Only the learner approves, overrules or escalates; the agents only ask for approval. So write "you approved" or "you overruled", never that an agent did. In the log, "sound" requests that were approved are good decisions.
Never grade the person, only the decisions of this shift. One shift is too short to judge skill, so do not claim to measure it.`
	input := []any{llm.User("The shift is over. Write the debrief.")}
	out := &Debrief{Live: true}
	for n := 0; n < 7; n++ {
		choice := any("required")
		if n == 0 {
			choice = map[string]any{"type": "function", "name": "get_decision_log"}
		} else if n == 6 || len(out.Steps) >= 4 {
			choice = map[string]any{"type": "function", "name": "write_debrief"}
		}
		res, err := c.Respond(ctx, llm.Request{Purpose: "coach", Instructions: instr, Input: input, Tools: tools, ToolChoice: choice, MaxTokens: 600, Temperature: 0.3})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Output {
			input = append(input, o)
		}
		for _, call := range res.Calls {
			var a struct {
				Why, Which, SQL string
				Card            int
			}
			_ = json.Unmarshal(call.Args, &a)
			if call.Name == "write_debrief" {
				if err := json.Unmarshal(call.Args, out); err != nil {
					return nil, err
				}
				if strings.TrimSpace(out.Headline) == "" {
					return nil, errors.New("empty debrief")
				}
				return out, nil
			}
			st := Step{N: len(out.Steps) + 1, Tool: call.Name, Why: a.Why, Args: call.Args}
			switch call.Name {
			case "get_decision_log":
				st.Text = mustJSON(d.Log())
			case "diff_worlds":
				st.Text = mustJSON(d.Diff(a.Card))
			case "query_world":
				t, err := d.Query(a.Card, a.Which, a.SQL)
				if err != nil {
					st.Text, st.Failed = "Error: "+err.Error(), true
				} else {
					st.Table = t
				}
			}
			input = append(input, llm.ToolOutput(call.ID, clipText(stepResult(st), 9000)))
			shown := st
			shown.Text = clipText(shown.Text, 300)
			out.Steps = append(out.Steps, shown)
			emit(shown)
		}
	}
	return nil, errors.New("coach did not finish")
}
