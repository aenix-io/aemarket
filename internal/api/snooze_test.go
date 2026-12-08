package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestHTTPSnoozeAndPostRoutes(t *testing.T) {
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

	// A person's post sent as a signal lands in the person's row.
	code, out = call(t, srv, "POST", "/api/signals", map[string]any{"company_id": co["id"], "category": "post", "title": "On sovereign AI",
		"url": "https://www.linkedin.com/posts/bobbykgeorge_sovereign-ai-activity-1", "relevance": 2})
	if code != http.StatusOK || out["post"].(map[string]any)["person_id"] != id {
		t.Fatalf("a person's post: %d %v", code, out)
	}
	code, sig := call(t, srv, "POST", "/api/signals", map[string]any{"company_id": co["id"], "category": "post", "title": "A repost",
		"url": "https://www.linkedin.com/feed/update/urn:li:activity:2/", "relevance": 2})
	if code != http.StatusCreated {
		t.Fatalf("a post nobody is named for stays a signal: %d %v", code, sig)
	}
	code, out = call(t, srv, "POST", "/api/signals/"+sig["id"].(string)+"/to-person", map[string]any{"person_id": id})
	if code != http.StatusOK || out["post"].(map[string]any)["about"] != "A repost" {
		t.Fatalf("to the person's row: %d %v", code, out)
	}

	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	for _, path := range []string{"/api/people/" + id + "/snooze", "/api/people/" + id + "/unsnooze", "/api/signals/x/to-person"} {
		if code, _ := call(t, reader, "POST", path, map[string]any{}); code != http.StatusForbidden {
			t.Fatalf("a reader: %s = %d", path, code)
		}
	}
}
