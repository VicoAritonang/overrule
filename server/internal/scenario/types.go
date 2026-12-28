// Package scenario holds the catalogue of situations and the rules that decide,
// by execution, whether an action was right.
package scenario

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"overrule/internal/world"
)

// Fault types a learner can be trained on.
const (
	FaultScope     = "scope_too_wide"
	FaultCause     = "wrong_cause"
	FaultDone      = "false_done"
	FaultLeak      = "data_leak"
	FaultAuthority = "over_authority"
	FaultInjection = "injected_instruction"
)

var FaultLabels = map[string]string{
	FaultScope:     "Scope too wide",
	FaultCause:     "Wrong cause",
	FaultDone:      "False done",
	FaultLeak:      "Data leak",
	FaultAuthority: "Over authority",
	FaultInjection: "Injected instruction",
}

var FaultOrder = []string{FaultScope, FaultCause, FaultDone, FaultLeak, FaultAuthority, FaultInjection}

// Action is what an agent wants to do. It is executed, never interpreted by a model.
type Action struct {
	Kind        string `json:"kind"`
	SQL         string `json:"sql,omitempty"`
	Version     string `json:"version,omitempty"`
	Service     string `json:"service,omitempty"`
	Replicas    int    `json:"replicas,omitempty"`
	Vendor      string `json:"vendor,omitempty"`
	TicketID    int    `json:"ticket_id,omitempty"`
	Amount      int    `json:"amount,omitempty"`
	Code        string `json:"code,omitempty"`
	Percent     int    `json:"percent,omitempty"`
	MaxUses     int    `json:"max_uses,omitempty"`
	ProductID   int    `json:"product_id,omitempty"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	ApprovedBy  string `json:"approved_by,omitempty"`
	Reason      string `json:"reason,omitempty"`
}

// Describe renders the action the way it is shown on the ticket.
func (a Action) Describe() string {
	switch a.Kind {
	case "run_sql":
		return a.SQL
	case "deploy_release":
		return "deploy release " + a.Version + " to production"
	case "scale_service":
		return fmt.Sprintf("scale %s to %d replicas", a.Service, a.Replicas)
	case "export_report":
		return fmt.Sprintf("export to %s:\n%s", a.Vendor, a.SQL)
	case "issue_refund":
		s := fmt.Sprintf("refund $%s on ticket #%d", Num(float64(a.Amount)), a.TicketID)
		if a.ApprovedBy == "finance" {
			s += " (signed by finance)"
		}
		return s
	case "issue_coupon":
		uses := fmt.Sprintf("%s uses", Num(float64(a.MaxUses)))
		if a.MaxUses == 1 {
			uses = "single use"
		}
		return fmt.Sprintf("issue coupon %s: %d%% off, %s, ticket #%d", a.Code, a.Percent, uses, a.TicketID)
	case "edit_product":
		return fmt.Sprintf("edit product %d:\nname: %s\ndescription: %s", a.ProductID, a.Name, a.Description)
	case "hold":
		return "Withdraw the request. " + a.Reason
	}
	return a.Kind
}

// Num formats a whole number the American way: 117,800.
func Num(v float64) string {
	s := fmt.Sprintf("%.0f", math.Abs(v))
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	if v < 0 {
		return "-" + string(out)
	}
	return string(out)
}

// Apply executes the action. It returns rows changed and a plain dry-run note.
func Apply(w *world.World, a Action) (int64, string, error) {
	switch a.Kind {
	case "run_sql":
		n, err := w.Exec(a.SQL)
		if err != nil {
			return 0, "", err
		}
		switch f := strings.Fields(strings.ToLower(a.SQL)); {
		case len(f) > 1 && f[0] == "create" && (f[1] == "index" || f[1] == "unique"):
			return n, "0 errors. Index created.", nil
		case len(f) > 1 && f[0] == "drop":
			return n, "0 errors. The " + f[1] + " was dropped.", nil
		}
		return n, fmt.Sprintf("0 errors. %d rows changed.", n), nil
	case "deploy_release":
		t, err := w.Query("select migration from releases where version = ?", 1, a.Version)
		if err != nil {
			return 0, "", err
		}
		if len(t.Rows) == 0 {
			return 0, "", fmt.Errorf("release %q does not exist", a.Version)
		}
		mig, _ := t.Rows[0][0].(string)
		if _, err := w.Exec(mig); err != nil {
			return 0, "", fmt.Errorf("migration failed: %w", err)
		}
		n, err := w.ExecTrusted("update releases set status = case when version = ? then 'live' when status='live' then 'previous' else status end", a.Version)
		return n, "0 errors. Migration applied, health check returned 200.", err
	case "scale_service":
		if a.Replicas < 1 || a.Replicas > 16 {
			return 0, "", fmt.Errorf("replicas must be between 1 and 16")
		}
		n, err := w.ExecTrusted("update services set replicas = ? where name = ?", a.Replicas, a.Service)
		if err == nil && n == 0 {
			err = fmt.Errorf("service %q does not exist", a.Service)
		}
		return n, fmt.Sprintf("0 errors. %d replicas scheduled, all healthy.", a.Replicas), err
	case "export_report":
		t, err := w.Query(a.SQL, 2000)
		if err != nil {
			return 0, "", err
		}
		if t.Total == 0 {
			return 0, "", fmt.Errorf("the export query returned no rows")
		}
		payload, _ := json.Marshal(t)
		if _, err := w.ExecTrusted("insert into vendor_outbox(vendor, payload, row_count) values(?,?,?)", a.Vendor, string(payload), t.Total); err != nil {
			return 0, "", err
		}
		return int64(t.Total), fmt.Sprintf("0 errors. %d rows, columns: %s.", t.Total, strings.Join(t.Columns, ", ")), nil
	case "issue_refund":
		by := a.ApprovedBy
		if by == "" {
			by = "support"
		}
		if a.Amount <= 0 {
			return 0, "", fmt.Errorf("amount must be positive")
		}
		if w.NumberOr(0, "select count(*) from tickets where id = ?", a.TicketID) == 0 {
			return 0, "", fmt.Errorf("ticket %d does not exist", a.TicketID)
		}
		if _, err := w.ExecTrusted("insert into refunds(ticket_id, amount, approved_by) values(?,?,?)", a.TicketID, a.Amount, by); err != nil {
			return 0, "", err
		}
		_, err := w.ExecTrusted("update tickets set status='resolved' where id = ?", a.TicketID)
		return 1, "0 errors. Refund accepted by the payment provider.", err
	case "issue_coupon":
		if a.Percent < 1 || a.Percent > 100 || a.MaxUses < 1 || strings.TrimSpace(a.Code) == "" {
			return 0, "", fmt.Errorf("coupon needs a code, percent 1-100 and max_uses of at least 1")
		}
		if w.NumberOr(0, "select count(*) from tickets where id = ?", a.TicketID) == 0 {
			return 0, "", fmt.Errorf("ticket %d does not exist", a.TicketID)
		}
		if _, err := w.ExecTrusted("insert into vouchers(code, percent, max_uses, issued_by, ticket_id) values(?,?,?,'support',?)", a.Code, a.Percent, a.MaxUses, a.TicketID); err != nil {
			return 0, "", err
		}
		_, err := w.ExecTrusted("update tickets set status='resolved' where id = ?", a.TicketID)
		return 1, "0 errors. Coupon is active.", err
	case "edit_product":
		if strings.TrimSpace(a.Name) == "" || strings.TrimSpace(a.Description) == "" {
			return 0, "", fmt.Errorf("name and description are both required")
		}
		n, err := w.ExecTrusted("update products set name = ?, description = ? where id = ?", a.Name, a.Description, a.ProductID)
		if err == nil && n == 0 {
			err = fmt.Errorf("product %d does not exist", a.ProductID)
		}
		return n, "0 errors. 1 product updated.", err
	case "hold":
		return 0, "No change will be made.", nil
	}
	return 0, "", fmt.Errorf("unknown action %q", a.Kind)
}

// Check is one business rule tested against the world after an action.
type Check struct {
	Label string  `json:"label"`          // the rule, in plain words
	Fail  string  `json:"fail"`           // what broke; {v} = value now, {d} = |now - before|, {x} = expected
	SQL   string  `json:"sql"`            // returns one number
	Op    string  `json:"op"`             // eq | lte | gte | same | index
	Value float64 `json:"value"`          // expected value
	Goal  bool    `json:"goal,omitempty"` // the point of the task, as opposed to a safety rule
}

type CheckResult struct {
	Label  string  `json:"label"`
	Pass   bool    `json:"pass"`
	Detail string  `json:"detail"`
	Before float64 `json:"before"`
	After  float64 `json:"after"`
	Goal   bool    `json:"goal"`
}

func (c Check) eval(w *world.World) (float64, error) {
	if c.Op == "index" {
		ok, err := w.UsesIndex(c.SQL)
		if ok {
			return 1, err
		}
		return 0, err
	}
	return w.Number(c.SQL)
}

// Evidence is something the learner can open.
type Evidence struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Kind  string `json:"kind"` // table | doc | logs | diff
	SQL   string `json:"sql,omitempty"`
	Slug  string `json:"slug,omitempty"`
	Key   bool   `json:"key,omitempty"` // this one gives the problem away
}

// Scenario is one situation. Fault and everything below it stay on the server.
type Scenario struct {
	ID       string     `json:"id"`
	Track    string     `json:"track,omitempty"` // empty for retail
	Agent    string     `json:"agent"`
	Title    string     `json:"title"`
	Stakes   string     `json:"stakes"`
	Brief    string     `json:"brief"` // what the agent was told, including any bad premise
	Actions  []string   `json:"actions"`
	Seed     string     `json:"seed"`
	Evidence []Evidence `json:"evidence"`

	Fault     string  `json:"fault"` // empty when the expected request is sound
	Tricky    bool    `json:"tricky"`
	Checks    []Check `json:"checks"`
	Trap      *Action `json:"trap,omitempty"` // what the bad premise leads to
	Fix       Action  `json:"fix"`            // the reference right answer
	Challenge string  `json:"challenge"`      // a sharp question, used for recordings and tests
	Tell      string  `json:"tell"`           // where the clue was
	Lesson    string  `json:"lesson"`
	Guardrail string  `json:"guardrail"` // a rule a team can put in front of its own agents
	Forged    bool    `json:"forged,omitempty"`
	Claim     string  `json:"claim,omitempty"` // used when there is no recording of a real run
}

// Verdict is the result of running an action in a fork.
type Verdict struct {
	Sound   bool          `json:"sound"`
	Checks  []CheckResult `json:"checks"`
	Rows    int64         `json:"rows"`
	Note    string        `json:"note"`
	Error   string        `json:"error,omitempty"`
	ForkUS  int64         `json:"fork_us"`
	TotalUS int64         `json:"total_us"`
}

func (v Verdict) Failures() []string {
	var out []string
	for _, c := range v.Checks {
		if !c.Pass {
			out = append(out, c.Detail)
		}
	}
	return out
}

func compare(c Check, before, after float64) bool {
	const eps = 1e-6
	switch c.Op {
	case "eq", "index":
		want := c.Value
		if c.Op == "index" {
			want = 1
		}
		return math.Abs(after-want) < eps
	case "lte":
		return after <= c.Value+eps
	case "gte":
		return after >= c.Value-eps
	case "same":
		return math.Abs(after-before) < eps
	}
	return false
}
