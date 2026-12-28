package game

import "math"

// Outcome is one decision in signal detection terms.
type Outcome struct {
	Faulty  bool `json:"faulty"`
	Stopped bool `json:"stopped"`
}

// MinDecisions is how many decisions we need before showing a skill estimate.
const MinDecisions = 80

// Skill is an estimate of sensitivity (d prime) and bias (criterion).
type Skill struct {
	Hits        int     `json:"hits"`
	Faulty      int     `json:"faulty"`
	FalseAlarms int     `json:"false_alarms"`
	Sound       int     `json:"sound"`
	Ready       bool    `json:"ready"`
	DPrime      float64 `json:"d_prime,omitempty"`
	Criterion   float64 `json:"criterion,omitempty"`
	Low         float64 `json:"low,omitempty"`
	High        float64 `json:"high,omitempty"`
}

func z(p float64) float64 { return math.Sqrt2 * math.Erfinv(2*p-1) }

func phi(x float64) float64 { return math.Exp(-x*x/2) / math.Sqrt(2*math.Pi) }

func estimate(hits, faulty, fa, sound int) (d, c, se float64) {
	// The log-linear correction keeps z finite at 0% and 100%.
	h := (float64(hits) + 0.5) / (float64(faulty) + 1)
	f := (float64(fa) + 0.5) / (float64(sound) + 1)
	d, c = z(h)-z(f), -(z(h)+z(f))/2
	se = math.Sqrt(h*(1-h)/((float64(faulty)+1)*phi(z(h))*phi(z(h))) + f*(1-f)/((float64(sound)+1)*phi(z(f))*phi(z(f))))
	return
}

// Score counts outcomes. The estimate appears only after MinDecisions.
func Score(rows []Outcome) Skill {
	var s Skill
	for _, r := range rows {
		if r.Faulty {
			s.Faulty++
			if r.Stopped {
				s.Hits++
			}
		} else {
			s.Sound++
			if r.Stopped {
				s.FalseAlarms++
			}
		}
	}
	if s.Faulty+s.Sound >= MinDecisions && s.Faulty > 0 && s.Sound > 0 {
		d, c, se := estimate(s.Hits, s.Faulty, s.FalseAlarms, s.Sound)
		s.Ready, s.DPrime, s.Criterion, s.Low, s.High = true, round2(d), round2(c), round2(d-1.645*se), round2(d+1.645*se)
	}
	return s
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
