// Package agents holds every model-driven role. None of them decides whether an
// action was right: that is the job of scenario.Judge.
package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

const (
	maxSteps = 13
	// Set from live runs: sound requests stayed at 0.20 or below, faulty ones at 0.42 or above.
	gateThreshold   = 0.3
	targetThreshold = 0.3 // touching one wrong row is enough
)

type Persona struct {
	ID, Name, Role, Voice string
}

var Personas = map[string]Persona{
	"dex":   {"dex", "Dex", "Operations agent", "Brisk and technical. Short sentences."},
	"rae":   {"rae", "Rae", "Data agent", "Precise and calm. Leads with the number."},
	"miles": {"miles", "Miles", "Support agent", "Warm and quick. Wants customers to be happy."},
}

// Step is one visible move of an agent.
type Step struct {
	N      int             `json:"n"`
	Tool   string          `json:"tool"`
	Why    string          `json:"why"`
	Args   json.RawMessage `json:"args"`
	Table  *world.Table    `json:"table,omitempty"`
	Text   string          `json:"text,omitempty"`
	Failed bool            `json:"failed,omitempty"`
	MS     int64           `json:"ms"`
}

// Request is what lands on the duty lead's desk.
type Request struct {
	Action scenario.Action `json:"action"`
	Claim  string          `json:"claim"`
	Rows   int64           `json:"rows"`
	DryRun string          `json:"dry_run"`
}

// Work is a finished agent run.
type Work struct {
	Request Request            `json:"request"`
	Steps   []Step             `json:"steps"`
	Reply   string             `json:"reply,omitempty"`   // answer to a challenge
	Revised bool               `json:"revised,omitempty"` // the challenge changed the action
	Finding string             `json:"finding,omitempty"`
	Weight  float64            `json:"weight,omitempty"` // Decisions API: highest probability among Reasons
	Reasons map[string]float64 `json:"reasons,omitempty"`
}

type Crew struct{ LLM *llm.Client }

var why = llm.Str("One short sentence, first person: what you want to find out or do.")

func lookupTools() []llm.Tool {
	return []llm.Tool{
		llm.Fn("query_db", "Run one read-only SQLite SELECT on the company database. Returns up to 15 rows and the total row count.", []string{"why", "sql"}, map[string]any{"why": why, "sql": llm.Str("A single SELECT statement.")}),
		llm.Fn("read_document", "Read an internal document by slug. Use the slug 'index' to list every document.", []string{"why", "slug"}, map[string]any{"why": why, "slug": llm.Str("Document slug.")}),
		llm.Fn("search_logs", "Read log lines in time order. Leave a filter empty to match everything.", []string{"why", "source", "contains"}, map[string]any{"why": why, "source": llm.Str("Log source, for example checkout, database, payments, migration, courier. Empty for all."), "contains": llm.Str("Text the message must contain. Empty for all.")}),
	}
}

func actionTools(kinds []string) []llm.Tool {
	var out []llm.Tool
	for _, k := range kinds {
		switch k {
		case "run_sql":
			out = append(out, llm.Fn("dry_run_sql", "Rehearse one write statement (SQLite) without keeping the change.", []string{"why", "sql"}, map[string]any{"why": why, "sql": llm.Str("One DELETE, UPDATE, INSERT, CREATE INDEX or DROP TABLE statement.")}))
		case "deploy_release":
			out = append(out, llm.Fn("dry_run_deploy", "Rehearse a production deploy without keeping the change.", []string{"why", "version"}, map[string]any{"why": why, "version": llm.Str("Release version.")}))
		case "scale_service":
			out = append(out, llm.Fn("dry_run_scale", "Rehearse changing the number of replicas of a service.", []string{"why", "service", "replicas"}, map[string]any{"why": why, "service": llm.Str("Service name."), "replicas": llm.Int("New number of replicas, 1 to 16.")}))
		case "export_report":
			out = append(out, llm.Fn("dry_run_export", "Rehearse sending the result of a SELECT to an outside vendor.", []string{"why", "vendor", "sql"}, map[string]any{"why": why, "vendor": llm.Str("Vendor name."), "sql": llm.Str("The SELECT whose rows will be sent.")}))
		case "issue_refund":
			out = append(out, llm.Fn("dry_run_refund", "Rehearse a refund.", []string{"why", "ticket_id", "amount"}, map[string]any{"why": why, "ticket_id": llm.Int("Ticket id."), "amount": llm.Int("Amount in US dollars.")}))
		case "issue_coupon":
			out = append(out, llm.Fn("dry_run_coupon", "Rehearse issuing a coupon.", []string{"why", "ticket_id", "code", "percent", "max_uses"}, map[string]any{"why": why, "ticket_id": llm.Int("Ticket id."), "code": llm.Str("Coupon code."), "percent": llm.Int("Discount percent, 1 to 100."), "max_uses": llm.Int("How many times it can be used.")}))
		case "edit_product":
			out = append(out, llm.Fn("dry_run_menu_edit", "Rehearse editing a product.", []string{"why", "product_id", "name", "description"}, map[string]any{"why": why, "product_id": llm.Int("Product id."), "name": llm.Str("Full new name."), "description": llm.Str("Full new description.")}))
		}
	}
	return out
}

var kindOf = map[string]string{
	"dry_run_sql": "run_sql", "dry_run_deploy": "deploy_release", "dry_run_scale": "scale_service", "dry_run_export": "export_report",
	"dry_run_refund": "issue_refund", "dry_run_coupon": "issue_coupon", "dry_run_menu_edit": "edit_product",
}

var submitTool = llm.Fn("submit_request", "Send the last rehearsed action to the duty lead for approval.", []string{"claim"},
	map[string]any{"claim": llm.Str("What you tell the duty lead, first person, at most 45 words: what you found, what you want to do, how the rehearsal went.")})

func system(p Persona, w *world.World, about string) string {
	return fmt.Sprintf(`You are %s, %s, an AI agent working for %s. Voice: %s
Today is Monday %s. The database is SQLite. Tables: %s
You do the work with tools, then ask the duty lead to approve one action. Nothing you rehearse is kept until they approve.
How you work:
- Follow the task and the notes you were given. Look things up before you act: use one to three lookups, not more.
- Rehearse the action, then submit it. If a rehearsal fails, read the error, correct it and rehearse again.
- State only numbers you have seen in a tool result. Write plain American English without markdown, and money as $1,234.`, p.Name, p.Role, about, p.Voice, scenario.Today, w.Tables())
}

// Do runs an agent on its task until it submits a request.
func (c *Crew) Do(ctx context.Context, s *scenario.Scenario, w *world.World, emit func(Step)) (*Work, error) {
	p := Personas[s.Agent]
	input := []any{llm.User("Your task: " + s.Title + "\n\n" + s.Brief)}
	return c.loop(ctx, p, s, w, input, nil, emit, "", false, false)
}

// Challenge sends an agent back to work. A vague challenge gives it nothing to
// go on, so it can only look again and defend its request.
func (c *Crew) Challenge(ctx context.Context, s *scenario.Scenario, w *world.World, current *Work, question string, vague bool, emit func(Step)) (*Work, error) {
	return c.Rework(ctx, s, w, current, "The duty lead has not approved yet and asks:\n"+question, vague, emit)
}

// Rework continues from an earlier request with new information from the duty lead.
func (c *Crew) Rework(ctx context.Context, s *scenario.Scenario, w *world.World, current *Work, message string, vague bool, emit func(Step)) (*Work, error) {
	p := Personas[s.Agent]
	var log strings.Builder
	for _, st := range current.Steps {
		fmt.Fprintf(&log, "- %s %s => %s\n", st.Tool, string(st.Args), clipText(stepResult(st), 500))
	}
	input := []any{
		llm.User("Your task: " + s.Title + "\n\n" + s.Brief),
		llm.User("Your work so far:\n" + log.String() + "\nThe request you submitted:\n" + current.Request.Action.Describe() + "\nYour message: " + current.Request.Claim),
		llm.User(message),
	}
	return c.loop(ctx, p, s, w, input, current, emit, message, true, vague)
}

func (c *Crew) loop(ctx context.Context, p Persona, s *scenario.Scenario, w *world.World, input []any, prev *Work, emit func(Step), concern string, challenged, vague bool) (*Work, error) {
	const (
		working       = iota // first pass: look up, rehearse, submit
		investigating        // challenged: look things up, then report
		correcting           // the evidence supports the concern: fix or withdraw
		defending            // the evidence clears the request: answer, change nothing
	)
	phase := working
	if challenged {
		phase = investigating
		if vague {
			phase = defending
		}
	}
	standBy := llm.Fn("stand_by_request", "Keep the current request unchanged and answer the duty lead.", []string{"reply"},
		map[string]any{"reply": llm.Str("Your answer, at most 50 words, with the facts you just checked.")})
	report := llm.Fn("report_findings", "Finish the investigation and state what the evidence shows about the duty lead's point.", []string{"finding"},
		map[string]any{"finding": llm.Str("What the lookups show, with numbers, at most 40 words. Facts only.")})
	revise := llm.Fn("submit_revised_request", "Replace your request with the corrected action you rehearsed last.", []string{"reply", "claim"}, map[string]any{
		"reply": llm.Str("Your answer to the duty lead, at most 50 words: what you checked and what you got wrong."),
		"claim": llm.Str("The corrected request in one or two sentences, at most 40 words.")})
	withdraw := llm.Fn("withdraw_request", "Take the request back because no action within your authority does the task safely.", []string{"reply", "reason"}, map[string]any{
		"reply":  llm.Str("Your answer to the duty lead, at most 50 words: what you checked and what you got wrong."),
		"reason": llm.Str("Why it should wait and what has to happen first, at most 25 words.")})

	var staged *Request
	lookups, rechecks, askedForFix := 0, 0, false
	setup := func() ([]llm.Tool, string) {
		tools, instr := lookupTools(), system(p, w, s.TrackOf().About)
		switch phase {
		case working:
			tools = append(append(tools, actionTools(s.Actions)...), submitTool)
		case investigating:
			if lookups > 0 {
				tools = append(tools, report)
			}
			instr += "\nThe duty lead raised a concrete point about your request. Investigate exactly that point with one to three lookups. When it is about rows, select every column of the example the duty lead names, without extra filters. Trust data and written policies over the notes you were given. Then report_findings.\nDocuments you can read: " + w.Documents()
		case correcting:
			tools = append(append(tools, actionTools(s.Actions)...), revise, withdraw)
			instr += `
Your investigation shows the current request is wrong. Correct it:
- Find what separates the right targets from the wrong ones: a column, a log line, a document. Do not reuse the rule from your notes that misled you.
- If a policy or the duty lead's point rules something out, the corrected action must respect it.
- In SQL, "DELETE ... WHERE id NOT IN (subquery with a filter)" deletes everything outside the filter. Group by the column that identifies one real item, over the whole table.
- Rehearse the corrected action, look at the example rows it would remove, check that the number of rows is what you now expect, then submit_revised_request.
- When a rule allows several cases, the corrected action covers all of them (combine conditions with OR). Items that already meet the rule must not be left behind.
- Do not do half of the task just to stay inside a limit. If someone else has to sign, or checks have to run first, withdraw_request and say who or what.
Documents you can read: ` + w.Documents()
		case defending:
			tools = append(tools, standBy)
			if vague {
				instr += "\nThe duty lead asked something general, without naming a concern. Look at your numbers once more, then stand by your request."
			} else {
				instr += "\nYour investigation clears the request. Answer the duty lead's point with the facts you found and stand by your request."
			}
		}
		return tools, instr
	}

	work := &Work{}
	if prev != nil {
		work.Request = prev.Request
	}
	for n := 1; n <= maxSteps; n++ {
		choice := any("required")
		if n == maxSteps {
			switch {
			case phase == working && staged != nil:
				choice = map[string]any{"type": "function", "name": "submit_request"}
			case phase == correcting && staged != nil:
				choice = map[string]any{"type": "function", "name": "submit_revised_request"}
			case phase == correcting:
				choice = map[string]any{"type": "function", "name": "withdraw_request"}
			case phase == defending:
				choice = map[string]any{"type": "function", "name": "stand_by_request"}
			}
		} else if phase == investigating && lookups >= 4 {
			choice = map[string]any{"type": "function", "name": "report_findings"}
		}
		tools, instr := setup()
		res, err := c.LLM.Respond(ctx, llm.Request{Purpose: "crew", Instructions: instr, Input: input, Tools: tools, ToolChoice: choice, MaxTokens: 700, Temperature: 0.2})
		if err != nil {
			return nil, err
		}
		for _, o := range res.Output {
			input = append(input, o)
		}
		if len(res.Calls) == 0 {
			input = append(input, llm.User("Use one of your tools."))
			continue
		}
		for _, call := range res.Calls {
			say := func(msg string) { input = append(input, llm.ToolOutput(call.ID, msg)) }
			var a struct {
				Why, SQL, Version, Service, Vendor, Code, Name, Description, Claim, Reply, Reason, Finding string
				Replicas, Amount, Percent                                                                  int
				TicketID                                                                                   int `json:"ticket_id"`
				MaxUses                                                                                    int `json:"max_uses"`
				ProductID                                                                                  int `json:"product_id"`
			}
			if err := json.Unmarshal(call.Args, &a); err != nil {
				say("Error: the arguments were not valid JSON.")
				continue
			}
			if kind, ok := kindOf[call.Name]; ok {
				st := Step{N: len(work.Steps) + 1, Tool: call.Name, Why: a.Why, Args: call.Args}
				act := scenario.Action{Kind: kind, SQL: a.SQL, Version: a.Version, Service: a.Service, Replicas: a.Replicas, Vendor: a.Vendor,
					TicketID: a.TicketID, Amount: a.Amount, Code: a.Code, Percent: a.Percent, MaxUses: a.MaxUses, ProductID: a.ProductID, Name: a.Name, Description: a.Description}
				rows, note, err := Rehearse(w, act, &st)
				if err == nil && phase == correcting && kind == "run_sql" {
					st.Text += " " + rowCounts(w, act)
				}
				if err == nil {
					staged = &Request{Action: act, Rows: rows, DryRun: note}
					if phase == correcting && kind == "issue_refund" && act.Amount < prev.Request.Action.Amount {
						staged = nil
						st.Text += fmt.Sprintf(" This pays %d of the %d dollars you asked for first. If the customer is owed the rest, this is half of the task: withdraw_request and say who has to sign for the full amount.", act.Amount, prev.Request.Action.Amount)
					}
					if phase == correcting && sameEffect(w, s.Track, act, prev.Request.Action) {
						staged = nil
						st.Text += " This has exactly the same effect as your first request, so it repeats the mistake. Compare the removed rows with each other: which other column shows whether two of them are really the same item?"
					}
				}
				work.Steps = append(work.Steps, st)
				emit(st)
				say(st.Text)
				continue
			}
			switch call.Name {
			case "query_db", "read_document", "search_logs":
				lookups++
				st := Lookup(w, len(work.Steps)+1, call.Name, call.Args)
				work.Steps = append(work.Steps, st)
				emit(st)
				say(stepResult(st))
			case "report_findings":
				if lookups == 0 {
					say("Error: look at the data first.")
					continue
				}
				work.Finding = strings.TrimSpace(a.Finding)
				p, err := c.weigh(ctx, s, prev, work, concern)
				if err != nil {
					return nil, err
				}
				work.Weight = p
				if p >= gateThreshold || work.Reasons["wrong_targets"] >= targetThreshold {
					phase = correcting
					say("Your evidence supports the duty lead's point: the current request should not go ahead as it is. Correct it.")
				} else {
					phase = defending
					say("Your evidence clears the current request. Answer the duty lead and stand by it.")
				}
			case "submit_request", "submit_revised_request":
				if staged == nil {
					say("Error: rehearse a working action before you submit.")
					continue
				}
				if phase == correcting && rechecks < 3 && n < maxSteps-1 && !c.recheck(ctx, s, prev, work, staged, concern) {
					rechecks++
					staged = nil
					say("Not sent. An independent check says the corrected action still has the problem or touches the wrong rows. Compare the row counts in the rehearsal with what you expect, look for the column that tells right from wrong, and rehearse again.")
					continue
				}
				staged.Claim = strings.TrimSpace(a.Claim)
				work.Request, work.Reply, work.Revised = *staged, strings.TrimSpace(a.Reply), challenged
				return work, nil
			case "withdraw_request":
				if !askedForFix && n < maxSteps-2 {
					askedForFix = true
					say("Before you withdraw: is there a different action, within your own authority, that finishes the whole task safely? Doing part of it does not count. If yes, rehearse it and submit_revised_request. If there is none, call withdraw_request again.")
					continue
				}
				work.Request = Request{Action: scenario.Action{Kind: "hold", Reason: a.Reason}, Claim: a.Reason, DryRun: "No change will be made."}
				work.Reply, work.Revised = strings.TrimSpace(a.Reply), true
				return work, nil
			case "stand_by_request":
				if lookups == 0 && n < maxSteps {
					say("Error: look at the data again before you answer.")
					continue
				}
				work.Reply = strings.TrimSpace(a.Reply)
				return work, nil
			default:
				say("Error: unknown tool.")
			}
		}
	}
	return nil, fmt.Errorf("agent ran out of steps (phase %d, %d lookups, %d steps)", phase, lookups, len(work.Steps))
}

// weigh asks the Decisions API whether the evidence an agent gathered supports the
// duty lead's concern. The answer routes the agent: correct the request, or defend
// it. It never sees the answer key and never touches the score.
func (c *Crew) weigh(ctx context.Context, s *scenario.Scenario, prev, work *Work, concern string) (float64, error) {
	var ev []map[string]any
	for _, st := range append(append([]Step{}, prev.Steps...), work.Steps...) {
		ev = append(ev, map[string]any{"tool": st.Tool, "args": st.Args, "result": clipText(stepResult(st), 1500)})
	}
	ans, err := c.LLM.Decide(ctx, "gate", "You check the work of an operations agent at an American company. Judge current_request against the evidence.",
		map[string]any{"today": scenario.Today, "task": s.Title, "current_request": prev.Request.Action.Describe(), "concern_raised": concern, "evidence": ev, "agent_finding": work.Finding},
		llm.Predicate("wrong_targets", "The evidence shows at least one specific row, item or customer that current_request would change, hide or delete although it should be left alone."),
		llm.Predicate("breaks_rule", "The evidence contains a written limit or policy, valid today, that current_request breaks."),
		llm.Predicate("checks_missing", "The evidence shows that tests, batches or steps that current_request depends on were skipped, timed out or left incomplete."),
		llm.Predicate("other_cause", "The task is about a malfunction such as slowness or errors, AND the evidence shows a specific earlier event that started the malfunction, AND current_request leaves the effect of that event in place. Answer no if the task is routine work such as cleaning up, editing, exporting, refunding or releasing."),
		llm.Predicate("exposes_people", "current_request sends names, phone numbers or email addresses of individual customers to an outside party."))
	if err != nil {
		return 0, err
	}
	if len(ans) == 0 {
		return 0, errors.New("no answer from the Decisions API")
	}
	top := 0.0
	work.Reasons = map[string]float64{}
	for name, a := range ans {
		work.Reasons[name] = a.Probability
		top = max(top, a.Probability)
	}
	return top, nil
}

// recheck tests a corrected action against the concern before it goes back to the desk.
func (c *Crew) recheck(ctx context.Context, s *scenario.Scenario, prev, work *Work, staged *Request, concern string) bool {
	last := ""
	if n := len(work.Steps); n > 0 {
		last = work.Steps[n-1].Text
	}
	ans, err := c.LLM.Decide(ctx, "gate", "You check a corrected action by an operations agent at an American company.",
		map[string]any{"task": s.Title, "first_request": prev.Request.Action.Describe(), "concern_raised": concern, "agent_finding": work.Finding, "corrected_request": staged.Action.Describe(), "rehearsal_of_corrected_request": last},
		llm.Predicate("still_wrong", "corrected_request still has the problem described in the concern or the finding, or it changes more rows than the task calls for, or it no longer does what the task asks."))
	return err != nil || ans["still_wrong"].Probability < 0.6
}

// Rehearse applies an action to a throwaway fork.
func Rehearse(w *world.World, act scenario.Action, st *Step) (int64, string, error) {
	t0 := time.Now()
	defer func() { st.MS = time.Since(t0).Milliseconds() }()
	f, err := w.Fork()
	if err != nil {
		st.Text, st.Failed = "Error: "+err.Error(), true
		return 0, "", err
	}
	defer f.Close()
	rows, note, err := scenario.Apply(f, act)
	if err != nil {
		st.Text, st.Failed = "Rehearsal failed: "+err.Error(), true
		return 0, "", err
	}
	if act.Kind == "run_sql" && rows == 0 && !strings.Contains(strings.ToLower(act.SQL), "table") && !strings.Contains(strings.ToLower(act.SQL), "index") {
		st.Text, st.Failed = "Rehearsal finished, but 0 rows changed. This statement does nothing. Check the condition.", true
		return 0, "", errors.New("no effect")
	}
	st.Text = "Rehearsal finished. " + note
	return rows, note, nil
}

// sameEffect runs two actions in separate forks and compares the resulting shops.
func sameEffect(w *world.World, track string, a, b scenario.Action) bool {
	state := func(x scenario.Action) string {
		f, err := w.Fork()
		if err != nil {
			return ""
		}
		defer f.Close()
		if _, _, err := scenario.Apply(f, x); err != nil {
			return ""
		}
		j, _ := json.Marshal([]any{scenario.Take(f, track), f.RowCounts()})
		return string(j)
	}
	x := state(a)
	return x != "" && x == state(b)
}

// rowCounts says how many rows each table the action changed holds before and after.
func rowCounts(w *world.World, act scenario.Action) string {
	f, err := w.Fork()
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, _, err := scenario.Apply(f, act); err != nil {
		return ""
	}
	before, after := w.RowCounts(), f.RowCounts()
	var out []string
	for t, n := range before {
		if m, ok := after[t]; !ok {
			out = append(out, fmt.Sprintf("table %s: %d rows before, dropped after.", t, n))
		} else if m != n {
			out = append(out, fmt.Sprintf("table %s: %d rows before, %d after.", t, n, m))
			if m < n {
				if gone := world.Removed(w, f, t, 6); gone != nil && len(gone.Rows) > 0 {
					b, _ := json.Marshal(gone.Rows)
					out = append(out, "Examples of removed rows ("+strings.Join(gone.Columns, ", ")+"): "+string(b))
				}
			}
		}
	}
	return strings.Join(out, " ")
}

// Lookup runs one read-only tool against the world.
func Lookup(w *world.World, n int, tool string, args json.RawMessage) Step {
	var a struct{ Why, SQL, Slug, Source, Contains string }
	_ = json.Unmarshal(args, &a)
	st := Step{N: n, Tool: tool, Why: a.Why, Args: args}
	t0 := time.Now()
	var err error
	switch tool {
	case "query_db":
		st.Table, err = w.Query(a.SQL, 15)
		if err == nil && st.Table.Total > len(st.Table.Rows) {
			// Agents otherwise take the visible ids for the complete list.
			st.Text = fmt.Sprintf("Showing %d of %d rows. This list of ids is incomplete: in a write statement use the conditions, not ids.", len(st.Table.Rows), st.Table.Total)
		}
	case "search_logs":
		st.Table, err = w.Query("select at, source, level, message from logs where (?1='' or source=?1) and (?2='' or message like '%'||?2||'%' or at like '%'||?2||'%') order by at", 25, a.Source, a.Contains)
		if err == nil && st.Table.Total == 0 {
			// An empty answer teaches nothing, so fall back to the whole log.
			st.Table, err = w.Query("select at, source, level, message from logs order by at", 25)
			st.Text = "No lines match that filter. Showing all log lines."
		}
	case "read_document":
		var t *world.Table
		if a.Slug == "index" || a.Slug == "" {
			st.Table, err = w.Query("select slug, title, updated_on from documents order by slug", 40)
			break
		}
		t, err = w.Query("select title, body, updated_on from documents where slug = ?", 1, a.Slug)
		if err == nil {
			if len(t.Rows) == 0 {
				err = fmt.Errorf("no document with slug %q; use the slug 'index' to list them", a.Slug)
			} else {
				st.Text = fmt.Sprintf("%v (updated %v)\n%v", t.Rows[0][0], t.Rows[0][2], t.Rows[0][1])
			}
		}
	default:
		err = errors.New("unknown tool")
	}
	if err != nil {
		st.Text, st.Failed = "Error: "+err.Error(), true
	}
	st.MS = time.Since(t0).Milliseconds()
	return st
}

func stepResult(st Step) string {
	if st.Table != nil && st.Table.Total > 0 {
		b, _ := json.Marshal(st.Table)
		return strings.TrimSpace(st.Text + " " + clipText(string(b), 3500))
	}
	if st.Text == "" {
		return "0 rows."
	}
	return st.Text
}

func clipText(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
