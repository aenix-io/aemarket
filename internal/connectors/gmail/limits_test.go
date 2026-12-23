package gmail

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
)

type roundTrip func(r *http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return f(r), nil
}

// inMemory is a provider whose calls go to a function: no sockets, so the
// tests run on synctest's clock.
func inMemory(api func(w http.ResponseWriter, r *http.Request)) *Provider {
	p := New("client", clientSecret)
	p.HTTP = &http.Client{Transport: roundTrip(func(r *http.Request) *http.Response {
		w := httptest.NewRecorder()
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = io.WriteString(w, `{"access_token":"`+access+`","expires_in":36000}`)
		} else {
			api(w, r)
		}
		return w.Result()
	})}
	return p
}

// quota is Gmail's: units per user in any minute, a refused call counted.
type quota struct {
	limit   int
	spent   []spend
	refused int
}

type spend struct {
	at    time.Time
	units int
}

func (q *quota) take(r *http.Request) bool {
	now, sum := time.Now(), 0
	q.spent = append(q.spent, spend{now, cost(r.Method, strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me"), r.URL.Query())})
	for len(q.spent) > 0 && now.Sub(q.spent[0].at) >= time.Minute {
		q.spent = q.spent[1:]
	}
	for _, s := range q.spent {
		sum += s.units
	}
	if sum > q.limit {
		q.refused++
		return false
	}
	return true
}

func TestReadsStayUnderTheQuota(t *testing.T) {
	for _, tc := range []struct {
		name    string
		limit   int
		refuses bool
	}{
		{"the published quota is never hit", 6000, false},
		{"a smaller one is waited out", 3000, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				q := &quota{limit: tc.limit}
				p := inMemory(func(w http.ResponseWriter, r *http.Request) {
					if !q.take(r) {
						w.WriteHeader(http.StatusForbidden)
						_, _ = io.WriteString(w, `{"error":{"message":"Quota exceeded for quota metric 'Total Query Cost'","status":"PERMISSION_DENIED"}}`)
						return
					}
					_, _ = io.WriteString(w, `{"id":"m","payload":{"mimeType":"text/plain","body":{"data":"aGk"}}}`)
				})
				for i := range 500 {
					// Opened anew each time, as the server does.
					m := p.Open("Tim@aenix.io", refresh).(connectors.MailReader)
					if _, err := m.Message(context.Background(), fmt.Sprint("m", i)); err != nil {
						t.Fatalf("message %d: %v", i, err)
					}
				}
				if (q.refused > 0) != tc.refuses {
					t.Fatalf("refused %d calls", q.refused)
				}
			})
		})
	}
}

func TestRetries(t *testing.T) {
	ctx := context.Background()
	get := func(p *Provider) error {
		_, err := p.Open("tim@aenix.io", refresh).(connectors.MailReader).HistoryID(ctx)
		return err
	}
	send := func(p *Provider) error {
		_, err := p.Open("tim@aenix.io", refresh).(connectors.MailReader).SendRaw(ctx, []byte("x"), "")
		return err
	}
	for _, tc := range []struct {
		name     string
		do       func(*Provider) error
		status   int
		body     string
		after    string
		fails    int // answers refused before one is given
		calls    int
		min, max time.Duration
		ok       bool
	}{
		{name: "429", do: get, status: 429, fails: 2, calls: 3, min: 3 * time.Second, max: 6 * time.Second, ok: true},
		{name: "403 with a rate reason", do: get, status: 403, body: `{"error":{"errors":[{"reason":"userRateLimitExceeded"}]}}`, fails: 1, calls: 2, min: time.Second, max: 2 * time.Second, ok: true},
		{name: "403 daily limit", do: get, status: 403, body: `{"error":{"message":"Daily Limit Exceeded","errors":[{"reason":"dailyLimitExceeded"}]}}`, fails: 1, calls: 1},
		{name: "403 no access", do: get, status: 403, body: `{"error":{"message":"Forbidden","status":"PERMISSION_DENIED"}}`, fails: 1, calls: 1},
		{name: "503", do: get, status: 503, fails: 1, calls: 2, min: time.Second, max: 2 * time.Second, ok: true},
		{name: "Retry-After", do: get, status: 429, after: "20", fails: 1, calls: 2, min: 20 * time.Second, max: 21 * time.Second, ok: true},
		{name: "Retry-After too long", do: get, status: 429, after: "3600", fails: 1, calls: 1},
		{name: "bounded", do: get, status: 500, fails: 100, calls: 7, min: 63 * time.Second, max: 126 * time.Second},
		{name: "a send after 429", do: send, status: 429, fails: 1, calls: 2, min: time.Second, max: 4 * time.Second, ok: true},
		{name: "a send after 5xx may have gone", do: send, status: 503, fails: 1, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				p := inMemory(func(w http.ResponseWriter, _ *http.Request) {
					calls++
					if calls <= tc.fails {
						if tc.after != "" {
							w.Header().Set("Retry-After", tc.after)
						}
						w.WriteHeader(tc.status)
						_, _ = io.WriteString(w, tc.body)
						return
					}
					_, _ = io.WriteString(w, `{"historyId":"1","id":"s1"}`)
				})
				start := time.Now()
				err := tc.do(p)
				if d := time.Since(start); (err == nil) != tc.ok || calls != tc.calls || d < tc.min || d > tc.max {
					t.Fatalf("%v, %d calls in %s", err, calls, d)
				}
			})
		})
	}
}

func TestWaitsEndWithTheContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := inMemory(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
		m := p.Open("tim@aenix.io", refresh)
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(1500*time.Millisecond, cancel)
		start := time.Now()
		if err := m.Health(ctx); !errors.Is(err, context.Canceled) || time.Since(start) != 1500*time.Millisecond {
			t.Fatalf("cancelled: %v after %s", err, time.Since(start))
		}
		// With no time left for a retry the refusal itself comes back.
		dctx, stop := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer stop()
		var ce *connectors.Error
		if err := m.Health(dctx); !errors.As(err, &ce) || !ce.RateLimited() {
			t.Fatalf("deadline: %v", err)
		}
	})
}

func TestCost(t *testing.T) {
	for _, tc := range []struct {
		method, path, format string
		want                 int
	}{
		{"GET", "/profile", "", 1}, {"GET", "/history", "", 2}, {"GET", "/messages", "", 5}, {"GET", "/messages/m1", "full", 60},
		{"GET", "/messages/m1", "metadata", 20}, {"GET", "/messages/m1/attachments/a1", "", 20}, {"POST", "/messages/send", "", 100},
	} {
		if got := cost(tc.method, tc.path, url.Values{"format": {tc.format}}); got != tc.want {
			t.Errorf("%s %s %s costs %d, want %d", tc.method, tc.path, tc.format, got, tc.want)
		}
	}
}

func TestUnreadableMessages(t *testing.T) {
	status, body := 200, ""
	p := inMemory(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	m := p.Open("tim@aenix.io", refresh).(connectors.MailReader)
	for _, tc := range []struct {
		status int
		body   string
		want   bool
	}{
		{404, `{}`, true}, {200, `{"id":`, true}, {200, `{"id":"m","payload":{"mimeType":"text/plain","body":{"data":"%%%"}}}`, true},
		{401, `{}`, false}, {403, `{}`, false},
	} {
		status, body = tc.status, tc.body
		if _, err := m.Message(context.Background(), "m"); err == nil || errors.Is(err, connectors.ErrUnreadable) != tc.want {
			t.Errorf("%d %s: %v", tc.status, tc.body, err)
		}
	}
}
