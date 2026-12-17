package gdpr

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.org", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.org")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func write(t *testing.T, dir, path, body string) {
	t.Helper()
	p := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeRewritesTheHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "people/p1.yaml", "id: p1\nname: Fay Lindqvist\nemail: fay@example.org\n")
	write(t, dir, "people/p2.yaml", "id: p2\nname: Gus Moreau\nemail: gus@example.org\n")
	write(t, dir, "notes/n1.yaml", "id: n1\nbody: Fay Lindqvist (fay@example.org) asked Gus for a demo\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "add Fay Lindqvist <fay@example.org>")
	if err := os.Remove(filepath.Join(dir, "people/p1.yaml")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "notes/n1.yaml", "id: n1\nbody: '[erased] asked Gus for a demo'\n")
	write(t, dir, "crm/suppressions.yaml", "suppressions:\n  - hash: "+sales.HashEmail("fay@example.org")+"\n    reason: erased\n    source: erase:p1\n")
	run(t, dir, "add", "-A")
	run(t, dir, "commit", "-q", "-m", "erase person p1 on a data subject request: DSR-1")

	dry, err := Purge(context.Background(), dir, true)
	if err != nil || dry.People != 1 || dry.Changed == 0 {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	if !strings.Contains(run(t, dir, "log", "--all", "-p"), "fay@example.org") {
		t.Fatal("a dry run changes nothing")
	}
	res, err := Purge(context.Background(), dir, false)
	if err != nil || res.People != 1 {
		t.Fatalf("purge: %+v %v", res, err)
	}
	hist := run(t, dir, "log", "--all", "-p")
	if strings.Contains(hist, "fay@example.org") || strings.Contains(hist, "Fay Lindqvist") || strings.Contains(hist, "people/p1.yaml") {
		t.Fatalf("the history still names Fay:\n%s", hist)
	}
	if !strings.Contains(hist, "gus@example.org") || !strings.Contains(hist, "Gus Moreau") {
		t.Fatal("everyone else stays")
	}
	if n := strings.Count(run(t, dir, "log", "--oneline", "--all"), "\n"); n != 2 {
		t.Fatalf("the commits stay: %d", n)
	}
	if out := run(t, dir, "status", "--porcelain"); out != "" {
		t.Fatalf("the working copy follows: %s", out)
	}
	again, err := Purge(context.Background(), dir, true)
	if err != nil || again.Changed != 0 {
		t.Fatalf("a second purge finds nothing: %+v %v", again, err)
	}
}

func TestScrub(t *testing.T) {
	e := Erased{Hashes: map[string]bool{sales.HashEmail("fay@example.org"): true}, Names: []string{"Fay Lindqvist", "Al"}}
	got := string(e.Scrub([]byte("Fay Lindqvist <Fay@Example.org>, Al, gus@example.org")))
	if got != "[erased] <[erased]>, Al, gus@example.org" {
		t.Fatalf("%q", got)
	}
}
