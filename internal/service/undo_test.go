package service_test

import (
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// admin is the visitor who restores in these tests.
var admin = service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}

// A deleted deal goes to the Trash with the activities it unlinked; Restore
// brings the deal back and links the activities again, except one edited
// since, which is named. After 30 days the entry can no longer be restored.
func TestTrashRestoresADeletedDeal(t *testing.T) {
	f := salestest.New(t)
	now := salestest.Today
	f.Svc.Now = func() time.Time { return now }
	p := pipeline(t, f)
	co, _ := acme(t, f)
	s := salestest.Str
	deal := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: s("Acme"), CompanyID: &co.ID, PipelineID: p.ID}))
	call := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Call"), Due: s("2026-12-02"), DealID: &deal.ID}))
	mail := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: s("Mail"), Due: s("2026-12-02"), DealID: &deal.ID}))

	if err := f.Svc.DeleteDeal("tim", deal.ID); err != nil {
		t.Fatal(err)
	}
	trash := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoDelete))
	if len(trash) != 1 || trash[0].Entity != "deal" || trash[0].Title != "Acme" || !trash[0].Reversible || trash[0].By != "tim" {
		t.Fatalf("the trash: %+v", trash)
	}
	// Someone edits one of the unlinked activities meanwhile.
	salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("kvaps", mail.ID, service.ActivityInput{Subject: s("Mail them")}))

	res := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(admin, trash[0].ID))
	if res.Restored != 2 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "edited since") {
		t.Fatalf("restore: %+v", res)
	}
	d := f.Store.Data()
	var back bool
	for _, x := range d.CRM.Deals {
		back = back || x.ID == deal.ID
	}
	for _, a := range d.CRM.Activities {
		if a.ID == call.ID && a.DealID != deal.ID {
			t.Fatal("the call is linked again")
		}
		if a.ID == mail.ID && (a.DealID != "" || a.Subject != "Mail them") {
			t.Fatal("the edited activity keeps the edit")
		}
	}
	if !back {
		t.Fatal("the deal is back")
	}
	if _, err := f.Svc.RevertUndo(admin, trash[0].ID); err == nil {
		t.Fatal("restored twice")
	}

	// Another delete, restored too late.
	note := salestest.Must[model.Note](t)(f.Svc.CreateNote("tim", service.NoteInput{Body: s("Talked about pricing"), CompanyID: &co.ID}))
	if err := f.Svc.DeleteNote("tim", note.ID); err != nil {
		t.Fatal(err)
	}
	var noteEntry service.UndoView
	for _, e := range salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoDelete)) {
		if e.Entity == "note" {
			noteEntry = e
		}
	}
	if noteEntry.Title != "Talked about pricing" {
		t.Fatalf("%+v", noteEntry)
	}
	now = now.Add(31 * 24 * time.Hour)
	if _, err := f.Svc.RevertUndo(admin, noteEntry.ID); err == nil || !strings.Contains(err.Error(), "older than 30 days") {
		t.Fatalf("too late: %v", err)
	}
	if list := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoDelete)); len(list) != 0 {
		t.Fatalf("expired entries are not listed: %+v", list)
	}
}

// A bulk edit is in the activity log for 7 days and reverts record by
// record, sparing the ones edited since.
func TestBulkEditRevert(t *testing.T) {
	f := salestest.New(t)
	s := salestest.Str
	a := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: s("Alpha"), Segment: s("dream100")}))
	b := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: s("Beta"), Segment: s("dream100")}))
	owner := "kvaps"
	r := salestest.Must[service.BulkResult](t)(f.Svc.BulkCompanies("tim", service.BulkInput{IDs: []string{a.ID, b.ID}, Owner: &owner, AddTags: []string{"eu"}}))
	if r.Changed != 2 {
		t.Fatalf("%+v", r)
	}
	log := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoBulk))
	if len(log) != 1 || log[0].Count != 2 || !strings.Contains(log[0].Summary, "owner kvaps") {
		t.Fatalf("the log: %+v", log)
	}
	salestest.Must[model.Company](t)(f.Svc.UpdateCompany("tim", b.ID, service.CompanyInput{Name: s("Beta GmbH")}))
	res := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(admin, log[0].ID))
	if res.Restored != 1 || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0], "company Beta was edited since") {
		t.Fatalf("revert: %+v", res)
	}
	for _, c := range f.Store.Data().Companies {
		switch c.ID {
		case a.ID:
			if c.Owner == "kvaps" || len(c.Tags) != 0 {
				t.Fatalf("reverted: %+v", c)
			}
		case b.ID:
			if c.Owner != "kvaps" {
				t.Fatalf("kept: %+v", c)
			}
		}
	}
}

// A delete that unlinked a private email thread is listed and restored
// only for the thread's owner and admins.
func TestTrashKeepsPrivateThreadsPrivate(t *testing.T) {
	f := salestest.New(t)
	co, _ := acme(t, f)
	p := pipeline(t, f)
	deal := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Acme"), CompanyID: &co.ID, PipelineID: p.ID}))
	thread := model.MailThread{ID: "01THREAD", Subject: "Pricing", CompanyID: co.ID, DealID: deal.ID, Owner: "kvaps", At: "2026-12-01T09:00:00Z",
		Messages: []model.MailMessage{{From: "a@acme.example", At: "2026-12-01T09:00:00Z", BodyText: "the price"}}}
	if err := f.Store.Apply("kvaps", "mail", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{thread}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Svc.DeleteDeal("tim", deal.ID); err != nil {
		t.Fatal(err)
	}
	tim := service.Visitor{Login: "tim", CanRead: true, CanWrite: true}
	kvaps := service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true}
	if l := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(tim, model.UndoDelete)); len(l) != 0 {
		t.Fatalf("an editor who may not read the thread sees the entry: %+v", l)
	}
	all := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoDelete))
	if len(all) != 1 {
		t.Fatalf("admins see it: %+v", all)
	}
	_, err := f.Svc.RevertUndo(tim, all[0].ID)
	if e, ok := service.AsError(err); !ok || e.Status != 403 {
		t.Fatalf("an editor restores another's private thread: %v", err)
	}
	if l := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(kvaps, model.UndoDelete)); len(l) != 1 {
		t.Fatalf("the owner sees it: %+v", l)
	}
	res := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(kvaps, all[0].ID))
	if res.Restored < 2 {
		t.Fatalf("the deal and the thread's link come back: %+v", res)
	}
	for _, m := range f.Store.Data().CRM.Mail {
		if m.ID == "01THREAD" && m.DealID != deal.ID {
			t.Fatal("the thread is linked again")
		}
	}
}

// A CSV import is in the activity log: undoing it puts back the fields it
// filled in and removes the records it created, sparing the ones edited or
// linked since; only the importer or an admin may undo it.
func TestImportUndo(t *testing.T) {
	f := salestest.New(t)
	s := salestest.Str
	old := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: s("Acme"), Segment: s("dream100")}))
	csv := "Full Name,Email,Company,Website\nAda Lovelace,ada@acme.example,Acme,acme.example\nBob Byte,bob@bytes.example,Bytes,bytes.example\nCy Cypher,cy@bytes.example,Bytes,bytes.example\n"
	plan, err := f.Svc.ImportCSV("tim", csv, "dream100", 2, false)
	if err != nil {
		t.Fatal(err)
	}
	if plan.UndoID == "" || plan.Created.People != 3 || plan.Created.Companies != 1 || plan.Updated.Companies != 1 {
		t.Fatalf("plan: %+v", plan)
	}
	log := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoBulk))
	if len(log) != 1 || log[0].Kind != model.UndoImport || log[0].ID != plan.UndoID || !strings.Contains(log[0].Summary, "import 1 companies and 3 people") {
		t.Fatalf("the log: %+v", log)
	}
	var bob, cy string
	for _, p := range f.Store.Data().People {
		switch p.Name {
		case "Bob Byte":
			bob = p.ID
		case "Cy Cypher":
			cy = p.ID
		}
	}
	// Bob is edited and Cy gets a touch: both stay, and so does their company.
	salestest.Must[model.Person](t)(f.Svc.UpdatePerson("tim", bob, service.PersonInput{Title: s("CTO")}))
	if err := f.Store.Apply("tim", "touch", store.Change{Touches: []model.Touch{{ID: "t1", PersonID: cy, Kind: model.TouchEmail, At: "2026-12-01T09:00:00Z"}}}); err != nil {
		t.Fatal(err)
	}
	other := service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true}
	if _, err := f.Svc.RevertUndo(other, plan.UndoID); err == nil || !strings.Contains(err.Error(), "ran this import") {
		t.Fatalf("someone else: %v", err)
	}
	tim := service.Visitor{Login: "tim", CanRead: true, CanWrite: true}
	res := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(tim, plan.UndoID))
	skipped := strings.Join(res.Skipped, "; ")
	if res.Restored != 2 || !strings.Contains(skipped, "person Bob Byte was edited since") || !strings.Contains(skipped, "person Cy Cypher has activity since") ||
		!strings.Contains(skipped, "company Bytes has people or activity since") {
		t.Fatalf("revert: %+v", res)
	}
	d := f.Store.Data()
	names := map[string]bool{}
	for _, p := range d.People {
		names[p.Name] = true
	}
	if names["Ada Lovelace"] || !names["Bob Byte"] || !names["Cy Cypher"] {
		t.Fatalf("people after the undo: %v", names)
	}
	for _, c := range d.Companies {
		if c.ID == old.ID && c.Domain != "" {
			t.Fatalf("the filled-in domain is put back: %+v", c)
		}
	}
}
