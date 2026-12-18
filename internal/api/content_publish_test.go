package api_test

import (
	"bytes"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

func TestHTTPPublishing(t *testing.T) {
	f := salestest.New(t)
	files, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = files
	f.Svc.Publish = service.PublishDeps{Registry: content.NewRegistry(), Secrets: &content.FileSecrets{Path: filepath.Join(t.TempDir(), "s.json")},
		Media: content.BlobMedia{Files: files}}
	ed := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	ro := serve(t, f, service.Visitor{Login: "ro", CanRead: true})

	if code, out := call(t, ro, "GET", "/api/content/destinations", nil); code != 200 || len(out["destinations"].([]any)) < 19 || out["rules"] == nil {
		t.Fatalf("destinations %d %v", code, out)
	}
	if code, _ := call(t, ro, "POST", "/api/content/variants", map[string]any{"destination": "hn"}); code != http.StatusForbidden {
		t.Fatalf("a reader drafts nothing: %d", code)
	}
	code, v := call(t, ed, "POST", "/api/content/variants", map[string]any{"destination": "hn", "fields": map[string]string{"title": "Cozystack on Raspberry Pi", "url": "https://aenix.io/blog/pi/"}})
	if code != http.StatusCreated || v["status"] != "draft" || v["hash"] == "" {
		t.Fatalf("create %d %v", code, v)
	}
	id := v["id"].(string)
	if code, out := call(t, ed, "POST", "/api/content/variants/"+id+"/approve", map[string]any{"hash": "nope"}); code != http.StatusConflict || out["code"] != "hashChanged" {
		t.Fatalf("approve with a stale hash %d %v", code, out)
	}
	if code, out := call(t, ed, "POST", "/api/content/variants/"+id+"/approve", map[string]any{"hash": v["hash"]}); code != 200 || out["status"] != "approved" {
		t.Fatalf("approve %d %v", code, out)
	}
	if code, out := call(t, ed, "PATCH", "/api/content/variants/"+id, map[string]any{"fields": map[string]string{"title": "Cozystack on three Raspberry Pis", "url": "https://aenix.io/blog/pi/"}}); code != 200 || out["status"] != "needs_approval" {
		t.Fatalf("an edit drops the approval %d %v", code, out)
	}
	if code, out := call(t, ro, "GET", "/api/content/variants/"+id+"/k8s_preview", nil); code != http.StatusUnprocessableEntity || out["code"] != "notK8sBlog" {
		t.Fatalf("a Hacker News post has no Kubernetes panel %d %v", code, out)
	}
	if code, _ := call(t, ed, "POST", "/api/content/variants/"+id+"/frobnicate", nil); code != http.StatusNotFound {
		t.Fatalf("unknown action %d", code)
	}
	if code, out := call(t, ed, "GET", "/api/content/calendar?from=2026-12-01&to=2026-12-07", nil); code != 200 || len(out["days"].([]any)) != 7 {
		t.Fatalf("calendar %d %v", code, out)
	}
	if code, out := call(t, ed, "GET", "/api/content/variants?destination=hn", nil); code != 200 || len(out["variants"].([]any)) != 1 {
		t.Fatalf("list %d %v", code, out)
	}
	// Accounts are for admins.
	if code, _ := call(t, ed, "POST", "/api/content/accounts/token/telegram", map[string]any{"values": map[string]string{}}); code != http.StatusForbidden {
		t.Fatalf("an editor connects nothing: %d", code)
	}

	// A resumable upload in two chunks.
	data := []byte(strings.Repeat("0123456789", 100))
	code, up := call(t, ed, "POST", "/api/content/uploads", map[string]any{"name": "notes.txt", "size": len(data)})
	if code != http.StatusCreated {
		t.Fatalf("start %d %v", code, up)
	}
	uid := up["id"].(string)
	put := func(a, b int) int {
		req, _ := http.NewRequest("PUT", ed.URL+"/api/content/uploads/"+uid, bytes.NewReader(data[a:b+1]))
		req.Header.Set("Content-Range", "bytes "+strconv.Itoa(a)+"-"+strconv.Itoa(b)+"/"+strconv.Itoa(len(data)))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if c := put(0, 599); c != 200 {
		t.Fatalf("chunk 1 %d", c)
	}
	if code, st := call(t, ed, "GET", "/api/content/uploads/"+uid, nil); code != 200 || st["offset"] != 600.0 {
		t.Fatalf("offset %d %v", code, st)
	}
	if c := put(600, 999); c != 200 {
		t.Fatalf("chunk 2 %d", c)
	}
	code, m := call(t, ed, "POST", "/api/content/uploads/"+uid+"/finish", nil)
	if code != 200 || m["size"] != 1000.0 {
		t.Fatalf("finish %d %v", code, m)
	}
	resp, err := http.Get(ro.URL + "/api/content/media/" + m["sha"].(string))
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("media %v %v", resp, err)
	}
	_ = resp.Body.Close()
}

// TestHTTPWriteThePosts: with the article hooks wired, "Write the posts"
// queues a variants task on the article.
func TestHTTPWriteThePosts(t *testing.T) {
	f := salestest.New(t)
	files, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = files
	f.Svc.Publish = service.PublishDeps{Registry: content.NewRegistry(), Secrets: &content.FileSecrets{Path: filepath.Join(t.TempDir(), "s.json")},
		Media: content.BlobMedia{Files: files}}
	ed := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	code, a := call(t, ed, "POST", "/api/content/articles", map[string]any{"title": "Cloud on Pi", "lang": "en"})
	if code != http.StatusCreated {
		t.Fatalf("article %d %v", code, a)
	}
	aid := a["id"].(string)
	code, v := call(t, ed, "POST", "/api/content/variants", map[string]any{"destination": "hn", "article_id": aid, "lang": "en"})
	if code != http.StatusCreated {
		t.Fatalf("variant %d %v", code, v)
	}
	body := map[string]any{"article_id": aid, "variant_ids": []string{v["id"].(string)}}
	if code, out := call(t, ed, "POST", "/api/content/variants/write", body); code != http.StatusPreconditionFailed || out["code"] != "tasksOff" {
		t.Fatalf("without the hooks %d %v", code, out)
	}
	f.Svc.Publish.Articles = f.Svc.ArticleHooks()
	code, out := call(t, ed, "POST", "/api/content/variants/write", body)
	if code != http.StatusCreated || out["hook"] != true || out["task_id"] == "" {
		t.Fatalf("write %d %v", code, out)
	}
	code, task := call(t, ed, "GET", "/api/content/tasks/"+out["task_id"].(string), nil)
	if code != 200 || task["kind"] != "variants" || task["status"] != "queued" || !strings.Contains(task["body"].(string), "Hacker News") {
		t.Fatalf("task %d %v", code, task)
	}
}
