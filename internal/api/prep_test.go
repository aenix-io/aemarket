package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestHTTPPrepRoutes(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "leo", CanRead: true, CanWrite: true})
	_, co := call(t, srv, "POST", "/api/companies", map[string]any{"name": "Acme"})
	_, p := call(t, srv, "POST", "/api/people", map[string]any{"name": "Anna", "company_id": co["id"]})
	id := p["id"].(string)

	code, out := call(t, srv, "PUT", "/api/people/"+id+"/post", map[string]any{"url": "https://li/p/1", "about": "On GPUs"})
	if code != http.StatusOK || out["post"].(map[string]any)["about"] != "On GPUs" {
		t.Fatalf("post: %d %v", code, out)
	}
	if code, _ := call(t, srv, "PUT", "/api/people/"+id+"/post", map[string]any{"url": "nope"}); code != http.StatusBadRequest {
		t.Fatalf("a bad url: %d", code)
	}
	if code, out = call(t, srv, "DELETE", "/api/people/"+id+"/post", nil); code != http.StatusOK || out["post"] != nil {
		t.Fatalf("clear: %d %v", code, out)
	}

	code, out = call(t, srv, "POST", "/api/prepare", map[string]any{"for": "tym83", "items": []map[string]any{{"kind": "person", "id": id}, {"kind": "company", "id": co["id"]}}})
	if code != http.StatusOK || len(out["prepared"].([]any)) != 2 {
		t.Fatalf("prepare: %d %v", code, out)
	}
	if code, out = call(t, srv, "DELETE", "/api/prepare", map[string]any{"items": []map[string]any{{"kind": "person", "id": id}}}); code != http.StatusOK {
		t.Fatalf("unprepare: %d %v", code, out)
	}

	code, out = call(t, srv, "POST", "/api/people/"+id+"/exclude", map[string]any{"reason": "duplicate", "note": "twice"})
	if code != http.StatusOK || out["excluded"].(map[string]any)["by"] != "leo" {
		t.Fatalf("exclude: %d %v", code, out)
	}
	_, state := call(t, srv, "GET", "/api/state", nil)
	if len(state["people"].([]any)) != 0 || len(state["excluded_people"].([]any)) != 1 {
		t.Fatalf("state: people %v excluded %v", state["people"], state["excluded_people"])
	}
	if code, out = call(t, srv, "POST", "/api/people/"+id+"/restore", nil); code != http.StatusOK || out["excluded"] != nil {
		t.Fatalf("restore: %d %v", code, out)
	}

	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	for _, r := range []struct{ method, path string }{{"POST", "/api/people/" + id + "/exclude"}, {"POST", "/api/people/" + id + "/restore"}, {"PUT", "/api/people/" + id + "/post"}, {"DELETE", "/api/people/" + id + "/post"}, {"POST", "/api/prepare"}, {"DELETE", "/api/prepare"}} {
		if code, _ := call(t, reader, r.method, r.path, map[string]any{}); code != http.StatusForbidden {
			t.Fatalf("a reader: %s %s = %d", r.method, r.path, code)
		}
	}
}
