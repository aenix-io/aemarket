package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAcceptsGzip(t *testing.T) {
	for header, want := range map[string]bool{
		"gzip": true, "gzip, deflate, br": true, "br;q=1.0, gzip;q=0.8": true, "*": true,
		"gzip;q=0, *;q=1": false, "*;q=1, gzip;q=0": false, "*;q=0, gzip": true,
		"": false, "br": false, "identity": false, "gzip;q=0": false, "gzip; q=0.0, br": false,
	} {
		if got := acceptsGzip(header); got != want {
			t.Errorf("%q: %v", header, got)
		}
	}
}

func TestCompressible(t *testing.T) {
	for ct, want := range map[string]bool{
		"application/json": true, "application/problem+json": true, "text/html; charset=utf-8": true,
		"text/javascript; charset=utf-8": true, "text/css": true,
		"image/png": false, "application/zip": false, "": false, "text/event-stream": false,
	} {
		if got := compressible(ct); got != want {
			t.Errorf("%q: %v", ct, got)
		}
	}
}

func serveWith(h http.HandlerFunc, method, path, accept string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	if accept != "" {
		r.Header.Set("Accept-Encoding", accept)
	}
	w := httptest.NewRecorder()
	withGzip(h).ServeHTTP(w, r)
	return w
}

func body(t *testing.T, resp *httptest.ResponseRecorder) string {
	t.Helper()
	var rd io.Reader = resp.Body
	if resp.Header().Get("Content-Encoding") == "gzip" {
		zr, err := gzip.NewReader(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		rd = zr
	}
	b, err := io.ReadAll(rd)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestGzipCompressesJSON(t *testing.T) {
	big := `{"x":"` + strings.Repeat("a", 50_000) + `"}`
	h := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, big)
	}
	resp := serveWith(h, "GET", "/api/state", "gzip, deflate")
	if resp.Header().Get("Content-Encoding") != "gzip" || resp.Header().Get("Vary") != "Accept-Encoding" {
		t.Fatalf("headers: %v", resp.Header())
	}
	if got := body(t, resp); got != big {
		t.Fatalf("round trip: %d bytes", len(got))
	}
	if plain := serveWith(h, "GET", "/api/state", ""); plain.Header().Get("Content-Encoding") != "" || plain.Header().Get("Vary") != "Accept-Encoding" || body(t, plain) != big {
		t.Fatal("a client without gzip must get the plain body")
	}
}

func TestGzipLeavesAlone(t *testing.T) {
	png := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(make([]byte, 4096))
	}
	small := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "2")
		_, _ = io.WriteString(w, "{}")
	}
	noContent := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }
	json := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, strings.Repeat(" ", 4096))
	}
	cases := []struct {
		name   string
		h      http.HandlerFunc
		method string
		path   string
	}{
		{"an image", png, "GET", "/assets/a.png"},
		{"a small body of known length", small, "GET", "/api/x"},
		{"no content", noContent, "DELETE", "/api/x"},
		{"MCP", json, "POST", "/mcp"},
		{"HEAD", json, "HEAD", "/api/state"},
	}
	for _, c := range cases {
		if resp := serveWith(c.h, c.method, c.path, "gzip"); resp.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: compressed", c.name)
		}
	}
}
