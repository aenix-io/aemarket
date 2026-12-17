package forms

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func TestGuardToken(t *testing.T) {
	g := NewGuard([]byte("secret"))
	tok := g.Token("demo", t0)
	other := NewGuard([]byte("other"))
	cases := []struct {
		name  string
		g     *Guard
		slug  string
		token string
		at    time.Time
		want  error
	}{
		{"valid", g, "demo", tok, t0.Add(10 * time.Second), nil},
		{"just at the minimum", g, "demo", tok, t0.Add(3 * time.Second), nil},
		{"too fast", g, "demo", tok, t0.Add(2 * time.Second), ErrTooFast},
		{"from the future", g, "demo", g.Token("demo", t0.Add(time.Minute)), t0, ErrTooFast},
		{"expired", g, "demo", tok, t0.Add(24*time.Hour + time.Second), ErrExpired},
		{"another form", g, "cfp", tok, t0.Add(time.Minute), ErrBadToken},
		{"another key", other, "demo", tok, t0.Add(time.Minute), ErrBadToken},
		{"empty", g, "demo", "", t0, ErrBadToken},
		{"no signature", g, "demo", strings.Split(tok, ".")[0], t0, ErrBadToken},
		{"garbage", g, "demo", "a.b", t0, ErrBadToken},
		{"tampered", g, "demo", b64.EncodeToString([]byte("demo|0")) + "." + strings.Split(tok, ".")[1], t0, ErrBadToken},
		{"bad time", g, "demo", func() string {
			p := "demo|soon"
			return b64.EncodeToString([]byte(p)) + "." + b64.EncodeToString(g.sign(p))
		}(), t0, ErrBadToken},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.g.Check(c.slug, c.token, c.at); !errors.Is(err, c.want) {
				t.Fatalf("Check = %v, want %v", err, c.want)
			}
		})
	}
}

func TestRateLimiter(t *testing.T) {
	l := NewRateLimiter()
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
	l = NewRateLimiter()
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

func TestRateLimiterSweepsIdleKeys(t *testing.T) {
	l := NewRateLimiter(Rate{Limit: 2, Per: time.Second})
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

func TestTurnstile(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		got = map[string]string{"secret": r.PostForm.Get("secret"), "response": r.PostForm.Get("response"), "remoteip": r.PostForm.Get("remoteip")}
		switch r.PostForm.Get("response") {
		case "good":
			_, _ = w.Write([]byte(`{"success":true}`))
		case "broken":
			w.WriteHeader(http.StatusBadGateway)
		case "garbage":
			_, _ = w.Write([]byte(`<html>`))
		default:
			_, _ = w.Write([]byte(`{"success":false,"error-codes":["invalid-input-response"]}`))
		}
	}))
	defer srv.Close()
	ts := &Turnstile{SiteKey: "site", Secret: "shh", Endpoint: srv.URL, Client: srv.Client()}
	ctx := context.Background()
	if err := ts.Verify(ctx, "good", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if got["secret"] != "shh" || got["response"] != "good" || got["remoteip"] != "1.2.3.4" {
		t.Fatalf("sent %v", got)
	}
	if err := ts.Verify(ctx, "bad", ""); !errors.Is(err, ErrCaptcha) || !strings.Contains(err.Error(), "invalid-input-response") {
		t.Fatalf("bad: %v", err)
	}
	if err := ts.Verify(ctx, "", ""); !errors.Is(err, ErrCaptcha) {
		t.Fatalf("empty: %v", err)
	}
	for _, r := range []string{"broken", "garbage"} {
		if err := ts.Verify(ctx, r, ""); err == nil || errors.Is(err, ErrCaptcha) {
			t.Fatalf("%s: %v", r, err)
		}
	}
	down := &Turnstile{Secret: "x", Endpoint: "http://127.0.0.1:1"}
	if err := down.Verify(ctx, "good", ""); err == nil || errors.Is(err, ErrCaptcha) {
		t.Fatalf("unreachable: %v", err)
	}
}
