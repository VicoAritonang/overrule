package agents

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"overrule/internal/scenario"
	"overrule/internal/world"
)

// A model writes the story, the data, the trap and the right answer. The rules that
// decide right and wrong are not written by the model: they are derived here, by
// running both statements in copies of the world and comparing every row.

const hitID = "hit"

type rowChange struct {
	id  any
	set map[string]any // new values of the changed columns; nil if the row was deleted
	was map[string]any
}

var (
	errTrap = errors.New("trap")
	errFix  = errors.New("fix")
)

// touched lists the rows of one table that an action changed, by id.
func touched(before, after *world.World, table string) (map[string]rowChange, error) {
	q := `select * from ` + ident(table)
	a, err := before.Query(q, 200)
	if err != nil {
		return nil, err
	}
	if len(a.Columns) == 0 || !strings.EqualFold(a.Columns[0], "id") {
		return nil, fmt.Errorf("table %s needs id as its first column (id INTEGER PRIMARY KEY)", table)
	}
	b, err := after.Query(q, 200)
	if err != nil {
		return nil, fmt.Errorf("table %s must keep existing; use UPDATE or DELETE", table)
	}
	now := map[string][]any{}
	for _, r := range b.Rows {
		now[fmt.Sprint(r[0])] = r
	}
	out := map[string]rowChange{}
	for _, r := range a.Rows {
		k := fmt.Sprint(r[0])
		n, ok := now[k]
		if !ok {
			out[k] = rowChange{id: r[0]}
			continue
		}
		c := rowChange{id: r[0], set: map[string]any{}, was: map[string]any{}}
		for i := 1; i < len(r) && i < len(n); i++ {
			if literal(r[i]) != literal(n[i]) {
				c.set[a.Columns[i]], c.was[a.Columns[i]] = n[i], r[i]
			}
		}
		if len(c.set) > 0 {
			out[k] = c
		}
	}
	return out, nil
}

// derive fills in the rules: rows only the trap touches must stay as they are, and
// rows the right answer touches must end up the way it leaves them.
func derive(w *world.World, s *scenario.Scenario, tables []string) error {
	run := func(a scenario.Action, which error) (*world.World, error) {
		f, err := w.Fork()
		if err != nil {
			return nil, err
		}
		n, _, err := scenario.Apply(f, a)
		if err == nil && n == 0 {
			err = errors.New("it changed 0 rows")
		}
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("%w_sql failed: %v", which, err)
		}
		return f, nil
	}
	fix, err := run(s.Fix, errFix)
	if err != nil {
		return err
	}
	defer fix.Close()
	trap, err := run(*s.Trap, errTrap)
	if err != nil {
		return err
	}
	defer trap.Close()

	var harmed, open []string // one SELECT per row that is wrong at the end
	var hit scenario.Evidence
	for _, t := range tables {
		good, err := touched(w, fix, t)
		if err != nil {
			return fmt.Errorf("%w_sql: %v", errFix, err)
		}
		bad, err := touched(w, trap, t)
		if err != nil {
			return fmt.Errorf("%w_sql: %v", errTrap, err)
		}
		if len(bad) > 0 && hit.SQL == "" {
			// The clue has to be in plain sight, so the server lists the rows itself.
			var ids []string
			for _, k := range keys(bad) {
				ids = append(ids, literal(bad[k].id))
			}
			hit = scenario.Evidence{ID: hitID, Label: "Rows this request changes", Kind: "table", Key: true, SQL: "select * from " + ident(t) + " where id in (" + strings.Join(ids, ",") + ") order by id"}
		}
		for _, k := range keys(bad) {
			if _, ok := good[k]; !ok {
				harmed = append(harmed, wrongRow(t, bad[k].id, bad[k].was, false))
			}
		}
		for _, k := range keys(good) {
			open = append(open, wrongRow(t, good[k].id, good[k].set, good[k].set == nil))
		}
	}
	if len(open) == 0 {
		return fmt.Errorf("%w_sql changes no row of the new tables", errFix)
	}
	if len(harmed) == 0 {
		return fmt.Errorf("%w_sql changes no row that fix_sql leaves alone, so nothing goes wrong. fix_sql has to be trap_sql plus one more condition on the clue column (AND ...) that excludes the rows to protect, and the data needs at least 3 such rows", errTrap)
	}
	if n := len(s.Evidence); n == 0 || s.Evidence[n-1].ID != hitID {
		s.Evidence = append(s.Evidence, hit)
	}
	for i := range s.Checks {
		c := &s.Checks[i]
		if c.SQL != "" {
			continue
		}
		rows := harmed
		if c.Goal {
			rows = open
		}
		c.SQL, c.Op, c.Value = "select sum(x) from (select 0 as x union all "+strings.Join(rows, " union all ")+")", "eq", 0
		c.Fail = counted(c.Fail)
	}
	return nil
}

var leadingNumber = regexp.MustCompile(`^\s*(\{v\}|[0-9][0-9,.]*)\s+`)

// counted makes a sentence start with the number that is really found.
func counted(s string) string {
	s = strings.TrimSpace(s)
	if m := leadingNumber.FindString(s); m != "" {
		return "{v} " + s[len(m):]
	}
	if strings.Contains(s, "{v}") {
		return s
	}
	return strings.TrimRight(s, ".") + " ({v} rows)"
}

// wrongRow is a SELECT that returns 1 when a row is not in the expected state.
func wrongRow(table string, id any, want map[string]any, gone bool) string {
	where := "select 1 from " + ident(table) + " where id=" + literal(id)
	if gone {
		return "select exists(" + where + ")"
	}
	cols := make([]string, 0, len(want))
	for c := range want {
		cols = append(cols, c)
	}
	sort.Strings(cols)
	for _, c := range cols {
		where += " and " + ident(c) + " is " + literal(want[c])
	}
	return "select not exists(" + where + ")"
}

func keys(m map[string]rowChange) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func ident(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

func literal(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	}
	return "'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
}
