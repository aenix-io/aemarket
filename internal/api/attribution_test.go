package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestAttributionOverHTTP(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	code, out := call(t, srv, "GET", "/api/attribution", nil)
	if code != http.StatusOK || out["model"] != "first" || out["to"] != f.Svc.Today() || out["channels"] == nil || out["outcomes"] == nil {
		t.Fatalf("a reader sees the last 90 days by the first touch: %d %v", code, out)
	}
	if code, _ := call(t, srv, "GET", "/api/attribution?by=middle", nil); code != http.StatusBadRequest {
		t.Fatalf("an unknown model: %d", code)
	}
	if code, _ := call(t, srv, "GET", "/api/attribution?from=2026-12-10&to=2026-12-01", nil); code != http.StatusBadRequest {
		t.Fatalf("a period backwards: %d", code)
	}
}
