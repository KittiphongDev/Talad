// Command server runs the Talad marketplace API.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/KittiphongDev/talad/backend/internal/api"
	"github.com/KittiphongDev/talad/backend/internal/auth"
	"github.com/KittiphongDev/talad/backend/internal/chat"
	"github.com/KittiphongDev/talad/backend/internal/db"
	"github.com/KittiphongDev/talad/backend/internal/ratelimit"
	"github.com/KittiphongDev/talad/backend/internal/store"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	// JSON logs: one object per line, which Vercel's log viewer can search and filter.
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	dbURL := env("DATABASE_URL", "postgres://postgres:postgres@localhost:5433/talad?sslmode=disable")
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = "dev-only-secret-change-me"
		log.Warn("JWT_SECRET is not set; using an insecure development secret")
	}

	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer pool.Close()
	if err := db.Migrate(ctx, pool); err != nil {
		log.Error("migrate", "err", err)
		os.Exit(1)
	}

	limits := api.DefaultLimits()
	stopCleanup := make(chan struct{})
	defer close(stopCleanup)
	for _, l := range []*ratelimit.Limiter{limits.Auth, limits.Write, limits.Uploads, limits.Chat} {
		go l.Cleanup(10*time.Minute, stopCleanup)
	}

	srv := &api.Server{
		Store:      store.New(pool),
		Tokens:     auth.Tokens{Secret: []byte(secret), TTL: 7 * 24 * time.Hour},
		StaticDir:  os.Getenv("STATIC_DIR"),
		Log:        log,
		Limits:     limits,
		TrustProxy: os.Getenv("TRUST_PROXY") == "1",
		CronSecret: os.Getenv("CRON_SECRET"),
		Chat:       chat.NewHub(pool, log),
	}
	if origins := os.Getenv("WS_ORIGINS"); origins != "" {
		srv.WSOrigins = strings.Split(origins, ",")
	}

	// Self-hosted (Docker): expire stale purchase requests from a background
	// goroutine. On Vercel, Vercel Cron calls /api/cron/expire-orders instead.
	if every, err := time.ParseDuration(os.Getenv("EXPIRE_EVERY")); err == nil && every > 0 {
		go api.RunExpiryWorker(ctx, srv.Store, log, every)
	}
	httpSrv := &http.Server{
		Addr:              ":" + env("PORT", "8080"),
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(shutdownCtx)
	}()

	log.Info("listening", "addr", httpSrv.Addr)
	if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}
