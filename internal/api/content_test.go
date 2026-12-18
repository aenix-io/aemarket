package api_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestContentOverHTTP(t *testing.T) {
	f := salestest.New(t)
	bs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	w := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	ro := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	if code, _ := call(t, ro, "POST", "/api/content/articles", map[string]any{"title": "x"}); code != http.StatusForbidden {
		t.Fatalf("a reader writes no article: %d", code)
	}
	code, a := call(t, w, "POST", "/api/content/articles", map[string]any{"title": "Hello", "lang": "en", "project": "dream100"})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, a)
	}
	id := a["id"].(string)
	texts := a["texts"].(map[string]any)
	base := texts["en"].(map[string]any)["hash"].(string)
	code, r := call(t, w, "PUT", "/api/content/articles/"+id+"/texts/en", map[string]any{"text": "# Hello\n\nBody.\n", "base": base})
	if code != http.StatusOK || r["changed"] != true {
		t.Fatalf("save: %d %v", code, r)
	}
	if code, r := call(t, w, "PUT", "/api/content/articles/"+id+"/texts/en", map[string]any{"text": "other", "base": base}); code != http.StatusConflict || r["code"] != "textChanged" {
		t.Fatalf("stale save: %d %v", code, r)
	}
	code, list := callList(t, ro, "/api/content/articles?project=dream100")
	if code != http.StatusOK || len(list) != 1 {
		t.Fatalf("list: %d %v", code, list)
	}
	code, hist := callList(t, ro, "/api/content/articles/"+id+"/texts/en/history")
	if code != http.StatusOK || len(hist) != 2 {
		t.Fatalf("history: %d %v", code, hist)
	}
	commit := hist[1].(map[string]any)["commit"].(string)
	if code, v := call(t, ro, "GET", "/api/content/articles/"+id+"/texts/en/history/"+commit, nil); code != http.StatusOK || v["text"] != "# Hello\n" {
		t.Fatalf("old version: %d %v", code, v)
	}
	code, c := call(t, w, "POST", "/api/content/articles/"+id+"/comments", map[string]any{"lang": "en", "quote": "Body", "text": "longer"})
	if code != http.StatusCreated {
		t.Fatalf("comment: %d %v", code, c)
	}
	code, task := call(t, w, "POST", "/api/content/articles/"+id+"/tasks", map[string]any{"kind": "comments"})
	if code != http.StatusCreated || task["status"] != "queued" {
		t.Fatalf("task: %d %v", code, task)
	}
	tid := task["id"].(string)
	if code, q := callList(t, ro, "/api/content/tasks?status=queued"); code != http.StatusOK || len(q) != 1 {
		t.Fatalf("queue: %d %v", code, q)
	}
	if code, tv := call(t, ro, "GET", "/api/content/tasks/"+tid, nil); code != http.StatusOK || tv["body"] == "" {
		t.Fatalf("one task: %d %v", code, tv)
	}
	if code, tv := call(t, w, "POST", "/api/content/tasks/"+tid+"/take", map[string]any{"session": "s1", "via": "dashboard"}); code != http.StatusOK || tv["status"] != "taken" {
		t.Fatalf("take: %d %v", code, tv)
	}
	if code, tv := call(t, w, "POST", "/api/content/tasks/"+tid+"/take", map[string]any{"session": "s2"}); code != http.StatusConflict || tv["code"] != "taskTaken" {
		t.Fatalf("take twice: %d %v", code, tv)
	}
	if code, v := call(t, ro, "GET", "/api/content/articles/"+id+"?text=0", nil); code != http.StatusOK || v["stage"] != "agent" || v["task"].(map[string]any)["session"] != "s1" {
		t.Fatalf("who has it: %d %v", code, v)
	}
	if code, r := call(t, w, "POST", "/api/content/articles/"+id+"/resolve", map[string]any{"ids": []string{c["id"].(string)}, "note": "done"}); code != http.StatusOK || r["resolved"] != 1.0 {
		t.Fatalf("resolve: %d %v", code, r)
	}
	if code, tv := call(t, w, "POST", "/api/content/tasks/"+tid+"/done", map[string]any{"note": "ok"}); code != http.StatusOK || tv["status"] != "done" {
		t.Fatalf("done: %d %v", code, tv)
	}

	// a picture: upload, read, describe
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "shot.png")
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	_, _ = fw.Write(png)
	_ = mw.WriteField("alt", "a screenshot")
	_ = mw.Close()
	req, _ := http.NewRequest("POST", w.URL+"/api/content/articles/"+id+"/images", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload: %d", resp.StatusCode)
	}
	resp, err = http.Get(ro.URL + "/api/content/articles/" + id + "/images/img/01.png")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !bytes.Equal(got, png) || resp.Header.Get("Content-Type") != "image/png" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("picture: %d %q", resp.StatusCode, resp.Header)
	}
	if code, im := call(t, w, "PATCH", "/api/content/articles/"+id+"/images/img/01.png", map[string]any{"alt": "new"}); code != http.StatusOK || im["alt"] != "new" {
		t.Fatalf("alt: %d %v", code, im)
	}
	// a shared picture one folder up is addressed by ?name=
	body.Reset()
	mw = multipart.NewWriter(&body)
	fw, _ = mw.CreateFormFile("file", "x.png")
	_, _ = fw.Write(png)
	_ = mw.WriteField("name", "../img/x.png")
	_ = mw.Close()
	req, _ = http.NewRequest("POST", w.URL+"/api/content/articles/"+id+"/images", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if resp, err = http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("upload up: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	if code, im := call(t, w, "PATCH", "/api/content/articles/"+id+"/image?name=..%2Fimg%2Fx.png", map[string]any{"alt": "up"}); code != http.StatusOK || im["alt"] != "up" {
		t.Fatalf("alt by query: %d %v", code, im)
	}
	if resp, err = http.Get(ro.URL + "/api/content/articles/" + id + "/image?name=..%2Fimg%2Fx.png"); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("picture by query: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	if code, v := call(t, w, "POST", "/api/content/articles/"+id+"/publications", map[string]any{"destination": "devto", "url": "https://dev.to/x"}); code != http.StatusOK || v["stage"] != "published" {
		t.Fatalf("publication: %d %v", code, v)
	}
	if code, v := call(t, w, "PATCH", "/api/content/articles/"+id, map[string]any{"title": "Renamed"}); code != http.StatusOK || v["title"] != "Renamed" {
		t.Fatalf("patch: %d %v", code, v)
	}
	if code, _ := call(t, w, "DELETE", "/api/content/articles/"+id, nil); code != http.StatusNoContent && code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := call(t, ro, "GET", "/api/content/articles/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("deleted: %d", code)
	}
	// the older content pieces keep their routes
	if code, _ := callList(t, ro, "/api/content"); code != http.StatusOK {
		t.Fatalf("GET /api/content: %d", code)
	}
}
