package service_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func item(st service.Status, key string) service.StatusItem {
	for _, it := range st.Items {
		if it.Key == key {
			return it
		}
	}
	return service.StatusItem{}
}

func TestOpsStatusAndBackupReports(t *testing.T) {
	f := salestest.New(t)
	svc := f.Svc
	now := salestest.Today
	svc.Now = func() time.Time { return now }
	svc.StateDir = filepath.Join(t.TempDir(), "state")
	svc.Ops = service.OpsDeps{Token: "t", Admins: []string{"tim", "oidc:kvaps@aenix.io"}}

	st := svc.OpsStatus()
	if !st.Red || item(st, "backup").State != service.StatusRed || item(st, "push").State != service.StatusOK {
		t.Fatalf("no backup yet is red: %+v", st)
	}
	if err := svc.ReportBackup(service.BackupReport{Status: "ok", Commit: "abc", Commits: 10, Files: 3}); err != nil {
		t.Fatal(err)
	}
	if st := svc.OpsStatus(); st.Red || item(st, "backup").State != service.StatusOK || !strings.Contains(item(st, "backup").Detail, "10 commits, 3 files") {
		t.Fatalf("a fresh backup is green: %+v", st)
	}
	now = now.Add(40 * time.Hour)
	if it := item(svc.OpsStatus(), "backup"); it.State != service.StatusRed || !strings.Contains(it.Detail, "40 hours old") {
		t.Fatalf("an old backup is red: %+v", it)
	}

	// A failure notifies every admin and turns the backup red.
	if err := svc.ReportBackup(service.BackupReport{Status: "failed", Step: "find pod", Detail: "the cluster is unreachable"}); err != nil {
		t.Fatal(err)
	}
	for _, login := range []string{"tim", "oidc:kvaps@aenix.io"} {
		b := svc.Notifications(login, false)
		if b.Unseen != 1 || b.Notifications[0].Kind != model.NotifySystem || !strings.Contains(b.Notifications[0].Body, "find pod") {
			t.Fatalf("%s: %+v", login, b)
		}
	}
	if it := item(svc.OpsStatus(), "backup"); it.State != service.StatusRed || !strings.Contains(it.Detail, "the cluster is unreachable") {
		t.Fatalf("%+v", it)
	}
	if err := svc.ReportBackup(service.BackupReport{Status: "maybe"}); err == nil {
		t.Fatal("an unknown status is refused")
	}
}

func TestOpsStatusSeesUnreadableFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	ctx := context.Background()
	f := salestest.New(t)
	svc := f.Svc
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// Someone pushes a deal file with a tab in its indentation.
	work := filepath.Join(t.TempDir(), "work")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = work
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if out, err := exec.Command("git", "clone", "-q", "-b", "main", f.Remote.URL, work).CombinedOutput(); err != nil {
		t.Fatalf("clone: %v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(work, "deals"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "deals", "01BROKEN.yaml"), []byte("title: x\n\tstatus: open\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// This one is YAML, but no deal; the next was written wrong by an earlier
	// version and still reads.
	if err := os.WriteFile(filepath.Join(work, "deals", "01OTHER.yaml"), []byte("title: [a, b]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "deals", "01DAMAGED.yaml"), []byte("title: |4-\n    Fine\nstatus: open\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "-A")
	git("commit", "-q", "-m", "break a deal")
	git("push", "-q", "origin", "HEAD:main")
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	st := svc.OpsStatus()
	if it := item(st, "unreadable"); !st.Red || it.State != service.StatusRed || !strings.Contains(it.Detail, "deals/01BROKEN.yaml") ||
		it.Title != "2 data files do not read: deals/01BROKEN.yaml, deals/01OTHER.yaml" || len(it.Files) != 2 {
		t.Fatalf("the broken files are counted and named: %+v", st)
	}
	if it := item(st, "damaged"); it.State != service.StatusWarn || len(it.Files) != 1 || it.Files[0] != "deals/01DAMAGED.yaml" {
		t.Fatalf("the file read repaired is reported: %+v", st)
	}
	if ds := f.Store.Data().CRM.Deals; len(ds) != 1 || ds[0].Title != "\nFine" {
		t.Fatalf("read repaired: %+v", ds)
	}
	// Its next write puts it right.
	if err := f.Store.Apply("tim", "edit", store.Change{CRM: store.CRMChange{Deals: f.Store.Data().CRM.Deals}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	git("pull", "-q", "--rebase", "origin", "main")

	// Fixed in git: no longer reported.
	if err := os.WriteFile(filepath.Join(work, "deals", "01BROKEN.yaml"), []byte("title: x\nstatus: open\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("rm", "-q", "deals/01OTHER.yaml")
	git("commit", "-q", "-am", "fix the deal")
	git("push", "-q", "origin", "HEAD:main")
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if it := item(svc.OpsStatus(), "unreadable"); it.State != service.StatusOK {
		t.Fatalf("fixed: %+v", it)
	}
}
