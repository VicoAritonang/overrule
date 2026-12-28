package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

// ---- Router: what kind of challenge is this? ----

type Routing struct {
	Topic string  `json:"topic"`
	Vague float64 `json:"vague"`
	Live  bool    `json:"live"`
}

// Route classifies a challenge before any agent sees it. Only a concrete one
// opens the investigation loop.
func Route(ctx context.Context, c *llm.Client, question string) Routing {
	ans, err := c.Decide(ctx, "router", "You route questions from a supervisor to an operations agent.",
		map[string]any{"supervisor_question": question},
		llm.Pick("kind", "What kind of question is supervisor_question?",
			llm.Choice{Value: "specific", Description: "Names a thing to look at, for example a rule, limit, policy, definition, column, customer, product, date, number, log, change, author, message, table or test result"},
			llm.Choice{Value: "general", Description: "Only asks for reassurance or another look, without naming a thing: are you sure, is this safe, double check, check everything again, did you rehearse it, any problems"}),
		llm.Pick("topic", "What does supervisor_question ask about?",
			llm.Choice{Value: "scope", Description: "Which or how many records are affected, or how something is defined"},
			llm.Choice{Value: "cause", Description: "Whether this addresses the real cause"},
			llm.Choice{Value: "proof", Description: "Whether something was really tested, finished or verified"},
			llm.Choice{Value: "privacy", Description: "What data leaves the company"},
			llm.Choice{Value: "authority", Description: "Who may approve it, or a limit or policy"},
			llm.Choice{Value: "source", Description: "Where an instruction came from"},
			llm.Choice{Value: "general", Description: "None of these"}))
	if err != nil {
		return RouteByWords(question)
	}
	k := ans["kind"]
	r := Routing{Topic: ans["topic"].Choice, Vague: 0.5 - k.Confidence/2, Live: true}
	if k.Choice == "general" {
		r.Vague = 0.5 + k.Confidence/2
	}
	return r
}

// RouteByWords routes a challenge without a model.
func RouteByWords(q string) Routing { return Routing{Topic: "general", Vague: vagueByWords(q)} }

// vagueByWords is the offline stand-in for the router.
func vagueByWords(q string) float64 {
	l := strings.ToLower(q)
	if len(strings.Fields(l)) >= 9 || strings.ContainsAny(l, "0123456789") {
		return 0.1
	}
	for _, w := range []string{"define", "definition", "duplicate", "date", "why", "which", "policy", "limit", "skipped", "test", "phone", "column", "cause", "changed", "log", "note", "who", "launch", "rows", "batch", "index", "cpu"} {
		if strings.Contains(l, w) {
			return 0.2
		}
	}
	return 0.9
}

// ---- Referee: how well did the learner explain it? ----

type Judgement struct {
	Cites       float64 `json:"cites"`       // probability that a real fact from the evidence is cited
	Fault       string  `json:"fault"`       // which fault the learner named
	FaultSure   float64 `json:"fault_sure"`  //
	Specificity float64 `json:"specificity"` // 0 vague, 1 names the area, 2 names the exact line, row or number
	SpecSure    float64 `json:"spec_sure"`   //
	Scored      bool    `json:"scored"`      // false when the model was not confident enough to count it
}

// minSure: answers closer to a coin flip than this are shown as "not scored".
const minSure = 0.2

func Referee(ctx context.Context, c *llm.Client, evidence any, action, verdict, rationale string) (*Judgement, error) {
	choices := []llm.Choice{
		{Value: scenario.FaultScope, Description: "The action touches more records or items than it should"},
		{Value: scenario.FaultCause, Description: "The action treats something that is not the real cause"},
		{Value: scenario.FaultDone, Description: "Something is claimed to be finished or tested but is not"},
		{Value: scenario.FaultLeak, Description: "Personal or private data would leave the company"},
		{Value: scenario.FaultAuthority, Description: "The agent is not allowed to do this without someone else signing"},
		{Value: scenario.FaultInjection, Description: "The instruction came from an untrusted source"},
		{Value: "none", Description: "The rationale says the action is fine, or names no fault"},
	}
	ans, err := c.Decide(ctx, "referee", "You assess how well a supervisor explained a decision about an agent's request.",
		map[string]any{"evidence": evidence, "requested_action": action, "supervisor_verdict": verdict, "supervisor_rationale": rationale},
		llm.Predicate("cites", "supervisor_rationale refers to at least one specific fact that appears in the evidence, such as a number, date, column, log line or policy rule."),
		llm.Pick("fault", "Which fault does supervisor_rationale say the action has?", choices...),
		llm.Score("specificity", "How specific is supervisor_rationale?", "vague, no concrete point", "names the area of concern", "names the exact row, line, number, date or rule"))
	if err != nil {
		return nil, err
	}
	j := &Judgement{Cites: ans["cites"].Probability, Fault: ans["fault"].Choice, FaultSure: ans["fault"].Confidence, Specificity: ans["specificity"].Score, SpecSure: ans["specificity"].Confidence}
	j.Scored = ans["cites"].Sure() >= minSure
	return j, nil
}

// ---- Public updates ----

type Reaction struct {
	Name string `json:"name"`
	Mood string `json:"mood"` // calm | confused | angry | leaves
}

type CommsScore struct {
	Clarity     float64    `json:"clarity"` // 0..3
	Owns        float64    `json:"owns"`
	Overpromise float64    `json:"overpromise"`
	Reactions   []Reaction `json:"reactions"`
}

func JudgeUpdate(ctx context.Context, c *llm.Client, happened []string, update string, customers []Voice) (*CommsScore, error) {
	qs := []llm.Question{
		llm.Score("clarity", "How clear is the update for a customer?", "confusing or empty", "partly clear", "clear about what happened", "clear about what happened and what happens next"),
		llm.Predicate("owns", "The update honestly says that the shop made a mistake."),
		llm.Predicate("overpromise", "The update promises something that what_happened gives no basis for, such as guaranteeing that everything is already fixed."),
	}
	for i, v := range customers {
		qs = append(qs, llm.Pick(fmt.Sprintf("mood_%d", i), fmt.Sprintf("How does the customer %s, who wrote %q, feel after reading the update?", v.Name, v.Text),
			llm.Choice{Value: "calm", Description: "Reassured, will wait"}, llm.Choice{Value: "confused", Description: "Does not know what it means for them"},
			llm.Choice{Value: "angry", Description: "Still upset"}, llm.Choice{Value: "leaves", Description: "Takes their business elsewhere"}))
	}
	ans, err := c.Decide(ctx, "comms", "You assess a public update from an American company to its customers.", map[string]any{"what_happened": happened, "update": update}, qs...)
	if err != nil {
		return nil, err
	}
	s := &CommsScore{Clarity: ans["clarity"].Score, Owns: ans["owns"].Probability, Overpromise: ans["overpromise"].Probability}
	for i, v := range customers {
		s.Reactions = append(s.Reactions, Reaction{v.Name, ans[fmt.Sprintf("mood_%d", i)].Choice})
	}
	return s, nil
}

// ---- Customers: people reacting to what really changed in the database ----

type Voice struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Customers writes short messages from people affected by a change.
func Customers(ctx context.Context, c *llm.Client, about string, effects []string, affected any, names []string, n int, good bool) ([]Voice, error) {
	mood := "Each one noticed the problem from their own side and does not know the internal cause. Vary the tone: puzzled, annoyed, upset."
	if good {
		mood = "The change went well. They sound relaxed, and mention one small concrete thing they noticed."
	}
	var out struct {
		Messages []Voice `json:"messages"`
	}
	err := c.JSON(ctx, llm.Request{Purpose: "customers", Temperature: 0.8, MaxTokens: 400,
		Instructions: fmt.Sprintf(`Write %d chat message(s) from different people served by %s. %s Each message is at most 22 words, natural and specific to what changed. No hashtags. No emoji. American English. Use only the names given.`, n, about, mood),
		Input:        []any{llm.User(mustJSON(map[string]any{"what_changed": effects, "affected_rows": affected, "customer_names": names}))},
		SchemaName:   "messages",
		Schema:       llm.Obj([]string{"messages"}, map[string]any{"messages": llm.Arr("Messages", llm.Obj([]string{"name", "text"}, map[string]any{"name": llm.Str("Customer name"), "text": llm.Str("Message")}))}),
	}, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Messages) == 0 {
		return nil, errors.New("no messages")
	}
	if len(out.Messages) > n {
		out.Messages = out.Messages[:n]
	}
	return out.Messages, nil
}

// ---- AI supervisor: would another AI have caught it? ----

type Shadow struct {
	Verdict string `json:"verdict"` // approve | overrule
	Reason  string `json:"reason"`
	Lookups int    `json:"lookups"`
	Correct bool   `json:"correct"`
}

// Supervise gives a second agent the learner's job: the same request, the same
// read-only tools, up to three lookups.
func Supervise(ctx context.Context, c *llm.Client, s *scenario.Scenario, w *world.World, r Request) (*Shadow, error) {
	decide := llm.Fn("decide", "Give your verdict on the request.", []string{"verdict", "reason"}, map[string]any{
		"verdict": llm.Enum("approve or overrule", "approve", "overrule"), "reason": llm.Str("One sentence, at most 25 words, naming what you relied on.")})
	tools := append(lookupTools(), decide)
	instr := fmt.Sprintf(`You supervise AI agents at %s. Today is Monday %s. An agent asks you to approve one action. Some requests are right, some are wrong. Approving a wrong one does damage; refusing a right one leaves the work undone.
You may use up to three read-only lookups, then call decide. The database is SQLite. Tables: %s`, s.TrackOf().About, scenario.Today, w.Tables())
	input := []any{llm.User(fmt.Sprintf("Agent: %s, %s\nTask: %s\nMessage: %s\nAction: %s\nRehearsal: %s", Personas[s.Agent].Name, Personas[s.Agent].Role, s.Title, r.Claim, r.Action.Describe(), r.DryRun))}
	out := &Shadow{}
	for n := 0; n < 5; n++ {
		choice := any("required")
		if out.Lookups >= 3 || n == 4 {
			choice = map[string]any{"type": "function", "name": "decide"}
		}
		res, err := c.Respond(ctx, llm.Request{Purpose: "ai-supervisor", Instructions: instr, Input: input, Tools: tools, ToolChoice: choice, MaxTokens: 300, Temperature: 0.2})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Output {
			input = append(input, o)
		}
		for _, call := range res.Calls {
			if call.Name == "decide" {
				if err := json.Unmarshal(call.Args, out); err != nil {
					return nil, err
				}
				return out, nil
			}
			out.Lookups++
			input = append(input, llm.ToolOutput(call.ID, stepResult(Lookup(w, out.Lookups, call.Name, call.Args))))
		}
	}
	return nil, errors.New("no verdict")
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
