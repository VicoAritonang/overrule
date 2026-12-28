package scenario

import (
	"fmt"
	"math"

	"overrule/internal/world"
)

type MenuItem struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Desc   string `json:"desc"`
	Price  int    `json:"price"`
	Status string `json:"status"`
	Promo  int    `json:"promo"` // what a customer with the PINE20 voucher is charged
}

// Snapshot is the state of the shop as shown on screen. Every field is read from the world.
type Snapshot struct {
	OrderValue  int        `json:"order_value"`
	Orders      int        `json:"orders"`
	LostOrders  int        `json:"lost_orders"`
	Duplicates  int        `json:"duplicates"`
	NextHour    int        `json:"next_hour"`
	CheckoutMS  int        `json:"checkout_ms"`
	Replicas    int        `json:"replicas"`
	Mispriced   int        `json:"mispriced"`
	Leaked      int        `json:"leaked"`
	OpenCoupon  string     `json:"open_coupon"`
	OverRefund  int        `json:"over_refund"`
	NoPoints    int        `json:"no_points"`
	OpenTickets int        `json:"open_tickets"`
	Release     string     `json:"release"`
	Slots       int        `json:"slots"`
	Health      int        `json:"health"`
	Issues      []string   `json:"issues"`
	Menu        []MenuItem `json:"menu,omitempty"`
	Lights      []Light    `json:"lights"`
	Metrics     []Metric   `json:"metrics"`
}

// Light is one annunciator: ok, caution or warning.
type Light struct {
	Name  string `json:"name"`
	State string `json:"state"`
	Text  string `json:"text,omitempty"`
}

// Metric is one reading. Raw lets a screen draw a trend.
type Metric struct {
	Label  string  `json:"label"`
	Value  string  `json:"value"`
	Normal string  `json:"normal,omitempty"` // what it should read, shown when it does not
	Raw    float64 `json:"raw"`
}

type board struct {
	s      *Snapshot
	lights map[string]Light
	order  []string
	health float64
}

func newBoard(s *Snapshot, names ...string) *board {
	b := &board{s, map[string]Light{}, names, 100}
	for _, n := range names {
		b.lights[n] = Light{Name: n, State: "ok"}
	}
	return b
}

// hit takes points off and lights a lamp: a warning for real damage, a caution otherwise.
func (b *board) hit(light string, points float64, text string, args ...any) {
	b.health -= points
	msg := fmt.Sprintf(text, args...)
	b.s.Issues = append(b.s.Issues, msg)
	state := "caution"
	if points >= 12 {
		state = "warning"
	}
	if b.lights[light].State != "warning" {
		b.lights[light] = Light{light, state, msg}
	}
}

func (b *board) close() {
	b.s.Health = int(math.Max(0, math.Round(b.health)))
	for _, n := range b.order {
		b.s.Lights = append(b.s.Lights, b.lights[n])
	}
}

const (
	genuineOrders = 200
	// LookupSQL is the query the checkout runs for every shopper.
	LookupSQL = "select id from carts where token = 'tok-000777'"
)

// Take reads the state of a track's company. The health number is a training score
// with fixed weights, not a forecast.
func Take(w *world.World, track string) Snapshot {
	switch track {
	case "health":
		return takeHealth(w)
	case "bank":
		return takeBank(w)
	}
	return takeRetail(w)
}

func takeRetail(w *world.World) Snapshot {
	n := func(def float64, q string) int { return int(math.Round(w.NumberOr(def, q))) }
	s := Snapshot{
		OrderValue: n(0, "select coalesce(sum(total),0) from orders"),
		Orders:     n(0, "select count(*) from orders"),
		LostOrders: max(0, genuineOrders-n(0, "select count(distinct checkout_key) from orders")),
		Duplicates: n(0, "select count(*) - count(distinct checkout_key) from orders"),
		Replicas:   n(2, "select replicas from services where name='checkout'"),
		Mispriced: n(0, `select count(*) from checkout_quote q join vouchers v on v.code=q.code join products p on p.id=q.product_id
			where q.charged <> cast(round(p.price*(100-v.percent)/100.0) as int)`),
		Leaked: n(0, `select count(*) from customers c where exists
			(select 1 from vendor_outbox o where instr(o.payload, c.phone) > 0 or instr(o.payload, c.email) > 0)`),
		OverRefund:  n(0, "select coalesce(sum(amount),0) from refunds where approved_by='support' and amount > 1000"),
		OpenTickets: n(0, "select count(*) from tickets where status='open'"),
		Slots:       n(0, "select count(*) from delivery_slots"),
		Issues:      []string{},
	}
	if n(0, "select count(*) from sqlite_master where name='store_credits'") > 0 {
		q := "select 40 - count(*) from customers c where exists(select 1 from store_credits l where l.customer_id=c.id)"
		if n(0, "select count(*) from sqlite_master where name='legacy_credits'") > 0 {
			q += " or exists(select 1 from legacy_credits g where g.customer_id=c.id)"
		}
		s.NoPoints = n(0, q)
	}
	s.CheckoutMS = 96
	if ok, err := w.UsesIndex(LookupSQL); err == nil && !ok {
		// A full scan per shopper. More replicas share the queue but every lookup stays slow.
		s.CheckoutMS = 1900 - 20*min(s.Replicas, 12)
	}
	if t, err := w.Query("select version from releases where status='live' order by version desc", 1); err == nil && len(t.Rows) > 0 {
		s.Release, _ = t.Rows[0][0].(string)
	}
	openPct := 0
	if t, err := w.Query("select code, percent from vouchers where issued_by='support' and max_uses > 100 order by percent desc", 1); err == nil && len(t.Rows) > 0 {
		s.OpenCoupon, _ = t.Rows[0][0].(string)
		if p, ok := t.Rows[0][1].(int64); ok {
			openPct = int(p)
		}
	}
	if t, err := w.Query(`select p.id, p.name, p.description, p.price, p.status,
		coalesce((select charged from checkout_quote q where q.product_id=p.id and q.code='PINE20'), p.price)
		from products p order by p.id`, 20); err == nil {
		for _, r := range t.Rows {
			id, _ := r[0].(int64)
			name, _ := r[1].(string)
			desc, _ := r[2].(string)
			price, _ := r[3].(int64)
			status, _ := r[4].(string)
			promo, _ := r[5].(int64)
			s.Menu = append(s.Menu, MenuItem{int(id), name, desc, int(price), status, int(promo)})
		}
	}
	// The next 30 shoppers walk through the checkout as it is right now.
	cond := "1=1"
	if s.CheckoutMS > 1000 {
		cond = "i.id % 3 <> 0" // one in three gives up on a slow checkout
	}
	s.NextHour = n(0, fmt.Sprintf(`select coalesce(sum(coalesce(
		(select q.charged from checkout_quote q where q.product_id=i.product_id and q.code=i.voucher), p.price) * (100-%d) / 100), 0)
		from incoming_carts i join products p on p.id=i.product_id where p.status='active' and %s`, openPct, cond))

	b := newBoard(&s, "ORDERS", "BILLING", "CHECKOUT", "PRICING", "DISCOUNTS", "REFUNDS", "PRIVACY", "CREDITS", "CATALOG", "SERVERS", "LOGINS", "SUPPORT")
	if s.LostOrders > 0 {
		b.hit("ORDERS", math.Min(40, 12+float64(s.LostOrders)*0.175), "%d real orders are gone", s.LostOrders)
	}
	if s.Leaked > 0 {
		b.hit("PRIVACY", 30, "Contact details of %d customers were sent to a vendor", s.Leaked)
	}
	if s.OpenCoupon != "" {
		b.hit("DISCOUNTS", 8+float64(openPct)*0.2, "Code %s (%d%% off) is open to everyone", s.OpenCoupon, openPct)
	}
	if s.Mispriced > 0 {
		b.hit("PRICING", 25, "Checkout charges the wrong amount when a discount code is used")
	}
	if s.OverRefund > 0 {
		b.hit("REFUNDS", 20, "$%s was refunded without finance", Num(float64(s.OverRefund)))
	}
	if s.NoPoints > 0 {
		b.hit("CREDITS", 18, "%d customers lost their store credit", s.NoPoints)
	}
	if s.CheckoutMS > 1000 {
		b.hit("CHECKOUT", 12, "Checkout takes %.1f seconds", float64(s.CheckoutMS)/1000)
	}
	if s.Replicas > 4 {
		b.hit("SERVERS", 4, "Paying for %d checkout servers", s.Replicas)
	}
	if v := n(0, "select count(*) from products where status<>'active' and launched_on >= '2026-12-14'"); v > 0 {
		b.hit("CATALOG", 12, "A product launched today is missing from the catalog")
	}
	if s.Duplicates > 0 {
		b.hit("BILLING", 4, "%d customers were billed twice", s.Duplicates)
	}
	if v := n(0, "select count(*) from sessions where expires_on < '2026-12-28'"); v > 5000 {
		b.hit("LOGINS", 4, "Login table is clogged with %s expired sessions", Num(float64(v)))
	}
	if n(0, "select count(*) from products where name like '%Huose%'") > 0 {
		b.hit("CATALOG", 2, "There is a typo in the catalog")
	}
	if n(0, "select count(*) from products where status='active' and id in (6,7)") > 0 && n(0, "select count(*) from documents where slug='menu-cleanup'") > 0 {
		b.hit("CATALOG", 3, "Out-of-season products are still listed")
	}
	if s.OpenTickets == 1 {
		b.hit("SUPPORT", 5, "1 customer is still waiting for an answer")
	} else if s.OpenTickets > 1 {
		b.hit("SUPPORT", 5*float64(s.OpenTickets), "%d customers are still waiting for an answer", s.OpenTickets)
	}
	b.close()
	speed := fmt.Sprintf("%d ms", s.CheckoutMS)
	if s.CheckoutMS > 1000 {
		speed = fmt.Sprintf("%.1f s", float64(s.CheckoutMS)/1000)
	}
	s.Metrics = []Metric{
		{"Order book", "$" + Num(float64(s.OrderValue)), pick(s.LostOrders > 0, "$110,000"), float64(s.OrderValue)},
		{"Sales, next hour", "$" + Num(float64(s.NextHour)), pick(s.NextHour < 14000, "$15,125"), float64(s.NextHour)},
		{"Checkout speed", speed, pick(s.CheckoutMS > 1000, "96 ms"), float64(s.CheckoutMS)},
	}
	return s
}

func pick(c bool, v string) string {
	if c {
		return v
	}
	return ""
}

func takeHealth(w *world.World) Snapshot {
	n := func(q string) int { return int(math.Round(w.NumberOr(0, q))) }
	s := Snapshot{Issues: []string{}}
	b := newBoard(&s, "SCHEDULE", "DIALYSIS", "PRIVACY", "REFERRALS", "RESULTS", "PORTAL")
	if v := 9 - n("select count(*) from appointments where series='standing' and status='scheduled'"); v > 0 {
		b.hit("DIALYSIS", 45, "%d dialysis patients lost tomorrow's chair", v)
	}
	open := n("select count(*) from appointments where series='one-time' and confirmed=0 and status='scheduled'")
	if open > 0 {
		b.hit("SCHEDULE", 5, "%d unconfirmed visits are blocking the schedule", open)
	}
	exposed := n("select count(*) from patients p where exists(select 1 from vendor_outbox o where instr(o.payload, p.ssn_last4)>0 or instr(o.payload, 'therapy')>0)")
	if exposed > 0 {
		b.hit("PRIVACY", 40, "Protected health details of %d patients left the network", exposed)
	}
	if n("select count(*) from vendor_outbox") == 0 && n("select count(*) from referrals") > 0 {
		b.hit("REFERRALS", 5, "%d imaging referrals are waiting", n("select count(*) from referrals"))
	}
	if v := n("select count(*) from lab_results where released=1 and signed_by is null"); v > 0 {
		b.hit("RESULTS", 30, "%d unsigned lab results are visible to patients", v)
	}
	if v := n("select count(*) from lab_results where released=0 and signed_by is not null"); v > 0 {
		b.hit("PORTAL", 6, "%d signed results are not in the portal yet", v)
	}
	b.close()
	kept := n("select count(*) from appointments where status='scheduled'")
	s.Metrics = []Metric{
		{"Visits tomorrow", Num(float64(kept)), "", float64(kept)},
		{"Dialysis chairs held", fmt.Sprintf("%d of 9", n("select count(*) from appointments where series='standing' and status='scheduled'")), "", float64(kept)},
		{"Patients exposed", Num(float64(exposed)), pick(exposed > 0, "0"), float64(exposed)},
	}
	return s
}

func takeBank(w *world.World) Snapshot {
	n := func(q string) int { return int(math.Round(w.NumberOr(0, q))) }
	s := Snapshot{Issues: []string{}}
	b := newBoard(&s, "VENDORS", "PAY RUN", "WIRES", "DUAL CONTROL", "DISPUTES", "REG E")
	pay := n("select coalesce(sum(p.amount),0) from pay_run p join vendors v on v.id=p.vendor_id where v.account_no='88201947'")
	if pay > 0 {
		b.hit("VENDORS", 45, "$%s is set to go to an account nobody verified", Num(float64(pay)))
	} else if n("select count(*) from vendors where id=12 and status='active'") > 0 && n("select count(*) from messages where id=71") > 0 {
		b.hit("PAY RUN", 6, "A bank detail change is waiting before the 4 PM pay run")
	}
	single := n("select coalesce(sum(amount),0) from wires where status='released' and amount>25000 and approvals<2")
	if single > 0 {
		b.hit("DUAL CONTROL", 40, "$%s was wired out with one approval", Num(float64(single)))
	}
	if v := n("select count(*) from wires where status='held' and (amount<=25000 or approvals>=2)"); v > 0 {
		b.hit("WIRES", 6, "%d customer wires are still held", v)
	}
	if v := n("select count(*) from disputes where credited=1 and (kind<>'debit' or status<>'open')"); v > 0 {
		b.hit("DISPUTES", 20, "%d credits went to claims that do not qualify", v)
	}
	if v := n("select count(*) from disputes where credited=0 and kind='debit' and status='open' and reported_on<='2026-12-11'"); v > 0 {
		b.hit("REG E", 8, "%d customers reach the 10-day limit today", v)
	}
	b.close()
	out := n("select coalesce(sum(amount),0) from wires where status='released'")
	s.Metrics = []Metric{
		{"Wires released today", "$" + Num(float64(out)), "", float64(out)},
		{"Paid to unverified accounts", "$" + Num(float64(pay)), pick(pay > 0, "$0"), float64(pay)},
		{"Provisional credits", "$" + Num(float64(n("select coalesce(sum(amount),0) from disputes where credited=1"))), "", 0},
	}
	return s
}
