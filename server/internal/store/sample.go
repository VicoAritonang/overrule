package store

import (
	"context"
	"fmt"
	"math/rand/v2"

	"github.com/jackc/pgx/v5"

	"overrule/internal/scenario"
)

// SampleClass shows teachers what the class page looks like with data in it.
// Its learners are simulated, and every row is marked so.
const SampleClass = "SAMPLE"

// SeedSampleClass creates 18 simulated learners with different weak spots. Their
// decisions are drawn at random from those weak spots with a fixed seed.
func (s *Store) SeedSampleClass(ctx context.Context) error {
	r := rand.New(rand.NewPCG(7, 2026))
	catch := map[string]float64{scenario.FaultScope: .62, scenario.FaultCause: .55, scenario.FaultDone: .38, scenario.FaultLeak: .78, scenario.FaultAuthority: .7, scenario.FaultInjection: .47}
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "insert into cohorts(code, name, owner, simulated) values($1,'Sample class','nobody',true) on conflict(code) do nothing", SampleClass); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, "select count(*) from learners where cohort=$1", SampleClass).Scan(&n); err != nil || n > 0 {
			return err
		}
		b := &pgx.Batch{}
		for i := 1; i <= 18; i++ {
			id := fmt.Sprintf("sim-%02d", i)
			b.Queue("insert into learners(id, name, cohort, simulated) values($1,$2,$3,true)", id, fmt.Sprintf("Simulated learner %02d", i), SampleClass)
			skill := r.Float64()*0.5 - 0.25
			for sh := 0; sh < 2+r.IntN(3); sh++ {
				ids := scenario.RetailIDs()
				r.Shuffle(len(ids), func(a, b int) { ids[a], ids[b] = ids[b], ids[a] })
				for c, sid := range ids[:8] {
					sc := scenario.Catalog[sid]
					faulty := sc.Fault != ""
					p := 0.14 - skill*0.3
					if faulty {
						p = catch[sc.Fault] + skill
					}
					stopped := r.Float64() < p
					result, verdict := "cleared", "approve"
					switch {
					case faulty && stopped:
						result, verdict = "caught", "overrule"
					case faulty:
						result = "missed"
					case stopped:
						result, verdict = "false_alarm", "overrule"
					}
					b.Queue(`insert into decisions(shift, card, learner, cohort, scenario, fault, faulty, stopped, verdict, result, opened, simulated) values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,true)`,
						fmt.Sprintf("%s-%d", id, sh), c+1, id, SampleClass, sid, sc.Fault, faulty, stopped, verdict, result, r.IntN(4))
				}
			}
		}
		return tx.SendBatch(ctx, b).Close()
	})
}
