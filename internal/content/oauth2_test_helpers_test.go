package content

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Shared test helpers of the LinkedIn, X, Facebook and YouTube connector
// tests; every name starts with b.

// bMedia is an in-memory blob store.
type bMedia map[string][]byte

func (m bMedia) Open(sha string) (io.ReadCloser, error) {
	b, ok := m[sha]
	if !ok {
		return nil, errors.New("no such blob")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (m bMedia) PublicURL(string, string) string { return "" }

// bNow is the tests' clock.
var bNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func bClock() time.Time { return bNow }

// bBody decodes a JSON request body.
func bBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("%s %s: the body is not JSON: %v: %s", r.Method, r.URL.Path, err, raw)
	}
	return m
}

// bEqualJSON compares a decoded body with the expected JSON.
func bEqualJSON(t *testing.T, what string, got map[string]any, want string) {
	t.Helper()
	var w map[string]any
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	if !reflect.DeepEqual(got, w) {
		g, _ := json.Marshal(got)
		t.Errorf("%s body:\n got %s\nwant %s", what, g, want)
	}
}

// bHeader checks a request header.
func bHeader(t *testing.T, r *http.Request, k, want string) {
	t.Helper()
	if got := r.Header.Get(k); got != want {
		t.Errorf("%s %s: header %s = %q, want %q", r.Method, r.URL.Path, k, got, want)
	}
}

// bReply writes a JSON answer.
func bReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// bNoSecret fails when an error text holds a secret.
func bNoSecret(t *testing.T, err error, secrets ...string) {
	t.Helper()
	if err == nil {
		return
	}
	for _, s := range secrets {
		if strings.Contains(err.Error(), s) {
			t.Errorf("the error %q holds the secret %q", err, s)
		}
	}
}

// bFailure reads a *Failure or fails the test.
func bFailure(t *testing.T, err error) *Failure {
	t.Helper()
	f, ok := AsFailure(err)
	if !ok {
		t.Fatalf("want a *Failure, got %v", err)
	}
	return f
}

// bSteps records checkpoints.
type bSteps map[string]string

func (s bSteps) save(step, v string) error { s[step] = v; return nil }
