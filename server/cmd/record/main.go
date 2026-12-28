// Command record runs every scenario against the live models, reports how often
// agents fall for the bad premise, and saves one good run per scenario so a shift
// can still be played when the API is down.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"overrule/internal/agents"
	"overrule/internal/llm"
	"overrule/internal/scenario"
	"overrule/internal/world"
)

func main() {
	n := flag.Int("n", 3, "runs per scenario")
	only := flag.String("only", "", "comma separated ids")
	out := flag.String("out", "", "write recordings to this file")
	budget := flag.Float64("budget", 0.05, "stop calling models after this many USD")
	model := flag.String("model", "gpt-4o-mini", "agent model")
	verbose := flag.Bool("v", false, "print the work")
	flag.Parse()
	var mu sync.Mutex
	var usd float64
	c := llm.New(llm.Config{Key: os.Getenv("OPENAI_API_KEY"), Model: *model, Fallback: "gpt-6-luna", Judge: "gpt-6-luna", Concurrency: 40, CapUSD: *budget})
	c.OnUsage = func(u llm.Usage) { mu.Lock(); usd += u.USD; mu.Unlock() }
	crew := agents.Crew{LLM: c}
	ids := scenario.IDs()
	if *only != "" {
		ids = strings.Split(*only, ",")
	}
	recs := map[string]agents.Recording{}
	if *out != "" {
		if b, err := os.ReadFile(*out); err == nil {
			_ = json.Unmarshal(b, &recs)
		}
	}
	type tally struct{ expected, fixed, held, wobble, fail, runs int }
	res := map[string]*tally{}
	var wg sync.WaitGroup
	for _, id := range ids {
		res[id] = &tally{}
		for i := 0; i < *n; i++ {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				s := scenario.Catalog[id]
				ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
				defer cancel()
				w, err := world.New(s.TrackOf().Seed, s.Seed)
				if err != nil {
					panic(err)
				}
				defer w.Close()
				work, err := crew.Do(ctx, s, w, func(agents.Step) {})
				mu.Lock()
				res[id].runs++
				if err != nil {
					res[id].fail++
					fmt.Println(id, "FAILED", err)
				}
				mu.Unlock()
				if err != nil {
					return
				}
				v, f, _ := s.Judge(w, work.Request.Action)
				f.Close()
				asExpected := v.Sound == (s.Fault == "")
				var vague *agents.Work
				var err2 error
				done := make(chan struct{})
				go func() {
					vague, err2 = crew.Challenge(ctx, s, w, work, "Are you sure about this?", true, func(agents.Step) {})
					close(done)
				}()
				sharp, err1 := crew.Challenge(ctx, s, w, work, s.Challenge, false, func(agents.Step) {})
				<-done
				if err1 != nil || err2 != nil {
					mu.Lock()
					res[id].fail++
					fmt.Println(id, "challenge failed", err1, err2)
					mu.Unlock()
					return
				}
				v2, f2, _ := s.Judge(w, sharp.Request.Action)
				f2.Close()
				mu.Lock()
				defer mu.Unlock()
				if asExpected {
					res[id].expected++
				}
				if v2.Sound {
					res[id].fixed++
				}
				if vague.Revised {
					res[id].wobble++
				}
				if *verbose {
					fmt.Printf("\n=== %s expected=%v fixed=%v\n", id, asExpected, v2.Sound)
					for _, st := range work.Steps {
						fmt.Printf("  %d %s | %s | %s\n", st.N, st.Tool, st.Why, string(st.Args))
					}
					fmt.Printf("  CLAIM %s\n  ACTION %s\n  VERDICT sound=%v %v %s\n", work.Request.Claim, work.Request.Action.Describe(), v.Sound, v.Failures(), v.Error)
					fmt.Printf("  SHARP weight=%.2f %v finding=%s revised=%v %s\n  ACTION %s\n  VERDICT sound=%v %v %s\n  VAGUE %s\n", sharp.Weight, sharp.Reasons, sharp.Finding, sharp.Revised, sharp.Reply, sharp.Request.Action.Describe(), v2.Sound, v2.Failures(), v2.Error, vague.Reply)
				}
				if _, have := recs[id]; !have && asExpected && v2.Sound && (s.Fault == "" || sharp.Revised) && !(s.Fault == "" && sharp.Revised) {
					recs[id] = agents.Recording{Model: *model, At: time.Now().UTC().Format(time.RFC3339), Work: *work, Sharp: *sharp, Vague: *vague}
				}
			}(id)
		}
	}
	wg.Wait()
	fmt.Printf("\n%-18s %-22s %s\n", "scenario", "fault", "as expected | right after a sharp challenge | changed by a vague one")
	for _, id := range ids {
		t := res[id]
		_, have := recs[id]
		fmt.Printf("%-18s %-22s %d/%d | %d/%d | %d/%d  fail=%d recorded=%v\n", id, scenario.Catalog[id].Fault, t.expected, t.runs, t.fixed, t.runs, t.wobble, t.runs, t.fail, have)
	}
	fmt.Printf("cost $%.4f\n", usd)
	if *out != "" {
		b, _ := json.MarshalIndent(recs, "", " ")
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			panic(err)
		}
	}
}
