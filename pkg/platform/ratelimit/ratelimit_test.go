package ratelimit

import (
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

var rates = []Rate{{Limit: 5, Per: time.Minute}, {Limit: 30, Per: time.Hour}}

func TestLimiter(t *testing.T) {
	l := New(rates...)
	now := t0
	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("1.2.3.4", now); !ok {
			t.Fatalf("request %d refused", i+1)
		}
	}
	ok, wait := l.Allow("1.2.3.4", now)
	if ok || wait != 12*time.Second {
		t.Fatalf("sixth: ok %v wait %v", ok, wait)
	}
	if ok, _ := l.Allow("5.6.7.8", now); !ok {
		t.Fatal("another IP is limited")
	}
	// A token is back after 12 s.
	if ok, _ := l.Allow("1.2.3.4", now.Add(12*time.Second)); !ok {
		t.Fatal("refill did not happen")
	}
	// The hourly limit: a request every 30 s passes the minute limit, but
	// the hourly bucket holds 30 and refills 15 in half an hour.
	l = New(rates...)
	allowed := 0
	for i := 0; i < 60; i++ {
		if ok, _ := l.Allow("ip", t0.Add(time.Duration(i)*time.Minute/2)); ok {
			allowed++
		}
	}
	if allowed < 44 || allowed > 45 {
		t.Fatalf("allowed %d in 30 minutes, want 44 or 45", allowed)
	}
}

func TestLimiterSweepsIdleKeys(t *testing.T) {
	l := New(Rate{Limit: 2, Per: time.Second})
	for i := 0; i < sweepEvery-1; i++ {
		l.Allow(strings.Repeat("x", i%50+1), t0)
	}
	if l.Len() != 50 {
		t.Fatalf("tracked %d keys", l.Len())
	}
	l.Allow("fresh", t0.Add(time.Hour)) // the sweeping call
	if l.Len() != 1 {
		t.Fatalf("after the sweep %d keys", l.Len())
	}
}

// TestLimiterNeedsRates: a limiter without rates would limit nothing.
func TestLimiterNeedsRates(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic without rates")
		}
	}()
	New()
}
