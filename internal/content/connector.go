// Package content holds the publisher's side effects: one connector per
// destination behind one interface, the credentials store, the OAuth
// flows and the browser job queue. The rules (variants, checks) live in
// pkg/content. Design: docs/design/content.md, "Publishing"; the requests
// of every destination: docs/research/crossposting.md.
package content

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	model "github.com/aenix-io/aemarket/pkg/content"
)

// Credentials are what a connector publishes with. They live in the secret
// aemarket-content (or the local secrets file), never in the data
// repository.
type Credentials struct {
	AccessToken  string `json:"access_token,omitempty"`
	RefreshToken string `json:"refresh_token,omitempty"`
	// ExpiresAt is when the access token runs out (zero: it does not);
	// RefreshExpiresAt the refresh token.
	ExpiresAt        time.Time `json:"expires_at,omitzero"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at,omitzero"`
	// Values are the pasted fields (bot token, app password, API key,
	// chat id, publication id) and the per-instance client of Mastodon.
	Values map[string]string `json:"values,omitempty"`
}

// MarshalJSON writes the credentials in full, tokens included: the only
// writers are the secret stores (the Secret aemarket-content and the local
// secrets file), which exist to keep them.
func (c Credentials) MarshalJSON() ([]byte, error) {
	type stored Credentials
	return json.Marshal(stored(c))
}

// Value reads a pasted field.
func (c Credentials) Value(k string) string { return strings.TrimSpace(c.Values[k]) }

// MediaSource opens the blobs a variant refers to.
type MediaSource interface {
	// Open reads a blob by its SHA-256.
	Open(sha string) (io.ReadCloser, error)
	// PublicURL is a URL an outside service can fetch the blob from (dev.to
	// takes images by URL); empty when the server has no public address.
	PublicURL(sha, name string) string
}

// Request is one publication.
type Request struct {
	Account     model.Account
	Credentials Credentials
	Variant     model.Variant
	// Video is the variant's video, for the YouTube upload.
	Video *model.Video
	Media MediaSource
	// Checkpoint records a remote side effect as soon as it is done (a
	// thread part posted, a file uploaded), under a step key, so that a
	// retry after a failure or a restart resumes instead of posting twice.
	// The steps already done are in Variant.Result.Steps.
	Checkpoint func(step, value string) error
}

// Done reads a step recorded by an earlier attempt.
func (r Request) Done(step string) (string, bool) {
	v, ok := r.Variant.Result.Steps[step]
	return v, ok && v != ""
}

// Save records a step; a nil Checkpoint keeps it in the variant only.
func (r *Request) Save(step, value string) error {
	if r.Variant.Result.Steps == nil {
		r.Variant.Result.Steps = map[string]string{}
	}
	r.Variant.Result.Steps[step] = value
	if r.Checkpoint == nil {
		return nil
	}
	return r.Checkpoint(step, value)
}

// Published is what a publication returns.
type Published struct {
	RemoteID string
	URL      string
	// HandedOff: the post is prepared and waits for the owner (a pull
	// request waiting for approval or CI, a prefilled link).
	HandedOff bool
	// Handoff is the link the owner opens to finish.
	Handoff string
	// CostUSD is what the destination charged (X).
	CostUSD float64
}

// Publisher publishes to one destination.
type Publisher interface {
	Destination() model.Destination
	// Publish posts the variant and returns its remote id and URL. An
	// error is a *Failure when the connector knows whether to retry.
	Publish(ctx context.Context, r Request) (Published, error)
}

// Follower finishes a publication that was handed off to a later step: a
// pull request waiting for CI to merge it. The loop asks it again on every
// tick while the variant is handed_off; done reports the post is out (or
// finally refused, with an error).
type Follower interface {
	Follow(ctx context.Context, r Request) (p Published, done bool, err error)
}

// Preparer does the part of a publication that is safe before approval:
// the Git sites push the branch so the owner can preview it.
type Preparer interface {
	Prepare(ctx context.Context, r Request) (Published, error)
}

// Refresher renews an account's access token.
type Refresher interface {
	// Refresh returns renewed credentials; a *Failure with Expired when
	// the owner must connect again.
	Refresh(ctx context.Context, a model.Account, c Credentials) (Credentials, error)
}

// Expiry says when an account must be reconnected: the refresh token's
// end, else the access token's when it cannot be refreshed; zero: never.
func Expiry(c Credentials) time.Time {
	if c.RefreshToken != "" {
		return c.RefreshExpiresAt
	}
	return c.ExpiresAt
}

// Identity is who an account is at its destination, read on connect.
type Identity struct {
	RemoteID string
	Name     string
	Handle   string
	URL      string
	Instance string
	// MaxCharacters of a Mastodon instance.
	MaxCharacters int
	Scopes        []string
}

// OAuthConnector connects an account by signing in at the destination.
type OAuthConnector interface {
	// AuthURL is where the owner signs in; challenge is the PKCE S256
	// challenge (X needs it; others ignore it). instance is the server of
	// a Mastodon account.
	AuthURL(ctx context.Context, state, redirect, challenge, instance string) (string, error)
	// Exchange trades the code for credentials and reads the account.
	Exchange(ctx context.Context, code, redirect, verifier, instance string) (Credentials, Identity, error)
}

// TokenConnector connects an account from pasted fields (an app password,
// a bot token, an API key) and checks them at the destination.
type TokenConnector interface {
	Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error)
}

// Failure is a publication or connection that failed, with what to do
// about it.
type Failure struct {
	// Temporary: try again (network, 5xx, rate limit).
	Temporary bool
	// RetryAfter is what the destination asked to wait.
	RetryAfter time.Duration
	// Expired: the token is no longer valid; the account must be
	// connected again.
	Expired bool
	// Code is the destination's own error code.
	Code    string
	Message string
	Status  int
}

func (f *Failure) Error() string { return f.Message }

// AsFailure reads a *Failure from an error; ok is false for any other.
func AsFailure(err error) (*Failure, bool) {
	var f *Failure
	if errors.As(err, &f) {
		return f, true
	}
	return nil, false
}

// Permanent is a failure that is not retried.
func Permanent(format string, a ...any) *Failure {
	return &Failure{Message: fmt.Sprintf(format, a...)}
}

// Classify turns an HTTP answer into a failure: 5xx, 408 and 429 are
// temporary (with Retry-After), 401 is an expired token, and any other
// 4xx is permanent. service names the destination in the message.
func Classify(service string, status int, header http.Header, body []byte, now time.Time) *Failure {
	f := &Failure{Status: status, Message: service + ": " + describe(status, body)}
	switch {
	case status == http.StatusTooManyRequests || status == http.StatusRequestTimeout || status >= 500:
		f.Temporary = true
		f.RetryAfter = RetryAfter(header, now)
	case status == http.StatusUnauthorized:
		f.Expired = true
	}
	return f
}

// describe picks the service's message from a JSON error body.
func describe(status int, body []byte) string {
	msg := jsonMessage(body)
	if msg == "" {
		msg = strings.TrimSpace(string(body))
	}
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return strconv.Itoa(status) + " " + msg
}

// jsonMessage finds the message in the common error shapes: {"message"},
// {"error": "..."} or {"error": {"message"}}, {"error_description"},
// {"detail"}, {"description"} (Telegram), {"errors": [{"message"}]}.
func jsonMessage(body []byte) string {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return ""
	}
	for _, k := range []string{"message", "error_description", "detail", "description", "error", "title"} {
		switch v := m[k].(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any:
			if s, ok := v["message"].(string); ok && s != "" {
				return s
			}
		}
	}
	if errs, ok := m["errors"].([]any); ok && len(errs) > 0 {
		if e, ok := errs[0].(map[string]any); ok {
			for _, k := range []string{"message", "detail", "title"} {
				if s, ok := e[k].(string); ok && s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// RetryAfter reads a Retry-After header (seconds or an HTTP date), else
// the rate-limit reset headers (x-rate-limit-reset, X-RateLimit-Reset,
// ratelimit-reset) as a Unix time or seconds.
func RetryAfter(h http.Header, now time.Time) time.Duration {
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if s, err := strconv.Atoi(v); err == nil && s >= 0 {
			return time.Duration(s) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil && t.After(now) {
			return t.Sub(now)
		}
	}
	for _, k := range []string{"x-rate-limit-reset", "X-RateLimit-Reset", "ratelimit-reset"} {
		v := strings.TrimSpace(h.Get(k))
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			continue
		}
		if n > 1_000_000_000 { // a Unix time
			if t := time.Unix(n, 0); t.After(now) {
				return t.Sub(now)
			}
			continue
		}
		return time.Duration(n) * time.Second
	}
	return 0
}

// Client is the HTTP side shared by the API connectors: it sends a
// request, classifies a failure and decodes a JSON answer.
type Client struct {
	HTTP *http.Client
	// Now is the clock for Retry-After dates.
	Now func() time.Time
}

func (c Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

func (c Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Call is one request of a connector.
type Call struct {
	Service string
	Method  string
	URL     string
	Header  http.Header
	// JSON is marshalled as the body; Form is sent form-encoded; Body is
	// sent as it is with ContentType.
	JSON        any
	Form        url.Values
	Body        io.Reader
	ContentType string
	// Secrets are redacted from every error.
	Secrets []string
}

// Response is an answer with its headers.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Do sends a call. A non-2xx answer is a *Failure (Classify); a network
// error is a temporary *Failure. out (nil skips) gets the decoded JSON.
func (c Client) Do(ctx context.Context, call Call, out any) (Response, error) {
	var body io.Reader
	ctype := call.ContentType
	switch {
	case call.JSON != nil:
		raw, err := json.Marshal(call.JSON)
		if err != nil {
			return Response{}, err
		}
		body, ctype = bytes.NewReader(raw), "application/json"
	case call.Form != nil:
		body, ctype = strings.NewReader(call.Form.Encode()), "application/x-www-form-urlencoded"
	case call.Body != nil:
		body = call.Body
	}
	req, err := http.NewRequestWithContext(ctx, call.Method, call.URL, body)
	if err != nil {
		return Response{}, Permanent("%s: %s", call.Service, connectors.Redact(err.Error(), call.Secrets...))
	}
	for k, vs := range call.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if ctype != "" && req.Header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", ctype)
	}
	if req.Header.Get("Accept") == "" && out != nil {
		req.Header.Set("Accept", "application/json")
	}
	resp, err := c.http().Do(req)
	if err != nil {
		msg := err.Error()
		var ue *url.Error
		if errors.As(err, &ue) {
			msg = ue.Err.Error()
		}
		if ctx.Err() != nil {
			return Response{}, &Failure{Temporary: true, Message: call.Service + ": " + ctx.Err().Error()}
		}
		return Response{}, &Failure{Temporary: true, Message: call.Service + ": " + connectors.Redact(msg, call.Secrets...)}
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	r := Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}
	if err != nil {
		return r, &Failure{Temporary: true, Message: call.Service + ": reading the answer: " + err.Error()}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		f := Classify(call.Service, resp.StatusCode, resp.Header, raw, c.now())
		f.Message = connectors.Redact(f.Message, call.Secrets...)
		return r, f
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return r, Permanent("%s: the answer does not decode: %v", call.Service, err)
		}
	}
	return r, nil
}

// ReadAll reads a blob of the variant whole, at most max bytes.
func ReadAll(m MediaSource, sha string, max int64) ([]byte, error) {
	rc, err := m.Open(sha)
	if err != nil {
		return nil, Permanent("the file %s is not in the file store: %v", short(sha), err)
	}
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, Permanent("the file %s is larger than %d bytes", short(sha), max)
	}
	return b, nil
}

func short(sha string) string {
	if len(sha) > 12 {
		return sha[:12]
	}
	return sha
}

// Registry is every connector by destination.
type Registry struct {
	Publishers map[model.Destination]Publisher
	OAuth      map[model.Destination]OAuthConnector
	Tokens     map[model.Destination]TokenConnector
	Refreshers map[model.Destination]Refresher
	Followers  map[model.Destination]Follower
	Preparers  map[model.Destination]Preparer
}

// NewRegistry is an empty registry.
func NewRegistry() *Registry {
	return &Registry{
		Publishers: map[model.Destination]Publisher{},
		OAuth:      map[model.Destination]OAuthConnector{},
		Tokens:     map[model.Destination]TokenConnector{},
		Refreshers: map[model.Destination]Refresher{},
		Followers:  map[model.Destination]Follower{},
		Preparers:  map[model.Destination]Preparer{},
	}
}

// Add registers a connector under each interface it implements, for the
// destination it names (or for ds, when one connector serves several).
func (r *Registry) Add(x any, ds ...model.Destination) {
	if len(ds) == 0 {
		if p, ok := x.(Publisher); ok {
			ds = []model.Destination{p.Destination()}
		}
	}
	for _, d := range ds {
		if p, ok := x.(Publisher); ok {
			r.Publishers[d] = p
		}
		if o, ok := x.(OAuthConnector); ok {
			r.OAuth[d] = o
		}
		if t, ok := x.(TokenConnector); ok {
			r.Tokens[d] = t
		}
		if f, ok := x.(Refresher); ok {
			r.Refreshers[d] = f
		}
		if f, ok := x.(Follower); ok {
			r.Followers[d] = f
		}
		if p, ok := x.(Preparer); ok {
			r.Preparers[d] = p
		}
	}
}
