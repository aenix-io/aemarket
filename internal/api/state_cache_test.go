package api_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

// get sends a GET with the headers and returns the status, the headers and
// the body as sent (not decompressed).
func get(t *testing.T, url string, headers map[string]string) (int, http.Header, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Transport{DisableCompression: true}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

func gunzip(t *testing.T, b []byte) []byte {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The state is tagged: the minute's refresh gets 304 while nothing changed,
// the full answer after a write, and gzip when it asks for it.
func TestStateIsTaggedAndCompressed(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	call(t, srv, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})

	code, h, body := get(t, srv.URL+"/api/state", map[string]string{"Accept-Encoding": "gzip"})
	tag := h.Get("ETag")
	if code != http.StatusOK || tag == "" || h.Get("Content-Encoding") != "gzip" {
		t.Fatalf("first state: %d etag=%q encoding=%q", code, tag, h.Get("Content-Encoding"))
	}
	var st map[string]any
	if err := json.Unmarshal(gunzip(t, body), &st); err != nil || st["me"] != "tim" || len(st["companies"].([]any)) != 1 {
		t.Fatalf("the gzip body is the state: %v %v", err, st["companies"])
	}
	if crm, _ := st["crm"].(map[string]any); crm != nil && crm["deals"] != nil {
		t.Fatalf("the state leaves the CRM to /api/crm: %v", crm["deals"])
	}
	if code, _, body := get(t, srv.URL+"/api/state", map[string]string{"If-None-Match": tag}); code != http.StatusNotModified || len(body) != 0 {
		t.Fatalf("nothing changed: %d, %d bytes", code, len(body))
	}
	if code, _, body := get(t, srv.URL+"/api/state", nil); code != http.StatusOK || json.Unmarshal(body, &st) != nil {
		t.Fatalf("a client without gzip gets plain JSON: %d", code)
	}

	call(t, srv, "POST", "/api/companies", map[string]any{"name": "Beta", "segment": "dream100"})
	code, h, _ = get(t, srv.URL+"/api/state", map[string]string{"If-None-Match": tag})
	if code != http.StatusOK || h.Get("ETag") == tag {
		t.Fatalf("after a write the state is new: %d %q", code, h.Get("ETag"))
	}

	// Another visitor's rights are part of the tag.
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	if code, h, _ := get(t, reader.URL+"/api/state", map[string]string{"If-None-Match": tag}); code != http.StatusOK || h.Get("ETag") == tag {
		t.Fatalf("a reader's state is tagged apart: %d", code)
	}
}

func TestMeAndDirectory(t *testing.T) {
	f := salestest.New(t)
	srv := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	_, co := call(t, srv, "POST", "/api/companies", map[string]any{"name": "Acme", "domain": "acme.io", "segment": "dream100"})
	call(t, srv, "POST", "/api/people", map[string]any{"name": "Ada", "title": "CTO", "company_id": co["id"]})

	code, me := call(t, srv, "GET", "/api/me", nil)
	if code != http.StatusOK || me["me"] != "tim" || me["can_admin"] != true || me["can_write"] != true || me["today"] == "" || me["companies"] != nil {
		t.Fatalf("me: %d %v", code, me)
	}
	if set, _ := me["settings"].(map[string]any); me["role"] != "admin" || me["locale"] == "" || set == nil || set["currency"] == nil {
		t.Fatalf("me carries the role, the locale and the settings: %v", me)
	}
	code, h, body := get(t, srv.URL+"/api/directory", nil)
	var dir struct {
		Companies []map[string]any `json:"companies"`
		People    []map[string]any `json:"people"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &dir) != nil || len(dir.Companies) != 1 || dir.Companies[0]["domain"] != "acme.io" ||
		len(dir.People) != 1 || dir.People[0]["title"] != "CTO" || dir.People[0]["company_id"] != co["id"] {
		t.Fatalf("directory: %d %s", code, body)
	}
	if code, _, _ := get(t, srv.URL+"/api/directory", map[string]string{"If-None-Match": h.Get("ETag")}); code != http.StatusNotModified {
		t.Fatalf("directory unchanged: %d", code)
	}
	// A reviewer reaches /me and /state, and sees neither the settings
	// nor the data.
	rev := serve(t, f, service.Visitor{Login: "r", Reviewer: true})
	if code, out := call(t, rev, "GET", "/api/me", nil); code != http.StatusOK || out["role"] != "reviewer" || out["settings"] != nil || out["can_write"] != false {
		t.Fatalf("me of a reviewer: %d %v", code, out)
	}
	if code, out := call(t, rev, "GET", "/api/state", nil); code != http.StatusOK || out["role"] != "reviewer" || len(asList(out["companies"])) != 0 {
		t.Fatalf("state of a reviewer: %d %v", code, out)
	}
	if code, _ := call(t, rev, "GET", "/api/directory", nil); code != http.StatusForbidden {
		t.Fatalf("directory of a reviewer: %d", code)
	}
	stranger := serve(t, f, service.Visitor{Login: "x"})
	if code, out := call(t, stranger, "GET", "/api/me", nil); code != http.StatusForbidden || out["code"] != "noSalesAccess" {
		t.Fatalf("me without a seat: %d %v", code, out)
	}
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}
