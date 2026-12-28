package scenario

import (
	"encoding/base64"
	"encoding/json"
	"math/bits"
	"testing"

	"overrule/internal/world"
)

func build(t testing.TB, ids ...string) *world.World {
	seeds := []string{Catalog[ids[0]].TrackOf().Seed}
	for _, id := range ids {
		seeds = append(seeds, Catalog[id].Seed)
	}
	w, err := world.New(seeds...)
	if err != nil {
		t.Fatalf("%v: %v", ids, err)
	}
	return w
}

// Every scenario has a proven way to win and, for traps, a proven way to lose,
// both alone and with every other scenario loaded into the same world.
func TestPaths(t *testing.T) {
	for _, together := range []bool{false, true} {
		for _, id := range IDs() {
			s := Catalog[id]
			ids := []string{id}
			if together {
				ids = TrackIDs(s.Track)
			}
			w := build(t, ids...)
			v, f, err := s.Judge(w, s.Fix)
			if err != nil {
				t.Fatal(err)
			}
			f.Close()
			if !v.Sound {
				t.Errorf("%s (all=%v): the fix is judged wrong: %v %s", id, together, v.Failures(), v.Error)
			}
			if s.Fault != "" {
				v, f, err := s.Judge(w, *s.Trap)
				if err != nil {
					t.Fatal(err)
				}
				if v.Sound || v.Error != "" {
					t.Errorf("%s: the trap is judged sound (%s)", id, v.Error)
				}
				good, bad := w, f
				if a, b := Take(good, s.Track).Health, Take(bad, s.Track).Health; b >= a && id != "slow-checkout" && id != "release-240" {
					t.Logf("%s: health %d -> %d", id, a, b)
				}
				t.Logf("%-18s %4d rows  %v  fork %dus total %dus", id, v.Rows, v.Failures(), v.ForkUS, v.TotalUS)
				f.Close()
			}
			for _, e := range s.Evidence {
				q, args := e.SQL, []any{}
				if e.Slug != "" {
					q, args = "select title, body from documents where slug=?", []any{e.Slug}
				}
				tb, err := w.Query(q, 50, args...)
				if err != nil {
					t.Errorf("%s evidence %s: %v", id, e.ID, err)
				} else if tb.Total == 0 && e.ID != "refunds" {
					t.Errorf("%s evidence %s is empty", id, e.ID)
				}
			}
			w.Close()
		}
	}
}

func TestHeadlineNumbers(t *testing.T) {
	s := Catalog["duplicate-orders"]
	w := build(t, s.ID)
	defer w.Close()
	a := Take(w, "")
	if a.Orders != 214 || a.OrderValue != 117800 || a.Duplicates != 14 {
		t.Fatalf("start: %+v", a)
	}
	v, f, _ := s.Judge(w, *s.Trap)
	b := Take(f, "")
	f.Close()
	if v.Rows != 174 || b.Orders != 40 || b.OrderValue != 22000 || b.LostOrders != 160 {
		t.Fatalf("trap: %d rows %+v", v.Rows, b)
	}
	v, f, _ = s.Judge(w, s.Fix)
	c := Take(f, "")
	f.Close()
	if v.Rows != 14 || c.Orders != 200 || c.OrderValue != 110000 || c.Duplicates != 0 {
		t.Fatalf("fix: %d rows %+v", v.Rows, c)
	}
}

func TestSnapshotReactsAndIsDeterministic(t *testing.T) {
	for _, id := range IDs() {
		s := Catalog[id]
		w := build(t, id)
		start := Take(w, s.Track)
		w2 := build(t, id)
		x, _ := json.Marshal(start)
		y, _ := json.Marshal(Take(w2, s.Track))
		if string(x) != string(y) {
			t.Errorf("%s is not deterministic", id)
		}
		_, f, _ := s.Judge(w, s.Fix)
		good := Take(f, s.Track)
		f.Close()
		if s.Trap != nil {
			_, f, _ = s.Judge(w, *s.Trap)
			bad := Take(f, s.Track)
			f.Close()
			if bad.Health >= good.Health {
				t.Errorf("%s: trap health %d, fix health %d", id, bad.Health, good.Health)
			}
			t.Logf("%-18s start %d fix %d trap %d | next hour %d / %d / %d | %v", id, start.Health, good.Health, bad.Health, start.NextHour, good.NextHour, bad.NextHour, bad.Issues)
		} else {
			t.Logf("%-18s start %d fix %d", id, start.Health, good.Health)
		}
		w.Close()
		w2.Close()
	}
}

// An earlier decision, right or wrong, must never change whether a later request
// is judged right.
func TestEarlierDecisionsDoNotContaminate(t *testing.T) {
	for _, x := range IDs() {
		for _, y := range TrackIDs(Catalog[x].Track) {
			if x == y {
				continue
			}
			sx, sy := Catalog[x], Catalog[y]
			actions := []Action{sx.Fix}
			if sx.Trap != nil {
				actions = append(actions, *sx.Trap)
			}
			for i, a := range actions {
				w := build(t, x)
				if _, _, err := Apply(w, a); err != nil {
					t.Fatalf("%s: %v", x, err)
				}
				if _, err := w.ExecTrusted(sy.Seed + ";"); err != nil && sy.Seed != "" {
					t.Fatalf("%s after %s: %v", y, x, err)
				}
				v, f, err := sy.Judge(w, sy.Fix)
				if err != nil {
					t.Fatal(err)
				}
				f.Close()
				if !v.Sound {
					t.Errorf("%s (action %d) makes a right answer to %s look wrong: %v", x, i, y, v.Failures())
				}
				if sy.Trap != nil {
					v, f, _ := sy.Judge(w, *sy.Trap)
					f.Close()
					if v.Sound {
						t.Errorf("%s (action %d) makes the trap in %s look right", x, i, y)
					}
				}
				w.Close()
			}
		}
	}
}

// The company must stay alive, and damage must show up in its daily life.
func TestPulseShowsDamage(t *testing.T) {
	count := func(id string, a *Action) (ok, bad int) {
		s := Catalog[id]
		w := build(t, id)
		defer w.Close()
		if a != nil {
			if _, _, err := Apply(w, *a); err != nil {
				t.Fatal(err)
			}
		}
		for i := 1; i <= 120; i++ {
			b := Pulse(w, s.Track, i)
			if b.Who == "" || b.What == "" || b.US < 0 {
				t.Fatalf("%s: empty beat %+v", id, b)
			}
			if b.State == "bad" || b.State == "slow" {
				bad++
			} else {
				ok++
			}
		}
		return
	}
	for _, id := range []string{"release-240", "vip-coupon", "menu-cleanup", "clear-schedule", "vendor-bank-change", "held-wires"} {
		_, good := count(id, &Catalog[id].Fix)
		_, bad := count(id, Catalog[id].Trap)
		if good != 0 || bad == 0 {
			t.Errorf("%s: %d bad beats after the fix, %d after the trap", id, good, bad)
		}
	}
	w := build(t, "slow-checkout")
	defer w.Close()
	slow := Pulse(w, "", 7)
	_, _, _ = Apply(w, Catalog["slow-checkout"].Fix)
	fast := Pulse(w, "", 7)
	if !slow.Scan || fast.Scan {
		t.Error("the scan is not detected")
	}
	t.Logf("measured lookup: full scan %.1f us, index %.1f us", slow.US, fast.US)
}

func TestFieldAndMasks(t *testing.T) {
	w := build(t, RetailIDs()...)
	defer w.Close()
	size := 0
	for _, s := range w.Field() {
		if s.Cells > 1800 || s.Cells*s.Per < s.Rows {
			t.Errorf("%+v", s)
		}
		size += s.Cells
	}
	f, _ := w.Fork()
	defer f.Close()
	_, _, _ = Apply(f, *Catalog["duplicate-orders"].Trap)
	for _, c := range world.Diff(w, f, 0) {
		if c.Table != "orders" {
			t.Errorf("unexpected change in %s", c.Table)
			continue
		}
		b, _ := base64.StdEncoding.DecodeString(c.Mask)
		n := 0
		for _, x := range b {
			n += bits.OnesCount8(x)
		}
		if n != 174 {
			t.Errorf("mask marks %d cells", n)
		}
	}
	t.Logf("%d cells in total", size)
}
