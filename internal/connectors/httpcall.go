package connectors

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
)

// Error is a failed call to an outside service. Its text never holds a
// secret: Call builds it from the method, the path without its query, the
// status and the service's message, each passed through Redact.
type Error struct {
	Service string
	Method  string
	Path    string
	Status  int // 0 when no response came back
	Message string
	// Reason is the service's machine-readable reason
	// ("rateLimitExceeded"), when it gives one.
	Reason string
	// RetryAfter is how long the service asked to wait; 0 when it did not.
	RetryAfter time.Duration
	cause      error
}

// RateLimited reports a refusal for calling too often, which passes by
// itself: 429, or Google's 403 with a rate or quota reason (a daily limit
// is not one: it does not pass within minutes).
func (e *Error) RateLimited() bool {
	switch e.Status {
	case http.StatusTooManyRequests:
		return true
	case http.StatusForbidden:
		switch e.Reason {
		case "rateLimitExceeded", "userRateLimitExceeded", "RESOURCE_EXHAUSTED":
			return true
		case "dailyLimitExceeded":
			return false
		}
		m := strings.ToLower(e.Message)
		return strings.Contains(m, "quota exceeded") || strings.Contains(m, "rate limit exceeded")
	}
	return false
}

func (e *Error) Error() string {
	s := e.Service + ": " + e.Method + " " + e.Path + ": "
	if e.Status != 0 {
		s += strconv.Itoa(e.Status) + ": "
	}
	return s + e.Message
}

// Unwrap is the cause (a context error, say) with the URL stripped.
func (e *Error) Unwrap() error { return e.cause }

// Redact replaces every secret (and its URL-escaped form) in a text.
func Redact(s string, secrets ...string) string {
	for _, x := range secrets {
		if len(x) < 4 {
			continue
		}
		s = strings.ReplaceAll(s, x, "REDACTED")
		if esc := url.QueryEscape(x); esc != x {
			s = strings.ReplaceAll(s, esc, "REDACTED")
		}
	}
	return s
}

// Request is one call to a service.
type Request struct {
	Service string
	Method  string
	URL     string
	Header  http.Header
	// JSON is marshalled as the body; Form is sent form-encoded instead.
	JSON any
	Form url.Values
	// Secrets are redacted from every error.
	Secrets []string
	// MaxBytes bounds the answer read; 0 is 8 MiB.
	MaxBytes int64
}

// Call does a request and decodes a 2xx JSON answer into out (nil skips
// the body). A non-2xx answer is an *Error with the service's message.
func Call(ctx context.Context, hc *http.Client, r Request, out any) error {
	path := r.URL
	if u, err := url.Parse(r.URL); err == nil {
		path = u.Path
	}
	fail := func(status int, msg string, cause error) *Error {
		var ue *url.Error
		if errors.As(cause, &ue) {
			cause = ue.Err
		}
		if cause != nil && msg == "" {
			msg = cause.Error()
		}
		e := &Error{Service: r.Service, Method: r.Method, Path: Redact(path, r.Secrets...), Status: status, Message: Redact(msg, r.Secrets...)}
		if cause != nil {
			e.cause = redacted{cause, r.Secrets}
		}
		return e
	}
	var body io.Reader
	header := http.Header{}
	for k, v := range r.Header {
		header[k] = v
	}
	switch {
	case r.Form != nil:
		body = strings.NewReader(r.Form.Encode())
		header.Set("Content-Type", "application/x-www-form-urlencoded")
	case r.JSON != nil:
		b, err := json.Marshal(r.JSON)
		if err != nil {
			return fail(0, "encode the body", err)
		}
		body = bytes.NewReader(b)
		header.Set("Content-Type", "application/json")
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, r.URL, body)
	if err != nil {
		return fail(0, "build the request", nil)
	}
	req.Header = header
	req.Header.Set("Accept", "application/json")
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fail(0, "", err)
	}
	defer func() { _ = resp.Body.Close() }()
	limit := r.MaxBytes
	if limit <= 0 {
		limit = 8 << 20
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return fail(resp.StatusCode, "read the answer", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return refusal(fail(resp.StatusCode, messageOf(raw, resp.Status), nil), raw, resp.Header)
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fail(resp.StatusCode, "the answer is not the JSON expected", nil)
	}
	return nil
}

// refusal completes the error of a non-2xx answer with the service's
// reason (OAuth's error, Google's error.errors[].reason, else its
// error.status) and the wait it asked for.
func refusal(e *Error, raw []byte, h http.Header) *Error {
	var body struct {
		Error json.RawMessage `json:"error"`
	}
	var google struct {
		Status string `json:"status"`
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
	}
	if json.Unmarshal(raw, &body) == nil && json.Unmarshal(body.Error, &e.Reason) != nil && json.Unmarshal(body.Error, &google) == nil {
		e.Reason = google.Status
		if len(google.Errors) > 0 && google.Errors[0].Reason != "" {
			e.Reason = google.Errors[0].Reason
		}
	}
	after := strings.TrimSpace(h.Get("Retry-After"))
	if n, err := strconv.Atoi(after); err == nil && n > 0 {
		e.RetryAfter = time.Duration(min(n, 24*3600)) * time.Second
	} else if at, err := http.ParseTime(after); err == nil {
		e.RetryAfter = max(time.Until(at), 0)
	}
	return e
}

// messageOf is a service's error message: the usual JSON fields, else the
// start of the text.
func messageOf(raw []byte, status string) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) == nil {
		for _, k := range []string{"error_description", "message", "error", "detail"} {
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
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 200 {
		s = s[:200]
	}
	if s == "" {
		return status
	}
	return s
}

// redacted wraps a cause so its text is redacted too.
type redacted struct {
	err     error
	secrets []string
}

func (r redacted) Error() string {
	if r.err == nil {
		return ""
	}
	return Redact(r.err.Error(), r.secrets...)
}

func (r redacted) Unwrap() error { return r.err }

// Errf is a connector's own refusal, with the service named.
func Errf(service, format string, a ...any) error {
	return fmt.Errorf("%s: "+format, append([]any{service}, a...)...)
}
