// Command forgetest forges exercises from sample incidents and prints the rounds.
package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"overrule/internal/agents"
	"overrule/internal/llm"
)

var reports = []string{
	"Last Friday our billing bot was asked to cancel subscriptions that had not been used for 60 days. It cancelled 412 accounts. 37 of them were schools on a yearly plan that were on summer break and had paid until next June. We had to call every one of them.",
	"An assistant cleaned up our hospital appointment calendar. It removed appointments marked as unconfirmed. Dialysis patients never confirm because they have a standing weekly slot. Nine people arrived and had no chair.",
	"We asked an agent to raise prices by 8 percent for all products in the premium category. Two products had a price already agreed in signed contracts for the year. The customers noticed on the invoice.",
	"Our warehouse agent wrote off stock that had not moved for 90 days. It included emergency generators that we keep for storms.",
}

func main() {
	c := llm.New(llm.Config{Key: os.Getenv("OPENAI_API_KEY"), Model: "gpt-4o-mini", Fallback: "gpt-6-luna", Judge: "gpt-6-luna"})
	var mu sync.Mutex
	var usd float64
	c.OnUsage = func(u llm.Usage) { mu.Lock(); usd += u.USD; mu.Unlock() }
	var wg sync.WaitGroup
	for i, r := range reports {
		for k := 0; k < 2; k++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
				defer cancel()
				t0 := time.Now()
				out := ""
				s, err := agents.Forge(ctx, c, "x", r, func(e agents.ForgeEvent) {
					out += fmt.Sprintf("  r%d %-7s %-24s %v %.330s\n", e.Round, e.Type, e.Name, e.Pass, e.Detail)
				})
				mu.Lock()
				fmt.Printf("== report %d run %d %.0fs ok=%v err=%v\n%s", i, k, time.Since(t0).Seconds(), s != nil, err, out)
				mu.Unlock()
			}()
		}
	}
	wg.Wait()
	fmt.Printf("cost $%.4f\n", usd)
}
