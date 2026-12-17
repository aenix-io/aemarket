package store_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestAnEmptyRepositoryHasTheDefaultLists(t *testing.T) {
	f := salestest.New(t)
	c := f.Store.Data().CRM
	if !reflect.DeepEqual(c.Config.Lists, model.DefaultLists()) || len(c.Config.Pipelines) != 0 || len(c.Deals) != 0 {
		t.Fatalf("crm = %+v", c)
	}
}

func crmChange() store.CRMChange {
	prob := 40
	return store.CRMChange{
		Pipelines: &[]model.Pipeline{{ID: "sales", Name: "Sales", Stages: []model.Stage{{ID: "q", Name: "Qualified", Probability: 20, RottingDays: 14},
			{ID: "won", Name: "Client", Probability: 100, Kind: model.StageWon}}}},
		Fields:  &[]model.FieldDef{{Key: "budget", Entity: model.EntityDeal, Label: "Budget", Type: model.FieldMoney}},
		Layouts: &[]model.Layout{{Entity: model.EntityDeal, Sections: []model.LayoutSection{{Title: "Money", Fields: []string{"amount", "budget"}}}}},
		Lists:   &model.Lists{LostReasons: []string{"Timing"}, DealTypes: []string{"new_business"}, Sources: []string{"inbound"}, Products: []model.Product{{Name: "Support", Price: 1000, Currency: "EUR", Billing: model.BillingAnnual}}},
		Deals: []model.Deal{{ID: "d1", Title: "Acme — Cozystack", CompanyID: "c1", PersonIDs: []string{"p1"}, PipelineID: "sales", StageID: "q",
			Status: model.DealOpen, Amount: 1000, Currency: "EUR", Probability: &prob, Items: []model.LineItem{{Product: "Support", Quantity: 1, UnitPrice: 1000}},
			UTM: model.UTM{Source: "google"}, StageHistory: []model.StageEntry{{PipelineID: "sales", StageID: "q", At: "2026-11-30T10:00:00Z", By: "tim"}},
			Fields: map[string]any{"budget": 5000}, CreatedAt: "2026-11-30T10:00:00Z", Extra: map[string]any{"future": "kept"}}},
		Activities: []model.Activity{{ID: "a1", Kind: model.ActivityCall, Subject: "Call", Due: "2026-12-02", DealID: "d1", RemindAt: "2026-12-02T09:00:00Z",
			CreatedAt: "2026-11-30T10:00:00Z", Extra: map[string]any{"future": "kept"}}},
		Notes:       []model.Note{{ID: "n1", Body: "**Hi**", At: "2026-11-30T10:00:00Z", DealID: "d1", Extra: map[string]any{"future": "kept"}}},
		Mail:        []model.MailThread{{ID: "t1", Subject: "Re: hi", At: "2026-10-05T10:00:00Z", Messages: []model.MailMessage{{From: "a@acme.com", At: "2026-10-05T10:00:00Z", BodyText: "hi"}}}},
		Files:       []model.File{{ID: "f1", Name: "offer.pdf", Size: 3, Type: "application/pdf", SHA256: strings.Repeat("a", 64), At: "2026-11-30T10:00:00Z", DealID: "d1"}},
		Forms:       []model.Form{{ID: "fm1", Slug: "demo", Title: "Demo", Fields: []model.FormField{{Key: "email", Label: "Email", Type: model.FieldEmail, MapsTo: "person.email"}}, Target: model.FormTarget{Kind: model.TargetLead}, Active: true}},
		Submissions: []model.Submission{{ID: "s1", FormID: "fm1", At: "2026-11-30T10:00:00Z", Answers: map[string]any{"email": "a@acme.com"}, Status: model.SubmissionNew}},
	}
}

func TestEveryCRMKindRoundTrips(t *testing.T) {
	f := salestest.New(t)
	ch := crmChange()
	if err := f.Store.Apply("tim", "crm", store.Change{CRM: ch}); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"crm/pipelines.yaml", "crm/fields.yaml", "crm/layouts.yaml", "crm/lists.yaml", "deals/d1.yaml",
		"activities/2026/11/a1.yaml", "notes/2026/11/n1.yaml", "mail/2026/10/t1.yaml", "files/2026/11/f1.yaml", "forms/fm1.yaml",
		"submissions/2026/11/s1.yaml"} {
		if _, err := f.Store.File(p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]model.CRMData{"cache": f.Store.Data().CRM, "another clone": salestest.OpenAt(t, f.Remote).Data().CRM} {
		if !reflect.DeepEqual(got.Config.Pipelines, *ch.Pipelines) || !reflect.DeepEqual(got.Config.Fields, *ch.Fields) ||
			!reflect.DeepEqual(got.Config.Layouts, *ch.Layouts) || !reflect.DeepEqual(got.Config.Lists, *ch.Lists) {
			t.Fatalf("%s: config %+v", name, got.Config)
		}
		d := got.Deals[0]
		if len(got.Deals) != 1 || d.ID != "d1" || *d.Probability != 40 || d.Items[0].Product != "Support" || d.UTM.Source != "google" ||
			d.StageHistory[0].By != "tim" || d.Fields["budget"] != 5000 || d.Extra["future"] != "kept" {
			t.Fatalf("%s: deal %+v", name, got.Deals)
		}
		if len(got.Activities) != 1 || got.Activities[0].RemindAt != "2026-12-02T09:00:00Z" || got.Activities[0].Extra["future"] != "kept" {
			t.Fatalf("%s: activities %+v", name, got.Activities)
		}
		if len(got.Notes) != 1 || got.Notes[0].Body != "**Hi**" || got.Notes[0].Extra["future"] != "kept" {
			t.Fatalf("%s: notes %+v", name, got.Notes)
		}
		if len(got.Mail) != 1 || got.Mail[0].Messages[0].BodyText != "hi" {
			t.Fatalf("%s: mail %+v", name, got.Mail)
		}
		if len(got.Files) != 1 || got.Files[0].SHA256 != strings.Repeat("a", 64) {
			t.Fatalf("%s: files %+v", name, got.Files)
		}
		if len(got.Forms) != 1 || got.Forms[0].Slug != "demo" || got.Forms[0].Fields[0].MapsTo != "person.email" {
			t.Fatalf("%s: forms %+v", name, got.Forms)
		}
		if len(got.Submissions) != 1 || got.Submissions[0].Answers["email"] != "a@acme.com" {
			t.Fatalf("%s: submissions %+v", name, got.Submissions)
		}
	}
}

func TestADatedCRMRecordStaysWhereItWasFiledAndIsDeleted(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.Apply("tim", "crm", store.Change{CRM: crmChange()}); err != nil {
		t.Fatal(err)
	}
	// A note and an activity with the same id in two kinds do not collide.
	a := f.Store.Data().CRM.Activities[0]
	a.CreatedAt, a.Subject = "2027-03-01T10:00:00Z", "moved"
	if err := f.Store.Apply("tim", "edit", store.Change{CRM: store.CRMChange{Activities: []model.Activity{a},
		Notes: []model.Note{{ID: "a1", Body: "same id", At: "2027-01-01T00:00:00Z"}}}}); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Store.File("activities/2026/11/a1.yaml"); err != nil || !strings.Contains(got, "moved") {
		t.Fatalf("the activity moved: %v %q", err, got)
	}
	if _, err := f.Store.File("notes/2027/01/a1.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Apply("tim", "delete", store.Change{CRM: store.CRMChange{DeleteActivities: []string{"a1"}, DeleteDeals: []string{"d1"},
		DeleteNotes: []string{"n1"}, DeleteMail: []string{"t1"}, DeleteFiles: []string{"f1"}, DeleteForms: []string{"fm1"}, DeleteSubmissions: []string{"s1"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.File("activities/2026/11/a1.yaml"); err == nil {
		t.Fatal("the activity file is still there")
	}
	c := f.Store.Data().CRM
	if len(c.Activities)+len(c.Deals)+len(c.Mail)+len(c.Files)+len(c.Forms)+len(c.Submissions) != 0 || len(c.Notes) != 1 || c.Notes[0].Body != "same id" {
		t.Fatalf("after the delete %+v", c)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c := salestest.OpenAt(t, f.Remote).Data().CRM; len(c.Notes) != 1 || len(c.Activities) != 0 {
		t.Fatalf("another clone %+v", c)
	}
}

func TestUnknownKeysOfTheCRMConfigurationSurvive(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.CommitRaw("crm/pipelines.yaml", "pipelines:\n  - id: a\n    name: A\n    stages: []\nboards: {wide: true}\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.CommitRaw("crm/lists.yaml", "lost_reasons: [Timing]\n"); err != nil {
		t.Fatal(err)
	}
	c := f.Store.Data().CRM.Config
	if len(c.Pipelines) != 1 || !reflect.DeepEqual(c.Lists.LostReasons, []string{"Timing"}) || len(c.Lists.Sources) == 0 {
		t.Fatalf("a list the file leaves out keeps its default: %+v", c)
	}
	ps := append(slices.Clone(c.Pipelines), model.Pipeline{ID: "b", Name: "B"})
	if err := f.Store.Apply("tim", "add", store.Change{CRM: store.CRMChange{Pipelines: &ps}}); err != nil {
		t.Fatal(err)
	}
	raw, err := f.Store.File("crm/pipelines.yaml")
	if err != nil || !strings.Contains(raw, "wide: true") || !strings.Contains(raw, "name: B") {
		t.Fatalf("file %q %v", raw, err)
	}
}
