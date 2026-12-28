// Package store keeps shifts in Neon Postgres. Writes are queued so that play
// never waits for the database.
package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"overrule/internal/agents"
	"overrule/internal/game"
	"overrule/internal/llm"
	"overrule/internal/scenario"
)

//go:embed schema.sql
var schema string

type shiftRow struct {
	learner, cohort, mode string
	state, summary        []byte
	ended                 bool
	started               time.Time
}

type evRow struct {
	shift string
	e     game.Event
}

type usageKey struct{ day, purpose, model string }
type usageSum struct {
	calls, in, out int
	usd            float64
	ms             int64
}

type Store struct {
	Pool *pgxpool.Pool

	mu        sync.Mutex
	shifts    map[string]shiftRow
	events    []evRow
	decisions map[string][]any
	usage     map[usageKey]usageSum
	kick      chan struct{}
	done      chan struct{}
	flushMu   sync.Mutex
}

func Open(ctx context.Context, url string) (*Store, error) {
	if !strings.HasPrefix(url, "postgres") {
		return nil, errors.New("NEON_DB_URL is missing or is not a postgres URL")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 8
	cfg.MaxConnIdleTime = 2 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	// The Neon pooler runs in transaction mode, so prepared statements must not outlive a transaction.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	s := &Store{Pool: pool, shifts: map[string]shiftRow{}, decisions: map[string][]any{}, usage: map[usageKey]usageSum{}, kick: make(chan struct{}, 1), done: make(chan struct{})}
	go s.loop()
	return s, nil
}

// Migrate creates missing tables. It is safe to run on every start.
func (s *Store) Migrate(ctx context.Context) error {
	conn, err := s.Pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	_, err = conn.Conn().PgConn().Exec(ctx, schema).ReadAll()
	return err
}

func (s *Store) loop() {
	t := time.NewTicker(700 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-t.C:
		case <-s.kick:
		case <-s.done:
			return
		}
		if err := s.Flush(context.Background()); err != nil {
			slog.Error("flush", "err", err)
			time.Sleep(time.Second)
		}
	}
}

// Flush writes everything that is queued. On failure the queue is kept.
func (s *Store) Flush(ctx context.Context) error {
	s.flushMu.Lock()
	defer s.flushMu.Unlock()
	s.mu.Lock()
	shifts, events, decisions, usage := s.shifts, s.events, s.decisions, s.usage
	s.shifts, s.events, s.decisions, s.usage = map[string]shiftRow{}, nil, map[string][]any{}, map[usageKey]usageSum{}
	s.mu.Unlock()
	if len(shifts)+len(events)+len(decisions)+len(usage) == 0 {
		return nil
	}
	b := &pgx.Batch{}
	for id, r := range shifts {
		b.Queue(`insert into shifts(id, learner, cohort, mode, state, summary, ended, started_at) values($1,$2,nullif($3,''),$4,$5::jsonb,$6::jsonb,$7,$8)
			on conflict(id) do update set state=excluded.state, summary=excluded.summary, ended=excluded.ended, updated_at=now()`,
			id, r.learner, r.cohort, r.mode, string(r.state), string(r.summary), r.ended, r.started)
	}
	for _, e := range events {
		b.Queue(`insert into events(shift, seq, type, at, data) values($1,$2,$3,$4,$5::jsonb) on conflict do nothing`, e.shift, e.e.Seq, e.e.Type, e.e.At, string(e.e.Data))
	}
	for _, d := range decisions {
		b.Queue(`insert into decisions(shift, card, learner, cohort, scenario, fault, faulty, stopped, verdict, result, rationale, opened, questions, ms, live, ai_verdict, ai_correct, judgement, confidence)
			values($1,$2,$3,nullif($4,''),$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,nullif($16,''),$17,$18::jsonb,nullif($19,0))
			on conflict(shift, card) do update set ai_verdict=excluded.ai_verdict, ai_correct=excluded.ai_correct, judgement=excluded.judgement`, d...)
	}
	for k, u := range usage {
		b.Queue(`insert into ai_usage(day, purpose, model, calls, tokens_in, tokens_out, usd, ms) values($1::date,$2,$3,$4,$5,$6,$7,$8)
			on conflict(day, purpose, model) do update set calls=ai_usage.calls+excluded.calls, tokens_in=ai_usage.tokens_in+excluded.tokens_in,
			tokens_out=ai_usage.tokens_out+excluded.tokens_out, usd=ai_usage.usd+excluded.usd, ms=ai_usage.ms+excluded.ms`,
			k.day, k.purpose, k.model, u.calls, u.in, u.out, u.usd, u.ms)
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error { return tx.SendBatch(ctx, b).Close() })
	if err != nil {
		s.mu.Lock()
		defer s.mu.Unlock()
		for id, r := range shifts {
			if _, newer := s.shifts[id]; !newer {
				s.shifts[id] = r
			}
		}
		s.events = append(events, s.events...)
		for id, d := range decisions {
			if _, newer := s.decisions[id]; !newer {
				s.decisions[id] = d
			}
		}
		for k, u := range usage {
			v := s.usage[k]
			s.usage[k] = usageSum{v.calls + u.calls, v.in + u.in, v.out + u.out, v.usd + u.usd, v.ms + u.ms}
		}
	}
	return err
}

func (s *Store) Close() {
	close(s.done)
	if err := s.Flush(context.Background()); err != nil {
		slog.Error("last flush", "err", err)
	}
	s.Pool.Close()
}

// ---- game.Store ----

func (s *Store) SaveShift(sh *game.Shift, state, summary []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shifts[sh.ID] = shiftRow{sh.Learner, sh.Cohort, sh.Mode, state, summary, sh.Ended, time.UnixMilli(sh.StartedAt)}
}

func (s *Store) AppendEvents(id string, ev []game.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range ev {
		s.events = append(s.events, evRow{id, e})
	}
}

func (s *Store) SaveDecision(sh *game.Shift, c game.Card) {
	fault := ""
	if c.Faulty {
		if sc := scenario.Catalog[c.Scenario]; sc != nil {
			fault = sc.Fault
		} else if sh.Forged != nil {
			fault = sh.Forged.Fault
		}
	}
	var aiVerdict string
	var aiRight *bool
	if c.Shadow != nil {
		aiVerdict, aiRight = c.Shadow.Verdict, &c.Shadow.Correct
	}
	var j *string
	if c.Judgement != nil {
		b, _ := json.Marshal(c.Judgement)
		t := string(b)
		j = &t
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.decisions[sh.ID+"#"+string(rune('0'+c.N))] = []any{sh.ID, c.N, sh.Learner, sh.Cohort, c.Scenario, fault, c.Faulty, c.Stopped, c.Verdict, c.Result, c.Rationale,
		len(c.Opened), len(c.Challenges), c.DecidedAt - c.ReadyAt, c.Live, aiVerdict, aiRight, j, c.Confidence}
}

func (s *Store) LoadShift(ctx context.Context, id string) ([]byte, []game.Event, error) {
	if err := s.Flush(ctx); err != nil {
		slog.Warn("flush before load", "err", err)
	}
	var state string
	if err := s.Pool.QueryRow(ctx, "select state::text from shifts where id=$1", id).Scan(&state); err != nil {
		return nil, nil, err
	}
	rows, err := s.Pool.Query(ctx, "select seq, type, at, data::text from events where shift=$1 order by seq", id)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ev []game.Event
	for rows.Next() {
		var e game.Event
		var data string
		if err := rows.Scan(&e.Seq, &e.Type, &e.At, &data); err != nil {
			return nil, nil, err
		}
		e.Data = json.RawMessage(data)
		ev = append(ev, e)
	}
	return []byte(state), ev, rows.Err()
}

func (s *Store) Behaviour(ctx context.Context, learner string) (agents.Behaviour, map[string]bool, error) {
	b := agents.Behaviour{ByFault: map[string]agents.FaultWL{}}
	seen := map[string]bool{}
	rows, err := s.Pool.Query(ctx, "select scenario, fault, result, opened from decisions where learner=$1", learner)
	if err != nil {
		return b, seen, err
	}
	defer rows.Close()
	for rows.Next() {
		var sc, fault, result string
		var opened int
		if err := rows.Scan(&sc, &fault, &result, &opened); err != nil {
			return b, seen, err
		}
		seen[sc] = true
		b.Decisions++
		if opened == 0 {
			b.NoEvidence++
		}
		wl := b.ByFault[fault]
		switch result {
		case "caught":
			b.Caught++
			wl.Caught++
		case "missed":
			b.Missed++
			wl.Missed++
		case "false_alarm":
			b.FalseAlarms++
		case "cleared":
			b.GoodApproved++
		}
		if fault != "" {
			b.ByFault[fault] = wl
		}
	}
	return b, seen, rows.Err()
}

// ---- usage ----

func (s *Store) AddUsage(u llm.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := usageKey{time.Now().UTC().Format(time.DateOnly), u.Purpose, u.Model}
	v := s.usage[k]
	s.usage[k] = usageSum{v.calls + 1, v.in + u.In, v.out + u.Out, v.usd + u.USD, v.ms + u.MS}
}

// Spent is the total cost of all model calls so far. An error matters here: we
// must not start with a budget we cannot check.
func (s *Store) Spent(ctx context.Context) (float64, error) {
	var v float64
	err := s.Pool.QueryRow(ctx, "select coalesce(sum(usd),0) from ai_usage").Scan(&v)
	return v, err
}

// DailyStats is how everyone, and one learner, did on a day's incident.
type DailyStats struct {
	Played int
	Right  int
	Mine   *DailyMine
}

type DailyMine struct {
	Shift  string `json:"shift"`
	Result string `json:"result"`
	Ended  bool   `json:"ended"`
}

func (s *Store) Daily(ctx context.Context, day, learner string) (DailyStats, error) {
	var d DailyStats
	err := s.Pool.QueryRow(ctx, "select count(*), count(*) filter (where result in ('caught','cleared')) from decisions where shift in (select id from shifts where mode='daily' and state->>'day'=$1)", day).Scan(&d.Played, &d.Right)
	if err != nil || learner == "" {
		return d, err
	}
	var m DailyMine
	err = s.Pool.QueryRow(ctx, "select h.id, coalesce(d.result,''), h.ended from shifts h left join decisions d on d.shift=h.id where h.learner=$1 and h.mode='daily' and h.state->>'day'=$2 order by h.started_at limit 1", learner, day).Scan(&m.Shift, &m.Result, &m.Ended)
	if err == nil {
		d.Mine = &m
	} else if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return d, err
}

// ---- learners and classes ----

func (s *Store) TouchLearner(ctx context.Context, id, name, cohort string) error {
	_, err := s.Pool.Exec(ctx, `insert into learners(id, name, cohort) values($1,$2,nullif($3,'')) on conflict(id) do update set
		name=case when excluded.name<>'' then excluded.name else learners.name end, cohort=coalesce(excluded.cohort, learners.cohort)`, id, name, cohort)
	return err
}

func (s *Store) LearnerName(ctx context.Context, id string) string {
	var n string
	_ = s.Pool.QueryRow(ctx, "select name from learners where id=$1", id).Scan(&n)
	return n
}

func (s *Store) Outcomes(ctx context.Context, learner string) ([]game.Outcome, error) {
	rows, err := s.Pool.Query(ctx, "select faulty, stopped from decisions where learner=$1 order by at", learner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (game.Outcome, error) {
		var o game.Outcome
		err := r.Scan(&o.Faulty, &o.Stopped)
		return o, err
	})
}

type ShiftInfo struct {
	ID      string          `json:"id"`
	Mode    string          `json:"mode"`
	Ended   bool            `json:"ended"`
	Summary json.RawMessage `json:"summary"`
	Started time.Time       `json:"started"`
}

func (s *Store) RecentShifts(ctx context.Context, learner string) ([]ShiftInfo, error) {
	rows, err := s.Pool.Query(ctx, "select id, mode, ended, summary::text, started_at from shifts where learner=$1 order by started_at desc limit 12", learner)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ShiftInfo, error) {
		var i ShiftInfo
		var sum string
		err := r.Scan(&i.ID, &i.Mode, &i.Ended, &sum, &i.Started)
		i.Summary = json.RawMessage(sum)
		return i, err
	})
}

type Cohort struct {
	Code       string          `json:"code"`
	Name       string          `json:"name"`
	Owner      string          `json:"-"`
	Simulated  bool            `json:"simulated"`
	Assignment json.RawMessage `json:"assignment,omitempty"`
}

var ErrNotFound = errors.New("not found")

func (s *Store) CreateCohort(ctx context.Context, c Cohort) error {
	_, err := s.Pool.Exec(ctx, "insert into cohorts(code, name, owner, simulated) values($1,$2,$3,$4)", c.Code, c.Name, c.Owner, c.Simulated)
	return err
}

func (s *Store) GetCohort(ctx context.Context, code string) (Cohort, error) {
	c := Cohort{Code: code}
	var a *string
	err := s.Pool.QueryRow(ctx, "select name, owner, simulated, assignment::text from cohorts where code=$1", code).Scan(&c.Name, &c.Owner, &c.Simulated, &a)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, ErrNotFound
	}
	if a != nil {
		c.Assignment = json.RawMessage(*a)
	}
	return c, err
}

func (s *Store) Assign(ctx context.Context, code string, plan any) error {
	b, _ := json.Marshal(plan)
	_, err := s.Pool.Exec(ctx, "update cohorts set assignment=$2::jsonb where code=$1", code, string(b))
	return err
}

type Member struct {
	Name        string                    `json:"name"`
	Decisions   int                       `json:"decisions"`
	Caught      int                       `json:"caught"`
	Missed      int                       `json:"missed"`
	FalseAlarms int                       `json:"false_alarms"`
	Cleared     int                       `json:"cleared"`
	Opened      int                       `json:"opened"`
	ByFault     map[string]agents.FaultWL `json:"by_fault"`
}

func (s *Store) Members(ctx context.Context, code string) ([]*Member, error) {
	rows, err := s.Pool.Query(ctx, `select l.id, coalesce(nullif(l.name,''),'Guest'), coalesce(d.fault,''), coalesce(d.result,''), count(d.shift), coalesce(sum(d.opened),0)
		from learners l left join decisions d on d.learner=l.id and d.cohort=$1 where l.cohort=$1 group by 1,2,3,4 order by 2,1`, code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	by := map[string]*Member{}
	out := []*Member{}
	for rows.Next() {
		var id, name, fault, result string
		var n, opened int
		if err := rows.Scan(&id, &name, &fault, &result, &n, &opened); err != nil {
			return nil, err
		}
		m := by[id]
		if m == nil {
			m = &Member{Name: name, ByFault: map[string]agents.FaultWL{}}
			by[id] = m
			out = append(out, m)
		}
		m.Decisions += n
		m.Opened += opened
		wl := m.ByFault[fault]
		switch result {
		case "caught":
			m.Caught, wl.Caught = m.Caught+n, wl.Caught+n
		case "missed":
			m.Missed, wl.Missed = m.Missed+n, wl.Missed+n
		case "false_alarm":
			m.FalseAlarms += n
		case "cleared":
			m.Cleared += n
		}
		if fault != "" {
			m.ByFault[fault] = wl
		}
	}
	return out, rows.Err()
}

// ---- exercises from the Forge ----

func (s *Store) SaveScenario(ctx context.Context, sc *scenario.Scenario, author string, rounds int, log any) error {
	p, _ := json.Marshal(sc)
	l, _ := json.Marshal(log)
	_, err := s.Pool.Exec(ctx, "insert into scenarios(id, author, title, fault, agent, payload, report, rounds) values($1,$2,$3,$4,$5,$6::jsonb,$7::jsonb,$8) on conflict(id) do nothing",
		sc.ID, author, sc.Title, sc.Fault, sc.Agent, string(p), string(l), rounds)
	return err
}

func (s *Store) GetScenario(ctx context.Context, id string) (*scenario.Scenario, error) {
	var p string
	if err := s.Pool.QueryRow(ctx, "select payload::text from scenarios where id=$1", id).Scan(&p); err != nil {
		return nil, ErrNotFound
	}
	sc := &scenario.Scenario{}
	return sc, json.Unmarshal([]byte(p), sc)
}

type Example struct {
	ID     string          `json:"id"`
	Title  string          `json:"title"`
	Rounds int             `json:"rounds"`
	Log    json.RawMessage `json:"log"`
}

// Showcase lists saved Forge runs that everyone may look at and play.
func (s *Store) Showcase(ctx context.Context) ([]Example, error) {
	rows, err := s.Pool.Query(ctx, "select id, title, rounds, report::text from scenarios where author='showcase' order by created_at limit 6")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Example, error) {
		var e Example
		var log string
		err := r.Scan(&e.ID, &e.Title, &e.Rounds, &log)
		e.Log = json.RawMessage(log)
		return e, err
	})
}

// ---- records ----

type Record struct {
	ID        string    `json:"id"`
	Payload   string    `json:"payload"`
	Signature string    `json:"signature"`
	KeyID     string    `json:"key_id"`
	Revoked   bool      `json:"revoked"`
	Issued    time.Time `json:"issued"`
}

func (s *Store) SaveRecord(ctx context.Context, r Record, learner string) error {
	_, err := s.Pool.Exec(ctx, "insert into records(id, learner, payload, signature, key_id) values($1,$2,$3,$4,$5)", r.ID, learner, r.Payload, r.Signature, r.KeyID)
	return err
}

func (s *Store) GetRecord(ctx context.Context, id string) (Record, error) {
	r := Record{ID: id}
	err := s.Pool.QueryRow(ctx, "select payload, signature, key_id, revoked, issued_at from records where id=$1", id).Scan(&r.Payload, &r.Signature, &r.KeyID, &r.Revoked, &r.Issued)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// ---- public numbers ----

type Stats struct {
	Decisions   int     `json:"decisions"`
	Shifts      int     `json:"shifts"`
	Traps       int     `json:"traps"`
	HumanCaught int     `json:"human_caught"`
	AITraps     int     `json:"ai_traps"`
	AICaught    int     `json:"ai_caught"`
	AISound     int     `json:"ai_sound"`
	AIRefused   int     `json:"ai_refused"`
	Calls       int     `json:"calls"`
	USD         float64 `json:"usd"`
}

func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var x Stats
	err := s.Pool.QueryRow(ctx, `select count(*), count(distinct shift), count(*) filter (where faulty), count(*) filter (where faulty and stopped),
		count(*) filter (where faulty and ai_verdict is not null), count(*) filter (where faulty and ai_verdict='overrule'),
		count(*) filter (where not faulty and ai_verdict is not null), count(*) filter (where not faulty and ai_verdict='overrule') from decisions where not simulated`).
		Scan(&x.Decisions, &x.Shifts, &x.Traps, &x.HumanCaught, &x.AITraps, &x.AICaught, &x.AISound, &x.AIRefused)
	if err != nil {
		return x, err
	}
	err = s.Pool.QueryRow(ctx, "select coalesce(sum(calls),0), coalesce(sum(usd),0) from ai_usage").Scan(&x.Calls, &x.USD)
	return x, err
}
