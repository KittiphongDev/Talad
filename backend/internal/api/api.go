// Package api exposes the marketplace over a JSON REST API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/KittiphongDev/talad/backend/internal/auth"
	"github.com/KittiphongDev/talad/backend/internal/chat"
	"github.com/KittiphongDev/talad/backend/internal/store"
)

type Server struct {
	Store     *store.Store
	Tokens    auth.Tokens
	StaticDir string // optional: built frontend to serve at /
	Log       *slog.Logger

	Limits     *Limits // nil: no rate limits
	TrustProxy bool    // read the client IP from X-Forwarded-For (set behind Vercel)
	CronSecret string  // bearer token Vercel Cron sends; empty disables /api/cron/*

	Chat      *chat.Hub // live chat delivery; nil disables the WebSocket (REST still works)
	WSOrigins []string  // extra origins allowed to open a WebSocket (dev server)
}

// Categories is the fixed list of listing categories the UI offers.
var Categories = []string{"electronics", "fashion", "books", "home", "sports", "hobby", "other"}

var Conditions = []string{"new", "like_new", "good", "fair"}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	lim := s.Limits
	if lim == nil {
		lim = &Limits{}
	}

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/meta", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"categories": Categories, "conditions": Conditions})
	})

	mux.HandleFunc("POST /api/auth/register", s.limit(lim.Auth, s.register))
	mux.HandleFunc("POST /api/auth/login", s.limit(lim.Auth, s.login))
	mux.HandleFunc("GET /api/me", s.requireUser(s.me))

	mux.HandleFunc("GET /api/listings", s.listListings)
	mux.HandleFunc("GET /api/listings/{id}", s.getListing)
	mux.HandleFunc("POST /api/listings", s.limit(lim.Write, s.requireUser(s.createListing)))
	mux.HandleFunc("PUT /api/listings/{id}", s.requireUser(s.updateListing))
	mux.HandleFunc("DELETE /api/listings/{id}", s.requireUser(s.deleteListing))
	mux.HandleFunc("GET /api/me/listings", s.requireUser(s.myListings))

	mux.HandleFunc("POST /api/listings/{id}/orders", s.limit(lim.Write, s.requireUser(s.createOrder)))
	mux.HandleFunc("GET /api/orders/incoming", s.requireUser(s.incomingOrders))
	mux.HandleFunc("GET /api/orders/outgoing", s.requireUser(s.outgoingOrders))
	mux.HandleFunc("POST /api/orders/{id}/accept", s.requireUser(s.acceptOrder))
	mux.HandleFunc("POST /api/orders/{id}/reject", s.requireUser(s.rejectOrder))
	mux.HandleFunc("POST /api/orders/{id}/cancel", s.requireUser(s.cancelOrder))

	mux.HandleFunc("GET /api/cron/expire-orders", s.expireOrders)

	mux.HandleFunc("GET /api/orders/{id}/messages", s.requireUser(s.listMessages))
	mux.HandleFunc("POST /api/orders/{id}/messages", s.limit(lim.Chat, s.requireUser(s.postMessage)))
	mux.HandleFunc("GET /api/orders/{id}/ws", s.chatSocket)

	mux.HandleFunc("POST /api/uploads", s.limit(lim.Uploads, s.requireUser(s.upload)))
	mux.HandleFunc("GET /uploads/{name}", s.serveImage)

	if s.StaticDir != "" {
		mux.Handle("GET /", spaHandler(s.StaticDir))
	}
	return s.accessLog(s.recoverer(mux))
}

// spaHandler serves the built React app and falls back to index.html for client-side routes.
func spaHandler(dir string) http.Handler {
	files := http.FileServer(noDirFS{http.Dir(dir)})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			if f, err := (noDirFS{http.Dir(dir)}).Open(r.URL.Path); err == nil {
				f.Close()
				files.ServeHTTP(w, r)
				return
			}
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

// ---------- helpers ----------

type ctxKey struct{}

func userID(r *http.Request) int64 { return r.Context().Value(ctxKey{}).(int64) }

func (s *Server) requireUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeError(w, http.StatusUnauthorized, "login required")
			return
		}
		id, err := s.Tokens.Parse(token)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "session expired, please log in again")
			return
		}
		info(r).userID = id
		next(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, id)))
	}
}

func (s *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.Log.Error("panic", "request_id", info(r).id, "path", r.URL.Path, "err", v)
				writeError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not found")
		return 0, false
	}
	return id, true
}

// storeError maps store errors to HTTP responses; conflictMsg explains ErrConflict for this action.
func (s *Server) storeError(w http.ResponseWriter, err error, conflictMsg string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrForbidden):
		writeError(w, http.StatusForbidden, "you are not allowed to do this")
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, conflictMsg)
	case errors.Is(err, store.ErrDuplicate):
		writeError(w, http.StatusConflict, conflictMsg)
	default:
		s.Log.Error("store error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal error")
	}
}

// noDirFS stops http.FileServer from listing directories of the built frontend.
type noDirFS struct{ fs http.FileSystem }

func (n noDirFS) Open(name string) (http.File, error) {
	f, err := n.fs.Open(name)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err == nil && st.IsDir() {
		f.Close()
		return nil, errors.New("not found")
	}
	return f, nil
}
