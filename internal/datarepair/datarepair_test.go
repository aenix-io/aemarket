package datarepair

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

type thread struct {
	Subject  string    `yaml:"subject"`
	Messages []message `yaml:"messages"`
}

type message struct {
	Body string `yaml:"body"`
	From string `yaml:"from"`
}

func TestRun(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := filepath.Join(t.TempDir(), "work")
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want := thread{Subject: "Offer", Messages: []message{{Body: "\n<p>\n  Hi\n</p>\n", From: "a"}, {Body: "\tx\ny", From: "b"}, {Body: "  z\ny\n", From: "c"}}}
	old, err := yaml.Marshal(want) // yaml.v3 writes it wrong
	if err != nil {
		t.Fatal(err)
	}
	if yaml.Unmarshal(old, new(thread)) == nil {
		t.Fatal("yaml.v3 writes these texts right now: the package may go")
	}
	run("init", "-q", "-b", "main", dir)
	write("mail/2026/12/t 1.yaml", string(old))
	write("notes/n1.yaml", "body: |-\n    fine\n    too\n")
	write("deals/d1.yaml", "a: [\n")
	run("-C", dir, "add", "-A")
	run("-C", dir, "commit", "-q", "-m", "data")
	bare := filepath.Join(t.TempDir(), "bare.git")
	run("clone", "-q", "--bare", dir, bare)

	for _, repo := range []string{dir, bare} {
		head := run("-C", repo, "rev-parse", "HEAD")
		check := func(res Result, err error) {
			t.Helper()
			if err != nil || len(res.Files) != 1 || res.Strings != 3 || res.Unsure != 1 || len(res.Unread) != 1 || res.Unread[0].Path != "deals/d1.yaml" {
				t.Fatalf("%+v %v", res, err)
			}
		}
		check(Run(t.Context(), repo, true))
		if run("-C", repo, "rev-parse", "HEAD") != head {
			t.Fatal("a dry run commits nothing")
		}
		check(Run(t.Context(), repo, false))
		var got thread
		if err := yaml.Unmarshal([]byte(run("-C", repo, "show", "HEAD:mail/2026/12/t 1.yaml")), &got); err != nil {
			t.Fatal(err)
		}
		for i, m := range want.Messages {
			if got.Messages[i] != m {
				t.Errorf("message %d: %q, want %q", i, got.Messages[i].Body, m.Body)
			}
		}
		if names := strings.TrimSpace(run("-C", repo, "diff", "--name-only", strings.TrimSpace(head), "HEAD")); names != "mail/2026/12/t 1.yaml" {
			t.Fatalf("changed %s", names)
		}
		if res, err := Run(t.Context(), repo, false); err != nil || len(res.Files) != 0 {
			t.Fatalf("again: %+v %v", res, err)
		}
	}
	if st := run("-C", dir, "status", "--porcelain"); st != "" {
		t.Fatalf("the working copy follows: %s", st)
	}
	write("notes/n1.yaml", "body: x\n")
	if _, err := Run(t.Context(), dir, false); err == nil {
		t.Fatal("a working copy with changes is refused")
	}
}
