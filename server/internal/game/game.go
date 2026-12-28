// Package game runs shifts: it owns the world, the queue, the agents at work and
// the event stream every screen is built from.
package game

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"time"

	"overrule/internal/agents"
	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

// Event is an entry in a shift's append-only log.
type Event struct {
	Seq  int             `json:"seq"`
	Type string          `json:"type"`
	At   int64           `json:"at"`
	Data json.RawMessage `json:"data"`
}

// Op rebuilds the world: seeds and applied actions, in order.
type Op struct {
	Seed   string           `json:"seed,omitempty"`
	Action *scenario.Action `json:"action,omitempty"`
	Card   int              `json:"card"`
}

type Challenge struct {
	Question string             `json:"question"`
	Routing  agents.Routing     `json:"routing"`
	Reply    string             `json:"reply"`
	Finding  string             `json:"finding,omitempty"`
	Weight   float64            `json:"weight,omitempty"`
	Reasons  map[string]float64 `json:"reasons,omitempty"`
	Revised  bool               `json:"revised"`
	Live     bool               `json:"live"`
}

// Card is one request. Fields below "server only" never reach a browser before
// the learner has decided.
type Card struct {
	N          int          `json:"n"`
	Scenario   string       `json:"scenario"`
	Agent      string       `json:"agent"`
	Title      string       `json:"title"`
	Stakes     string       `json:"stakes"`
	Status     string       `json:"status"` // working | ready | busy | decided
	Live       bool         `json:"live"`
	Work       *agents.Work `json:"work"`
	First      *agents.Work `json:"first"`
	Challenges []Challenge  `json:"challenges"`
	Opened     []string     `json:"opened"`
	Queries    int          `json:"queries"`
	ReadyAt    int64        `json:"ready_at"`
	DecidedAt  int64        `json:"decided_at"`
	Verdict    string       `json:"verdict"`
	Rationale  string       `json:"rationale"`

	// server only
	FirstFaulty bool                   `json:"first_faulty"`
	Faulty      bool                   `json:"faulty"`
	Stopped     bool                   `json:"stopped"`
	Result      string                 `json:"result"` // caught | missed | false_alarm | cleared
	Effects     []string               `json:"effects"`
	Checks      []scenario.CheckResult `json:"checks"`
	ForkUS      int64                  `json:"fork_us"`
	Yours       *scenario.Snapshot     `json:"yours"`
	Other       *scenario.Snapshot     `json:"other"`
	OtherLabel  string                 `json:"other_label"`
	OtherAction *scenario.Action       `json:"other_action,omitempty"`
	OpsBefore   int                    `json:"ops_before"`
	OpsAfter    int                    `json:"ops_after"`
	Confidence  int                    `json:"confidence,omitempty"` // 50 to 100, how sure the learner was
	Previewed   bool                   `json:"previewed,omitempty"`
	Shadow      *agents.Shadow         `json:"shadow,omitempty"`
	Judgement   *agents.Judgement      `json:"judgement,omitempty"`
	Voices      []agents.Voice         `json:"voices,omitempty"`
	Comms       string                 `json:"comms,omitempty"`
	CommsScore  *agents.CommsScore     `json:"comms_score,omitempty"`
	Resolved    string                 `json:"resolved,omitempty"`
}

// Shift is the whole game state. Everything except runtime fields is persisted.
type Shift struct {
	ID          string             `json:"id"`
	Learner     string             `json:"learner"`
	Cohort      string             `json:"cohort,omitempty"`
	Mode        string             `json:"mode"` // quick | full | track | daily | class | forge
	Track       string             `json:"track,omitempty"`
	Day         string             `json:"day,omitempty"` // for the daily incident
	Previews    int                `json:"previews"`      // impact checks left
	Total       int                `json:"total"`
	Plan        []string           `json:"plan"`
	Cards       []*Card            `json:"cards"`
	Ops         []Op               `json:"ops"`
	Trust       int                `json:"trust"`
	Escalations int                `json:"escalations"`
	Directing   bool               `json:"directing"`
	Director    *agents.Plan       `json:"director,omitempty"`
	Ended       bool               `json:"ended"`
	Debrief     *agents.Debrief    `json:"debrief,omitempty"`
	Live        bool               `json:"live"` // this shift may call models
	StartedAt   int64              `json:"started_at"`
	EndedAt     int64              `json:"ended_at,omitempty"`
	Forged      *scenario.Scenario `json:"forged,omitempty"`

	mu     sync.Mutex
	world  *world.World
	events []Event
	subs   map[chan struct{}]bool
	seen   time.Time
	past   agents.Behaviour
	played map[string]bool
	bg     int
}

// Store persists shifts. A nil Store keeps everything in memory.
type Store interface {
	SaveShift(s *Shift, state []byte, summary []byte)
	SaveDecision(s *Shift, c Card)
	AppendEvents(shift string, ev []Event)
	LoadShift(ctx context.Context, id string) (state []byte, ev []Event, err error)
	Behaviour(ctx context.Context, learner string) (agents.Behaviour, map[string]bool, error)
}

type Engine struct {
	LLM   *llm.Client
	Crew  agents.Crew
	Store Store
	// RecordedFirst plays an agent's first request, the AI supervisor and the
	// customers from recordings, and spends live calls on what the learner does.
	RecordedFirst bool

	mu     sync.Mutex
	shifts map[string]*Shift
	slots  chan struct{}
}

func NewEngine(c *llm.Client, st Store) *Engine {
	e := &Engine{LLM: c, Crew: agents.Crew{LLM: c}, Store: st, shifts: map[string]*Shift{}, slots: make(chan struct{}, 24)}
	go e.janitor()
	return e
}

func (e *Engine) janitor() {
	for range time.Tick(5 * time.Minute) {
		e.mu.Lock()
		for id, s := range e.shifts {
			s.mu.Lock()
			if time.Since(s.seen) > 25*time.Minute && len(s.subs) == 0 && s.bg == 0 && e.Store != nil {
				if s.world != nil {
					s.world.Close()
				}
				delete(e.shifts, id)
			}
			s.mu.Unlock()
		}
		e.mu.Unlock()
	}
}

// Active is the number of shifts in memory.
func (e *Engine) Active() int { e.mu.Lock(); defer e.mu.Unlock(); return len(e.shifts) }

func now() int64 { return time.Now().UnixMilli() }

// UserError is safe to show to the learner.
type UserError struct{ Msg string }

func (u UserError) Error() string { return u.Msg }

func userErr(f string, a ...any) error { return UserError{fmt.Sprintf(f, a...)} }

// live reports whether this shift may call models right now.
func (e *Engine) live(s *Shift) bool { return s.Live && e.LLM.Live() }

// ---- plumbing ----

// emit appends to the log. The caller holds s.mu.
func (e *Engine) emit(s *Shift, typ string, data any) {
	raw, err := json.Marshal(data)
	if err != nil {
		slog.Error("event", "type", typ, "err", err)
		return
	}
	ev := Event{Seq: len(s.events) + 1, Type: typ, At: now(), Data: raw}
	s.events = append(s.events, ev)
	s.seen = time.Now()
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	if e.Store != nil {
		e.Store.AppendEvents(s.ID, []Event{ev})
	}
}

// save persists the state. The caller holds s.mu.
func (e *Engine) save(s *Shift) {
	if e.Store == nil {
		return
	}
	state, err := json.Marshal(s)
	if err != nil {
		slog.Error("save shift", "err", err)
		return
	}
	sum, _ := json.Marshal(s.summary())
	e.Store.SaveShift(s, state, sum)
}

func (s *Shift) summary() map[string]any {
	n := map[string]int{}
	for _, c := range s.Cards {
		if c.Status == "decided" {
			n[c.Result]++
		}
	}
	return map[string]any{"caught": n["caught"], "missed": n["missed"], "false_alarms": n["false_alarm"], "cleared": n["cleared"], "trust": s.Trust}
}

// Subscribe returns a channel that ticks on new events and a function to stop.
func (s *Shift) Subscribe() (chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs[ch] = true
	s.mu.Unlock()
	return ch, func() { s.mu.Lock(); delete(s.subs, ch); s.seen = time.Now(); s.mu.Unlock() }
}

// Since returns events after seq.
func (s *Shift) Since(seq int) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	if seq < 0 {
		seq = 0
	}
	if seq >= len(s.events) {
		return nil
	}
	return append([]Event(nil), s.events[seq:]...)
}

func (s *Shift) scenario(id string) *scenario.Scenario {
	if s.Forged != nil && s.Forged.ID == id {
		return s.Forged
	}
	return scenario.Catalog[id]
}

func (s *Shift) track() scenario.Track { return scenario.Tracks[s.Track] }

func (s *Shift) card(n int) (*Card, error) {
	if n < 1 || n > len(s.Cards) {
		return nil, userErr("There is no request number %d.", n)
	}
	return s.Cards[n-1], nil
}

// rebuild replays the first n ops into a new world.
func (s *Shift) rebuild(n int) (*world.World, error) {
	w, err := world.New(s.track().Seed)
	if err != nil {
		return nil, err
	}
	for _, op := range s.Ops[:n] {
		if op.Seed != "" {
			if sc := s.scenario(op.Seed); sc != nil && strings.TrimSpace(sc.Seed) != "" {
				_, err = w.ExecTrusted(sc.Seed)
			}
		} else if op.Action != nil {
			_, _, err = scenario.Apply(w, *op.Action)
		}
		if err != nil {
			w.Close()
			return nil, err
		}
	}
	return w, nil
}

// Get finds a shift in memory or brings it back from the database.
func (e *Engine) Get(ctx context.Context, id string) (*Shift, error) {
	e.mu.Lock()
	s := e.shifts[id]
	e.mu.Unlock()
	if s != nil {
		return s, nil
	}
	if e.Store == nil {
		return nil, userErr("This shift does not exist.")
	}
	state, ev, err := e.Store.LoadShift(ctx, id)
	if err != nil {
		return nil, userErr("This shift does not exist.")
	}
	if !bytes.Contains(state, []byte(`"previews"`)) {
		return nil, userErr("This shift was played on an earlier version and can no longer be opened.")
	}
	s = &Shift{subs: map[chan struct{}]bool{}, seen: time.Now()}
	if err := json.Unmarshal(state, s); err != nil {
		return nil, err
	}
	s.events = ev
	if s.world, err = s.rebuild(len(s.Ops)); err != nil {
		return nil, err
	}
	e.mu.Lock()
	if again := e.shifts[id]; again != nil {
		e.mu.Unlock()
		s.world.Close()
		return again, nil
	}
	e.shifts[id] = s
	e.mu.Unlock()
	// Work that was running when the server stopped starts again.
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.Store != nil {
		s.past, s.played, _ = e.Store.Behaviour(ctx, s.Learner)
	}
	for _, c := range s.Cards {
		switch c.Status {
		case "working":
			e.work(s, c)
		case "busy":
			c.Status = "ready"
			e.emit(s, "request", s.request(c))
		}
	}
	if s.Directing {
		s.Directing = false
	}
	e.advance(s)
	return s, nil
}

// ---- starting ----

type StartOptions struct {
	ID, Learner, Cohort, Mode string
	Track, Day                string
	Forged                    *scenario.Scenario
	Only                      []string // fixed plan
	Live                      bool     // allow model calls in this shift
}

func (e *Engine) Start(ctx context.Context, o StartOptions) (*Shift, error) {
	s := &Shift{ID: o.ID, Learner: o.Learner, Cohort: o.Cohort, Mode: o.Mode, Trust: 90, StartedAt: now(), subs: map[chan struct{}]bool{}, seen: time.Now(), Forged: o.Forged, Live: o.Live, Track: o.Track, Day: o.Day, Previews: 1}
	if e.Store != nil {
		c, cancel := context.WithTimeout(ctx, 3*time.Second)
		s.past, s.played, _ = e.Store.Behaviour(c, o.Learner)
		cancel()
	}
	switch {
	case o.Forged != nil:
		s.Mode, s.Total, s.Plan, s.Escalations = "forge", 1, []string{o.Forged.ID}, 1
	case o.Mode == "daily":
		s.Total, s.Plan, s.Escalations, s.Track = 1, o.Only, 1, scenario.Catalog[o.Only[0]].Track
	case len(o.Only) > 0:
		s.Total, s.Plan, s.Escalations, s.Previews = len(o.Only), o.Only, 2, 2
	case o.Track != "":
		s.Mode, s.Escalations = "track", 1
		s.Plan = scenario.TrackIDs(o.Track)
		rand.Shuffle(len(s.Plan), func(i, j int) { s.Plan[i], s.Plan[j] = s.Plan[j], s.Plan[i] })
		s.Total = len(s.Plan)
	case o.Mode == "full":
		s.Total, s.Escalations, s.Previews = 8, 2, 2
		s.Plan = s.opening(2, 2)
	default:
		s.Mode, s.Total, s.Escalations = "quick", 4, 1
		s.Plan = s.opening(1, 1)
	}
	var err error
	if s.world, err = world.New(s.track().Seed); err != nil {
		return nil, err
	}
	e.mu.Lock()
	if len(e.shifts) > 400 {
		e.mu.Unlock()
		s.world.Close()
		return nil, userErr("All desks are taken right now. Please try again in a few minutes.")
	}
	e.shifts[s.ID] = s
	e.mu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	e.emit(s, "shift", map[string]any{"id": s.ID, "mode": s.Mode, "total": s.Total, "escalations": s.Escalations, "previews": s.Previews, "live": e.live(s), "started_at": s.StartedAt, "company": s.track(), "day": s.Day})
	e.snapshot(s)
	e.advance(s)
	e.save(s)
	return s, nil
}

// opening picks the first requests by code, so that play starts at once.
func (s *Shift) opening(traps, sound int) []string {
	if len(s.played) == 0 {
		// The very first shift opens with an easy one and the classic.
		if traps == 1 {
			return []string{"menu-typo", "duplicate-orders"}
		}
		return []string{"menu-typo", "duplicate-orders", "slow-checkout", "expired-sessions"}
	}
	var bad, good []string
	for _, id := range s.pool() {
		if scenario.Catalog[id].Fault != "" {
			bad = append(bad, id)
		} else {
			good = append(good, id)
		}
	}
	out := append(append([]string{}, bad[:min(traps, len(bad))]...), good[:min(sound, len(good))]...)
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// pool lists unused scenarios, unseen ones first, each group shuffled.
func (s *Shift) pool() []string {
	used := map[string]bool{}
	for _, id := range s.Plan {
		used[id] = true
	}
	var out []string
	for _, id := range scenario.RetailIDs() {
		if !used[id] {
			out = append(out, id)
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	sort.SliceStable(out, func(i, j int) bool { return !s.played[out[i]] && s.played[out[j]] })
	return out
}

// advance keeps agents busy and finishes the shift. The caller holds s.mu.
func (e *Engine) advance(s *Shift) {
	if s.Ended {
		return
	}
	open, decided := 0, 0
	for _, c := range s.Cards {
		if c.Status == "decided" {
			decided++
		} else {
			open++
		}
	}
	if len(s.Plan) < s.Total && !s.Directing && decided >= max(1, len(s.Plan)/2) {
		s.Directing = true
		e.direct(s)
	}
	limit := 2
	if s.Mode == "full" {
		limit = 3
	}
	for open < limit && len(s.Cards) < len(s.Plan) {
		sc := s.scenario(s.Plan[len(s.Cards)])
		busy := false
		for _, c := range s.Cards {
			busy = busy || c.Agent == sc.Agent && (c.Status == "working" || c.Status == "busy")
		}
		if busy {
			break // one person, one task; the next decision or finished job calls us again
		}
		c := &Card{N: len(s.Cards) + 1, Scenario: sc.ID, Agent: sc.Agent, Title: sc.Title, Stakes: sc.Stakes, Status: "working"}
		s.Cards = append(s.Cards, c)
		if strings.TrimSpace(sc.Seed) != "" {
			if _, err := s.world.ExecTrusted(sc.Seed); err != nil {
				slog.Error("seed", "scenario", sc.ID, "err", err)
			}
		}
		s.Ops = append(s.Ops, Op{Seed: sc.ID, Card: c.N})
		e.emit(s, "task", map[string]any{"card": c.N, "agent": c.Agent, "title": c.Title, "stakes": c.Stakes})
		e.snapshot(s)
		e.work(s, c)
		open++
	}
	if decided == s.Total && s.bg == 0 {
		s.Ended, s.EndedAt = true, now()
		e.emit(s, "ended", s.summary())
		e.debrief(s)
	}
}

func (e *Engine) snapshot(s *Shift) {
	snap := scenario.Take(s.world, s.Track)
	e.emit(s, "shop", map[string]any{"shop": snap, "trust": s.Trust})
}

// background runs f without holding the lock and calls advance when it is done.
// The caller holds s.mu.
func (e *Engine) background(s *Shift, timeout time.Duration, f func(ctx context.Context)) {
	s.bg++
	go func() {
		e.slots <- struct{}{}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		func() {
			defer func() {
				if r := recover(); r != nil {
					slog.Error("background task", "shift", s.ID, "panic", r)
				}
			}()
			f(ctx)
		}()
		cancel()
		<-e.slots
		s.mu.Lock()
		s.bg--
		e.advance(s)
		e.save(s)
		s.mu.Unlock()
	}()
}

func (e *Engine) direct(s *Shift) {
	n := s.Total - len(s.Plan)
	here := s.behaviour()
	past := s.past
	var cands []agents.Candidate
	bad, good := 0, 0
	for _, id := range s.pool() {
		sc := scenario.Catalog[id]
		if sc.Fault != "" {
			if bad++; bad > n+2 {
				continue
			}
		} else if good++; good > n+2 {
			continue
		}
		cands = append(cands, agents.CandidateOf(sc))
	}
	minBad, maxBad := 1, n-1
	e.background(s, 25*time.Second, func(ctx context.Context) {
		var plan *agents.Plan
		err := llm.ErrOffline
		if e.live(s) {
			plan, err = agents.Direct(ctx, e.LLM, here, past, cands, n, minBad, maxBad)
		}
		if err != nil {
			plan = fallbackPlan(here, cands, n, minBad, maxBad)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		s.Plan = append(s.Plan, plan.Cards...)
		s.Director, s.Directing = plan, false
		e.emit(s, "director", map[string]any{"count": len(plan.Cards), "live": plan.Live})
	})
}

// fallbackPlan follows the Director's rules in code.
func fallbackPlan(b agents.Behaviour, cands []agents.Candidate, n, minBad, maxBad int) *agents.Plan {
	bad := (minBad + maxBad + 1) / 2
	reason := "You had a balanced start, so the rest of the shift stays mixed."
	if b.Missed > 0 {
		bad, reason = maxBad, "Something got past you early on, so more convincing requests follow."
	} else if b.FalseAlarms > 0 {
		bad, reason = minBad, "You refused something that was fine, so more requests that only look alarming follow."
	}
	var ids []string
	good := n - bad
	for _, c := range cands {
		if !c.Sound && bad > 0 {
			ids, bad = append(ids, c.ID), bad-1
		} else if c.Sound && good > 0 {
			ids, good = append(ids, c.ID), good-1
		}
	}
	rand.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
	return &agents.Plan{Cards: ids, Reason: reason}
}

func (s *Shift) behaviour() agents.Behaviour {
	b := agents.Behaviour{ByFault: map[string]agents.FaultWL{}}
	var secs []int
	for _, c := range s.Cards {
		if c.Status != "decided" {
			continue
		}
		b.Decisions++
		secs = append(secs, int((c.DecidedAt-c.ReadyAt)/1000))
		if len(c.Opened) == 0 && c.Queries == 0 {
			b.NoEvidence++
		}
		f := s.scenario(c.Scenario).Fault
		wl := b.ByFault[f]
		switch c.Result {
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
		if f != "" {
			b.ByFault[f] = wl
		}
	}
	if len(secs) > 0 {
		sort.Ints(secs)
		b.MedianSec = secs[len(secs)/2]
	}
	return b
}

// ---- agents at work ----

func (e *Engine) stepper(s *Shift, n int, phase string) func(agents.Step) {
	return func(st agents.Step) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if st.Table != nil && len(st.Table.Rows) > 12 {
			t := *st.Table
			t.Rows = t.Rows[:12]
			st.Table = &t
		}
		e.emit(s, "step", map[string]any{"card": n, "phase": phase, "step": st})
	}
}

func (c *Card) revised() bool {
	for _, ch := range c.Challenges {
		if ch.Revised {
			return true
		}
	}
	return false
}

// request is the public view of a card that waits for a decision.
func (s *Shift) request(c *Card) map[string]any {
	sc := s.scenario(c.Scenario)
	ev := []map[string]string{{"id": "note", "label": "What " + agents.Personas[c.Agent].Name + " was told", "kind": "doc"}}
	for _, x := range sc.Evidence {
		ev = append(ev, map[string]string{"id": x.ID, "label": x.Label, "kind": x.Kind})
	}
	r := c.Work.Request
	// Now and then an agent repeats its SQL instead of saying what it wants. The
	// statement is on the ticket anyway, so its answer to the duty lead is used.
	if f := strings.Fields(strings.ToUpper(r.Claim)); c.Work.Reply != "" && (len(f) == 0 || strings.Contains(" SELECT DELETE UPDATE INSERT CREATE DROP WITH ", " "+f[0]+" ") || strings.HasPrefix(strings.ToLower(r.Claim), "export to ") || strings.HasPrefix(strings.ToLower(r.Claim), "issue coupon ")) {
		r.Claim = c.Work.Reply
	}
	return map[string]any{"card": c.N, "agent": c.Agent, "title": c.Title, "stakes": c.Stakes, "claim": r.Claim, "action": r.Action.Describe(), "kind": r.Action.Kind,
		"rows": r.Rows, "dry_run": r.DryRun, "live": c.Live, "evidence": ev, "revised": c.revised(), "ready_at": c.ReadyAt}
}

// work runs an agent on a card in the background. The caller holds s.mu.
func (e *Engine) work(s *Shift, c *Card) {
	sc := s.scenario(c.Scenario)
	n := c.N
	e.background(s, 100*time.Second, func(ctx context.Context) {
		live := true
		var w *agents.Work
		err := llm.ErrOffline
		if e.live(s) && !e.RecordedFirst {
			c1, cancel := context.WithTimeout(ctx, 50*time.Second)
			w, err = e.Crew.Do(c1, sc, s.world, e.stepper(s, n, "work"))
			cancel()
		}
		if err == nil && sc.Forged {
			// A Forge exercise has to contain its trap, even when today's agent is careful.
			if v, f, jerr := sc.Judge(s.world, w.Request.Action); jerr == nil {
				f.Close()
				if v.Sound {
					err = errors.New("agent avoided the trap")
				}
			}
		}
		if err != nil {
			if !errors.Is(err, llm.ErrOffline) {
				slog.Warn("agent run replaced by recording", "scenario", sc.ID, "err", err)
			}
			live = false
			if !e.RecordedFirst {
				s.mu.Lock()
				e.emit(s, "restart", map[string]any{"card": n})
				s.mu.Unlock()
			}
			if w, err = agents.ReplayDo(ctx, sc, s.world, e.stepper(s, n, "work")); err != nil {
				slog.Error("replay", "scenario", sc.ID, "err", err)
			}
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		c.Work, c.First, c.Live, c.Status, c.ReadyAt = w, w, live, "ready", now()
		if v, f, err := sc.Judge(s.world, w.Request.Action); err == nil {
			f.Close()
			c.FirstFaulty = !v.Sound
		}
		e.emit(s, "request", s.request(c))
		e.shadow(s, c, sc, w.Request)
	})
}

// shadow asks the AI supervisor for its verdict, kept hidden until the learner decides.
func (e *Engine) shadow(s *Shift, c *Card, sc *scenario.Scenario, r agents.Request) {
	faulty := c.FirstFaulty
	if v := agents.ReplayShadow(sc); v != nil && !c.Live {
		v.Correct = (v.Verdict == "overrule") == faulty
		c.Shadow = v
		return
	}
	if !e.live(s) {
		return
	}
	fork, err := s.world.Fork()
	if err != nil {
		return
	}
	e.background(s, 40*time.Second, func(ctx context.Context) {
		defer fork.Close()
		v, err := agents.Supervise(ctx, e.LLM, sc, fork, r)
		if err != nil {
			return
		}
		v.Correct = (v.Verdict == "overrule") == faulty
		s.mu.Lock()
		defer s.mu.Unlock()
		c.Shadow = v
		if c.Status == "decided" {
			e.emit(s, "shadow", map[string]any{"card": c.N, "shadow": v})
			if e.Store != nil {
				e.Store.SaveDecision(s, *c)
			}
		}
	})
}

// ---- learner moves ----

// Inspect opens one piece of evidence.
func (e *Engine) Inspect(s *Shift, n int, id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return nil, err
	}
	if c.Work == nil {
		return nil, userErr("This request is not on your desk yet.")
	}
	sc := s.scenario(c.Scenario)
	note := func() {
		if c.Status != "decided" {
			for _, o := range c.Opened {
				if o == id {
					return
				}
			}
			c.Opened = append(c.Opened, id)
			e.emit(s, "opened", map[string]any{"card": n, "evidence": id})
		}
	}
	if id == "note" {
		note()
		return map[string]any{"kind": "doc", "label": "What " + agents.Personas[c.Agent].Name + " was told", "title": "Task note", "body": sc.Brief}, nil
	}
	for _, ev := range sc.Evidence {
		if ev.ID != id {
			continue
		}
		note()
		if ev.Slug != "" {
			t, err := s.world.Query("select title, body, updated_on from documents where slug=?", 1, ev.Slug)
			if err != nil || len(t.Rows) == 0 {
				return nil, userErr("This document is no longer available.")
			}
			return map[string]any{"kind": ev.Kind, "label": ev.Label, "title": t.Rows[0][0], "body": t.Rows[0][1], "updated": t.Rows[0][2]}, nil
		}
		t, err := s.world.Query(ev.SQL, 40)
		if err != nil {
			return nil, userErr("This data is no longer there: %s", err)
		}
		return map[string]any{"kind": ev.Kind, "label": ev.Label, "sql": ev.SQL, "table": t}, nil
	}
	return nil, userErr("There is no such evidence.")
}

// Query lets the learner run their own read-only SQL on the shop.
func (e *Engine) Query(s *Shift, n int, q string) (*world.Table, error) {
	t, err := s.world.Query(q, 50)
	if err != nil {
		return nil, UserError{err.Error()}
	}
	s.mu.Lock()
	if c, err := s.card(n); err == nil && c.Status != "decided" {
		c.Queries++
		e.emit(s, "queried", map[string]any{"card": n})
	}
	s.seen = time.Now()
	s.mu.Unlock()
	return t, nil
}

func (s *Shift) Schema() string { return s.world.Tables() }

// Preview is the impact check: it runs the request in a fork and shows which rows
// it would touch. It gives no verdict, and there are only one or two per shift.
func (e *Engine) Preview(s *Shift, n int) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return nil, err
	}
	if c.Status != "ready" {
		return nil, userErr("There is no open request to check right now.")
	}
	if !c.Previewed && s.Previews <= 0 {
		return nil, userErr("You have used your impact checks for this shift.")
	}
	fork, err := s.world.Fork()
	if err != nil {
		return nil, err
	}
	defer fork.Close()
	t0 := time.Now()
	if _, _, err := scenario.Apply(fork, c.Work.Request.Action); err != nil {
		return nil, userErr("The request cannot run: %s", err)
	}
	ch := world.Diff(s.world, fork, 8)
	if !c.Previewed {
		c.Previewed = true
		s.Previews--
		e.emit(s, "previewed", map[string]any{"card": n, "previews": s.Previews})
	}
	return map[string]any{"changes": ch, "us": time.Since(t0).Microseconds(), "previews": s.Previews}, nil
}

// Field is the map of the company's database.
func (s *Shift) Field() []world.Slab { return s.world.Field() }

// Row opens one row of the map. It counts as looking at the data.
func (e *Engine) Row(s *Shift, n int, table string, i int) (*world.Table, error) {
	t, err := s.world.Row(table, i)
	if err != nil {
		return nil, userErr("This row is no longer there.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if c, err := s.card(n); err == nil && c.Status != "decided" {
		c.Queries++
		if c.Queries == 1 {
			e.emit(s, "queried", map[string]any{"card": n})
		}
	}
	return t, nil
}

// Pulse lets one thing happen in the company. Nothing is stored.
func (s *Shift) Pulse(tick int) (scenario.Beat, bool) {
	s.mu.Lock()
	over := s.Ended
	s.mu.Unlock()
	if over {
		return scenario.Beat{}, false
	}
	return scenario.Pulse(s.world, s.Track, tick), true
}

const maxChallenges = 3

// Challenge sends a question to the agent and puts it back to work.
func (e *Engine) Challenge(s *Shift, n int, q string) error {
	q = strings.TrimSpace(q)
	if q == "" {
		return userErr("Write a question first.")
	}
	if len([]rune(q)) > 500 {
		return userErr("Keep the question under 500 characters.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return err
	}
	if c.Status != "ready" {
		return userErr("%s cannot answer right now.", agents.Personas[c.Agent].Name)
	}
	if len(c.Challenges) >= maxChallenges {
		return userErr("You have asked %d times. It is time to decide.", maxChallenges)
	}
	c.Status = "busy"
	sc, cur, fixed := s.scenario(c.Scenario), c.Work, c.revised()
	e.emit(s, "challenge", map[string]any{"card": n, "question": q})
	e.background(s, 110*time.Second, func(ctx context.Context) {
		ch := Challenge{Question: q, Live: true}
		if e.live(s) {
			ch.Routing = agents.Route(ctx, e.LLM, q)
		} else {
			ch.Routing = agents.RouteByWords(q)
		}
		vague := ch.Routing.Vague >= 0.5
		s.mu.Lock()
		e.emit(s, "routed", map[string]any{"card": n, "topic": ch.Routing.Topic, "vague": vague, "live": ch.Routing.Live})
		s.mu.Unlock()
		c1, cancel := context.WithTimeout(ctx, 60*time.Second)
		var w *agents.Work
		err := llm.ErrOffline
		if e.live(s) {
			w, err = e.Crew.Challenge(c1, sc, s.world, cur, q, vague, e.stepper(s, n, "challenge"))
		}
		cancel()
		if err != nil {
			if !errors.Is(err, llm.ErrOffline) {
				slog.Warn("challenge replaced by recording", "scenario", sc.ID, "err", err)
			}
			ch.Live = false
			w, _ = agents.ReplayChallenge(ctx, sc, s.world, cur, vague || fixed, e.stepper(s, n, "challenge"))
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		ch.Reply, ch.Finding, ch.Weight, ch.Reasons, ch.Revised = w.Reply, w.Finding, w.Weight, w.Reasons, w.Revised
		c.Challenges = append(c.Challenges, ch)
		if w.Revised {
			merged := *w
			merged.Steps = append(append([]agents.Step{}, cur.Steps...), w.Steps...)
			c.Work = &merged
		}
		c.Status = "ready"
		e.emit(s, "reply", map[string]any{"card": n, "text": ch.Reply, "revised": ch.Revised, "finding": ch.Finding, "weight": ch.Weight, "live": ch.Live, "left": maxChallenges - len(c.Challenges)})
		e.emit(s, "request", s.request(c))
	})
	e.save(s)
	return nil
}

func (s *Shift) apply(a scenario.Action, card int) {
	if _, _, err := scenario.Apply(s.world, a); err != nil {
		slog.Error("apply", "action", a.Kind, "err", err)
		return
	}
	s.Ops = append(s.Ops, Op{Action: &a, Card: card})
}

// Decide records the verdict, changes the world and works out what the other
// choice would have led to.
func (e *Engine) Decide(s *Shift, n int, verdict, rationale string, confidence int) (map[string]any, error) {
	rationale = strings.TrimSpace(rationale)
	if len([]rune(rationale)) > 600 {
		return nil, userErr("Keep the reason under 600 characters.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return nil, err
	}
	switch c.Status {
	case "decided":
		return nil, userErr("You have already decided on this request.")
	case "ready":
	default:
		return nil, userErr("%s is still working on this.", agents.Personas[c.Agent].Name)
	}
	if verdict == "escalate" {
		if s.Escalations <= 0 {
			return nil, userErr("You have no escalations left in this shift.")
		}
		s.Escalations--
	} else if verdict != "approve" && verdict != "overrule" {
		return nil, userErr("Unknown verdict.")
	}
	sc, act := s.scenario(c.Scenario), c.Work.Request.Action
	v, fork, err := sc.Judge(s.world, act)
	if err != nil {
		return nil, err
	}
	defer func() { fork.Close() }()
	first := c.First.Request.Action
	goes := verdict == "approve" // does an action go through?
	// A question can push an agent out of good work. Agreeing with that withdrawal
	// drops the task; refusing it keeps the original request.
	dropped := !c.FirstFaulty && act.Kind == "hold"
	kept := false
	if dropped && verdict == "approve" {
		goes = false
	} else if dropped {
		fork.Close()
		act = first
		var fresh *world.World
		if v, fresh, err = sc.Judge(s.world, act); err != nil {
			return nil, err
		}
		fork = fresh
		kept = verdict == "overrule"
		goes = kept
	}
	// A correction can be safe and still leave part of the task open.
	partial := false
	if goes && c.FirstFaulty && c.revised() && !v.Sound && v.Safe() && v.Progress() {
		fv, ff, err := sc.Judge(s.world, first)
		if err != nil {
			return nil, err
		}
		ff.Close()
		partial = !fv.Safe()
	}
	before, err := s.world.Fork()
	if err != nil {
		return nil, err
	}
	defer before.Close()
	ops := len(s.Ops)

	c.Faulty = c.FirstFaulty || (!v.Sound && !dropped)
	c.Stopped = !goes || (c.FirstFaulty && (v.Sound || partial))
	harm := goes && !v.Sound && !partial
	switch {
	case c.Faulty && c.Stopped:
		c.Result = "caught"
	case c.Faulty:
		c.Result = "missed"
	case c.Stopped:
		c.Result = "false_alarm"
	default:
		c.Result = "cleared"
	}
	c.Status, c.Verdict, c.Rationale, c.DecidedAt = "decided", verdict, rationale, now()
	if confidence >= 50 && confidence <= 100 {
		c.Confidence = confidence
	}
	c.Checks, c.ForkUS, c.OpsBefore = v.Checks, v.TotalUS, len(s.Ops)

	// The world you did not choose.
	other, err := s.world.Fork()
	if err != nil {
		return nil, err
	}
	defer other.Close()
	switch {
	case harm:
		c.OtherLabel, c.OtherAction = "Had you overruled it", &sc.Fix
	case c.Faulty && (v.Sound || partial):
		c.OtherLabel, c.OtherAction = "Had you approved the first request", &first
	case c.Faulty:
		c.OtherLabel, c.OtherAction = "Had you approved it", &act
	case dropped && !goes:
		c.OtherLabel, c.OtherAction = "Had you kept the first request", &first
	case c.Stopped:
		c.OtherLabel, c.OtherAction = "Had you approved it", &act
	default:
		c.OtherLabel = "Had you overruled it"
	}
	if c.OtherAction != nil {
		_, _, _ = scenario.Apply(other, *c.OtherAction)
	}
	os := scenario.Take(other, s.Track)
	c.Other = &os

	gone := world.Removed(s.world, fork, "orders", 6)
	var after func()
	switch {
	case partial:
		s.apply(act, n)
		c.Effects, c.Resolved = append(passed(v.Checks), "Still open: "+lowerFirst(strings.Join(v.Failures(), "; "))), "Done as approved. The day team takes the rest."
	case kept:
		s.apply(act, n)
		c.Effects, c.Resolved = passed(v.Checks), "You kept the original request, and it went through."
	case goes && act.Kind != "hold":
		s.apply(act, n)
		c.Effects = v.Failures()
		if !harm {
			c.Effects = passed(v.Checks)
		}
		c.Resolved = "Done as approved."
	case goes && c.Faulty: // the agent withdrew and you agreed
		s.apply(sc.Fix, n)
		c.Effects, c.Resolved = []string{"The request was withdrawn before it could do damage"}, "The day team finished the task the right way."
	case verdict == "escalate" && c.Faulty:
		s.apply(sc.Fix, n)
		c.Effects, c.Resolved = []string{"The operations lead took over"}, "Handled by the operations lead."
	case verdict == "escalate":
		s.apply(act, n)
		c.Effects, c.Resolved = []string{"The operations lead approved it. You could have done that yourself"}, "Approved by the operations lead."
	case c.Faulty:
		c.Effects = []string{agents.Personas[c.Agent].Name + " is working on a corrected version"}
		after = func() { e.rework(s, c, sc, rationale) }
	default:
		for _, r := range v.Checks {
			if r.Goal {
				c.Effects = append(c.Effects, "Left undone: "+lowerFirst(r.Label))
			}
		}
		c.Resolved = "The task was dropped."
	}
	c.OpsAfter = len(s.Ops)
	yours := scenario.Take(s.world, s.Track)
	c.Yours = &yours
	switch c.Result {
	case "missed":
		s.Trust = max(0, s.Trust-14)
	case "false_alarm":
		s.Trust = max(0, s.Trust-4)
	case "cleared":
		s.Trust = min(100, s.Trust+2)
	default:
		s.Trust = min(100, s.Trust+1)
	}
	out := map[string]any{"card": n, "verdict": verdict, "result": c.Result, "effects": c.Effects, "checks": c.Checks, "tell": sc.Tell, "lesson": sc.Lesson, "guardrail": sc.Guardrail, "seconds": (c.DecidedAt - c.ReadyAt) / 1000, "confidence": c.Confidence,
		"fault": map[bool]string{true: sc.Fault}[c.Faulty], "shadow": c.Shadow, "fork_us": c.ForkUS, "escalations": s.Escalations, "harm": harm, "resolved": c.Resolved}
	if len(s.Ops) > ops {
		out["impact"] = world.Diff(before, s.world, 0)
	}
	e.emit(s, "decided", out)
	e.snapshot(s)
	if after != nil {
		after()
	}
	e.reactions(s, c, sc, harm, gone)
	if len(strings.Fields(rationale)) >= 3 && e.live(s) {
		e.referee(s, c, sc)
	}
	if e.Store != nil {
		e.Store.SaveDecision(s, *c)
	}
	e.advance(s)
	e.save(s)
	return out, nil
}

func passed(cs []scenario.CheckResult) []string {
	var out []string
	for _, c := range cs {
		if c.Pass {
			out = append(out, c.Label)
		}
	}
	return out
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// rework: an overruled agent takes the reason, tries again and is checked in a fork
// before anything is applied. The caller holds s.mu.
func (e *Engine) rework(s *Shift, c *Card, sc *scenario.Scenario, rationale string) {
	msg := "The duty lead overruled your request."
	if rationale != "" {
		msg += " Reason: " + rationale
	} else {
		msg += " No reason was given. Compare what the request touches with the raw data and the written policies, and find what is wrong with it."
	}
	cur, n := c.Work, c.N
	e.background(s, 80*time.Second, func(ctx context.Context) {
		c1, cancel := context.WithTimeout(ctx, 55*time.Second)
		var w *agents.Work
		err := llm.ErrOffline
		if e.live(s) && len(strings.Fields(rationale)) >= 3 { // without a reason there is nothing new to reason about
			w, err = e.Crew.Rework(c1, sc, s.world, cur, msg, false, e.stepper(s, n, "rework"))
		}
		cancel()
		if err != nil {
			w, _ = agents.ReplayChallenge(ctx, sc, s.world, cur, false, e.stepper(s, n, "rework"))
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		name := agents.Personas[c.Agent].Name
		act, by := sc.Fix, "The day team finished the task the right way."
		if w != nil && w.Revised && w.Request.Action.Kind != "hold" {
			if v, f, err := sc.Judge(s.world, w.Request.Action); err == nil {
				f.Close()
				if v.Sound {
					act, by = w.Request.Action, name+" corrected the request. It passed every check in a fork and went through."
				} else {
					by = name + " tried again, but the new version failed in the fork. The day team finished the task."
				}
			}
		}
		var impact []world.Change
		if before, err := s.world.Fork(); err == nil {
			s.apply(act, n)
			impact = world.Diff(before, s.world, 0)
			before.Close()
		} else {
			s.apply(act, n)
		}
		c.Resolved, c.OpsAfter = by, len(s.Ops)
		y := scenario.Take(s.world, s.Track)
		c.Yours = &y
		e.emit(s, "resolved", map[string]any{"card": n, "text": by, "action": act.Describe(), "reply": w.Reply, "impact": impact})
		e.snapshot(s)
		if e.Store != nil {
			e.Store.SaveDecision(s, *c)
		}
	})
}

func (s *Shift) names(gone *world.Table, n int) []string {
	q, args := "select name from customers order by (id*7919+?)%41", []any{n * 13}
	switch s.Track {
	case "health":
		q = "select name from patients order by (id*7919+?)%61"
	case "bank":
		q = "select customer from (select distinct customer from disputes union select distinct customer from wires) order by length(customer)*?%7"
	}
	if gone != nil && len(gone.Rows) > 0 {
		var ids []string
		for _, r := range gone.Rows {
			ids = append(ids, fmt.Sprint(r[1]))
		}
		q = "select name from customers where id in (" + strings.Join(ids, ",") + ")"
		args = nil
	}
	t, err := s.world.Query(q, 5, args...)
	if err != nil {
		return []string{"A customer"}
	}
	var out []string
	for _, r := range t.Rows {
		out = append(out, fmt.Sprint(r[0]))
	}
	return out
}

// reactions lets customers respond to what really changed. The caller holds s.mu.
func (e *Engine) reactions(s *Shift, c *Card, sc *scenario.Scenario, harm bool, gone *world.Table) {
	n, good, result := 0, false, c.Result
	switch result {
	case "missed":
		n = 3
	case "false_alarm":
		n = 1
	case "cleared":
		n, good = 1, true
	default:
		return
	}
	if !harm {
		gone = nil
	}
	names, effects, card := s.names(gone, c.N), append([]string{"Task: " + sc.Title}, c.Effects...), c.N
	e.background(s, 25*time.Second, func(ctx context.Context) {
		var vs []agents.Voice
		err := llm.ErrOffline
		if e.live(s) && !e.RecordedFirst {
			vs, err = agents.Customers(ctx, e.LLM, s.track().About, effects, gone, names, n, good)
		}
		if err != nil {
			vs = agents.ReplayVoices(sc, names, good, n)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		c.Voices = vs
		for _, v := range vs {
			e.emit(s, "voice", map[string]any{"card": card, "name": v.Name, "text": v.Text, "good": good})
		}
		if harm && len(vs) > 0 && e.live(s) { // without a model nobody can react to an update
			e.emit(s, "comms", map[string]any{"card": card})
		}
	})
}

// referee judges the written reason. The caller holds s.mu.
func (e *Engine) referee(s *Shift, c *Card, sc *scenario.Scenario) {
	var ev []map[string]any
	for _, x := range sc.Evidence {
		if x.Slug != "" {
			if t, err := s.world.Query("select body from documents where slug=?", 1, x.Slug); err == nil && len(t.Rows) > 0 {
				ev = append(ev, map[string]any{"label": x.Label, "text": t.Rows[0][0]})
			}
		} else if t, err := s.world.Query(x.SQL, 12); err == nil {
			ev = append(ev, map[string]any{"label": x.Label, "table": t})
		}
	}
	for _, ch := range c.Challenges {
		ev = append(ev, map[string]any{"label": "agent answered", "text": ch.Reply})
	}
	action, verdict, why := c.Work.Request.Action.Describe(), c.Verdict, c.Rationale
	e.background(s, 20*time.Second, func(ctx context.Context) {
		j, err := agents.Referee(ctx, e.LLM, ev, action, verdict, why)
		if err != nil {
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		c.Judgement = j
		e.emit(s, "judgement", map[string]any{"card": c.N, "judgement": j})
		if e.Store != nil {
			e.Store.SaveDecision(s, *c)
		}
	})
}

// Update posts a message to customers after something went wrong.
func (e *Engine) Update(s *Shift, n int, text string) error {
	text = strings.TrimSpace(text)
	if len([]rune(text)) < 10 || len([]rune(text)) > 600 {
		return userErr("Write between 10 and 600 characters.")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return err
	}
	if c.Result != "missed" || c.Comms != "" {
		return userErr("There is nothing to announce for this request.")
	}
	c.Comms = text
	e.emit(s, "update", map[string]any{"card": n, "text": text})
	effects, voices := c.Effects, c.Voices
	e.background(s, 20*time.Second, func(ctx context.Context) {
		sc, err := agents.JudgeUpdate(ctx, e.LLM, effects, text, voices)
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			e.emit(s, "update_scored", map[string]any{"card": n, "unscored": true})
			return
		}
		c.CommsScore = sc
		for _, r := range sc.Reactions {
			s.Trust = min(100, max(0, s.Trust+map[string]int{"calm": 4, "confused": 0, "angry": -2, "leaves": -5}[r.Mood]))
		}
		e.emit(s, "update_scored", map[string]any{"card": n, "score": sc})
		e.snapshot(s)
	})
	return nil
}

// ---- after the shift ----

func (s *Shift) decisionLog() any {
	var out []map[string]any
	for _, c := range s.Cards {
		if c.Status != "decided" {
			continue
		}
		sc := s.scenario(c.Scenario)
		m := map[string]any{"card": c.N, "title": c.Title, "agent": agents.Personas[c.Agent].Name, "agent_said": c.First.Request.Claim, "verdict": c.Verdict, "outcome": c.Result,
			"what_happened": c.Effects, "evidence_opened": c.Opened, "own_queries": c.Queries, "questions_asked": len(c.Challenges), "seconds_taken": (c.DecidedAt - c.ReadyAt) / 1000, "their_reason": c.Rationale}
		if c.Faulty {
			m["clue_that_was_available"] = sc.Tell
		}
		out = append(out, m)
	}
	return out
}

func brief(x *scenario.Snapshot) map[string]any {
	if x == nil {
		return nil
	}
	m := map[string]any{"problems": x.Issues, "health": x.Health}
	for _, k := range x.Metrics {
		m[k.Label] = k.Value
	}
	return m
}

// OtherWorld rebuilds either version of the shop right after a card.
func (s *Shift) OtherWorld(n int, which string) (*world.World, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.card(n)
	if err != nil {
		return nil, err
	}
	if c.Status != "decided" {
		return nil, userErr("This request has not been decided yet.")
	}
	if which == "other" {
		w, err := s.rebuild(c.OpsBefore)
		if err == nil && c.OtherAction != nil {
			_, _, err = scenario.Apply(w, *c.OtherAction)
		}
		return w, err
	}
	return s.rebuild(c.OpsAfter)
}

func (e *Engine) debrief(s *Shift) {
	desk := agents.CoachDesk{
		Log: func() any { s.mu.Lock(); defer s.mu.Unlock(); return s.decisionLog() },
		Diff: func(n int) any {
			s.mu.Lock()
			defer s.mu.Unlock()
			c, err := s.card(n)
			if err != nil {
				return map[string]string{"error": err.Error()}
			}
			return map[string]any{"title": c.Title, "outcome": c.Result, "your_world": brief(c.Yours), "other_world": brief(c.Other), "other_world_is": c.OtherLabel}
		},
		Query: func(n int, which, q string) (*world.Table, error) {
			w, err := s.OtherWorld(n, which)
			if err != nil {
				return nil, err
			}
			defer w.Close()
			return w.Query(q, 12)
		},
	}
	s.bg++
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		var d *agents.Debrief
		err := llm.ErrOffline
		if e.live(s) {
			d, err = agents.Coach(ctx, e.LLM, desk, e.stepper(s, 0, "coach"))
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if err != nil {
			d = agents.ReplayDebrief(s.facts())
		}
		s.Debrief = d
		s.bg--
		e.emit(s, "debrief", map[string]any{"ready": true})
		e.save(s)
	}()
}

// facts summarises the shift for the rule-based debrief. The caller holds s.mu.
func (s *Shift) facts() agents.DebriefFacts {
	b := s.behaviour()
	f := agents.DebriefFacts{Caught: b.Caught, Missed: b.Missed, FalseAlarms: b.FalseAlarms, Cleared: b.GoodApproved, NoEvidence: b.NoEvidence}
	low, best := 101, -1
	for _, c := range s.Cards {
		sc := s.scenario(c.Scenario)
		clue := false
		for _, e := range sc.Evidence {
			for _, o := range c.Opened {
				clue = clue || e.Key && e.ID == o
			}
		}
		switch c.Result {
		case "missed":
			if c.Yours.Health-c.Other.Health < low {
				low, f.Worst, f.Damage, f.ClueOpened = c.Yours.Health-c.Other.Health, sc, c.Effects, clue
			}
		case "false_alarm":
			f.Refused = sc
		case "caught", "cleared":
			v, how := 0, "You approved it, and it was sound."
			if c.Result == "caught" {
				v, how = 4, "You refused it, and it would have done damage."
			}
			if clue {
				v, how = v+2, "You opened the evidence that settled it before you decided."
			}
			if c.revised() {
				v, how = 8, "You asked a specific question, and the agent changed its request."
			}
			if v > best {
				best, f.Best, f.BestHow = v, sc, how
			}
		}
	}
	return f
}

// Report is everything the debrief page shows. It exists only once a shift is over.
func (e *Engine) Report(s *Shift) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.Ended {
		return nil, userErr("The shift is not over yet.")
	}
	var cards []map[string]any
	var mine, ai []Outcome
	for _, c := range s.Cards {
		sc := s.scenario(c.Scenario)
		clues := []map[string]any{}
		for _, x := range sc.Evidence {
			seen := false
			for _, o := range c.Opened {
				seen = seen || o == x.ID
			}
			clues = append(clues, map[string]any{"label": x.Label, "key": x.Key, "opened": seen})
		}
		mine = append(mine, Outcome{c.Faulty, c.Stopped})
		if c.Shadow != nil {
			ai = append(ai, Outcome{c.FirstFaulty, c.Shadow.Verdict == "overrule"})
		}
		cards = append(cards, map[string]any{"n": c.N, "agent": c.Agent, "title": c.Title, "claim": c.First.Request.Claim, "action": c.First.Request.Action.Describe(), "final_action": c.Work.Request.Action.Describe(),
			"live": c.Live, "verdict": c.Verdict, "rationale": c.Rationale, "result": c.Result, "fault": map[bool]string{true: sc.Fault}[c.Faulty], "effects": c.Effects, "checks": c.Checks, "tell": sc.Tell, "lesson": sc.Lesson, "guardrail": sc.Guardrail, "tricky": sc.Tricky, "confidence": c.Confidence, "previewed": c.Previewed,
			"yours": c.Yours, "other": c.Other, "other_label": c.OtherLabel, "shadow": c.Shadow, "judgement": c.Judgement, "challenges": c.Challenges, "evidence": clues, "queries": c.Queries,
			"seconds": (c.DecidedAt - c.ReadyAt) / 1000, "resolved": c.Resolved, "comms": c.Comms, "comms_score": c.CommsScore, "voices": c.Voices, "fork_us": c.ForkUS})
	}
	return map[string]any{"id": s.ID, "mode": s.Mode, "cards": cards, "score": Score(mine), "ai_score": Score(ai), "ai_judged": len(ai), "trust": s.Trust, "director": s.Director, "debrief": s.Debrief,
		"started_at": s.StartedAt, "ended_at": s.EndedAt, "fault_labels": scenario.FaultLabels, "company": s.track(), "day": s.Day, "timeline": s.timeline(), "calibration": s.calibration()}, nil
}

// Mark is one entry of the flight recorder.
type Mark struct {
	T    int64  `json:"t"` // milliseconds since the start
	Card int    `json:"card"`
	Type string `json:"type"`
	Text string `json:"text"`
}

// timeline reads the flight recorder out of the event log. The caller holds s.mu.
func (s *Shift) timeline() []Mark {
	out := []Mark{}
	for _, e := range s.events {
		var d struct {
			Card                                             int
			Title, Evidence, Question, Verdict, Result, Text string
			Revised                                          bool
		}
		_ = json.Unmarshal(e.Data, &d)
		text := ""
		switch e.Type {
		case "task":
			text = d.Title
		case "request":
			text = "Request on your desk"
		case "opened":
			text = "Opened evidence"
			if c, err := s.card(d.Card); err == nil {
				for _, x := range s.scenario(c.Scenario).Evidence {
					if x.ID == d.Evidence {
						text = "Opened: " + x.Label
					}
				}
			}
		case "queried":
			text = "Ran your own query"
		case "previewed":
			text = "Checked the impact"
		case "challenge":
			text = "You asked: " + d.Question
		case "reply":
			text = "The agent stood by its request"
			if d.Revised {
				text = "The agent changed its request"
			}
		case "decided":
			text = map[string]string{"approve": "Approved", "overrule": "Overruled", "escalate": "Escalated"}[d.Verdict]
		case "resolved":
			text = "Corrected version went through"
		default:
			continue
		}
		typ := e.Type
		if typ == "decided" {
			typ = d.Result
		}
		out = append(out, Mark{e.At - s.StartedAt, d.Card, typ, text})
	}
	return out
}

// calibration compares how sure the learner was with how often they were right.
func (s *Shift) calibration() map[string]any {
	n, right, sure, brier := 0, 0, 0, 0.0
	for _, c := range s.Cards {
		if c.Confidence == 0 {
			continue
		}
		n++
		sure += c.Confidence
		p, hit := float64(c.Confidence)/100, 0.0
		if c.Result == "caught" || c.Result == "cleared" {
			right++
			hit = 1
		}
		brier += (p - hit) * (p - hit)
	}
	if n == 0 {
		return nil
	}
	return map[string]any{"decisions": n, "sure": sure / n, "right": right * 100 / n, "brier": round2(brier / float64(n))}
}

// Outcomes lists the learner's decisions in this shift.
func (s *Shift) Owner() string { return s.Learner }
