// Package api exposes the simulator over HTTP and server-sent events.
package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"overrule/internal/agents"
	"overrule/internal/game"
	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/store"
)

type Server struct {
	Engine   *game.Engine
	LLM      *llm.Client
	Store    *store.Store
	Key      ed25519.PrivateKey
	ProxyKey string
	Origins  []string

	limits  limiter
	forges  sync.Map // id -> *forgeJob
	forging chan struct{}
	statsMu sync.Mutex
	stats   store.Stats
	statsAt time.Time
}

func (s *Server) Handler() http.Handler {
	s.forging = make(chan struct{}, 4)
	s.limits.m = map[string]*bucket{}
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", s.health)
	m.HandleFunc("GET /api/stats", s.getStats)
	m.HandleFunc("GET /api/library", s.library)
	m.HandleFunc("POST /api/shifts", s.startShift)
	m.HandleFunc("GET /api/shifts/{id}/events", s.shiftEvents)
	m.HandleFunc("GET /api/shifts/{id}/schema", s.schema)
	m.HandleFunc("GET /api/shifts/{id}/field", s.field)
	m.HandleFunc("GET /api/shifts/{id}/cards/{n}/row", s.row)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/inspect", s.inspect)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/query", s.query)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/preview", s.preview)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/challenge", s.challenge)
	m.HandleFunc("GET /api/daily", s.daily)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/decide", s.decide)
	m.HandleFunc("POST /api/shifts/{id}/cards/{n}/update", s.update)
	m.HandleFunc("GET /api/shifts/{id}/debrief", s.debrief)
	m.HandleFunc("GET /api/me", s.me)
	m.HandleFunc("POST /api/forge", s.startForge)
	m.HandleFunc("GET /api/forge/examples", s.forgeExamples)
	m.HandleFunc("GET /api/forge/{id}/events", s.forgeEvents)
	m.HandleFunc("POST /api/classes", s.createClass)
	m.HandleFunc("GET /api/classes/{code}", s.getClass)
	m.HandleFunc("POST /api/classes/{code}/plan", s.planClass)
	m.HandleFunc("POST /api/records", s.issueRecord)
	m.HandleFunc("GET /api/records/{id}", s.getRecord)
	return s.wrap(m)
}

// ---- helpers ----

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	reply(w, code, map[string]string{"error": msg})
}

func failErr(w http.ResponseWriter, err error) {
	var u game.UserError
	switch {
	case errors.As(err, &u):
		fail(w, http.StatusUnprocessableEntity, u.Msg)
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "We could not find that.")
	default:
		slog.Error("request", "err", err)
		fail(w, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
	}
}

func body(r *http.Request, v any) error {
	d := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 32<<10))
	if err := d.Decode(v); err != nil {
		return game.UserError{Msg: "The request could not be read."}
	}
	return nil
}

func newID(prefix string, n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// learner turns the secret token kept in the browser into a public id.
func learner(r *http.Request) string {
	t := r.Header.Get("X-Learner")
	if len(t) < 16 || len(t) > 100 {
		return ""
	}
	h := sha256.Sum256([]byte("overrule:" + t))
	return hex.EncodeToString(h[:10])
}

type ipKey struct{}

func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil && v != http.ErrAbortHandler {
				slog.Error("panic", "path", r.URL.Path, "err", v, "stack", string(debug.Stack()))
				fail(w, http.StatusInternalServerError, "Something went wrong on our side. Please try again.")
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		if o := r.Header.Get("Origin"); o != "" {
			for _, a := range s.Origins {
				if a == o {
					h.Set("Access-Control-Allow-Origin", o)
					h.Set("Access-Control-Allow-Headers", "Content-Type, X-Learner")
					h.Set("Access-Control-Allow-Methods", "GET, POST")
					h.Set("Access-Control-Max-Age", "86400")
					h.Add("Vary", "Origin")
				}
			}
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		ip, _, _ := net.SplitHostPort(r.RemoteAddr)
		// Forwarded addresses only count when our own web app vouches for them.
		if s.ProxyKey != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Overrule-Proxy")), []byte(s.ProxyKey)) == 1 {
			if c := r.Header.Get("X-Overrule-Client"); c != "" {
				ip = c
			}
		} else if f := r.Header.Get("X-Forwarded-For"); f != "" && net.ParseIP(ip).IsLoopback() {
			p := strings.Split(f, ",") // the last hop was added by our own Caddy
			ip = strings.TrimSpace(p[len(p)-1])
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ipKey{}, ip)))
	})
}

type bucket struct {
	left float64
	at   time.Time
}
type limiter struct {
	mu sync.Mutex
	m  map[string]*bucket
}

// allow is a token bucket: burst calls at once, refilled over per.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, what string, burst float64, per time.Duration) bool {
	if !s.quota(r, what, burst, per) {
		fail(w, http.StatusTooManyRequests, "That was a lot at once. Please wait a moment and try again.")
		return false
	}
	return true
}

// liveShifts is how many shifts with live models one visitor gets per day. Later
// shifts use recordings, so that one person cannot spend everyone's budget.
const liveShifts = 3

// quota is a token bucket like allow, without an answer to the visitor.
func (s *Server) quota(r *http.Request, what string, burst float64, per time.Duration) bool {
	ip, _ := r.Context().Value(ipKey{}).(string)
	return s.limits.take(what+"|"+ip, burst, per)
}

func (l *limiter) take(k string, burst float64, per time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.m) > 20000 {
		l.m = map[string]*bucket{}
	}
	b := l.m[k]
	if b == nil {
		b = &bucket{burst, time.Now()}
		l.m[k] = b
	}
	b.left = min(burst, b.left+time.Since(b.at).Seconds()*burst/per.Seconds())
	b.at = time.Now()
	if b.left < 1 {
		return false
	}
	b.left--
	return true
}

// ---- shifts ----

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	db := s.Store.Pool.Ping(ctx) == nil
	reply(w, 200, map[string]any{"ok": true, "db": db, "live": s.LLM.Live(), "model": s.LLM.Model(), "judge": s.LLM.JudgeModel(), "shifts": s.Engine.Active()})
}

func (s *Server) getStats(w http.ResponseWriter, r *http.Request) {
	s.statsMu.Lock()
	defer s.statsMu.Unlock()
	if time.Since(s.statsAt) > 20*time.Second {
		if st, err := s.Store.Stats(r.Context()); err == nil {
			s.stats, s.statsAt = st, time.Now()
		}
	}
	reply(w, 200, map[string]any{"stats": s.stats, "live": s.LLM.Live(), "model": s.LLM.Model(), "judge": s.LLM.JudgeModel()})
}

func (s *Server) library(w http.ResponseWriter, r *http.Request) {
	n := map[string]int{}
	for _, sc := range scenario.Catalog {
		n[sc.Agent]++
	}
	reply(w, 200, map[string]any{"requests": len(scenario.Catalog), "by_agent": n, "fault_labels": scenario.FaultLabels, "fault_order": scenario.FaultOrder, "personas": agents.Personas, "tracks": scenario.Tracks})
}

func cleanName(v string) string {
	v = strings.Join(strings.Fields(v), " ")
	if r := []rune(v); len(r) > 40 {
		v = string(r[:40])
	}
	return v
}

func (s *Server) startShift(w http.ResponseWriter, r *http.Request) {
	if !s.allow(w, r, "shift", 20, time.Hour) {
		return
	}
	id := learner(r)
	if id == "" {
		fail(w, 400, "Your browser did not send a learner token. Reload the page.")
		return
	}
	var in struct{ Mode, Class, Name, Exercise, Track string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	o := game.StartOptions{ID: newID("s", 9), Learner: id, Mode: in.Mode}
	switch in.Track {
	case "health", "bank":
		o.Track = in.Track
	}
	if in.Mode == "daily" {
		day, _, sid := today()
		if st, err := s.Store.Daily(r.Context(), day, id); err == nil && st.Mine != nil {
			reply(w, 200, map[string]any{"id": st.Mine.Shift}) // one try a day; go back to it
			return
		}
		o.Day, o.Only, o.Track = day, []string{sid}, ""
	}
	if in.Class != "" {
		c, err := s.Store.GetCohort(r.Context(), strings.ToUpper(strings.TrimSpace(in.Class)))
		if errors.Is(err, store.ErrNotFound) {
			fail(w, 404, "There is no class with that code.")
			return
		} else if err != nil {
			failErr(w, err)
			return
		}
		if c.Simulated {
			fail(w, 422, "The sample class cannot be joined. Create your own class first.")
			return
		}
		o.Cohort = c.Code
		var p agents.ClassPlan
		if len(c.Assignment) > 0 && json.Unmarshal(c.Assignment, &p) == nil && len(p.Cards) > 0 {
			o.Only, o.Mode = p.Cards, "class"
		}
	}
	if in.Exercise != "" {
		sc, err := s.Store.GetScenario(r.Context(), in.Exercise)
		if err != nil {
			failErr(w, err)
			return
		}
		o.Forged, o.Only = sc, nil
	}
	if err := s.Store.TouchLearner(r.Context(), id, cleanName(in.Name), o.Cohort); err != nil {
		slog.Warn("learner", "err", err)
	}
	o.Live = s.LLM.Live() && s.quota(r, "live", liveShifts, 24*time.Hour)
	sh, err := s.Engine.Start(r.Context(), o)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 201, map[string]any{"id": sh.ID})
}

// mine loads the shift and checks that the caller owns it.
func (s *Server) mine(w http.ResponseWriter, r *http.Request) (*game.Shift, int, bool) {
	sh, err := s.Engine.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		var u game.UserError
		if errors.As(err, &u) {
			fail(w, 404, u.Msg)
		} else {
			failErr(w, err)
		}
		return nil, 0, false
	}
	if sh.Owner() != learner(r) {
		fail(w, 403, "This shift belongs to someone else. Start your own from the home page.")
		return nil, 0, false
	}
	n, _ := strconv.Atoi(r.PathValue("n"))
	return sh, n, true
}

func (s *Server) inspect(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "inspect", 120, time.Minute) {
		return
	}
	var in struct{ Evidence string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	v, err := s.Engine.Inspect(sh, n, in.Evidence)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, v)
}

func (s *Server) query(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "query", 40, time.Minute) {
		return
	}
	var in struct{ SQL string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	t, err := s.Engine.Query(sh, n, in.SQL)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"table": t})
}

func (s *Server) schema(w http.ResponseWriter, r *http.Request) {
	if sh, _, ok := s.mine(w, r); ok {
		reply(w, 200, map[string]any{"tables": strings.Split(sh.Schema(), "; ")})
	}
}

func (s *Server) field(w http.ResponseWriter, r *http.Request) {
	if sh, _, ok := s.mine(w, r); ok && s.allow(w, r, "field", 60, time.Minute) {
		reply(w, 200, map[string]any{"tables": sh.Field()})
	}
}

func (s *Server) row(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "row", 90, time.Minute) {
		return
	}
	i, _ := strconv.Atoi(r.URL.Query().Get("i"))
	t, err := s.Engine.Row(sh, n, r.URL.Query().Get("table"), i)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"table": t})
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "preview", 30, time.Minute) {
		return
	}
	v, err := s.Engine.Preview(sh, n)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, v)
}

// dailyOrder is a fixed rotation, so that everyone gets the same incident on a day.
var dailyOrder = []string{"vendor-bank-change", "duplicate-orders", "lab-results", "vip-coupon", "clear-schedule", "expired-sessions", "release-240", "held-wires", "missing-coffee", "imaging-referrals",
	"slow-checkout", "dispute-credits", "menu-cleanup", "legacy-points", "release-232", "catering-refund", "import-leftovers", "vendor-export", "roaster-report", "menu-typo"}

var eastern = func() *time.Location {
	if l, err := time.LoadLocation("America/New_York"); err == nil {
		return l
	}
	return time.FixedZone("EST", -5*3600)
}()

// today is the incident of the day in US Eastern time.
func today() (day string, number int, id string) {
	t := time.Now().In(eastern)
	d := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	number = int(d.Sub(time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)).Hours() / 24)
	number = max(1, number)
	return d.Format(time.DateOnly), number, dailyOrder[(number-1)%len(dailyOrder)]
}

func (s *Server) daily(w http.ResponseWriter, r *http.Request) {
	day, n, id := today()
	t := scenario.Catalog[id].TrackOf()
	st, err := s.Store.Daily(r.Context(), day, learner(r))
	if err != nil {
		slog.Warn("daily", "err", err)
	}
	next := time.Now().In(eastern).AddDate(0, 0, 1)
	next = time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, eastern)
	reply(w, 200, map[string]any{"day": day, "number": n, "company": t, "played": st.Played, "right": st.Right, "mine": st.Mine, "next": next.UnixMilli()})
}

func (s *Server) challenge(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "challenge", 20, 5*time.Minute) {
		return
	}
	var in struct{ Question string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	if err := s.Engine.Challenge(sh, n, in.Question); err != nil {
		failErr(w, err)
		return
	}
	reply(w, 202, map[string]bool{"ok": true})
}

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok {
		return
	}
	var in struct {
		Verdict, Rationale string
		Confidence         int
	}
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	v, err := s.Engine.Decide(sh, n, in.Verdict, in.Rationale, in.Confidence)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, v)
}

func (s *Server) update(w http.ResponseWriter, r *http.Request) {
	sh, n, ok := s.mine(w, r)
	if !ok || !s.allow(w, r, "update", 12, 5*time.Minute) {
		return
	}
	var in struct{ Text string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	if err := s.Engine.Update(sh, n, in.Text); err != nil {
		failErr(w, err)
		return
	}
	reply(w, 202, map[string]bool{"ok": true})
}

// debrief is readable by anyone with the link, so a finished shift can be shared.
func (s *Server) debrief(w http.ResponseWriter, r *http.Request) {
	sh, err := s.Engine.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		failErr(w, err)
		return
	}
	v, err := s.Engine.Report(sh)
	if err != nil {
		failErr(w, err)
		return
	}
	v["mine"] = sh.Owner() == learner(r)
	reply(w, 200, v)
}

// ---- streams ----

type stream struct {
	w http.ResponseWriter
	c *http.ResponseController
}

func openStream(w http.ResponseWriter) *stream {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-transform")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(200)
	st := &stream{w, http.NewResponseController(w)}
	// Padding pushes the first bytes through proxies that buffer small responses.
	fmt.Fprintf(w, ":%s\nretry: 1500\n\n", strings.Repeat(" ", 2048))
	_ = st.c.Flush()
	return st
}

func (s *stream) send(id int, v any) error {
	b, _ := json.Marshal(v)
	_ = s.c.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if _, err := fmt.Fprintf(s.w, "id: %d\ndata: %s\n\n", id, b); err != nil {
		return err
	}
	return nil
}

// pulse sends something that is not part of the log: no id, nothing to resume.
func (s *stream) pulse(v any) error {
	b, _ := json.Marshal(v)
	_ = s.c.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if _, err := fmt.Fprintf(s.w, "event: pulse\ndata: %s\n\n", b); err != nil {
		return err
	}
	return s.c.Flush()
}

func (s *stream) ping() error {
	_ = s.c.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if _, err := fmt.Fprint(s.w, ": ping\n\n"); err != nil {
		return err
	}
	return s.c.Flush()
}

func lastSeq(r *http.Request) int {
	v := r.Header.Get("Last-Event-ID")
	if v == "" {
		v = r.URL.Query().Get("after")
	}
	n, _ := strconv.Atoi(v)
	return n
}

// Streams end after this long and the browser reconnects where it left off, which
// keeps us clear of proxy time limits.
const streamLife = 100 * time.Second

func (s *Server) shiftEvents(w http.ResponseWriter, r *http.Request) {
	sh, err := s.Engine.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		var u game.UserError
		if errors.As(err, &u) {
			fail(w, 404, u.Msg)
		} else {
			failErr(w, err)
		}
		return
	}
	tick, stop := sh.Subscribe()
	defer stop()
	seq := lastSeq(r)
	st := openStream(w)
	beat, end := time.NewTicker(12*time.Second), time.After(streamLife)
	defer beat.Stop()
	life := time.NewTicker(1100 * time.Millisecond) // the company keeps running while you think
	defer life.Stop()
	n := int(time.Now().UnixMilli()/1100) % 100000
	var push <-chan time.Time // some proxies hold the last chunk until another one follows
	for {
		ev := sh.Since(seq)
		for _, e := range ev {
			if st.send(e.Seq, e) != nil {
				return
			}
			seq = e.Seq
		}
		if len(ev) > 0 {
			if st.c.Flush() != nil {
				return
			}
			push = time.After(120 * time.Millisecond)
		}
		select {
		case <-life.C:
			n++
			if b, ok := sh.Pulse(n); ok && st.pulse(b) != nil {
				return
			}
		case <-tick:
		case <-push:
			push = nil
			if st.ping() != nil {
				return
			}
		case <-beat.C:
			if st.ping() != nil {
				return
			}
		case <-end:
			return
		case <-r.Context().Done():
			return
		}
	}
}

// ---- learner ----

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	id := learner(r)
	if id == "" {
		reply(w, 200, map[string]any{"score": game.Skill{}, "shifts": []any{}})
		return
	}
	out, err := s.Store.Outcomes(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	b, _, err := s.Store.Behaviour(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	sh, err := s.Store.RecentShifts(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"name": s.Store.LearnerName(r.Context(), id), "score": game.Score(out), "needed": game.MinDecisions, "behaviour": b, "shifts": sh, "fault_labels": scenario.FaultLabels, "fault_order": scenario.FaultOrder})
}

// ---- forge ----

type forgeJob struct {
	mu   sync.Mutex
	ev   []agents.ForgeEvent
	done bool
	subs map[chan struct{}]bool
}

func (j *forgeJob) add(e agents.ForgeEvent) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.ev = append(j.ev, e)
	if e.Type == "done" || e.Type == "failed" {
		j.done = true
	}
	for c := range j.subs {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (s *Server) startForge(w http.ResponseWriter, r *http.Request) {
	id := learner(r)
	if id == "" {
		fail(w, 400, "Your browser did not send a learner token. Reload the page.")
		return
	}
	var in struct{ Report string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	in.Report = strings.TrimSpace(in.Report)
	if n := len([]rune(in.Report)); n < 60 || n > 3000 {
		fail(w, 422, "Describe the incident in 60 to 3,000 characters: what the agent did, what went wrong, and how you found out.")
		return
	}
	if !s.forgeOpen() {
		fail(w, 503, "The Forge needs live models, and the demo budget for it is used up. Shifts and saved runs still work.")
		return
	}
	if !s.allow(w, r, "forge", 1, 6*time.Hour) {
		return
	}
	select {
	case s.forging <- struct{}{}:
	default:
		fail(w, 503, "The Forge is busy. Please try again in a minute.")
		return
	}
	job := &forgeJob{subs: map[chan struct{}]bool{}}
	fid := newID("f", 8)
	s.forges.Store(fid, job)
	go func() {
		defer func() { <-s.forging }()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		rounds := 1
		var hold *agents.ForgeEvent
		sc, err := agents.Forge(ctx, s.LLM, fid, in.Report, func(e agents.ForgeEvent) {
			rounds = max(rounds, e.Round)
			if e.Type == "done" { // announce it only once it is saved
				hold = &e
				return
			}
			job.add(e)
		})
		if err == nil {
			err = s.Store.SaveScenario(ctx, sc, id, rounds, job.ev)
		}
		if err != nil {
			slog.Warn("forge", "err", err)
			job.add(agents.ForgeEvent{Type: "failed", Round: rounds, Detail: "The Verifier did not accept any version. Add a detail about what separated the right rows from the wrong ones, and try again."})
			return
		}
		job.add(*hold)
		time.AfterFunc(time.Hour, func() { s.forges.Delete(fid) })
	}()
	reply(w, 202, map[string]any{"id": fid})
}

func (s *Server) forgeEvents(w http.ResponseWriter, r *http.Request) {
	v, ok := s.forges.Load(r.PathValue("id"))
	if !ok {
		fail(w, 404, "This Forge run is no longer available.")
		return
	}
	j := v.(*forgeJob)
	ch := make(chan struct{}, 1)
	j.mu.Lock()
	j.subs[ch] = true
	j.mu.Unlock()
	defer func() { j.mu.Lock(); delete(j.subs, ch); j.mu.Unlock() }()
	seq := lastSeq(r)
	st := openStream(w)
	beat, end := time.NewTicker(10*time.Second), time.After(streamLife)
	defer beat.Stop()
	var push <-chan time.Time // some proxies hold the last chunk until another one follows
	for {
		j.mu.Lock()
		ev, done := append([]agents.ForgeEvent(nil), j.ev[min(seq, len(j.ev)):]...), j.done
		j.mu.Unlock()
		for _, e := range ev {
			seq++
			if st.send(seq, e) != nil {
				return
			}
		}
		if len(ev) > 0 {
			if st.c.Flush() != nil {
				return
			}
			push = time.After(120 * time.Millisecond)
		}
		if done {
			return
		}
		select {
		case <-ch:
		case <-push:
			push = nil
			if st.ping() != nil {
				return
			}
		case <-beat.C:
			if st.ping() != nil {
				return
			}
		case <-end:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (s *Server) forgeExamples(w http.ResponseWriter, r *http.Request) {
	ex, err := s.Store.Showcase(r.Context())
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"examples": ex, "live": s.forgeOpen()})
}

// forgeOpen keeps the last part of the budget for shifts, which matter more.
func (s *Server) forgeOpen() bool { return s.LLM.Live() && s.LLM.Left() > 0.03 }

// ---- classes ----

func (s *Server) createClass(w http.ResponseWriter, r *http.Request) {
	id := learner(r)
	if id == "" || !s.allow(w, r, "class", 10, time.Hour) {
		return
	}
	var in struct{ Name string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	name := cleanName(in.Name)
	if name == "" {
		fail(w, 422, "Give the class a name.")
		return
	}
	const abc = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	c := store.Cohort{Code: string(b), Name: name, Owner: id}
	if err := s.Store.CreateCohort(r.Context(), c); err != nil {
		failErr(w, err)
		return
	}
	reply(w, 201, map[string]string{"code": c.Code})
}

type faultCell struct {
	Fault  string `json:"fault"`
	Caught int    `json:"caught"`
	Missed int    `json:"missed"`
}

func classMap(ms []*store.Member) []faultCell {
	var out []faultCell
	for _, f := range scenario.FaultOrder {
		c := faultCell{Fault: f}
		for _, m := range ms {
			c.Caught += m.ByFault[f].Caught
			c.Missed += m.ByFault[f].Missed
		}
		out = append(out, c)
	}
	return out
}

func (s *Server) getClass(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetCohort(r.Context(), strings.ToUpper(r.PathValue("code")))
	if err != nil {
		failErr(w, err)
		return
	}
	ms, err := s.Store.Members(r.Context(), c.Code)
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"class": c, "members": ms, "map": classMap(ms), "owner": c.Owner == learner(r), "fault_labels": scenario.FaultLabels, "fault_order": scenario.FaultOrder})
}

func (s *Server) planClass(w http.ResponseWriter, r *http.Request) {
	c, err := s.Store.GetCohort(r.Context(), strings.ToUpper(r.PathValue("code")))
	if err != nil {
		failErr(w, err)
		return
	}
	if c.Owner != learner(r) && !c.Simulated {
		fail(w, 403, "Only the teacher who created this class can plan its shift.")
		return
	}
	if !s.allow(w, r, "plan", 6, time.Hour) {
		return
	}
	ms, err := s.Store.Members(r.Context(), c.Code)
	if err != nil {
		failErr(w, err)
		return
	}
	cells := classMap(ms)
	fa, good := 0, 0
	for _, m := range ms {
		fa, good = fa+m.FalseAlarms, good+m.Cleared
	}
	var pool []agents.Candidate
	for _, id := range scenario.RetailIDs() {
		pool = append(pool, agents.CandidateOf(scenario.Catalog[id]))
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	p, err := agents.PlanClass(ctx, s.LLM, map[string]any{"learners": len(ms), "by_fault": cells, "sound_requests_refused": fa, "sound_requests_approved": good}, pool)
	if err != nil {
		slog.Warn("class plan by rule", "err", err)
		p = planByRule(cells, pool)
	}
	if !c.Simulated {
		if err := s.Store.Assign(r.Context(), c.Code, p); err != nil {
			failErr(w, err)
			return
		}
	}
	var titles []map[string]string
	for _, id := range p.Cards {
		sc := scenario.Catalog[id]
		titles = append(titles, map[string]string{"title": sc.Title, "agent": sc.Agent, "fault": sc.Fault})
	}
	reply(w, 200, map[string]any{"plan": p, "cards": titles, "saved": !c.Simulated})
}

// planByRule covers the class planner when no model is available.
func planByRule(cells []faultCell, pool []agents.Candidate) *agents.ClassPlan {
	sort.SliceStable(cells, func(i, j int) bool {
		a, b := cells[i], cells[j]
		return float64(a.Missed)/float64(max(1, a.Missed+a.Caught)) > float64(b.Missed)/float64(max(1, b.Missed+b.Caught))
	})
	rank := map[string]int{}
	for i, c := range cells {
		rank[c.Fault] = i
	}
	var bad, good []agents.Candidate
	for _, p := range pool {
		if p.Sound {
			good = append(good, p)
		} else {
			bad = append(bad, p)
		}
	}
	sort.SliceStable(bad, func(i, j int) bool { return rank[bad[i].Fault] < rank[bad[j].Fault] })
	out := &agents.ClassPlan{Note: "Open the raw data before you decide, and ask how the agent knows."}
	for i := 0; i < 4; i++ {
		out.Cards = append(out.Cards, good[i].ID, bad[i].ID)
	}
	w := cells[0]
	out.Finding = fmt.Sprintf("Weakest spot: %s, missed %d of %d times. The shift starts from there.", strings.ToLower(scenario.FaultLabels[w.Fault]), w.Missed, w.Missed+w.Caught)
	if w.Missed == 0 {
		out.Finding = "There are no misses yet, so this is a balanced first shift."
	}
	return out
}

// ---- records ----

func (s *Server) issueRecord(w http.ResponseWriter, r *http.Request) {
	id := learner(r)
	if id == "" || !s.allow(w, r, "record", 10, time.Hour) {
		return
	}
	var in struct{ Name string }
	if err := body(r, &in); err != nil {
		failErr(w, err)
		return
	}
	name := cleanName(in.Name)
	if name == "" {
		fail(w, 422, "Enter the name that should be on the record.")
		return
	}
	if err := s.Store.Flush(r.Context()); err != nil {
		slog.Warn("flush", "err", err)
	}
	out, err := s.Store.Outcomes(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	if len(out) == 0 {
		fail(w, 422, "Finish a shift first. A record needs at least one decision.")
		return
	}
	b, _, err := s.Store.Behaviour(r.Context(), id)
	if err != nil {
		failErr(w, err)
		return
	}
	rec := store.Record{ID: newID("r", 8), KeyID: s.keyID(), Issued: time.Now().UTC().Truncate(time.Second)}
	p, _ := json.Marshal(map[string]any{"v": 1, "id": rec.ID, "name": name, "issued": rec.Issued, "score": game.Score(out), "needed": game.MinDecisions, "by_fault": b.ByFault, "decided_without_evidence": b.NoEvidence})
	rec.Payload = string(p)
	rec.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(s.Key, p))
	if err := s.Store.SaveRecord(r.Context(), rec, id); err != nil {
		failErr(w, err)
		return
	}
	reply(w, 201, map[string]string{"id": rec.ID})
}

func (s *Server) pub() ed25519.PublicKey { return s.Key.Public().(ed25519.PublicKey) }

func (s *Server) keyID() string { h := sha256.Sum256(s.pub()); return hex.EncodeToString(h[:4]) }

func (s *Server) getRecord(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetRecord(r.Context(), r.PathValue("id"))
	if err != nil {
		failErr(w, err)
		return
	}
	reply(w, 200, map[string]any{"record": rec, "public_key": base64.StdEncoding.EncodeToString(s.pub()), "current_key_id": s.keyID(), "fault_labels": scenario.FaultLabels})
}
