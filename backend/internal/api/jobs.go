package api

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/KittiphongDev/talad/backend/internal/store"
)

// PendingOrderTTL is how long a seller has to answer a purchase request before it
// expires and the buyer is free to look elsewhere.
const PendingOrderTTL = 72 * time.Hour

// expireOrders is called by Vercel Cron once a day. Vercel sends the project's
// CRON_SECRET as a bearer token; without a configured secret the endpoint doesn't
// exist, so nobody can trigger it from outside.
func (s *Server) expireOrders(w http.ResponseWriter, r *http.Request) {
	if s.CronSecret == "" {
		http.NotFound(w, r)
		return
	}
	got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	// ConstantTimeCompare takes as long for a wrong first letter as for a wrong last
	// one, so the secret can't be guessed letter by letter from response times.
	if subtle.ConstantTimeCompare([]byte(got), []byte(s.CronSecret)) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	n, err := s.Store.ExpireStaleOrders(r.Context(), PendingOrderTTL)
	if err != nil {
		s.storeError(w, err, "")
		return
	}
	s.Log.Info("expired stale orders", "count", n, "request_id", info(r).id)
	writeJSON(w, http.StatusOK, map[string]int64{"expired": n})
}

// RunExpiryWorker expires stale requests every `every` until ctx ends. It is the
// self-hosted alternative to Vercel Cron: `go RunExpiryWorker(...)` from main.
func RunExpiryWorker(ctx context.Context, st *store.Store, log *slog.Logger, every time.Duration) {
	run := func() {
		n, err := st.ExpireStaleOrders(ctx, PendingOrderTTL)
		if err != nil {
			log.Error("expire stale orders", "err", err)
			return
		}
		if n > 0 {
			log.Info("expired stale orders", "count", n)
		}
	}
	run() // once at start, so a server that was down catches up
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
