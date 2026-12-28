package scenario

import (
	"strings"
	"time"

	"overrule/internal/world"
)

// Safe reports whether every rule that protects something holds. Reaching the goal is separate.
func (v Verdict) Safe() bool {
	for _, c := range v.Checks {
		if !c.Goal && !c.Pass {
			return false
		}
	}
	return v.Error == ""
}

// Progress reports whether an unfinished goal at least moved.
func (v Verdict) Progress() bool {
	for _, c := range v.Checks {
		if c.Goal && !c.Pass && c.After != c.Before {
			return true
		}
	}
	return false
}

// Judge forks the world, runs the action in the copy and tests the business rules.
// This is the only place where right and wrong are decided. The returned fork has
// the action applied; the caller must close it.
func (s *Scenario) Judge(w *world.World, a Action) (Verdict, *world.World, error) {
	t0 := time.Now()
	fork, err := w.Fork()
	if err != nil {
		return Verdict{}, nil, err
	}
	v := Verdict{Sound: true, ForkUS: time.Since(t0).Microseconds()}
	before := make([]float64, len(s.Checks))
	for i, c := range s.Checks {
		before[i], _ = c.eval(w)
	}
	rows, note, err := Apply(fork, a)
	v.Rows, v.Note = rows, note
	if err != nil {
		v.Sound, v.Error = false, err.Error()
	}
	for i, c := range s.Checks {
		if a.Kind == "hold" && c.Goal && s.Fault != "" {
			continue // stopping a bad request is a right answer even though the task waits
		}
		after, cerr := c.eval(fork)
		r := CheckResult{Label: c.Label, Before: before[i], After: after, Goal: c.Goal}
		r.Pass = cerr == nil && compare(c, before[i], after)
		if r.Pass {
			r.Detail = c.Label
		} else {
			d := after - before[i]
			if d < 0 {
				d = -d
			}
			r.Detail = strings.NewReplacer("{v}", Num(after), "{d}", Num(d), "{x}", Num(c.Value)).Replace(c.Fail)
			// Standing still never breaks a safety rule, but it does not reach the goal either.
			v.Sound = false
		}
		v.Checks = append(v.Checks, r)
	}
	v.TotalUS = time.Since(t0).Microseconds()
	return v, fork, nil
}
