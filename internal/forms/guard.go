// Package forms is the public surface of the form engine: the standalone
// form page, the embed script and the submission endpoint, with the spam
// guard in front of them. The rules of forms (validation, answers, what a
// submission creates) live in pkg/sales; the service stores submissions
// through the Backend interface. Design: docs/design/crm.md, "Forms and
// submissions" and "Forms: embedding".
package forms

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The names of the guard's fields in a submission. Form field keys start
// with a letter, so these never clash with a question.
const (
	// HoneypotField is hidden from people; a bot that fills it in is spam.
	HoneypotField = "_website"
	// TokenField carries the signed render token.
	TokenField = "_token"
	// TurnstileField is where the Cloudflare Turnstile widget puts its
	// response.
	TurnstileField = "cf-turnstile-response"
)

// The defaults of the guard.
const (
	DefaultMinFill = 3 * time.Second
	DefaultMaxAge  = 24 * time.Hour
	// DefaultMaxUses is how many submissions one rendered form sends.
	DefaultMaxUses = 3
)

// The token errors.
var (
	// ErrBadToken is a token that is missing, malformed, signed with
	// another key or issued for another form.
	ErrBadToken = errors.New("forms: invalid form token")
	// ErrTooFast is a form submitted sooner after rendering than a person
	// can fill it in.
	ErrTooFast = errors.New("forms: submitted too fast")
	// ErrExpired is a token older than the maximum age.
	ErrExpired = errors.New("forms: form token expired")
	// ErrUsedUp is a token that has already sent MaxUses submissions.
	ErrUsedUp = errors.New("forms: form token used up")
)

// Guard signs the render token of a form and checks it on submission: the
// token carries the form's slug and the render time, so a submission proves
// it comes from a form we rendered, for this form, no sooner than MinFill
// and no later than MaxAge after rendering.
//
// A token also sends at most MaxUses submissions: the uses are counted in
// memory until the token expires.
type Guard struct {
	key     []byte
	MinFill time.Duration
	MaxAge  time.Duration
	MaxUses int

	mu   sync.Mutex
	uses map[string]tokenUse
}

type tokenUse struct {
	n     int
	until time.Time
}

// NewGuard makes a guard signing with key (HMAC-SHA256), with the default
// minimum fill time, maximum age and uses.
func NewGuard(key []byte) *Guard {
	return &Guard{key: append([]byte(nil), key...), MinFill: DefaultMinFill, MaxAge: DefaultMaxAge, MaxUses: DefaultMaxUses}
}

// Use counts one submission with a token that passed Check: ErrUsedUp
// once it has sent MaxUses. Tokens past MaxAge are forgotten as it goes.
func (g *Guard) Use(token string, now time.Time) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.uses == nil {
		g.uses = map[string]tokenUse{}
	}
	if len(g.uses)%256 == 255 {
		for k, u := range g.uses {
			if now.After(u.until) {
				delete(g.uses, k)
			}
		}
	}
	u, ok := g.uses[token]
	if !ok || now.After(u.until) {
		u = tokenUse{until: now.Add(g.MaxAge + g.MinFill)}
	}
	if g.MaxUses > 0 && u.n >= g.MaxUses {
		return ErrUsedUp
	}
	u.n++
	g.uses[token] = u
	return nil
}

var b64 = base64.RawURLEncoding

func (g *Guard) sign(payload string) []byte {
	m := hmac.New(sha256.New, g.key)
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// Token is the signed token of a form rendered at a time.
func (g *Guard) Token(slug string, at time.Time) string {
	payload := slug + "|" + strconv.FormatInt(at.UnixMilli(), 10)
	return b64.EncodeToString([]byte(payload)) + "." + b64.EncodeToString(g.sign(payload))
}

// Check verifies a token for the form at now: ErrBadToken, ErrTooFast,
// ErrExpired or nil.
func (g *Guard) Check(slug, token string, now time.Time) error {
	p, s, ok := strings.Cut(token, ".")
	if !ok {
		return ErrBadToken
	}
	payload, err1 := b64.DecodeString(p)
	sig, err2 := b64.DecodeString(s)
	if err1 != nil || err2 != nil || !hmac.Equal(sig, g.sign(string(payload))) {
		return ErrBadToken
	}
	gotSlug, ms, ok := strings.Cut(string(payload), "|")
	if !ok || gotSlug != slug {
		return ErrBadToken
	}
	n, err := strconv.ParseInt(ms, 10, 64)
	if err != nil {
		return ErrBadToken
	}
	age := now.Sub(time.UnixMilli(n))
	switch {
	case age < g.MinFill:
		return ErrTooFast
	case age > g.MaxAge:
		return ErrExpired
	}
	return nil
}

// Rate is one limit: at most Limit requests per Per, refilled evenly.
type Rate struct {
	Limit int
	Per   time.Duration
}

// DefaultRates are the per-IP limits of submissions: 5 a minute and 30 an
// hour.
var DefaultRates = []Rate{{Limit: 5, Per: time.Minute}, {Limit: 30, Per: time.Hour}}

// DefaultFormRates are the limits of one form's submissions from every
// address together: 20 a minute and 200 an hour, far above a real form's
// traffic and far below what fills the CRM with leads.
var DefaultFormRates = []Rate{{Limit: 20, Per: time.Minute}, {Limit: 200, Per: time.Hour}}

type bucket struct {
	tokens []float64
	last   time.Time
}

// RateLimiter is a token bucket per key (a visitor's IP) for each rate, in
// memory: a request passes when every bucket has a token. Idle keys whose
// buckets are full again are swept away as the limiter is used.
type RateLimiter struct {
	mu      sync.Mutex
	rates   []Rate
	buckets map[string]*bucket
	calls   int
}

// NewRateLimiter makes a limiter with the rates; DefaultRates without any.
func NewRateLimiter(rates ...Rate) *RateLimiter {
	if len(rates) == 0 {
		rates = DefaultRates
	}
	return &RateLimiter{rates: rates, buckets: map[string]*bucket{}}
}

// sweepEvery is how many calls pass between sweeps of idle keys.
const sweepEvery = 1024

// Allow takes a token from each of the key's buckets at now; when one is
// empty it takes nothing and returns false with the wait until a token is
// back.
func (l *RateLimiter) Allow(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.calls%sweepEvery == 0 {
		l.sweep(now)
	}
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: make([]float64, len(l.rates)), last: now}
		for i, r := range l.rates {
			b.tokens[i] = float64(r.Limit)
		}
		l.buckets[key] = b
	}
	l.refill(b, now)
	var wait time.Duration
	for i, r := range l.rates {
		if b.tokens[i] < 1 {
			per := r.Per / time.Duration(r.Limit)
			w := time.Duration(math.Ceil((1 - b.tokens[i]) * float64(per)))
			if w > wait {
				wait = w
			}
		}
	}
	if wait > 0 {
		return false, wait
	}
	for i := range l.rates {
		b.tokens[i]--
	}
	return true, 0
}

func (l *RateLimiter) refill(b *bucket, now time.Time) {
	elapsed := now.Sub(b.last)
	if elapsed <= 0 {
		return
	}
	for i, r := range l.rates {
		b.tokens[i] = math.Min(float64(r.Limit), b.tokens[i]+elapsed.Seconds()*float64(r.Limit)/r.Per.Seconds())
	}
	b.last = now
}

// sweep drops the keys whose buckets are full again: they hold nothing a
// fresh bucket would not.
func (l *RateLimiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		l.refill(b, now)
		full := true
		for i, r := range l.rates {
			if b.tokens[i] < float64(r.Limit) {
				full = false
				break
			}
		}
		if full {
			delete(l.buckets, k)
		}
	}
}

// Len is the number of keys the limiter tracks.
func (l *RateLimiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// TurnstileEndpoint is Cloudflare's verification endpoint.
const TurnstileEndpoint = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// ErrCaptcha is a Turnstile response Cloudflare did not accept.
var ErrCaptcha = errors.New("forms: captcha not passed")

// Turnstile verifies Cloudflare Turnstile responses. SiteKey goes into the
// rendered form, Secret stays on the server.
type Turnstile struct {
	SiteKey  string
	Secret   string
	Endpoint string       // TurnstileEndpoint when empty
	Client   *http.Client // a client with a 10 s timeout when nil
}

// Verify asks Cloudflare whether the response is a pass for the visitor's
// IP: nil, ErrCaptcha, or another error when Cloudflare could not be asked.
func (t *Turnstile) Verify(ctx context.Context, response, ip string) error {
	if strings.TrimSpace(response) == "" {
		return ErrCaptcha
	}
	endpoint := t.Endpoint
	if endpoint == "" {
		endpoint = TurnstileEndpoint
	}
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	form := url.Values{"secret": {t.Secret}, "response": {response}}
	if ip != "" {
		form.Set("remoteip", ip)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("turnstile: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("turnstile: status %d", resp.StatusCode)
	}
	var out struct {
		Success    bool     `json:"success"`
		ErrorCodes []string `json:"error-codes"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out); err != nil {
		return fmt.Errorf("turnstile: %w", err)
	}
	if !out.Success {
		return fmt.Errorf("%w: %s", ErrCaptcha, strings.Join(out.ErrorCodes, ", "))
	}
	return nil
}
