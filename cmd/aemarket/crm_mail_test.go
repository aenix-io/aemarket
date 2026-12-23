package main

import (
	"context"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	sales "github.com/aenix-io/aemarket/pkg/sales"
)

// A Gmail record of an imported conversation: merged by the command, put
// back by its undo, merged by the import itself, and left alone by the
// next import.
func TestMergeMailAndTheImport(t *testing.T) {
	out := captureStdout(t)
	remote := salestest.BareRemote(t)
	env := envOf(map[string]string{"AEMARKET_REPO": remote.URL, "AEMARKET_FILES_DIR": t.TempDir(), "AEMARKET_TZ": "Europe/Madrid"})
	crm := func(args ...string) error {
		t.Helper()
		out.Reset()
		return run(append(append([]string{"crm"}, args...), "--data", t.TempDir()), env, io.Discard)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%v\n%s", err, out.String())
		}
	}
	must(crm("import-pipedrive", "--dump", fixtureDump(t)))
	st := salestest.OpenAt(t, remote)
	n := len(st.Data().CRM.Mail)
	var p sales.MailThread
	for _, x := range st.Data().CRM.Mail {
		if len(x.Messages) > 0 && x.Owner != "" && x.Messages[0].At != "" {
			p = x
		}
	}
	if p.ID == "" {
		t.Fatal("the fixture has no thread to use")
	}
	m := p.Messages[0]
	m.PipedriveID, m.GmailID, m.MessageID, m.FileIDs, m.BodyHTML = 0, "m1", "<m1@x>", nil, ""
	g := sales.MailThread{ID: "01GMAILGMAILGMAILGMAILGMAI", Subject: p.Subject, GmailThreadID: "t1", MailboxID: "mb1", Owner: p.Owner, At: m.At, Messages: []sales.MailMessage{m}}
	must(st.Apply("sync", "mail", store.Change{CRM: store.CRMChange{Mail: []sales.MailThread{g}}}))
	must(st.Sync(context.Background()))
	before := salestest.OpenAt(t, remote).Data().CRM

	must(crm("merge-mail", "--dry-run"))
	if !strings.Contains(out.String(), "Imported threads to merge into Gmail ones: 1") || len(salestest.OpenAt(t, remote).Data().CRM.Mail) != n+1 {
		t.Fatalf("dry run:\n%s", out.String())
	}
	must(crm("merge-mail"))
	after := salestest.OpenAt(t, remote).Data().CRM
	if len(after.Mail) != n {
		t.Fatalf("%d threads, want %d", len(after.Mail), n)
	}
	must(crm("import-pipedrive", "--dump", fixtureDump(t)))
	if !strings.Contains(out.String(), "Written: 0 records, 0 files") {
		t.Fatalf("an import after the merge wrote:\n%s", out.String())
	}
	must(crm("merge-mail", "--undo"))
	back := salestest.OpenAt(t, remote).Data().CRM
	if !reflect.DeepEqual(back.Mail, before.Mail) || !reflect.DeepEqual(back.Files, before.Files) {
		t.Fatal("the undo puts the threads and files back")
	}
	if err := crm("merge-mail", "--undo"); err == nil {
		t.Fatal("nothing is left to undo")
	}
	// An import that writes nothing does not merge what was put back.
	must(crm("import-pipedrive", "--dump", fixtureDump(t)))
	if got := len(salestest.OpenAt(t, remote).Data().CRM.Mail); got != n+1 {
		t.Fatalf("%d threads after an import without changes", got)
	}
	// The import merges what it writes.
	st = salestest.OpenAt(t, remote)
	must(st.Apply("tim", "drop", store.Change{CRM: store.CRMChange{DeleteMail: []string{p.ID}}}))
	must(st.Sync(context.Background()))
	must(crm("import-pipedrive", "--dump", fixtureDump(t), "--dry-run"))
	if !strings.Contains(out.String(), "to be merged with those: 1") {
		t.Fatalf("the dry run says so:\n%s", out.String())
	}
	must(crm("import-pipedrive", "--dump", fixtureDump(t)))
	d := salestest.OpenAt(t, remote).Data().CRM
	if len(d.Mail) != n {
		t.Fatalf("%d threads after the import, want %d", len(d.Mail), n)
	}
	for _, x := range d.Mail {
		if x.ID == g.ID && (x.PipedriveID != p.PipedriveID || len(x.Messages) != len(p.Messages)) {
			t.Fatalf("merged by the import: %+v", x)
		}
	}
}

func TestMergeMailFlags(t *testing.T) {
	for _, args := range [][]string{{"--run", "x"}, {"extra"}, {}} {
		if err := run(append([]string{"crm", "merge-mail"}, args...), envOf(nil), io.Discard); err == nil || errors.Is(err, errUndoBlocked) {
			t.Errorf("%v: %v", args, err)
		}
	}
}
