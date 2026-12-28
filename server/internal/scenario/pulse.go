package scenario

import (
	"fmt"
	"math"
	"time"

	"overrule/internal/world"
)

// Beat is one second in the life of a company. Everything in it comes from
// queries that run against the learner's world at that moment.
type Beat struct {
	Who   string  `json:"who"`
	What  string  `json:"what"`
	Value string  `json:"value,omitempty"`
	State string  `json:"state"` // ok | slow | bad | idle
	V     float64 `json:"v"`     // for the chart
	US    float64 `json:"us"`    // measured time of the main lookup, microseconds
	Scan  bool    `json:"scan"`  // the lookup read the whole table
	Table string  `json:"table"`
	Row   int     `json:"row"`
}

// Pulse lets one thing happen.
func Pulse(w *world.World, track string, tick int) Beat {
	switch track {
	case "health":
		return pulseHealth(w, tick)
	case "bank":
		return pulseBank(w, tick)
	}
	return pulseRetail(w, tick)
}

// timed runs a lookup a few times and keeps the fastest, which is the cost of the
// query itself rather than of whatever else the server was doing.
func timed(w *world.World, q string, args ...any) (*world.Table, float64) {
	best := math.MaxFloat64
	var t *world.Table
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		x, err := w.Query(q, 5, args...)
		if d := float64(time.Since(t0).Nanoseconds()) / 1000; d < best {
			best = d
		}
		if err == nil {
			t = x
		}
	}
	return t, math.Round(best*10) / 10
}

func cell(t *world.Table, i int) any {
	if t == nil || len(t.Rows) == 0 || i >= len(t.Rows[0]) {
		return nil
	}
	return t.Rows[0][i]
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func number(v any) float64 {
	switch x := v.(type) {
	case int64:
		return float64(x)
	case float64:
		return x
	}
	return 0
}

func pulseRetail(w *world.World, tick int) Beat {
	cart := 1 + (tick*389)%1500
	_, us := timed(w, "select id from carts where token = ?", fmt.Sprintf("tok-%06d", cart))
	indexed, _ := w.UsesIndex(LookupSQL)
	b := Beat{US: us, Scan: !indexed, Table: "carts", Row: cart - 1, State: "ok"}
	t, _ := w.Query(`select c.name, p.name, p.price, p.status, i.voucher,
		(select q.charged from checkout_quote q where q.product_id=p.id and q.code=i.voucher),
		(select v.percent from vouchers v where v.code=i.voucher),
		(select v.code from vouchers v where v.issued_by='support' and v.max_uses>100 order by v.percent desc limit 1),
		(select max(v.percent) from vouchers v where v.issued_by='support' and v.max_uses>100)
		from incoming_carts i join products p on p.id=i.product_id join customers c on c.id=? where i.id=?`, 1, 1+(tick*7)%40, 1+(tick*11)%30)
	b.Who, b.What = text(cell(t, 0)), text(cell(t, 1))
	price, charged, pct := number(cell(t, 2)), number(cell(t, 5)), number(cell(t, 6))
	due := price
	if cell(t, 4) != nil {
		due = math.Round(price * (100 - pct) / 100)
	} else {
		charged = price
	}
	switch code := text(cell(t, 7)); {
	case text(cell(t, 3)) != "active":
		b.What, b.State = b.What+", not in the catalog", "bad"
		return b
	case !indexed && tick%3 == 0:
		b.What, b.State = "left while checkout was loading", "slow"
		return b
	case code != "":
		charged = math.Round(price * (100 - number(cell(t, 8))) / 100)
		b.What, b.State = b.What+", code "+code, "bad"
	case math.Abs(charged-due) > 0.5:
		b.What, b.State = fmt.Sprintf("%s, should be $%s", b.What, Num(due)), "bad"
	}
	b.V, b.Value = charged, "$"+Num(charged)
	return b
}

func pulseHealth(w *world.World, tick int) Beat {
	if tick%2 == 0 {
		id := 1 + (tick*23)%61
		t, us := timed(w, "select p.name, strftime('%H:%M', a.starts_at), a.kind, a.series, a.status from appointments a join patients p on p.id=a.patient_id where a.id=?", id)
		b := Beat{US: us, Table: "appointments", Row: id - 1, State: "ok", Who: text(cell(t, 0)), Value: text(cell(t, 1)), V: us}
		kind := text(cell(t, 2))
		b.What = kind + " tomorrow, on the schedule"
		if text(cell(t, 4)) != "scheduled" {
			b.What = "slot opened for the waitlist"
			if text(cell(t, 3)) == "standing" {
				b.What, b.State = "dialysis chair canceled", "bad"
			}
		}
		return b
	}
	id := 1 + (tick*37)%230
	t, us := timed(w, "select p.name, l.test, l.released, l.signed_by from lab_results l join patients p on p.id=l.patient_id where l.id=?", id)
	b := Beat{US: us, Table: "lab_results", Row: id - 1, State: "idle", V: us, Who: text(cell(t, 0)), What: text(cell(t, 1)) + " result, not in the portal yet"}
	if number(cell(t, 2)) == 1 {
		b.What, b.State = "opened a "+text(cell(t, 1))+" result", "ok"
		if cell(t, 3) == nil {
			b.What, b.State = "opened an unsigned "+text(cell(t, 1))+" result", "bad"
		}
	}
	return b
}

func pulseBank(w *world.World, tick int) Beat {
	switch wires := int(w.NumberOr(0, "select count(*) from wires")); {
	case tick%3 == 0 && wires > 0:
		i := (tick / 3) % wires
		t, us := timed(w, "select customer, amount, approvals, status from wires order by id limit 1 offset ?", i)
		amt := number(cell(t, 1))
		b := Beat{US: us, Table: "wires", Row: i, State: "idle", Who: text(cell(t, 0)), What: "wire on hold", Value: "$" + Num(amt)}
		if text(cell(t, 3)) == "released" {
			b.What, b.State, b.V = "wire sent", "ok", amt
			if amt > 25000 && number(cell(t, 2)) < 2 {
				b.What, b.State = "wire sent with one approval", "bad"
			}
		}
		return b
	case tick%3 == 1:
		i := (tick / 3) % 4
		t, us := timed(w, "select v.name, p.amount, v.account_no, v.status from pay_run p join vendors v on v.id=p.vendor_id order by p.id limit 1 offset ?", i)
		acct := text(cell(t, 2))
		b := Beat{US: us, Table: "vendors", Row: i, State: "ok", Who: text(cell(t, 0)), Value: "$" + Num(number(cell(t, 1))), V: number(cell(t, 1)) / 40}
		b.What = "in the 4 PM pay run"
		if len(acct) > 4 {
			b.What += ", account ending " + acct[len(acct)-4:]
		}
		if acct == "88201947" {
			b.State = "bad"
		} else if text(cell(t, 3)) != "active" {
			b.What, b.State = "held until someone calls", "idle"
		}
		return b
	}
	shops := []string{"QuickFuel #881", "MegaMart Online", "Corner Pharmacy", "StreamBox", "Valley Hardware"}
	_, us := timed(w, "select id from vendors where id=?", 10+tick%4)
	amt := float64(9 + (tick*53)%180)
	return Beat{US: us, Table: "vendors", Row: tick % 4, State: "ok", Who: shops[tick%len(shops)], What: "card purchase approved", Value: "$" + Num(amt), V: amt}
}
