package k8sblog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// fakeGitHub records the calls of the GitHub API.
type fakeGitHub struct {
	mu     sync.Mutex
	calls  []string
	opened []NewPR
	srv    *httptest.Server
	fail   int
}

func newFakeGitHub(t *testing.T) *fakeGitHub {
	g := &fakeGitHub{}
	g.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.calls = append(g.calls, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if g.fail != 0 {
			w.WriteHeader(g.fail)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
			return
		}
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/tym83/website/merge-upstream":
			_, _ = w.Write([]byte(`{"message":"ok"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/kubernetes/website/pulls":
			var out []PR
			for i, pr := range g.opened {
				if pr.Head == r.URL.Query().Get("head") {
					out = append(out, PR{Number: 100 + i, URL: "https://github.com/kubernetes/website/pull/" + string(rune('0'+i))})
				}
			}
			_ = json.NewEncoder(w).Encode(out)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/kubernetes/website/pulls":
			var pr NewPR
			_ = json.NewDecoder(r.Body).Decode(&pr)
			g.opened = append(g.opened, pr)
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(PR{Number: 99 + len(g.opened), URL: "https://github.com/kubernetes/website/pull/" + string(rune('0'+len(g.opened)-1))})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(g.srv.Close)
	return g
}

const article = `Stateful applications on Kubernetes fail in ways that are easy to miss in testing.
This post walks through three problems I met while running databases in production clusters.

## Why volume binding matters

The [StorageClass](https://kubernetes.io/docs/concepts/storage/storage-classes/) decides when a volume is bound.

![Pods and volumes across zones](img/zones.png)

The [etcd guide](https://etcd.io/docs/) and the [Prometheus docs](https://prometheus.io/docs/) explain quorum.
`

func approved(v Variant) Variant {
	v.Status, v.ApprovedBy, v.ApprovedAt = "approved", "tym83", time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	v.ApprovedHash = v.Hash()
	return v
}

func submitVariant() Variant {
	return approved(Variant{
		ID: "v1", ArticleID: "a1", Kind: KindSubmit,
		Input: blog.Input{
			Blog: blog.BlogMain, Title: "Running stateful workloads with fewer surprises", Lang: "en", Body: article, Year: 2026,
			Authors: []blog.Author{{Name: "Timur Tukaev", GitHub: "tym83", Affiliation: "Ænix"}},
			Images:  []blog.Image{{Name: "img/zones.png", Alt: "Pods and volumes across zones"}},
		},
		Submission: blog.Submission{CommitMessage: "Add blog post on stateful workloads", Author: owner},
	})
}

var media = MediaMap{"img/zones.png": []byte("\x89PNG\r\n\x1a\nnot really")}

func TestPublishSubmitOpensPROnce(t *testing.T) {
	f := newFixture(t)
	gh := newFakeGitHub(t)
	p := &Publisher{Repo: f.repo(), GitHub: &GitHub{BaseURL: gh.srv.URL, Token: "tok"}, Fork: "tym83/website", SyncFork: true}
	v := submitVariant()
	res, err := p.Publish(context.Background(), v, media)
	if err != nil {
		t.Fatalf("%v %+v", err, res.Findings)
	}
	slug := "running-stateful-workloads-fewer-surprises"
	if res.Status != StatusPublished || res.Branch != "blog-"+slug || res.PRNumber != 100 || !res.Hold.Pending || res.Hold.PR != res.PRURL {
		t.Fatalf("%+v", res)
	}
	if got := f.run("", "-C", f.fork, "diff", "--name-only", "main", res.Branch); got != "content/en/blog/_posts/2026/"+slug+"/index.md\ncontent/en/blog/_posts/2026/"+slug+"/zones.png" {
		t.Fatalf("files: %q", got)
	}
	index := f.run("", "-C", f.fork, "show", res.Branch+":content/en/blog/_posts/2026/"+slug+"/index.md")
	if !strings.HasPrefix(index, "---\nlayout: blog\ntitle: \"Running Stateful Workloads with Fewer Surprises\"\ndraft: true\nslug: "+slug+"\nauthor: >\n") ||
		!strings.Contains(index, `{{< figure src="zones.png" alt="Pods and volumes across zones" >}}`) {
		t.Fatalf("index:\n%s", index)
	}
	msg := f.run("", "-C", f.fork, "log", "-1", "--format=%B", res.Branch)
	if msg != "Add blog post on stateful workloads" {
		t.Fatalf("the commit message is the owner's, as written: %q", msg)
	}
	if len(gh.opened) != 1 || gh.opened[0].Head != "tym83:"+res.Branch || gh.opened[0].Base != "main" || gh.opened[0].Draft ||
		!strings.Contains(gh.opened[0].Body, "generative AI") || gh.opened[0].Title != "Add blog post on Running Stateful Workloads" {
		t.Fatalf("PR: %+v", gh.opened)
	}
	if gh.calls[0] != "POST /repos/tym83/website/merge-upstream?" {
		t.Fatalf("calls %v", gh.calls)
	}
	// A retry after a restart opens no second PR and makes the same commit.
	res2, err := p.Publish(context.Background(), v, media)
	if err != nil || res2.Commit != res.Commit || res2.PRURL != res.PRURL || len(gh.opened) != 1 {
		t.Fatalf("retry: %+v %v, opened %d", res2, err, len(gh.opened))
	}
}

func TestPublishRefusesUnapprovedAndFailingChecks(t *testing.T) {
	f := newFixture(t)
	p := &Publisher{Repo: f.repo(), Fork: "tym83/website"}
	v := submitVariant()
	v.Submission.CommitMessage = "Add blog post on something else" // edited after approval
	if _, err := p.Publish(context.Background(), v, media); !errors.Is(err, ErrNotApproved) || !Permanent(err) {
		t.Fatalf("edited after approval: %v", err)
	}
	v = submitVariant()
	v.Status = "needs_approval"
	if _, err := p.Publish(context.Background(), v, media); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("not approved: %v", err)
	}
	v = submitVariant()
	v.Submission.CommitMessage = "Add blog post on x\n\nAssisted-by: LLM"
	v.Input.Publications = []blog.Publication{{Destination: "habr", URL: "https://habr.com/x"}}
	v = approved(v)
	_, err := p.Publish(context.Background(), v, media)
	var ce *ChecksError
	if !errors.As(err, &ce) || !Permanent(err) || !strings.Contains(err.Error(), "published nowhere else") || !strings.Contains(err.Error(), "AI trailers") {
		t.Fatalf("checks: %v", err)
	}
	if out := f.run("", "-C", f.fork, "branch", "--list"); strings.Contains(out, "blog-") {
		t.Fatalf("pushed despite the checks: %s", out)
	}
	v = submitVariant()
	if _, err := p.Publish(context.Background(), v, MediaMap{}); err == nil {
		t.Fatal("missing image bytes accepted")
	}
}

func TestPublishHandsOffWithoutGitHub(t *testing.T) {
	f := newFixture(t)
	p := &Publisher{Repo: f.repo(), Fork: "tym83/website"}
	res, err := p.Publish(context.Background(), submitVariant(), media)
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusHandedOff || !strings.HasPrefix(res.OpenURL, "https://github.com/kubernetes/website/compare/main...tym83:blog-running-stateful-workloads-fewer-surprises?") || !strings.Contains(res.OpenURL, "title=Add+blog+post") {
		t.Fatalf("%+v", res)
	}
	v := submitVariant()
	v.Input.Blog = blog.BlogContributor
	v = approved(v)
	res, err = p.Publish(context.Background(), v, media)
	if err != nil || res.Status != StatusHandedOff || res.Commit != "" || !res.Hold.Pending {
		t.Fatalf("contributor blog: %+v %v", res, err)
	}
}

func TestPublishSchedule(t *testing.T) {
	f := newFixture(t)
	gh := newFakeGitHub(t)
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	p := &Publisher{Repo: f.repo(), GitHub: &GitHub{BaseURL: gh.srv.URL, Token: "tok"}, Fork: "tym83/website", Now: func() time.Time { return now }}
	sub := submitVariant()

	sched := func(d time.Time) Variant {
		return approved(Variant{ID: "v2", Kind: KindSchedule, Input: sub.Input, Date: d, SubmitPR: "https://github.com/kubernetes/website/pull/1",
			Submission: blog.Submission{CommitMessage: "Schedule stateful workloads blog post", Author: owner}})
	}
	mon := time.Date(2027, 1, 11, 9, 30, 0, 0, blog.Pacific)
	// Not merged yet: nothing to schedule.
	if _, err := p.Publish(context.Background(), sched(mon), nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unmerged: %v", err)
	}
	// Merge the submission upstream (into the fork's main, as after a sync).
	res, err := (&Publisher{Repo: f.repo(), Fork: "tym83/website"}).Publish(context.Background(), sub, media)
	if err != nil {
		t.Fatal(err)
	}
	f.run(f.work, "pull", "-q", "origin", res.Branch)
	f.run(f.work, "push", "-q", "origin", "main")

	// 2027-01-12 already has a post in the fixture.
	if _, err := p.Publish(context.Background(), sched(mon.AddDate(0, 0, 1)), nil); err == nil || !strings.Contains(err.Error(), "Another post") {
		t.Fatalf("taken day: %v", err)
	}
	r, err := p.Publish(context.Background(), sched(mon), nil)
	if err != nil {
		t.Fatalf("%v %+v", err, r.Findings)
	}
	slug := "running-stateful-workloads-fewer-surprises"
	if r.Branch != "schedule-blog-"+slug || r.CanonicalURL != "https://kubernetes.io/blog/2027/01/11/"+slug+"/" || r.Status != StatusPublished {
		t.Fatalf("%+v", r)
	}
	diff := f.run("", "-C", f.fork, "diff", "main", r.Branch)
	if !strings.Contains(diff, "-draft: true\n+date: 2027-01-11T09:30:00-08:00") || strings.Count(diff, "\n+") != 2 {
		t.Fatalf("diff:\n%s", diff)
	}
	last := gh.opened[len(gh.opened)-1]
	if last.Title != "Schedule Running Stateful Workloads blog post" || !strings.Contains(last.Body, "2027-01-11T09:30:00-08:00") {
		t.Fatalf("schedule PR: %+v", last)
	}
}

func TestGitHubErrors(t *testing.T) {
	gh := newFakeGitHub(t)
	c := &GitHub{BaseURL: gh.srv.URL, Token: "tok"}
	gh.fail = http.StatusBadGateway
	err := c.SyncFork(context.Background(), "tym83/website", "main")
	if err == nil || Permanent(err) {
		t.Fatalf("5xx is temporary: %v", err)
	}
	gh.fail = http.StatusUnprocessableEntity
	_, err = c.OpenPR(context.Background(), "kubernetes/website", NewPR{})
	if err == nil || !Permanent(err) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("422 is permanent: %v", err)
	}
	gh.fail = 0
	c.Token = "wrong"
	if _, _, err := c.FindPR(context.Background(), "kubernetes/website", "x:y"); err == nil {
		t.Fatal("bad token passes")
	}
}
