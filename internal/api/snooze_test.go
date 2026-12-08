package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestHTTPSnoozeRoutes(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "leo", CanRead: true, CanWrite: true})
	_, co := call(t, srv, "POST", "/api/companies", map[string]any{"name": "3M"})
	_, p := call(t, srv, "POST", "/api/people", map[string]any{"name": "Bobby George", "company_id": co["id"], "linkedin": "https://www.linkedin.com/in/bobbykgeorge"})
	id := p["id"].(string)

	code, out := call(t, srv, "POST", "/api/people/"+id+"/snooze", map[string]any{"days": 14, "reason": "quiet_linkedin", "note": "no posts"})
	if code != http.StatusOK || out["snoozed"].(map[string]any)["until"] != "2026-12-15" {
		t.Fatalf("snooze: %d %v", code, out)
	}
	if code, _ := call(t, srv, "POST", "/api/people/"+id+"/snooze", map[string]any{"days": 7}); code != http.StatusBadRequest {
		t.Fatalf("seven days: %d", code)
	}
	_, state := call(t, srv, "GET", "/api/state", nil)
	if pv := state["people"].([]any)[0].(map[string]any); pv["snoozed_now"] != true {
		t.Fatalf("the state marks the person snoozed: %v", pv)
	}
	if code, out = call(t, srv, "POST", "/api/people/"+id+"/unsnooze", nil); code != http.StatusOK || out["snoozed"] != nil {
		t.Fatalf("unsnooze: %d %v", code, out)
	}
	if code, _ = call(t, srv, "POST", "/api/people/"+id+"/unsnooze", nil); code != http.StatusConflict {
		t.Fatalf("unsnooze twice: %d", code)
	}

	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	for _, path := range []string{"/api/people/" + id + "/snooze", "/api/people/" + id + "/unsnooze"} {
		if code, _ := call(t, reader, "POST", path, map[string]any{}); code != http.StatusForbidden {
			t.Fatalf("a reader: %s = %d", path, code)
		}
	}
}
