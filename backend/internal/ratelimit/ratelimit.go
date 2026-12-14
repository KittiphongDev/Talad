// Package ratelimit limits how often one client can hit an endpoint.
//
// Each key (a client IP) gets a token bucket: it holds up to Burst tokens and
// refills at Rate tokens per second. A request takes one token; with none left it
// is refused and told how long to wait.
//
// Buckets live in memory, so every server instance counts on its own. That is
// enough to stop a script hammering the login form. A limit shared by every
// instance would keep its counters in Postgres or Redis instead.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

type Limiter struct {
	Rate  float64 // tokens added per second
	Burst float64 // bucket size: how many requests may come at once

	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
}

// New returns a limiter that allows `perMinute` requests a minute per key,
// with bursts of up to `burst`.
func New(perMinute, burst int) *Limiter {
	return &Limiter{
		Rate:    float64(perMinute) / 60,
		Burst:   float64(burst),
		buckets: map[string]*bucket{},
		now:     time.Now,
	}
}

// Allow takes a token for key. When none is left it returns false and how long
// until the next one.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.Burst, last: now}
		l.buckets[key] = b
	}
	// Refill for the time since the last request, up to the bucket size.
	b.tokens = math.Min(l.Burst, b.tokens+now.Sub(b.last).Seconds()*l.Rate)
	b.last = now

	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration((1 - b.tokens) / l.Rate * float64(time.Second))
	return false, wait
}

// Cleanup forgets buckets that have been full for a while, so memory doesn't
// grow with every IP ever seen. Run it in a goroutine; it returns when stop closes.
func (l *Limiter) Cleanup(every time.Duration, stop <-chan struct{}) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			l.mu.Lock()
			full := time.Duration(l.Burst / l.Rate * float64(time.Second))
			for key, b := range l.buckets {
				if l.now().Sub(b.last) > full {
					delete(l.buckets, key)
				}
			}
			l.mu.Unlock()
		}
	}
}
