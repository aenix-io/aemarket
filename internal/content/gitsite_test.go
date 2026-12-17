package content

import (
	"context"
	"encoding/json"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// gsRepo is a bare repository with a main branch, served by the file
// transport in place of github.com.
func gsRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	bare := filepath.Join(dir, "remote.git")
	work := filepath.Join(dir, "work")
	run := func(d string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = append(cmd.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(dir, "init", "-q", "--bare", "-b", "main", bare)
	run(dir, "init", "-q", "-b", "main", work)
	for _, msg := range []string{"one", "two"} {
		run(work, "commit", "-q", "--allow-empty", "-m", msg)
	}
	run(work, "push", "-q", bare, "main")
	return bare
}

func gsGit(t *testing.T, bare string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = bare
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

type gsGitHub struct {
	mu       sync.Mutex
	merged   bool
	closed   bool
	checks   string // "pending", "green", "failed"
	prExists bool
}

func gsFake(t *testing.T, st *gsGitHub, upstream, fork string) *fcFake {
	return newFC(t, func(w http.ResponseWriter, r *http.Request, body []byte) {
		st.mu.Lock()
		defer st.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer gh-token-1" {
			fcJSON(w, 401, map[string]string{"message": "Bad credentials"})
			return
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/user":
			fcJSON(w, 200, map[string]any{"id": 1001, "login": "tym83", "name": "Timur Tukaev"})
		case r.Method == "GET" && (r.URL.Path == "/repos/"+upstream || r.URL.Path == "/repos/"+fork):
			fcJSON(w, 200, map[string]any{"full_name": strings.TrimPrefix(r.URL.Path, "/repos/"), "permissions": map[string]bool{"push": true}})
		case r.Method == "POST" && r.URL.Path == "/repos/"+fork+"/merge-upstream":
			fcJSON(w, 200, map[string]string{"merge_type": "none"})
		case r.Method == "POST" && r.URL.Path == "/repos/"+upstream+"/pulls":
			if st.prExists {
				fcJSON(w, 422, map[string]any{"message": "Validation Failed", "errors": []any{map[string]string{"message": "A pull request already exists for tym83:blog/x."}}})
				return
			}
			fcJSON(w, 201, map[string]any{"number": 12, "html_url": "https://github.com/" + upstream + "/pull/12", "state": "open"})
		case r.Method == "GET" && r.URL.Path == "/repos/"+upstream+"/pulls":
			fcJSON(w, 200, []any{map[string]any{"number": 12, "html_url": "https://github.com/" + upstream + "/pull/12", "state": "open"}})
		case r.Method == "GET" && r.URL.Path == "/repos/"+upstream+"/pulls/12":
			state := "open"
			if st.closed || st.merged {
				state = "closed"
			}
			fcJSON(w, 200, map[string]any{"number": 12, "state": state, "merged": st.merged, "head": map[string]string{"sha": "abc123"}})
		case r.Method == "GET" && r.URL.Path == "/repos/"+upstream+"/commits/abc123/check-runs":
			runs := []any{map[string]string{"name": "build", "status": "completed", "conclusion": "success"}}
			switch st.checks {
			case "pending":
				runs = append(runs, map[string]any{"name": "hugo", "status": "in_progress", "conclusion": nil})
			case "failed":
				runs = append(runs, map[string]string{"name": "content-rules", "status": "completed", "conclusion": "failure"})
			}
			fcJSON(w, 200, map[string]any{"total_count": len(runs), "check_runs": runs})
		case r.Method == "GET" && r.URL.Path == "/repos/"+upstream+"/commits/abc123/status":
			fcJSON(w, 200, map[string]any{"state": "success", "statuses": []any{map[string]string{"context": "netlify/deploy-preview", "state": "success"}}})
		case r.Method == "PUT" && r.URL.Path == "/repos/"+upstream+"/pulls/12/merge":
			st.merged = true
			fcJSON(w, 200, map[string]any{"merged": true, "message": "Pull Request successfully merged"})
		default:
			fcJSON(w, 404, map[string]string{"message": "Not Found"})
		}
	})
}

func gsVariant(dest model.Destination) model.Variant {
	return model.Variant{ID: "v1", Destination: dest, Title: "Cozystack on Raspberry Pi",
		Fields: map[string]string{"date": "2026-12-17", "description": "How it runs", "pr_title": "feat(blog): Cozystack on Raspberry Pi", "pr_body": "## Summary\n\nA post."},
		Parts: []model.Part{{Text: "# Cozystack on Raspberry Pi\n\nIntro.\n\n![Three boards](img/01.png)\n",
			Media: []model.Media{{SHA: "pic", Name: "img/01.png", Type: "image/png"}}}}}
}

func TestGitSiteAenixFlow(t *testing.T) {
	bare := gsRepo(t)
	st := &gsGitHub{checks: "pending"}
	f := gsFake(t, st, "aenix-io/aenix.io", "aenix-io/aenix.io")
	cfg := AenixBlogConfig()
	cfg.API, cfg.Now = f.srv.URL, fcClock
	cfg.GitURL = func(repo string) string {
		if repo != "aenix-io/aenix.io" {
			t.Fatalf("clone of %s", repo)
		}
		return "file://" + bare
	}
	g := NewGitSite(cfg)
	ctx := context.Background()
	cr, id, err := g.Connect(ctx, map[string]string{"token": "gh-token-1"})
	if err != nil {
		t.Fatal(err)
	}
	f.one(t, "GET", "/repos/aenix-io/aenix.io")
	if cr.Value("login") != "tym83" || cr.Value("email") != "1001+tym83@users.noreply.github.com" || id.RemoteID != "tym83" || id.URL != "https://github.com/aenix-io/aenix.io" {
		t.Fatalf("%+v %+v", cr, id)
	}
	gh := f.one(t, "GET", "/user").Header
	if gh.Get("Accept") != "application/vnd.github+json" || gh.Get("X-GitHub-Api-Version") != "2022-11-28" {
		t.Fatalf("github headers %v", gh)
	}

	v := gsVariant(model.DestAenixBlog)
	media := fcMedia{files: map[string][]byte{"pic": []byte("PNGBYTES")}}
	steps := map[string]string{}
	req := func() Request { return fcReq(v, model.Account{}, cr, media, steps) }

	pp, err := g.Prepare(ctx, req())
	if err != nil {
		t.Fatal(err)
	}
	fcEq(t, "branch URL", pp.Handoff, "https://github.com/aenix-io/aenix.io/tree/blog/cozystack-on-raspberry-pi")
	branch := "blog/cozystack-on-raspberry-pi"
	index := gsGit(t, bare, "show", branch+":content/blog/2026/12/cozystack-on-raspberry-pi/index.md")
	want := "---\ntitle: \"Cozystack on Raspberry Pi\"\ndescription: \"How it runs\"\ndate: 2026-12-17\nauthor: \"Timur Tukaev\"\ntype: \"article\"\nlanguage: \"en\"\n---\n\nIntro.\n\n![Three boards](img/01.png)\n"
	fcEq(t, "index.md", index, want)
	fcEq(t, "image", gsGit(t, bare, "show", branch+":content/blog/2026/12/cozystack-on-raspberry-pi/img/01.png"), "PNGBYTES")
	msg := gsGit(t, bare, "log", "-1", "--format=%an <%ae>%n%B", branch)
	if !strings.Contains(msg, "Timur Tukaev <1001+tym83@users.noreply.github.com>\nfeat(blog): Cozystack on Raspberry Pi\n\nSigned-off-by: Timur Tukaev <1001+tym83@users.noreply.github.com>") ||
		strings.Contains(msg, "Assisted-by") {
		t.Fatalf("commit %q", msg)
	}
	fcEq(t, "parent is main", strings.TrimSpace(gsGit(t, bare, "rev-parse", branch+"^")), strings.TrimSpace(gsGit(t, bare, "rev-parse", "main")))
	before := strings.TrimSpace(gsGit(t, bare, "rev-parse", branch))

	// Publish keeps the branch (same variant) and opens the pull request.
	p, err := g.Publish(ctx, req())
	if err != nil {
		t.Fatal(err)
	}
	fcEq(t, "branch untouched", strings.TrimSpace(gsGit(t, bare, "rev-parse", branch)), before)
	pr := f.one(t, "POST", "/repos/aenix-io/aenix.io/pulls").json(t)
	raw, _ := json.Marshal(pr)
	fcEq(t, "PR", string(raw), `{"base":"main","body":"## Summary\n\nA post.","head":"blog/cozystack-on-raspberry-pi","title":"feat(blog): Cozystack on Raspberry Pi"}`)
	if !p.HandedOff || p.Handoff != "https://github.com/aenix-io/aenix.io/pull/12" || steps["pr"] != "12|https://github.com/aenix-io/aenix.io/pull/12" {
		t.Fatalf("%+v %v", p, steps)
	}

	// Pending checks: not done; green: merged by squash.
	if _, done, err := g.Follow(ctx, req()); err != nil || done {
		t.Fatalf("pending: done=%v %v", done, err)
	}
	st.checks = "green"
	fp, done, err := g.Follow(ctx, req())
	if err != nil || !done {
		t.Fatalf("green: done=%v %v", done, err)
	}
	merge := f.one(t, "PUT", "/repos/aenix-io/aenix.io/pulls/12/merge").json(t)
	if merge["merge_method"] != "squash" || merge["sha"] != "abc123" {
		t.Fatalf("merge %v", merge)
	}
	fcEq(t, "post URL", fp.URL, "https://aenix.io/blog/2026/12/cozystack-on-raspberry-pi/")

	// A failed check names it.
	st.merged, st.checks = false, "failed"
	_, _, err = g.Follow(ctx, req())
	if fl := fcFail(t, err); fl.Temporary || !strings.Contains(fl.Message, "content-rules") {
		t.Fatalf("failed check: %+v", fl)
	}

	// An edit moves the branch on the next publish.
	v.Parts[0].Text += "\nMore.\n"
	if _, err := g.Prepare(ctx, req()); err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(gsGit(t, bare, "rev-parse", branch)) == before {
		t.Fatal("the edited variant did not move the branch")
	}
}

func TestGitSiteCozystackFork(t *testing.T) {
	bare := gsRepo(t)
	st := &gsGitHub{}
	f := gsFake(t, st, "cozystack/website", "tym83/website")
	cfg := CozystackBlogConfig()
	cfg.API, cfg.Now = f.srv.URL, fcClock
	cfg.GitURL = func(repo string) string {
		if repo != "tym83/website" {
			t.Fatalf("clone of %s, want the fork", repo)
		}
		return "file://" + bare
	}
	g := NewGitSite(cfg)
	ctx := context.Background()
	cr, id, err := g.Connect(ctx, map[string]string{"token": "gh-token-1"})
	if err != nil {
		t.Fatal(err)
	}
	f.one(t, "GET", "/repos/tym83/website")
	fcEq(t, "fork URL", id.URL, "https://github.com/tym83/website")

	v := gsVariant(model.DestCozystackBlog)
	steps := map[string]string{}
	req := func() Request {
		return fcReq(v, model.Account{}, cr, fcMedia{files: map[string][]byte{"pic": []byte("PNG")}}, steps)
	}
	st.prExists = true
	p, err := g.Publish(ctx, req())
	if err != nil {
		t.Fatal(err)
	}
	if sync := f.one(t, "POST", "/repos/tym83/website/merge-upstream").json(t); sync["branch"] != "main" {
		t.Fatalf("merge-upstream %v", sync)
	}
	idx := gsGit(t, bare, "show", "blog/cozystack-on-raspberry-pi:content/en/blog/2026-12-17-cozystack-on-raspberry-pi/index.md")
	want := "---\ntitle: \"Cozystack on Raspberry Pi\"\nslug: cozystack-on-raspberry-pi\ndate: 2026-12-17\nauthor: \"Timur Tukaev\"\ndescription: \"How it runs\"\nimages:\n  - \"img/01.png\"\n---\n\nIntro.\n\n![Three boards](img/01.png)\n"
	fcEq(t, "index.md", idx, want)
	if pr := f.one(t, "POST", "/repos/cozystack/website/pulls").json(t); pr["head"] != "tym83:blog/cozystack-on-raspberry-pi" || pr["base"] != "main" {
		t.Fatalf("PR %v", pr)
	}
	// The pull request already existed: it is found and used.
	if q := f.one(t, "GET", "/repos/cozystack/website/pulls").Query; q.Get("head") != "tym83:blog/cozystack-on-raspberry-pi" || q.Get("state") != "open" {
		t.Fatalf("PR lookup %v", q)
	}
	fcEq(t, "PR URL", p.Handoff, "https://github.com/cozystack/website/pull/12")

	// Open: waiting; never merged by the service.
	if _, done, err := g.Follow(ctx, req()); err != nil || done {
		t.Fatalf("open: %v %v", done, err)
	}
	if len(f.find("PUT", "/repos/cozystack/website/pulls/12/merge")) != 0 {
		t.Fatal("the upstream PR was merged by the service")
	}
	st.merged = true
	fp, done, err := g.Follow(ctx, req())
	if err != nil || !done || fp.URL != "https://cozystack.io/blog/2026/12/cozystack-on-raspberry-pi/" {
		t.Fatalf("merged: %+v %v %v", fp, done, err)
	}
	st.merged, st.closed = false, true
	_, _, err = g.Follow(ctx, req())
	if fl := fcFail(t, err); fl.Temporary || !strings.Contains(fl.Message, "closed without merging") {
		t.Fatalf("closed: %+v", fl)
	}
}

func TestGitSiteCozystackWithoutImagesAndBadToken(t *testing.T) {
	bare := gsRepo(t)
	f := gsFake(t, &gsGitHub{}, "cozystack/website", "tym83/website")
	cfg := CozystackBlogConfig()
	cfg.API, cfg.Now = f.srv.URL, fcClock
	cfg.GitURL = func(string) string { return "file://" + bare }
	g := NewGitSite(cfg)
	v := model.Variant{Destination: model.DestCozystackBlog, Title: "Short note", Fields: map[string]string{"date": "2026-12-01"}, Parts: []model.Part{{Text: "Text."}}}
	cr := Credentials{AccessToken: "gh-token-1", Values: map[string]string{"login": "tym83", "name": "T", "email": "t@example.com"}}
	if _, err := g.Prepare(context.Background(), fcReq(v, model.Account{}, cr, fcMedia{}, map[string]string{})); err != nil {
		t.Fatal(err)
	}
	got := gsGit(t, bare, "show", "blog/short-note:content/en/blog/2026-12-01-short-note.md")
	fcEq(t, "single file", got, "---\ntitle: \"Short note\"\nslug: short-note\ndate: 2026-12-01\nauthor: \"Timur Tukaev\"\n---\n\nText.\n")

	_, _, err := g.Connect(context.Background(), map[string]string{"token": "gh-bad-token-9"})
	if fl := fcFail(t, err); !fl.Expired {
		t.Fatalf("bad token: %+v", fl)
	}
	fcNoSecret(t, err, "gh-bad-token-9")
}
