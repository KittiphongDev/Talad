package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/KittiphongDev/talad/backend/internal/ratelimit"
)

// Limits are the per-IP rate limits. A nil limiter means no limit.
type Limits struct {
	Auth    *ratelimit.Limiter // log in and sign up: guards against password guessing
	Write   *ratelimit.Limiter // new listings and purchase requests: guards against spam
	Uploads *ratelimit.Limiter // photo uploads: the most expensive requests
	Chat    *ratelimit.Limiter // chat messages: generous, just stops flooding
}

// DefaultLimits are what the live site uses.
func DefaultLimits() *Limits {
	return &Limits{
		Auth:    ratelimit.New(10, 5),
		Write:   ratelimit.New(20, 10),
		Uploads: ratelimit.New(20, 10),
		Chat:    ratelimit.New(60, 20),
	}
}

// requestInfo travels with a request so the access log can include what the
// handlers learn on the way, such as who the user turned out to be.
type requestInfo struct {
	id     string
	userID int64
}

type infoKey struct{}

func info(r *http.Request) *requestInfo {
	if v, ok := r.Context().Value(infoKey{}).(*requestInfo); ok {
		return v
	}
	return &requestInfo{}
}

// statusRecorder remembers the status code and size a handler wrote.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer (for flushing,
// hijacking a WebSocket, and so on).
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// accessLog writes one structured line per request: what was asked, how it went
// and how long it took. Every line carries a request ID, which is also sent back
// in X-Request-ID, so a user's error report can be matched to the log.
func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ri := &requestInfo{id: r.Header.Get("X-Request-ID")}
		if ri.id == "" {
			b := make([]byte, 8)
			_, _ = rand.Read(b)
			ri.id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", ri.id)

		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), infoKey{}, ri)))

		level := slog.LevelInfo
		switch {
		case rec.status >= 500:
			level = slog.LevelError
		case rec.status >= 400:
			level = slog.LevelWarn
		}
		attrs := []slog.Attr{
			slog.String("request_id", ri.id),
			slog.String("method", r.Method),
			slog.String("path", r.URL.Path),
			slog.Int("status", rec.status),
			slog.Int("bytes", rec.bytes),
			slog.Float64("duration_ms", math.Round(float64(time.Since(start).Microseconds()))/1000),
			slog.String("ip", s.clientIP(r)),
		}
		if ri.userID != 0 {
			attrs = append(attrs, slog.Int64("user_id", ri.userID))
		}
		s.Log.LogAttrs(r.Context(), level, "request", attrs...)
	})
}

// limit refuses a request with 429 when this client has used up its budget.
func (s *Server) limit(l *ratelimit.Limiter, next http.HandlerFunc) http.HandlerFunc {
	if l == nil {
		return next
	}
	return func(w http.ResponseWriter, r *http.Request) {
		ok, wait := l.Allow(s.clientIP(r))
		if !ok {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
			writeError(w, http.StatusTooManyRequests, "too many requests, try again shortly")
			return
		}
		next(w, r)
	}
}

// clientIP is the address a request came from. Behind a proxy that address is
// the proxy, so the real one comes from X-Forwarded-For, but only when
// TrustProxy says a proxy we trust (Vercel) set that header. Otherwise anyone
// could send a fake header to dodge the rate limit.
func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if fwd := r.Header.Get("X-Forwarded-For"); fwd != "" {
			first, _, _ := strings.Cut(fwd, ",")
			return strings.TrimSpace(first)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
