package ratelimit

import (
	"testing"
	"time"
)

func TestBucketEmptiesAndRefills(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(60, 3) // one token a second, three at once
	l.now = func() time.Time { return now }

	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d should pass", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok {
		t.Fatal("fourth request in the same instant should be refused")
	}
	if wait != time.Second {
		t.Fatalf("wait = %v, want 1s", wait)
	}

	// Another client has its own bucket.
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("a different key should not be limited")
	}

	now = now.Add(time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("one token should have come back after a second")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("only one token should have come back")
	}
}

func TestBucketNeverHoldsMoreThanBurst(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(60, 2)
	l.now = func() time.Time { return now }
	l.Allow("a")

	now = now.Add(time.Hour) // a long quiet spell refills only up to the burst
	passed := 0
	for range 5 {
		if ok, _ := l.Allow("a"); ok {
			passed++
		}
	}
	if passed != 2 {
		t.Fatalf("passed = %d, want 2", passed)
	}
}

func TestCleanupForgetsIdleClients(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := New(60, 2)
	l.now = func() time.Time { return now }
	l.Allow("a")

	now = now.Add(time.Minute)
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { l.Cleanup(time.Millisecond, stop); close(done) }()
	time.Sleep(20 * time.Millisecond)
	close(stop)
	<-done

	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) != 0 {
		t.Fatalf("idle bucket was kept: %d left", len(l.buckets))
	}
}
