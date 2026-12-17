package k8sblog

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// fixture is a local bare repository standing in for the owner's fork of
// kubernetes/website, with three commits on main; the tests reach it by a
// file:// URL, with no network.
type fixture struct {
	t    *testing.T
	git  string
	root string
	fork string // the bare repository
	work string // a clone used to add upstream commits
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	f := &fixture{t: t, git: gitBin, root: root, fork: filepath.Join(root, "fork.git"), work: filepath.Join(root, "work")}
	f.run("", "init", "--bare", "--initial-branch=main", f.fork)
	f.run("", "init", "--initial-branch=main", f.work)
	f.write("README.md", "website\n")
	f.write("content/en/blog/_posts/2026/older-post.md", "---\nlayout: blog\ntitle: \"Older\"\ndate: 2027-01-12T10:00:00-08:00\nslug: older-post\n---\n\nText.\n")
	f.commit("First")
	f.write("content/en/docs/home.md", "docs\n")
	f.commit("Second")
	f.write("content/en/blog/_posts/2026/other/index.md", "---\nlayout: blog\ntitle: \"Other\"\ndraft: true\nslug: other\n---\n")
	f.commit("Third")
	f.run(f.work, "remote", "add", "origin", f.fork)
	f.run(f.work, "push", "origin", "main")
	return f
}

func (f *fixture) run(dir string, args ...string) string {
	f.t.Helper()
	full := append([]string{"-c", "safe.directory=*", "-c", "user.name=Fixture", "-c", "user.email=fixture@example.com"}, args...)
	if dir != "" {
		full = append([]string{"-C", dir}, full...)
	}
	out, err := exec.Command(f.git, full...).CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) write(p, s string) {
	f.t.Helper()
	full := filepath.Join(f.work, p)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(s), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) commit(msg string) {
	f.run(f.work, "add", "-A")
	f.run(f.work, "commit", "-q", "-m", msg)
}

func (f *fixture) repo() *Repo {
	r, err := NewRepo(Config{CacheDir: filepath.Join(f.root, "cache"), ForkURL: "file://" + f.fork})
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

var owner = blog.Identity{Name: "Timur Tukaev", Email: "timur@example.com"}

func TestPrepareAndPush(t *testing.T) {
	f := newFixture(t)
	r := f.repo()
	ctx := context.Background()
	when := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	ch := Change{
		Branch:  "blog-x",
		Remove:  []string{"content/en/blog/_posts/2026/x", "content/en/blog/_posts/2026/x.md"},
		Files:   []FileContent{{Path: "content/en/blog/_posts/2026/x/index.md", Data: []byte("---\nlayout: blog\n---\n\nHello\n")}, {Path: "content/en/blog/_posts/2026/x/a.png", Data: []byte("png")}},
		Message: "Add blog post on x\n\nWritten by the owner.",
		Author:  owner,
		When:    when,
	}
	p, err := r.Prepare(ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	// The cache is shallow: only the base commit is there.
	if b, err := os.ReadFile(filepath.Join(r.dir(), "shallow")); err != nil || strings.TrimSpace(string(b)) != p.Base {
		t.Fatalf("shallow file %q %v, base %s", b, err, p.Base)
	}
	// Nothing reached the fork before Push.
	if out, _ := exec.Command(f.git, "-C", f.fork, "branch", "--list", "blog-x").CombinedOutput(); strings.TrimSpace(string(out)) != "" {
		t.Fatalf("pushed before Push: %s", out)
	}
	if err := r.Push(ctx, "blog-x"); err != nil {
		t.Fatal(err)
	}
	if got := f.run("", "-C", f.fork, "rev-parse", "blog-x"); got != p.Commit {
		t.Fatalf("fork has %s, want %s", got, p.Commit)
	}
	if got := f.run("", "-C", f.fork, "log", "-1", "--format=%an <%ae>%n%B", "blog-x"); got != "Timur Tukaev <timur@example.com>\nAdd blog post on x\n\nWritten by the owner." {
		t.Fatalf("commit: %q", got)
	}
	if got := f.run("", "-C", f.fork, "show", "blog-x:content/en/blog/_posts/2026/x/index.md"); got != "---\nlayout: blog\n---\n\nHello" {
		t.Fatalf("file: %q", got)
	}
	if got := f.run("", "-C", f.fork, "diff", "--name-status", "main", "blog-x"); got != "A\tcontent/en/blog/_posts/2026/x/a.png\nA\tcontent/en/blog/_posts/2026/x/index.md" {
		t.Fatalf("diff: %q", got)
	}
	f.run("", "-C", f.fork, "fsck", "--no-progress")

	// The same change again gives the same commit, and the push is a no-op.
	p2, err := r.Prepare(ctx, ch)
	if err != nil || p2.Commit != p.Commit {
		t.Fatalf("not deterministic: %s vs %s (%v)", p2.Commit, p.Commit, err)
	}
	if err := r.Push(ctx, "blog-x"); err != nil {
		t.Fatal(err)
	}

	// A new commit upstream and an edited post: the branch is rebuilt on the
	// fresh base, the removed image is gone, and the force push replaces it.
	f.write("NEWS.md", "news\n")
	f.commit("Fourth")
	f.run(f.work, "push", "origin", "main")
	ch.Files = ch.Files[:1]
	ch.Files[0].Data = []byte("---\nlayout: blog\n---\n\nHello again\n")
	p3, err := r.Prepare(ctx, ch)
	if err != nil {
		t.Fatal(err)
	}
	if p3.Base == p.Base {
		t.Fatal("base not refreshed")
	}
	if err := r.Push(ctx, "blog-x"); err != nil {
		t.Fatal(err)
	}
	if got := f.run("", "-C", f.fork, "diff", "--name-status", "main", "blog-x"); got != "A\tcontent/en/blog/_posts/2026/x/index.md" {
		t.Fatalf("diff after edit: %q", got)
	}
	f.run("", "-C", f.fork, "fsck", "--no-progress")
}

func TestPrepareRefusesBadInput(t *testing.T) {
	f := newFixture(t)
	r := f.repo()
	if _, err := r.Prepare(context.Background(), Change{Branch: "b", Message: " "}); err == nil {
		t.Fatal("empty message accepted")
	}
	if _, err := r.Prepare(context.Background(), Change{Branch: "a..b", Message: "Add x"}); err == nil {
		t.Fatal("bad branch accepted")
	}
	if err := r.Push(context.Background(), "never-prepared"); err == nil {
		t.Fatal("push of an unprepared branch")
	}
	if _, err := NewRepo(Config{}); err == nil {
		t.Fatal("empty config")
	}
}

func TestReadBase(t *testing.T) {
	f := newFixture(t)
	r := f.repo()
	got, err := r.ReadBase(context.Background(), "content/en/blog/_posts/2026", "README.md", "missing")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || string(got["README.md"]) != "website\n" || !strings.Contains(string(got["content/en/blog/_posts/2026/other/index.md"]), "slug: other") {
		t.Fatalf("%v", got)
	}
	if _, err := r.ReadBase(context.Background(), "nothing/here"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}
