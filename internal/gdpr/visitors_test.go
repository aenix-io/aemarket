package gdpr

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

const (
	oldSubmission = `form_id: f1
at: "2026-11-01T10:00:00Z"
answers:
    ip: an answer called ip
    text: |-
        user_agent: quoted
        ip: 5.5.5.5
ip: 192.0.2.1
user_agent: 'Mozilla/5.0 (X11)
    AppleWebKit: like'
status: new
`
	oldPerson = `name: Fay
email: fay@example.org
consent:
    source: form:news
    text: Send me the news
    at: "2026-11-01T10:00:00Z"
    ip: 192.0.2.1
    marketing: true
    confirmed_at: "2026-11-01T11:00:00Z"
    confirm_ip: 192.0.2.2
fields:
    ip: 7.7.7.7
`
)

func TestWithoutVisitor(t *testing.T) {
	undo := "kind: delete\nbefore:\n    people:\n        - id: p1\n          record:\n            name: Fay\n            pending_consent:\n                source: form:news\n                ip: 192.0.2.1\n                marketing: true\n" +
		"    submissions:\n        - id: s1\n          record:\n            form_id: f1\n            ip: 192.0.2.1\n            user_agent: Mozilla\n"
	for _, tc := range []struct{ name, path, in, want string }{
		{"a submission", "submissions/2026/11/s1.yaml", oldSubmission, strings.Replace(oldSubmission, "ip: 192.0.2.1\nuser_agent: 'Mozilla/5.0 (X11)\n    AppleWebKit: like'\n", "", 1)},
		{"a person", "people/p1.yaml", oldPerson, strings.NewReplacer("    ip: 192.0.2.1\n", "", "    confirm_ip: 192.0.2.2\n", "").Replace(oldPerson)},
		{"the Trash", "undo/2026/11/u1.yaml", undo, strings.NewReplacer("                ip: 192.0.2.1\n", "", "            ip: 192.0.2.1\n            user_agent: Mozilla\n", "").Replace(undo)},
		{"another file", "deals/d1.yaml", "ip: 192.0.2.1\n", "ip: 192.0.2.1\n"},
		{"flow style", "people/p1.yaml", "consent: {source: x, ip: 192.0.2.1}\n", "consent: {source: x}\n"},
		{"the only key", "people/p1.yaml", "name: Fay\nconsent:\n    ip: 192.0.2.1\n", "name: Fay\nconsent: {}\n"},
	} {
		got, err := WithoutVisitor(tc.path, []byte(tc.in))
		if err != nil || string(got) != tc.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", tc.name, err, got, tc.want)
		}
		if again, err := WithoutVisitor(tc.path, got); err != nil || string(again) != string(got) {
			t.Errorf("%s: a second time: %v\n%s", tc.name, err, again)
		}
	}
	if _, err := WithoutVisitor("people/p1.yaml", []byte("a: [")); err == nil {
		t.Error("a file that is not YAML is reported")
	}
}

func TestScrubVisitorsRewritesTheHistory(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir, ctx := t.TempDir(), context.Background()
	commit := func(msg string) {
		run(t, dir, "add", "-A")
		run(t, dir, "commit", "-q", "-m", msg)
	}
	run(t, dir, "init", "-q", "-b", "main")
	write(t, dir, "submissions/2026/11/s1.yaml", oldSubmission)
	write(t, dir, "notes/n1.yaml", "body: 'ip: 192.0.2.99'\n")
	commit("form demo: a submission")
	// A version only on a side branch whose change the merge drops.
	run(t, dir, "checkout", "-q", "-b", "side")
	write(t, dir, "submissions/2026/11/s1.yaml", strings.Replace(oldSubmission, "192.0.2.1", "192.0.2.3", 1))
	commit("side")
	run(t, dir, "checkout", "-q", "main")
	write(t, dir, "people/p1.yaml", oldPerson)
	commit("a person")
	run(t, dir, "merge", "-q", "-s", "ours", "-m", "merge", "side")
	run(t, dir, "branch", "-q", "-D", "side")
	write(t, dir, "people/p1.yaml", strings.Replace(oldPerson, "Fay", "Fay L.", 1))
	commit("rename")

	head := run(t, dir, "rev-parse", "HEAD")
	dry, err := ScrubVisitors(ctx, dir, true)
	if err != nil || dry.Changed != 4 || run(t, dir, "rev-parse", "HEAD") != head {
		t.Fatalf("dry run: %+v %v", dry, err)
	}
	res, err := ScrubVisitors(ctx, dir, false)
	if err != nil || res.Changed != 4 || len(res.Unread) != 0 {
		t.Fatalf("scrub: %+v %v", res, err)
	}
	hist := run(t, dir, "log", "--all", "-m", "-p", "--full-history")
	for _, gone := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "Mozilla"} {
		if strings.Contains(strings.ReplaceAll(hist, "192.0.2.99", ""), gone) {
			t.Errorf("the history still holds %s", gone)
		}
	}
	for _, kept := range []string{"7.7.7.7", "5.5.5.5", "an answer called ip", "confirmed_at", "Send me the news", "192.0.2.99", "Fay L."} {
		if !strings.Contains(hist, kept) {
			t.Errorf("the history lost %q", kept)
		}
	}
	if n := strings.Count(run(t, dir, "log", "--oneline", "--all"), "\n"); n != 5 {
		t.Errorf("the commits stay: %d", n)
	}
	if out := run(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("the working copy follows: %s", out)
	}
	head = run(t, dir, "rev-parse", "HEAD")
	if again, err := ScrubVisitors(ctx, dir, false); err != nil || again.Changed != 0 || run(t, dir, "rev-parse", "HEAD") != head {
		t.Errorf("a second run changes nothing: %+v %v", again, err)
	}
}
