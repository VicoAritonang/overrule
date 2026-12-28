// Package world is a private, forkable database per shift.
//
// Every world is an in-memory SQLite database. Forking serialises the pages and
// loads them into a second database, which takes a few milliseconds, so we can
// afford to run every proposed action in a copy before anyone decides on it.
package world

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
)

const (
	limitLength   = 0 // SQLITE_LIMIT_LENGTH
	limitAttached = 7 // SQLITE_LIMIT_ATTACHED
	stmtTimeout   = 3 * time.Second
	maxCell       = 600
	scanCap       = 20000
)

// World is safe for concurrent use.
type World struct {
	mu   sync.Mutex
	db   *sql.DB
	conn *sql.Conn
}

// Table is a query result prepared for people and models: capped rows, true total.
type Table struct {
	Columns []string `json:"columns"`
	Rows    [][]any  `json:"rows"`
	Total   int      `json:"total"`
}

func open() (*World, error) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		db.Close()
		return nil, err
	}
	w := &World{db: db, conn: conn}
	// No other database file can ever be attached (also disables VACUUM INTO),
	// and no single value can balloon memory.
	if _, err := sqlite.Limit(conn, limitAttached, 0); err != nil {
		w.Close()
		return nil, err
	}
	if _, err := sqlite.Limit(conn, limitLength, 4_000_000); err != nil {
		w.Close()
		return nil, err
	}
	return w, nil
}

// New builds a world by running trusted seed scripts.
func New(seeds ...string) (*World, error) {
	w, err := open()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if _, err := w.conn.ExecContext(ctx, "PRAGMA max_page_count=8000"); err != nil {
		w.Close()
		return nil, err
	}
	for i, s := range seeds {
		if strings.TrimSpace(s) == "" {
			continue
		}
		if _, err := w.conn.ExecContext(ctx, s); err != nil {
			w.Close()
			return nil, fmt.Errorf("seed %d: %w", i, err)
		}
	}
	return w, nil
}

func (w *World) Close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn != nil {
		w.conn.Close()
		w.db.Close()
		w.conn = nil
	}
}

type serializer interface {
	Serialize() ([]byte, error)
	Deserialize([]byte) error
}

var errClosed = errors.New("world is closed")

// Fork returns an independent copy.
func (w *World) Fork() (*World, error) {
	w.mu.Lock()
	if w.conn == nil {
		w.mu.Unlock()
		return nil, errClosed
	}
	var buf []byte
	err := w.conn.Raw(func(dc any) error {
		s, ok := dc.(serializer)
		if !ok {
			return errors.New("driver cannot serialize")
		}
		var e error
		buf, e = s.Serialize()
		return e
	})
	w.mu.Unlock()
	if err != nil {
		return nil, err
	}
	f, err := open()
	if err != nil {
		return nil, err
	}
	err = f.conn.Raw(func(dc any) error { return dc.(serializer).Deserialize(buf) })
	if err == nil {
		_, err = f.conn.ExecContext(context.Background(), "PRAGMA max_page_count=8000")
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

var (
	reLineComment  = regexp.MustCompile(`--[^\n]*`)
	reBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reString       = regexp.MustCompile(`'(?:[^']|'')*'`)
	reBanned       = regexp.MustCompile(`(?i)\b(attach|detach|pragma|vacuum|load_extension|reindex|writable_schema|sqlite_dbpage)\b`)
	reWriteStart   = regexp.MustCompile(`(?i)^(insert|update|delete|create|drop|alter|replace|with)\b`)
	reReadStart    = regexp.MustCompile(`(?i)^(select|with|values|explain)\b`)
)

func clean(q string) (string, error) {
	q = strings.TrimSpace(strings.TrimRight(strings.TrimSpace(q), "; \n\t"))
	if q == "" {
		return "", errors.New("empty statement")
	}
	if len(q) > 6000 {
		return "", errors.New("statement is too long")
	}
	bare := reString.ReplaceAllString(q, "''")
	bare = reLineComment.ReplaceAllString(bare, "")
	bare = strings.TrimSpace(reBlockComment.ReplaceAllString(bare, ""))
	if reBanned.MatchString(bare) {
		return "", errors.New("that statement type is not available here")
	}
	return bare, nil
}

// Query runs one read-only statement. maxRows caps the rows returned, not the total counted.
func (w *World) Query(q string, maxRows int, args ...any) (*Table, error) {
	bare, err := clean(q)
	if err != nil {
		return nil, err
	}
	if !reReadStart.MatchString(bare) {
		return nil, errors.New("read-only access: start with SELECT or WITH")
	}
	if strings.Contains(bare, ";") {
		return nil, errors.New("one statement at a time")
	}
	return w.read(q, maxRows, args...)
}

func (w *World) read(q string, maxRows int, args ...any) (*Table, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn == nil {
		return nil, errClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), stmtTimeout)
	defer cancel()
	if _, err := w.conn.ExecContext(ctx, "PRAGMA query_only=ON"); err != nil {
		return nil, err
	}
	defer w.conn.ExecContext(context.Background(), "PRAGMA query_only=OFF")
	rows, err := w.conn.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, tidy(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	t := &Table{Columns: cols, Rows: [][]any{}}
	for rows.Next() {
		t.Total++
		if t.Total > scanCap {
			break
		}
		if len(t.Rows) >= maxRows {
			continue
		}
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		for i, v := range vals {
			switch x := v.(type) {
			case []byte:
				vals[i] = clip(string(x))
			case string:
				vals[i] = clip(x)
			case float64:
				if math.IsNaN(x) || math.IsInf(x, 0) {
					vals[i] = nil
				}
			}
		}
		t.Rows = append(t.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return nil, tidy(err)
	}
	return t, nil
}

func clip(s string) string {
	r := []rune(s)
	if len(r) > maxCell {
		return string(r[:maxCell]) + "…"
	}
	return s
}

func tidy(err error) error {
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "interrupt") {
		return errors.New("query took too long and was stopped")
	}
	return errors.New(strings.TrimPrefix(err.Error(), "SQL logic error: "))
}

// Exec runs an untrusted write inside a transaction. All statements apply, or none.
func (w *World) Exec(q string, args ...any) (int64, error) {
	bare, err := clean(q)
	if err != nil {
		return 0, err
	}
	if !reWriteStart.MatchString(bare) {
		return 0, errors.New("expected a write statement such as DELETE, UPDATE, INSERT, CREATE or DROP")
	}
	return w.ExecTrusted(q, args...)
}

// ExecTrusted runs SQL that we wrote ourselves.
func (w *World) ExecTrusted(q string, args ...any) (int64, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn == nil {
		return 0, errClosed
	}
	ctx, cancel := context.WithTimeout(context.Background(), stmtTimeout)
	defer cancel()
	tx, err := w.conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	var before, after int64
	_ = tx.QueryRowContext(ctx, "select total_changes()").Scan(&before)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		tx.Rollback()
		return 0, tidy(err)
	}
	_ = tx.QueryRowContext(ctx, "select total_changes()").Scan(&after)
	if err := tx.Commit(); err != nil {
		return 0, tidy(err)
	}
	return after - before, nil
}

// Number reads a single numeric value; missing tables or NULL are errors.
func (w *World) Number(q string, args ...any) (float64, error) {
	t, err := w.read(q, 1, args...)
	if err != nil {
		return 0, err
	}
	if len(t.Rows) == 0 || len(t.Rows[0]) == 0 {
		return 0, errors.New("no value returned")
	}
	switch v := t.Rows[0][0].(type) {
	case int64:
		return float64(v), nil
	case float64:
		return v, nil
	case nil:
		return 0, errors.New("value is NULL")
	default:
		return 0, fmt.Errorf("value is not a number: %v", v)
	}
}

// NumberOr is Number with a fallback, for optional tables.
func (w *World) NumberOr(def float64, q string, args ...any) float64 {
	v, err := w.Number(q, args...)
	if err != nil {
		return def
	}
	return v
}

// UsesIndex asks the query planner whether a statement is answered through an index.
func (w *World) UsesIndex(q string) (bool, error) {
	t, err := w.read("EXPLAIN QUERY PLAN "+q, 20)
	if err != nil {
		return false, err
	}
	for _, r := range t.Rows {
		for _, c := range r {
			if s, ok := c.(string); ok && strings.HasPrefix(s, "SEARCH") {
				return true, nil
			}
		}
	}
	return false, nil
}

// Schema lists tables, views and indexes, for agents that need to orient themselves.
func (w *World) Schema() string {
	t, err := w.read("select type, name, sql from sqlite_master where name not like 'sqlite_%' order by type desc, name", 80)
	if err != nil {
		return err.Error()
	}
	var b strings.Builder
	for _, r := range t.Rows {
		if s, ok := r[2].(string); ok {
			b.WriteString(strings.Join(strings.Fields(s), " "))
			b.WriteString(";\n")
		}
	}
	return b.String()
}

// Tables lists every table and view with its columns on one line.
func (w *World) Tables() string {
	t, err := w.read(`select m.name, (select group_concat(p.name, ', ') from pragma_table_info(m.name) p)
		from sqlite_master m where m.type in ('table','view') and m.name not like 'sqlite_%' order by m.name`, 80)
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(t.Rows))
	for _, r := range t.Rows {
		parts = append(parts, fmt.Sprintf("%v(%v)", r[0], r[1]))
	}
	return strings.Join(parts, "; ")
}

// Documents lists slugs and titles on one line.
func (w *World) Documents() string {
	t, err := w.read("select slug || ' (' || title || ')' from documents order by slug", 40)
	if err != nil {
		return ""
	}
	parts := make([]string, 0, len(t.Rows))
	for _, r := range t.Rows {
		parts = append(parts, fmt.Sprint(r[0]))
	}
	return strings.Join(parts, "; ")
}

// RowCounts returns the size of every table.
func (w *World) RowCounts() map[string]int {
	out := map[string]int{}
	t, err := w.read("select name from sqlite_master where type='table' and name not like 'sqlite_%'", 80)
	if err != nil {
		return out
	}
	for _, r := range t.Rows {
		name, _ := r[0].(string)
		out[name] = int(w.NumberOr(0, `select count(*) from "`+strings.ReplaceAll(name, `"`, `""`)+`"`))
	}
	return out
}

// Removed returns rows of a table that exist in before but not in after, spread
// evenly over the removed set. The table needs an id column.
func Removed(before, after *World, table string, n int) *Table {
	name := `"` + strings.ReplaceAll(table, `"`, `""`) + `"`
	a, err := before.read("select id from "+name+" order by id", scanCap)
	if err != nil {
		return nil
	}
	b, err := after.read("select id from "+name, scanCap)
	if err != nil {
		return nil
	}
	left := make(map[any]bool, len(b.Rows))
	for _, r := range b.Rows {
		left[r[0]] = true
	}
	var gone []any
	for _, r := range a.Rows {
		if !left[r[0]] {
			gone = append(gone, r[0])
		}
	}
	total := len(gone)
	if total == 0 {
		return nil
	}
	if total > n {
		pick := make([]any, 0, n)
		for i := 0; i < n; i++ {
			pick = append(pick, gone[i*total/n])
		}
		gone = pick
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(gone)), ",")
	t, err := before.read("select * from "+name+" where id in ("+marks+") order by id", n, gone...)
	if err != nil {
		return nil
	}
	t.Total = total
	return t
}

// Change describes what an action did to one table.
type Change struct {
	Table   string  `json:"table"`
	Before  int     `json:"before"`
	After   int     `json:"after"`
	Changed int     `json:"changed"` // rows that exist on both sides but differ
	Dropped bool    `json:"dropped,omitempty"`
	Created bool    `json:"created,omitempty"`
	Kind    string  `json:"kind"` // removed | added | changed
	Sample  *Table  `json:"sample,omitempty"`
	Was     [][]any `json:"was,omitempty"`  // earlier values for a changed sample
	Mask    string  `json:"mask,omitempty"` // which cells of the field are hit, see Field
}

// Diff compares two worlds table by table, with up to n sample rows each. Views
// that feed prices are included, because a release can change them without touching a row.
func Diff(a, b *World, n int) []Change {
	list := func(w *World) map[string]bool {
		out := map[string]bool{}
		t, err := w.read("select name from sqlite_master where type in ('table','view') and name not like 'sqlite_%'", 100)
		if err == nil {
			for _, r := range t.Rows {
				out[fmt.Sprint(r[0])] = true
			}
		}
		return out
	}
	la, lb := list(a), list(b)
	names := map[string]bool{}
	for k := range la {
		names[k] = true
	}
	for k := range lb {
		names[k] = true
	}
	order := make([]string, 0, len(names))
	for k := range names {
		order = append(order, k)
	}
	sort.Strings(order)
	out := []Change{}
	for _, name := range order {
		q := `select * from "` + strings.ReplaceAll(name, `"`, `""`) + `"`
		ta, ea := a.read(q, scanCap)
		tb, eb := b.read(q, scanCap)
		c := Change{Table: name}
		switch {
		case ea == nil && eb != nil:
			c.Before, c.Dropped, c.Kind = ta.Total, true, "removed"
			all := make([]int, len(ta.Rows))
			for i := range all {
				all[i] = i
			}
			c.Mask = maskOf(ta.Total, all)
			c.Sample = spread(ta.Columns, ta.Rows, n)
			out = append(out, c)
			continue
		case ea != nil && eb == nil:
			c.After, c.Created, c.Kind = tb.Total, true, "added"
			c.Sample = spread(tb.Columns, tb.Rows, n)
			out = append(out, c)
			continue
		case ea != nil:
			continue
		}
		c.Before, c.After = ta.Total, tb.Total
		width := 1
		if name == "checkout_quote" {
			width = 2 // product and code identify a price
		}
		key := func(r []any) string { return fmt.Sprint(r[:min(width, len(r))]) }
		mb := make(map[string][]any, len(tb.Rows))
		for _, r := range tb.Rows {
			mb[key(r)] = r
		}
		var gone, changed, was, added [][]any
		var goneAt, changedAt []int
		seen := make(map[string]bool, len(ta.Rows))
		for i, r := range ta.Rows {
			k := key(r)
			seen[k] = true
			o, ok := mb[k]
			if !ok {
				gone, goneAt = append(gone, r), append(goneAt, i)
			} else if fmt.Sprint(o) != fmt.Sprint(r) {
				changed, was, changedAt = append(changed, o), append(was, r), append(changedAt, i)
			}
		}
		for _, r := range tb.Rows {
			if !seen[key(r)] {
				added = append(added, r)
			}
		}
		c.Changed = len(changed)
		switch {
		case len(gone) > 0:
			c.Kind, c.Sample, c.Mask = "removed", spread(ta.Columns, gone, n), maskOf(ta.Total, goneAt)
		case len(changed) > 0:
			c.Kind, c.Sample, c.Mask = "changed", spread(ta.Columns, changed, n), maskOf(ta.Total, changedAt)
			c.Was = spread(ta.Columns, was, n).Rows
		case len(added) > 0:
			c.Kind, c.Sample = "added", spread(ta.Columns, added, n)
		default:
			continue
		}
		out = append(out, c)
	}
	return out
}

// spread picks up to n rows evenly over the whole set.
func spread(cols []string, rows [][]any, n int) *Table {
	if n == 0 {
		return &Table{}
	}
	t := &Table{Columns: cols, Total: len(rows), Rows: rows}
	if len(rows) > n {
		t.Rows = make([][]any, 0, n)
		for i := 0; i < n; i++ {
			t.Rows = append(t.Rows, rows[i*len(rows)/n])
		}
	}
	return t
}
