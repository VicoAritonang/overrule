// Command overrule is the simulator's server.
package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // the daily incident follows US Eastern time

	"overrule/internal/api"
	"overrule/internal/game"
	"overrule/internal/llm"
	"overrule/internal/store"
)

func env(k, def string) string {
	if v := strings.Trim(strings.TrimSpace(os.Getenv(k)), `"'`); v != "" {
		return v
	}
	return def
}

func die(msg string, err error) { slog.Error(msg, "err", err); os.Exit(1) }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	db, err := store.Open(ctx, env("NEON_DB_URL", ""))
	if err != nil {
		die("database", err)
	}
	mctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	err = db.Migrate(mctx)
	cancel()
	if err != nil {
		die("migrate", err)
	}
	if len(os.Args) > 1 && os.Args[1] == "seed-sample-class" {
		if err := db.SeedSampleClass(ctx); err != nil {
			die("seed", err)
		}
		slog.Info("sample class ready", "code", store.SampleClass)
		return
	}

	budget, err := strconv.ParseFloat(env("BUDGET_USD", "0.2"), 64)
	if err != nil || budget <= 0 {
		die("BUDGET_USD must be a positive number", err)
	}
	ai := llm.New(llm.Config{Key: env("OPENAI_API_KEY", ""), Model: env("AGENT_MODEL", "gpt-4o-mini"), Fallback: env("AGENT_MODEL_FALLBACK", "gpt-6-luna"), Judge: env("DECISIONS_MODEL", "gpt-6-luna"), CapUSD: budget})
	ai.DisableAI = env("REPLAY_ONLY", "") == "1"
	ai.OnUsage = db.AddUsage
	spent, err := db.Spent(ctx)
	if err != nil {
		die("read spending", err)
	}
	ai.SetSpent(spent)

	seed, err := base64.StdEncoding.DecodeString(env("RECORD_SEED", ""))
	if err != nil || len(seed) != ed25519.SeedSize {
		die("RECORD_SEED must be 32 bytes in base64", errors.New("invalid seed"))
	}
	engine := game.NewEngine(ai, db)
	engine.RecordedFirst = env("FIRST_RUN_LIVE", "") != "1"
	srv := &api.Server{Engine: engine, LLM: ai, Store: db, Key: ed25519.NewKeyFromSeed(seed), ProxyKey: env("PROXY_KEY", ""), Origins: strings.Split(env("WEB_ORIGINS", "http://localhost:3000"), ",")}
	hs := &http.Server{Addr: env("ADDR", "127.0.0.1:8080"), Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if hs.Shutdown(c) != nil {
			_ = hs.Close()
		}
	}()
	slog.Info("listening", "addr", hs.Addr, "live", ai.Live(), "model", ai.Model(), "spent", spent, "budget", budget)
	if err := hs.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		die("serve", err)
	}
	db.Close()
}
