package api_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/blobstore"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestCRMOverHTTP(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	pipeline := map[string]any{"name": "Sales", "stages": []any{map[string]any{"name": "Qualified", "probability": 20}, map[string]any{"name": "Lost", "kind": "lost"}}}
	if code, out := call(t, writer, "POST", "/api/crm/pipelines", pipeline); code != http.StatusForbidden || out["code"] != "adminRequired" {
		t.Fatalf("a writer edits no pipeline: %d %v", code, out)
	}
	code, p := call(t, admin, "POST", "/api/crm/pipelines", pipeline)
	if code != http.StatusCreated {
		t.Fatalf("pipeline: %d %v", code, p)
	}
	stages := p["stages"].([]any)
	qualified := stages[0].(map[string]any)["id"].(string)
	_, co := call(t, writer, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	code, deal := call(t, writer, "POST", "/api/crm/deals", map[string]any{"title": "Acme", "company_id": co["id"], "pipeline_id": p["id"],
		"amount": 1000, "currency": "EUR", "next_step": "Call", "next_step_at": "2026-11-30"})
	if code != http.StatusCreated || deal["amount_report"] != 1080.0 || deal["effective_probability"] != 20.0 || deal["stage_id"] != qualified {
		t.Fatalf("deal: %d %v", code, deal)
	}
	id := deal["id"].(string)
	if code, out := call(t, reader, "PATCH", "/api/crm/deals/"+id, map[string]any{"title": "x"}); code != http.StatusForbidden {
		t.Fatalf("a reader edits no deal: %d %v", code, out)
	}
	code, out := call(t, writer, "DELETE", "/api/crm/pipelines/"+p["id"].(string)+"/stages/"+qualified, nil)
	if code != http.StatusForbidden {
		t.Fatalf("a writer deletes no stage: %d %v", code, out)
	}
	code, out = call(t, admin, "DELETE", "/api/crm/pipelines/"+p["id"].(string)+"/stages/"+qualified, nil)
	if code != http.StatusConflict || out["code"] != "stageHasDeals" || !strings.Contains(out["detail"].(string), "1 deal") {
		t.Fatalf("a stage with deals: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/deals/"+id+"/lose", map[string]any{"reason": "Timing"}); code != http.StatusOK || out["status"] != "lost" {
		t.Fatalf("lose: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/crm/deals/"+id+"/reopen", nil); code != http.StatusOK || out["status"] != "open" || out["stage_id"] != qualified {
		t.Fatalf("reopen: %d %v", code, out)
	}
	code, act := call(t, writer, "POST", "/api/crm/activities", map[string]any{"kind": "call", "subject": "Discovery", "due": "2026-12-01", "deal_id": id})
	if code != http.StatusCreated || act["remind_at"] != "2026-12-01T09:00:00Z" || act["owner"] != "kvaps" {
		t.Fatalf("activity: %d %v", code, act)
	}
	if code, out := call(t, writer, "POST", "/api/crm/notes", map[string]any{"body": "hello", "deal_id": id}); code != http.StatusCreated || out["company_id"] != co["id"] {
		t.Fatalf("note: %d %v", code, out)
	}
	req, _ := http.NewRequest("GET", writer.URL+"/api/crm/reminders", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if !strings.Contains(string(body), `"activity_id":"`+act["id"].(string)) || !strings.Contains(string(body), `"kind":"next_step"`) {
		t.Fatalf("reminders: %s", body)
	}
	if code, out := call(t, writer, "POST", "/api/crm/activities/"+act["id"].(string)+"/complete", map[string]any{}); code != http.StatusOK || out["done"] != true {
		t.Fatalf("complete: %d %v", code, out)
	}

	_, st := call(t, reader, "GET", "/api/state", nil)
	crm := st["crm"].(map[string]any)
	deals := crm["deals"].([]any)
	if len(deals) != 1 || crm["counts"].(map[string]any)[id].(map[string]any)["notes"] != 1.0 || crm["layouts"].(map[string]any)["deal"] == nil {
		t.Fatalf("state's crm: %v", crm)
	}
	if lists := crm["config"].(map[string]any)["lists"].(map[string]any); len(lists["lost_reasons"].([]any)) == 0 {
		t.Fatalf("lists: %v", lists)
	}
	var due []any
	for _, g := range st["actions"].([]any) {
		if g.(map[string]any)["kind"] == model.ActionDealDue {
			due = g.(map[string]any)["items"].([]any)
		}
	}
	if len(due) != 1 || due[0].(map[string]any)["deal_id"] != id {
		t.Fatalf("the overdue next step is an action: %v", due)
	}

	if code, out := call(t, writer, "POST", "/api/crm/fields/deal", map[string]any{"label": "Budget", "type": "money"}); code != http.StatusCreated || out["key"] != "budget" {
		t.Fatalf("field: %d %v", code, out)
	}
	if code, out := call(t, writer, "PATCH", "/api/crm/values/deal/"+id, map[string]any{"fields": map[string]any{"budget": "lots"}}); code != http.StatusBadRequest {
		t.Fatalf("a text in a money field: %d %v", code, out)
	}
	if code, out := call(t, writer, "PATCH", "/api/crm/values/deal/"+id, map[string]any{"fields": map[string]any{"budget": 5000}}); code != http.StatusOK || out["fields"].(map[string]any)["budget"] != 5000.0 {
		t.Fatalf("values: %d %v", code, out)
	}
	if code, out := call(t, writer, "PUT", "/api/crm/layouts/deal", map[string]any{"sections": []any{map[string]any{"title": "Money", "fields": []string{"budget"}}}}); code != http.StatusOK {
		t.Fatalf("layout: %d %v", code, out)
	}
	if code, _ := call(t, writer, "PUT", "/api/crm/lists", map[string]any{"lost_reasons": []string{"x"}}); code != http.StatusForbidden {
		t.Fatalf("a writer edits no list: %d", code)
	}

	req, _ = http.NewRequest("GET", reader.URL+"/api/crm/timeline?deal_id="+id, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"kind":"note"`) || !strings.Contains(string(body), `"kind":"activity"`) {
		t.Fatalf("timeline: %d %s", resp.StatusCode, body)
	}
	if code, _ := call(t, reader, "GET", "/api/crm/timeline", nil); code != http.StatusBadRequest {
		t.Fatalf("a timeline of nothing: %d", code)
	}
}

func TestCreateDealOverHTTP(t *testing.T) {
	f := salestest.New(t)
	w := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	_, p := call(t, w, "POST", "/api/crm/pipelines", map[string]any{"name": "Dream 100", "stages": []any{map[string]any{"name": "Meeting booked"}}})
	if code, out := call(t, w, "PUT", "/api/crm/targets", map[string]any{"dream100": map[string]any{"pipeline_id": p["id"]}}); code != http.StatusOK {
		t.Fatalf("targets: %d %v", code, out)
	}
	_, co := call(t, w, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	_, anna := call(t, w, "POST", "/api/people", map[string]any{"name": "Anna", "company_id": co["id"]})
	if code, out := call(t, w, "POST", "/api/companies/"+co["id"].(string)+"/deal", map[string]any{}); code != http.StatusConflict || out["code"] != "notReadyForDeal" {
		t.Fatalf("before a commercial answer: %d %v", code, out)
	}
	call(t, w, "POST", "/api/touches", map[string]any{"kind": "meeting", "person_id": anna["id"]})
	code, out := call(t, w, "POST", "/api/companies/"+co["id"].(string)+"/deal", map[string]any{})
	if code != http.StatusCreated || out["pipeline_id"] != p["id"] || out["primary_person_id"] != anna["id"] {
		t.Fatalf("create deal: %d %v", code, out)
	}
}

func upload(t *testing.T, url string, fields map[string]string, name string, content io.Reader) (int, string) {
	t.Helper()
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		for k, v := range fields {
			_ = mw.WriteField(k, v)
		}
		part, _ := mw.CreateFormFile("file", name)
		_, err := io.Copy(part, content)
		if err == nil {
			err = mw.Close()
		}
		_ = pw.CloseWithError(err)
	}()
	req, _ := http.NewRequest("POST", url+"/api/files", pr)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err.Error()
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func TestFilesOverHTTP(t *testing.T) {
	f := salestest.New(t)
	bs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	w := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	_, co := call(t, w, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	code, body := upload(t, w.URL, map[string]string{"company_id": co["id"].(string)}, "page.html", strings.NewReader("<script>alert(1)</script>"))
	if code != http.StatusCreated || !strings.Contains(body, `"type":"text/html"`) {
		t.Fatalf("upload: %d %s", code, body)
	}
	id := body[strings.Index(body, `"id":"`)+6:]
	id = id[:strings.Index(id, `"`)]
	resp, err := http.Get(w.URL + "/api/files/" + id)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	h := resp.Header
	if string(got) != "<script>alert(1)</script>" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") ||
		!strings.Contains(h.Get("Content-Disposition"), `filename=page.html`) || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("download: %q %v", got, h)
	}
	code, body = upload(t, w.URL, map[string]string{"company_id": co["id"].(string)}, "pic.png", bytes.NewReader([]byte("\x89PNG\r\n\x1a\nxxxx")))
	if code != http.StatusCreated {
		t.Fatalf("png: %d %s", code, body)
	}
	pid := body[strings.Index(body, `"id":"`)+6:]
	pid = pid[:strings.Index(pid, `"`)]
	resp, _ = http.Get(w.URL + "/api/files/" + pid)
	_ = resp.Body.Close()
	if resp.Header.Get("Content-Type") != "image/png" || !strings.HasPrefix(resp.Header.Get("Content-Disposition"), "inline") {
		t.Fatalf("an image shows in place: %v", resp.Header)
	}
	stranger := serve(t, f, service.Visitor{Login: "x"})
	if resp, _ := http.Get(stranger.URL + "/api/files/" + pid); resp.StatusCode != http.StatusForbidden {
		t.Fatalf("a visitor without access: %d", resp.StatusCode)
	}
	if code, body := upload(t, w.URL, map[string]string{"company_id": co["id"].(string)}, "big.bin", io.LimitReader(zeroes{}, service.MaxFileSize+2<<20)); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large: %d %s", code, body)
	}
	if code, _ := upload(t, w.URL, map[string]string{}, "a.txt", strings.NewReader("x")); code != http.StatusBadRequest {
		t.Fatalf("a file on nothing: %d", code)
	}
}

type zeroes struct{}

func (zeroes) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestViewsOverHTTP(t *testing.T) {
	f := salestest.New(t)
	tim := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	kv := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	view := map[string]any{"entity": "deal", "name": "Rotting", "layout": "table", "state": map[string]any{"filters": []any{}}}
	if code, out := call(t, reader, "PUT", "/api/crm/views/rotting", view); code != http.StatusForbidden {
		t.Fatalf("a reader saves no view: %d %v", code, out)
	}
	if code, out := call(t, tim, "PUT", "/api/crm/views/rotting", view); code != http.StatusOK || out["owner"] != "tim" || out["shared"] != false {
		t.Fatalf("put: %d %v", code, out)
	}
	if code, out := call(t, tim, "PUT", "/api/crm/views/other", view); code != http.StatusOK || out["id"] != "other" {
		t.Fatalf("the id comes from the path: %d %v", code, out)
	}
	view["id"] = "elsewhere"
	if code, out := call(t, tim, "PUT", "/api/crm/views/rotting", view); code != http.StatusBadRequest {
		t.Fatalf("an id unlike the path's: %d %v", code, out)
	}
	if code, list := callList(t, kv, "/api/crm/views?entity=deal"); code != http.StatusOK || len(list) != 0 {
		t.Fatalf("another user's personal views: %d %v", code, list)
	}
	if code, list := callList(t, tim, "/api/crm/views?entity=deal"); code != http.StatusOK || len(list) != 2 {
		t.Fatalf("own views: %d %v", code, list)
	}
	if code, out := call(t, kv, "DELETE", "/api/crm/views/rotting", nil); code != http.StatusNotFound {
		t.Fatalf("another user's view is not found: %d %v", code, out)
	}
	if code, _ := call(t, tim, "DELETE", "/api/crm/views/rotting", nil); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
}
