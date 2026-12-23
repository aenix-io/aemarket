package service_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// k8sFork is a bare fork of kubernetes/website and a work tree that plays
// the upstream editors.
type k8sFork struct {
	t          *testing.T
	git        string
	fork, work string
	url        string
}

func newK8sFork(t *testing.T) *k8sFork {
	t.Helper()
	g, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	f := &k8sFork{t: t, git: g, fork: filepath.Join(root, "fork.git"), work: filepath.Join(root, "work")}
	f.run("", "init", "-q", "--bare", "--initial-branch=main", f.fork)
	f.run("", "init", "-q", "--initial-branch=main", f.work)
	// A history deeper than the cache's shallow fetch.
	for i, p := range []string{"README.md", "content/en/docs/home.md", "content/en/blog/_posts/2026/older-post.md"} {
		f.write(p, "---\ntitle: \"Page\"\n---\n")
		f.run(f.work, "add", "-A")
		f.run(f.work, "commit", "-q", "-m", "Commit "+string(rune('1'+i)))
	}
	f.run(f.work, "remote", "add", "origin", f.fork)
	f.run(f.work, "push", "-q", "origin", "main")
	f.run("", "-C", f.fork, "config", "http.receivepack", "true")
	// Served over smart HTTP, as GitHub serves it: the server's own file
	// transport is go-git's in-process one, which has no shallow fetch.
	srv := httptest.NewServer(&cgi.Handler{Path: g, Args: []string{"http-backend"},
		Env: []string{"GIT_PROJECT_ROOT=" + root, "GIT_HTTP_EXPORT_ALL=1", "GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=safe.directory", "GIT_CONFIG_VALUE_0=*"}})
	t.Cleanup(srv.Close)
	f.url = srv.URL + "/fork.git"
	return f
}

func (f *k8sFork) run(dir string, args ...string) string {
	f.t.Helper()
	full := append([]string{"-c", "safe.directory=*", "-c", "user.name=Editor", "-c", "user.email=editor@example.com"}, args...)
	if dir != "" {
		full = append([]string{"-C", dir}, full...)
	}
	out, err := exec.Command(f.git, full...).CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *k8sFork) write(p, s string) {
	f.t.Helper()
	full := filepath.Join(f.work, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

// merge lands a branch of the fork on main, as the editors do upstream.
func (f *k8sFork) merge(branch string) {
	f.run(f.work, "fetch", "-q", "origin", branch)
	f.run(f.work, "merge", "-q", "--no-edit", "FETCH_HEAD")
	f.run(f.work, "push", "-q", "origin", "main")
}

// k8sGitHub fakes the GitHub API of the account check, the fork sync and
// the pull requests.
type k8sGitHub struct {
	mu     sync.Mutex
	opened []map[string]any
	srv    *httptest.Server
}

func newK8sGitHub(t *testing.T) *k8sGitHub {
	g := &k8sGitHub{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		if !strings.HasSuffix(r.Header.Get("Authorization"), " tok") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/user":
			_, _ = w.Write([]byte(`{"id":1,"login":"tym83","name":"Timur Tukaev"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/tym83/website":
			_, _ = w.Write([]byte(`{"full_name":"tym83/website","permissions":{"push":true}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/tym83/website/merge-upstream":
			_, _ = w.Write([]byte(`{"message":"ok"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/kubernetes/website/pulls":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/kubernetes/website/pulls":
			var pr map[string]any
			_ = json.NewDecoder(r.Body).Decode(&pr)
			g.opened = append(g.opened, pr)
			n := 100 + len(g.opened)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{"number": n, "html_url": "https://github.com/kubernetes/website/pull/" + strings.Repeat("1", len(g.opened))})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

const k8sArticle = `Stateful applications on Kubernetes fail in ways that are easy to miss in testing.
This post walks through three problems we met while running databases in production clusters.

## Why volume binding matters

The [StorageClass](https://kubernetes.io/docs/concepts/storage/storage-classes/) decides when a volume is bound.

![Pods and volumes across zones](img/zones.png)

Running databases this way needs care with quorum, which the etcd documentation explains well.
`

// TestK8sBlogSubmissionHoldsTheArticle walks the Kubernetes blog through
// the publisher: the preview, the approval, the submission PR from the
// owner's own commit message, the hold on the article's full-text posts,
// the schedule PR, and the hold lifted once the post is out, with its
// address as the other posts' canonical link.
func TestK8sBlogSubmissionHoldsTheArticle(t *testing.T) {
	fork := newK8sFork(t)
	gh := newK8sGitHub(t)
	pf := newPublish(t, pub.DestDevTo)
	svc := pf.Svc
	svc.Publish.K8s = service.K8sDeps{CacheDir: filepath.Join(t.TempDir(), "k8s-fork"), GitHubAPI: gh.srv.URL,
		GitURL: func(string) string { return fork.url }}
	svc.Publish.Registry.Add(service.NewK8sBlog(svc), pub.DestK8sBlog)
	k8sSettings(t, svc)

	k8sAcct := salestest.Must[service.AccountView](t)(svc.ConnectToken(context.Background(), "tim", pub.DestK8sBlog, map[string]string{"token": "tok"}))
	if k8sAcct.Handle != "@tym83" {
		t.Fatalf("account %+v", k8sAcct)
	}
	sha, _, err := svc.Files.Put(bytes.NewReader([]byte("\x89PNG\r\n\x1a\nnot really")), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	ds, title := string(pub.DestK8sBlog), "Running stateful workloads with fewer surprises"
	parts := []pub.Part{{Text: k8sArticle, Media: []pub.Media{{SHA: sha, Name: "img/zones.png", Type: "image/png", Alt: "Pods and volumes across zones"}}}}
	kv := salestest.Must[service.VariantView](t)(svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &k8sAcct.ID,
		ArticleID: salestest.Str("a1"), Title: &title, Parts: &parts}))

	// Without the owner's commit message the panel blocks the submission.
	pv := salestest.Must[service.K8sPreviewView](t)(svc.K8sPreview(context.Background(), kv.ID))
	if !pv.Preview.Blocked || pv.Preview.CommitMessage != "" || !strings.Contains(strings.Join(pv.Preview.Tree, " "), "zones.png") {
		t.Fatalf("preview without a message: %+v", pv.Preview)
	}
	if pv.Preview.PRFindings == nil || pv.Preview.CommitFindings == nil || pv.Preview.Findings == nil {
		t.Fatalf("the panel's lists are never null: %+v", pv.Preview)
	}
	if _, err := svc.ApproveVariant("tim", kv.ID, kv.Hash); err == nil {
		t.Fatalf("approved without a commit message: %v", err)
	}
	fields := map[string]string{"commit_message": "Add blog post on stateful workloads"}
	kv = salestest.Must[service.VariantView](t)(svc.UpdateVariant("tim", kv.ID, service.VariantInput{Fields: &fields}))
	pv = salestest.Must[service.K8sPreviewView](t)(svc.K8sPreview(context.Background(), kv.ID))
	if pv.Preview.Blocked {
		t.Fatalf("preview: %+v %+v %+v", pv.Preview.Findings, pv.Preview.CommitFindings, pv.Preview.PRFindings)
	}

	// A dev.to copy of the article and a short announcement.
	dev := salestest.Must[service.AccountView](t)(svc.ConnectToken(context.Background(), "tim", pub.DestDevTo, map[string]string{"api_key": "k"}))
	devDest := string(pub.DestDevTo)
	full := []pub.Part{{Text: k8sArticle}}
	copyV := salestest.Must[service.VariantView](t)(svc.CreateVariant("tim", service.VariantInput{Destination: &devDest, AccountID: &dev.ID,
		ArticleID: salestest.Str("a1"), Title: &title, Parts: &full}))

	salestest.Must[service.VariantView](t)(svc.ApproveVariant("tim", kv.ID, kv.Hash))
	if r := pf.tick(t); r.Published != 1 {
		t.Fatalf("tick %+v %+v", r, pf.variant(t, kv.ID).Result)
	}
	got := pf.variant(t, kv.ID)
	if got.Status != pub.StatusPublished || got.Result.URL == "" || len(gh.opened) != 1 {
		t.Fatalf("submission: %+v %+v", got.Status, got.Result)
	}
	if msg := fork.run("", "-C", fork.fork, "log", "-1", "--format=%B", got.Result.Steps["branch"]); msg != "Add blog post on stateful workloads" {
		t.Fatalf("commit message %q", msg)
	}
	if body, _ := gh.opened[0]["body"].(string); !strings.Contains(body, "AI") {
		t.Fatalf("the PR body discloses the AI help: %q", body)
	}

	// The full copy is held while the submission is pending.
	held := pf.variant(t, copyV.ID)
	if !hasCheck(held.Checks, "k8s_hold") {
		t.Fatalf("the copy is held: %+v", held.Checks)
	}
	if _, err := svc.ApproveVariant("tim", copyV.ID, held.Hash); err == nil {
		t.Fatal("a held copy is not approved")
	}

	// The editors merge the draft; the owner schedules it.
	fork.merge(got.Result.Steps["branch"])
	sched := map[string]string{"kind": "schedule", "date": "2026-12-08 09:00", "commit_message": "Schedule the stateful workloads post"}
	sv := salestest.Must[service.VariantView](t)(svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &k8sAcct.ID,
		ArticleID: salestest.Str("a1"), Title: &title, Parts: &parts, Fields: &sched}))
	salestest.Must[service.VariantView](t)(svc.ApproveVariant("tim", sv.ID, sv.Hash))
	if r := pf.tick(t); r.Published != 1 {
		t.Fatalf("schedule tick %+v %+v", r, pf.variant(t, sv.ID).Result)
	}
	sg := pf.variant(t, sv.ID)
	canonical := sg.Result.Steps["canonical_url"]
	if !strings.HasPrefix(canonical, "https://kubernetes.io/blog/2026/12/08/") || len(gh.opened) != 2 {
		t.Fatalf("schedule: %+v", sg.Result)
	}
	if body, _ := gh.opened[1]["body"].(string); !strings.Contains(body, got.Result.URL) {
		t.Fatalf("the schedule PR cites the submission: %q", body)
	}

	// Before the date nothing changes; after it, with the schedule merged,
	// the hold lifts and the copy goes out with the canonical link.
	pf.tick(t)
	if !hasCheck(pf.variant(t, copyV.ID).Checks, "k8s_hold") {
		t.Fatal("still held before the date")
	}
	// The hourly looks at the blog commit nothing while it is not out.
	*pf.now = time.Date(2026, 12, 9, 6, 0, 0, 0, time.UTC)
	pf.tick(t)
	before := commits(t, pf.Store)
	for range 3 {
		*pf.now = pf.now.Add(61 * time.Minute)
		pf.tick(t)
	}
	if n := commits(t, pf.Store); n != before {
		t.Fatalf("%d commits of checks that found nothing", n-before)
	}
	fork.merge(sg.Result.Steps["branch"])
	*pf.now = time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	pf.tick(t)
	free := pf.variant(t, copyV.ID)
	if hasCheck(free.Checks, "k8s_hold") {
		t.Fatalf("the hold lifts: %+v %+v", free.Checks, pf.variant(t, sv.ID).Result.Steps)
	}
	salestest.Must[service.VariantView](t)(svc.ApproveVariant("tim", copyV.ID, free.Hash))
	pf.tick(t)
	out := pf.variant(t, copyV.ID)
	if out.Status != pub.StatusPublished || pf.conn.fields[len(pf.conn.fields)-1]["canonical_url"] != canonical || out.Field("canonical_url") != "" || !out.Approved() {
		t.Fatalf("the copy: %+v %v", out.Variant, pf.conn.fields)
	}
}

func k8sSettings(t *testing.T, svc *service.Service) {
	t.Helper()
	st := svc.Settings()
	st.K8sBlog = model.K8sBlogSettings{Authors: []model.K8sBlogAuthor{{Name: "Timur Tukaev", GitHub: "tym83", Affiliation: "Ænix"}},
		GitName: "Timur Tukaev", GitEmail: "timur@example.com", CLAEmail: "timur@example.com", Products: []string{"Cozystack"}}
	salestest.Must[model.Settings](t)(svc.UpdateSettings("tim", st))
}

func hasCheck(cs []pub.Check, code string) bool {
	for _, c := range cs {
		if c.Code == code {
			return true
		}
	}
	return false
}

// TestK8sBlogRefusesWithoutSetup: a server without the fork's cache
// fails the post with a reason, and the owner can still record the post's
// kubernetes.io address by hand.
func TestK8sBlogRefusesWithoutSetup(t *testing.T) {
	pf := newPublish(t, pub.DestDevTo)
	svc := pf.Svc
	gh := newK8sGitHub(t)
	svc.Publish.K8s = service.K8sDeps{GitHubAPI: gh.srv.URL}
	k8sSettings(t, svc)
	svc.Publish.Registry.Add(service.NewK8sBlog(svc), pub.DestK8sBlog)
	acct := salestest.Must[service.AccountView](t)(svc.ConnectToken(context.Background(), "tim", pub.DestK8sBlog, map[string]string{"token": "tok"}))
	ds, title := string(pub.DestK8sBlog), "Running stateful workloads with fewer surprises"
	parts := []pub.Part{{Text: strings.Replace(k8sArticle, "![Pods and volumes across zones](img/zones.png)\n", "", 1)}}
	fields := map[string]string{"commit_message": "Add blog post on stateful workloads"}
	v := salestest.Must[service.VariantView](t)(svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &acct.ID,
		ArticleID: salestest.Str("a1"), Title: &title, Parts: &parts, Fields: &fields}))
	salestest.Must[service.VariantView](t)(svc.ApproveVariant("tim", v.ID, v.Hash))
	pf.tick(t)
	got := pf.variant(t, v.ID)
	if got.Status != pub.StatusFailed || !strings.Contains(got.Result.Error, "cache folder") {
		t.Fatalf("%+v", got.Result)
	}
	// The owner opened the PR by hand and pastes the post once it is out.
	marked := salestest.Must[service.VariantView](t)(svc.MarkPublished("tim", v.ID, "https://kubernetes.io/blog/2026/12/08/x/"))
	if marked.Status != pub.StatusPublished {
		t.Fatal(marked.Status)
	}
	if _, err := svc.MarkPublished("tim", v.ID, "https://kubernetes.io/blog/2026/12/08/y/"); err != nil {
		t.Fatalf("the open PR's variant takes the post's address: %v", err)
	}
}
