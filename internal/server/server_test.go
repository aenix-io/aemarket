package server_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
)

type harness struct {
	t   *testing.T
	srv *httptest.Server
}

func newHarness(t *testing.T, login string) *harness {
	t.Helper()
	f := salestest.New(t)
	ui := fstest.MapFS{"index.html": {Data: []byte("<title>aemarket</title>")}}
	srv := httptest.NewServer(server.New(server.Config{DevLogin: login, UI: ui}, f.Svc).Handler())
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv}
}
func (h *harness) do(method, path string, hd http.Header, body any) (int, map[string]any, string) {
	h.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, rd)
	for k, v := range hd {
		req.Header[k] = v
	}
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, string(raw)
}
func TestStandalonePaths(t *testing.T) {
	h := newHarness(t, "dev")
	for _, path := range []string{"/", "/companies", "/api/state", "/healthz"} {
		if code, _, _ := h.do("GET", path, nil, nil); code != 200 {
			t.Errorf("%s: %d", path, code)
		}
	}
	for _, path := range []string{"/.well-known/aeman-extension", "/api/x/sales/state"} {
		if code, _, _ := h.do("GET", path, nil, nil); code != 404 {
			t.Errorf("removed %s: %d", path, code)
		}
	}
}

// GET /api/state is the UI's one big read; it travels compressed.
func TestStateIsGzipped(t *testing.T) {
	h := newHarness(t, "dev")
	req, _ := http.NewRequest("GET", h.srv.URL+"/api/state", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := h.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	zr, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.NewDecoder(zr).Decode(&out); err != nil || out["me"] != "dev" {
		t.Fatalf("state: %v %v", err, out["me"])
	}
}

func TestForwardedIdentityIsNotAuthentication(t *testing.T) {
	h := newHarness(t, "")
	hd := http.Header{"X-Aeman-Identity": {"untrusted"}, "X-Aeman-Forge-Token": {"secret"}}
	if code, _, _ := h.do("GET", "/api/state", hd, nil); code != 401 {
		t.Fatal(code)
	}
}

func TestDevLoginGrantsItsLoginEverything(t *testing.T) {
	h := newHarness(t, "tym83")
	if code, out, _ := h.do("GET", "/api/access", nil, nil); code != http.StatusOK || out["read"] != true || out["write"] != true {
		t.Fatalf("dev access: %d %v", code, out)
	}
	if code, out, _ := h.do("POST", "/api/companies", nil, map[string]any{"name": "Acme"}); code != http.StatusCreated || out["created_by"] != "tym83" {
		t.Fatalf("dev write: %d %v", code, out)
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8790": true, "127.0.0.2:1": true, "localhost:8790": true, "[::1]:8790": true,
		":8790": false, "0.0.0.0:8790": false, "[::]:8790": false, "192.168.1.2:8790": false, "example.com:80": false, "127.evil.example:8790": false, "127.999.1.1:8790": false,
	} {
		if got := server.IsLoopback(addr); got != want {
			t.Errorf("%s: %v", addr, got)
		}
	}
}
