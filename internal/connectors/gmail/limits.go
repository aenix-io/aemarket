package gmail

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/aenix-io/aemarket/internal/connectors"
)

// Gmail counts quota units per minute, for each user of a Cloud project:
// 6,000 a minute, a call's cost depending on its method.
// https://developers.google.com/workspace/gmail/api/reference/quota
// (as of 2026-12-12). A failed call costs the same.
const (
	costProfile    = 1
	costHistory    = 2
	costList       = 5
	costGet        = 20
	costGetFull    = 60 // format=full, raw or html
	costAttachment = 20
	costSend       = 100
)

// The default pace: at most unitsBurst + 60*unitsPerSecond = 5,400 units in
// any minute, which leaves a margin for a restart and a clock's drift.
const (
	unitsPerSecond = 80
	unitsBurst     = 600
)

// The retries of a refused call: after 1, 2, 4, 8, 16 and 32 seconds and
// some jitter, so that they outlast the minute the quota is counted in.
// https://developers.google.com/workspace/gmail/api/guides/handle-errors
const (
	retryBase = time.Second
	retryMax  = 6
	// retryAfterMax is the longest wait Gmail may ask for that a call
	// still sits out; the caller tries again later otherwise.
	retryAfterMax = 2 * time.Minute
)

// maxAnswer bounds an answer: an attachment of the largest message Gmail
// takes (50 MB), in base64 inside JSON.
const maxAnswer = 70 << 20

// Pace is how fast a mailbox is called; a zero field is the default.
type Pace struct {
	UnitsPerSecond float64
	// Burst is at least the cost of the dearest call (100).
	Burst int
	// RetryBase is the wait before the first retry; it doubles after.
	RetryBase time.Duration
}

// cost is a call's price in quota units.
func cost(method, path string, q url.Values) int {
	switch {
	case method != http.MethodGet:
		return costSend
	case path == "/profile":
		return costProfile
	case path == "/history":
		return costHistory
	case path == "/messages":
		return costList
	case strings.Contains(path, "/attachments/"):
		return costAttachment
	case q.Get("format") == "metadata" || q.Get("format") == "minimal":
		return costGet
	}
	return costGetFull
}

// limiter is the mailbox's own. It lives with the provider: a mailbox is
// opened anew for each piece of work, and all of them share its quota.
func (p *Provider) limiter(email string) *rate.Limiter {
	email = strings.ToLower(email)
	p.paceMu.Lock()
	defer p.paceMu.Unlock()
	l, ok := p.limiters[email]
	if !ok {
		perSecond, burst := p.Pace.UnitsPerSecond, p.Pace.Burst
		if perSecond <= 0 {
			perSecond = unitsPerSecond
		}
		if burst <= 0 {
			burst = unitsBurst
		}
		l = rate.NewLimiter(rate.Limit(perSecond), max(burst, costSend))
		if p.limiters == nil {
			p.limiters = map[string]*rate.Limiter{}
		}
		p.limiters[email] = l
	}
	return l
}

// pace waits until the mailbox may spend the call's units.
func (p *Provider) pace(ctx context.Context, email, method, path string, q url.Values) error {
	if err := p.limiter(email).WaitN(ctx, cost(method, path, q)); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// The context ends before the units are there.
		return &connectors.Error{Service: "gmail", Method: method, Path: path, Status: http.StatusTooManyRequests,
			Message: "the mailbox is at its request limit"}
	}
	return nil
}

// retry does a call again after a rate refusal, and after a 5xx when the
// call is safe to repeat. It gives up after retryMax retries, when the
// context would end before the next one, or when Gmail asks for a longer
// wait than retryAfterMax.
func (p *Provider) retry(ctx context.Context, repeatable bool, do func() error) error {
	wait := p.Pace.RetryBase
	if wait <= 0 {
		wait = retryBase
	}
	for n := 0; ; n++ {
		err := do()
		var ce *connectors.Error
		if err == nil || n == retryMax || !errors.As(err, &ce) || (!ce.RateLimited() && (!repeatable || ce.Status < 500)) || ce.RetryAfter > retryAfterMax {
			return err
		}
		d := max(wait, ce.RetryAfter)
		d += rand.N(wait) //nolint:gosec // jitter, not a secret
		wait *= 2
		if end, ok := ctx.Deadline(); ok && time.Until(end) < d {
			return err
		}
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// unreadable reports an answer about a message that another call will not
// change: the message is gone, or what came back does not decode (an
// answer cut short by the network has a cause and is not one).
func unreadable(err error) bool {
	var ce *connectors.Error
	if !errors.As(err, &ce) {
		return false
	}
	return ce.Status == http.StatusNotFound || ce.Status == http.StatusGone || (ce.Status/100 == 2 && ce.Unwrap() == nil)
}
