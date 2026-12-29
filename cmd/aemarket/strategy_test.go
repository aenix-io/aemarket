package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStrategyImport(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "start"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	plan := filepath.Join("..", "..", "pkg", "sales", "testdata", "strategy", "plan.yaml")
	text := filepath.Join(t.TempDir(), "strategy.md")
	if err := os.WriteFile(text, []byte("# Strategy\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := run([]string{"strategy", "check", "--plan", plan}, os.Getenv, &out); err != nil {
		t.Fatalf("check: %v %s", err, out.String())
	}
	if err := run([]string{"strategy", "import", "--repo", repo, "--plan", plan, "--text", text, "--actor", "someone"}, os.Getenv, &out); err != nil {
		t.Fatalf("import: %v %s", err, out.String())
	}
	got, err := exec.Command("git", "-C", repo, "show", "--stat", "--format=%B", "HEAD").CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sales: strategy 2027: import the plan and the text", "Aeman-Actor: someone", "strategy/2027/plan.yaml", "strategy/2027/strategy.md"} {
		if !strings.Contains(string(got), want) {
			t.Errorf("the commit lacks %q:\n%s", want, got)
		}
	}

	bad := filepath.Join(t.TempDir(), "bad.yaml")
	if err := os.WriteFile(bad, []byte("year: 2027\ncolour: blue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"strategy", "import", "--repo", repo, "--plan", bad}, os.Getenv, &out); err == nil || !strings.Contains(out.String(), "colour") {
		t.Errorf("a bad plan was imported: %v %s", err, out.String())
	}
}
