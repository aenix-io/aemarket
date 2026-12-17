package service_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// chmodTree sets the mode of every directory under root.
func chmodTree(t *testing.T, root string, mode os.FileMode) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(p, mode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A submission that arrives while the store cannot write (a full volume
// stands in as an object directory nobody may write) is thanked as usual,
// waits in the queue on the data volume, and becomes the usual person,
// deal and submission once writing works again.
func TestFormSubmissionQueuedWhileTheStoreCannotWrite(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	p := pipeline(t, f)
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", cfpForm(p))).Form
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(ctx, clone, f.Remote, gitstore.Options{Committer: gitstore.Identity{Name: "aeman", Email: "aeman@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := salestest.NewService(st, nil)
	svc.StateDir = filepath.Join(t.TempDir(), "state")

	objects := filepath.Join(clone, "objects")
	chmodTree(t, objects, 0o500)
	t.Cleanup(func() { chmodTree(t, objects, 0o750) })
	sub, err := svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@gmail.com", "talk": "Etcd at scale"}, forms.SubmissionMeta{})
	if err != nil || sub.ID == "" {
		t.Fatalf("the visitor is thanked: %+v %v", sub, err)
	}
	if n := svc.QueuedSubmissions(); n != 1 || len(st.Data().CRM.Submissions) != 0 {
		t.Fatalf("queued %d, stored %d", n, len(st.Data().CRM.Submissions))
	}
	if n, err := svc.DrainFormQueue(); n != 0 || err == nil {
		t.Fatalf("still broken: %d %v", n, err)
	}

	chmodTree(t, objects, 0o750)
	if n, err := svc.DrainFormQueue(); n != 1 || err != nil {
		t.Fatalf("drain: %d %v", n, err)
	}
	d := st.Data()
	if svc.QueuedSubmissions() != 0 || len(d.CRM.Submissions) != 1 || d.CRM.Submissions[0].ID != sub.ID || d.CRM.Submissions[0].DealID == "" {
		t.Fatalf("applied: %+v", d.CRM.Submissions)
	}
	var ann bool
	for _, x := range d.People {
		ann = ann || x.Email == "ann@gmail.com"
	}
	if !ann {
		t.Fatal("the person was created")
	}

}

// Queued submissions go through the same rules when the queue is applied:
// the screening holds a doubtful one, a repeat joins the earlier deal, and
// an edit link given while the store could not write works afterwards.
func TestQueuedSubmissionsAreScreenedAndJoinRepeats(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	form := leadForm(t, f)
	first, err := f.Svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@acme.io"}, forms.SubmissionMeta{})
	if err != nil || first.DealID == "" {
		t.Fatalf("the first one opens a deal: %+v %v", first, err)
	}
	p := pipeline(t, f)
	cfp := cfpForm(p)
	cfp.Deadline = salestest.Today.Add(48 * time.Hour).Format(time.RFC3339)
	cfp = salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", cfp)).Form
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(ctx, clone, f.Remote, gitstore.Options{Committer: gitstore.Identity{Name: "aeman", Email: "aeman@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := salestest.NewService(st, nil)
	svc.StateDir = filepath.Join(t.TempDir(), "state")
	objects := filepath.Join(clone, "objects")
	chmodTree(t, objects, 0o500)
	t.Cleanup(func() { chmodTree(t, objects, 0o750) })

	again, err := svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@acme.io"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	fast, err := svc.Submit(ctx, form, map[string]any{"name": "Bo Lind", "email": "bo@lind.example"}, forms.SubmissionMeta{Signals: []string{model.SignalTooFast}})
	if err != nil {
		t.Fatal(err)
	}
	talk, err := svc.Submit(ctx, cfp, map[string]any{"name": "Cy Dahl", "email": "cy@cyco.example", "talk": "Cilium"}, forms.SubmissionMeta{})
	if err != nil || talk.EditToken == "" {
		t.Fatalf("the speaker gets an edit link while queued: %+v %v", talk, err)
	}
	if n := svc.QueuedSubmissions(); n != 3 {
		t.Fatalf("queued %d", n)
	}
	if raw, _ := os.ReadFile(filepath.Join(svc.StateDir, "forms-queue", talk.ID+".json")); len(raw) == 0 || strings.Contains(string(raw), talk.EditToken) {
		t.Fatal("the queue keeps the link's hash, never the token")
	}

	chmodTree(t, objects, 0o750)
	if n, err := svc.DrainFormQueue(); n != 3 || err != nil {
		t.Fatalf("drain: %d %v", n, err)
	}
	byID := map[string]model.Submission{}
	for _, x := range st.Data().CRM.Submissions {
		byID[x.ID] = x
	}
	if x := byID[again.ID]; x.DealID != first.DealID || x.RepeatOf != first.ID {
		t.Fatalf("the repeat joins the earlier deal: %+v", x)
	}
	if x := byID[fast.ID]; x.Status != model.SubmissionHeld || x.DealID != "" || x.PersonID != "" {
		t.Fatalf("the doubtful one is held and creates nothing: %+v", x)
	}
	f2, _ := svc.FormBySlug("cfp")
	if _, ok := svc.EditableSubmission(f2, talk.EditToken); !ok {
		t.Fatal("the edit link given while queued works")
	}
}

// A double opt-in form's submission that waited in the queue gets its
// confirmation mail when the queue is applied, as a direct one does.
func TestQueuedSubmissionIsConfirmedByMail(t *testing.T) {
	ctx := context.Background()
	w := newCampaignWorld(t)
	f := w.f
	salestest.Must[model.SenderIdentity](t)(f.Svc.PutSender("tim", model.SenderIdentity{FromName: "Ænix", FromEmail: "news@news.aenix.io",
		PostalAddress: "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}))
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", model.Form{Slug: "news", Title: "Newsletter", Active: true, Marketing: true,
		Target: model.FormTarget{Kind: model.TargetLead},
		Fields: []model.FormField{{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "agree", Label: "Send me the newsletter", Type: model.FieldConsent}}})).Form
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(ctx, clone, f.Remote, gitstore.Options{Committer: gitstore.Identity{Name: "aeman", Email: "aeman@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := salestest.NewService(st, nil)
	svc.StateDir = filepath.Join(t.TempDir(), "state")
	svc.Campaigns = f.Svc.Campaigns

	objects := filepath.Join(clone, "objects")
	chmodTree(t, objects, 0o500)
	t.Cleanup(func() { chmodTree(t, objects, 0o750) })
	if _, err := svc.Submit(ctx, form, map[string]any{"email": "hal@example.org", "agree": true}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	if svc.QueuedSubmissions() != 1 {
		t.Fatal("the submission waits in the queue")
	}
	for _, m := range w.relay.Mails() {
		if strings.EqualFold(m.To, "hal@example.org") {
			t.Fatal("nothing is mailed before the submission is stored")
		}
	}
	chmodTree(t, objects, 0o750)
	if n, err := svc.DrainFormQueue(); n != 1 || err != nil {
		t.Fatalf("drain: %d %v", n, err)
	}
	if raw := body(t, mailTo(t, w, "hal@example.org")); !strings.Contains(raw, "https://aemarket.test/confirm?t=") {
		t.Fatalf("the confirmation is mailed once the queue is applied:\n%s", raw)
	}
}
