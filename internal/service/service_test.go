package service_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestWritesAreCommittedPushedAndReadBackByAnotherClone(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme GmbH"), Domain: salestest.Str("https://www.acme.com")}))
	p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna Berg"), CompanyID: &co.ID}))
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: p.ID, URL: "https://linkedin.com/feed/1"}))
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := salestest.OpenAt(t, f.Remote).Data()
	if len(d.Companies) != 1 || d.Companies[0].Domain != "acme.com" || len(d.People) != 1 || len(d.Touches) != 1 {
		t.Fatalf("the other clone reads %+v", d)
	}
	tch := d.Touches[0]
	if tch.CompanyID != co.ID || tch.By != "tim" || tch.At != "2026-12-01" {
		t.Fatalf("touch = %+v: it carries the person's company, the actor and today", tch)
	}
}

func TestConcurrentWritersBothLand(t *testing.T) {
	f := salestest.New(t)
	otherStore := salestest.OpenAt(t, f.Remote)
	other := salestest.NewService(otherStore, nil)
	salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("One")}))
	salestest.Must[model.Company](t)(other.CreateCompany("kvaps", service.CompanyInput{Name: salestest.Str("Two")}))
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The second push is rejected, fetched, replayed and pushed again.
	if err := otherStore.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(salestest.OpenAt(t, f.Remote).Data().Companies); n != 2 {
		t.Fatalf("companies on the remote = %d, want both", n)
	}
	if n := len(otherStore.Data().Companies); n != 2 {
		t.Fatalf("the replaying clone reloads what it fetched: %d", n)
	}
}

func TestUnknownKeysSurviveARewrite(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	co.Extra = map[string]any{"crm_score": 42}
	if err := f.Store.Apply("tim", "a newer writer", store.Change{Companies: []model.Company{co}}); err != nil {
		t.Fatal(err)
	}
	salestest.Must[model.Company](t)(f.Svc.UpdateCompany("tim", co.ID, service.CompanyInput{Notes: salestest.Str("hello")}))
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := salestest.OpenAt(t, f.Remote).Data().Companies[0]
	if got.Notes != "hello" || got.Extra["crm_score"] != 42 {
		t.Fatalf("company = %+v", got)
	}
}

func TestDuplicatesAreRefused(t *testing.T) {
	f := salestest.New(t)
	salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Domain: salestest.Str("acme.com")}))
	_, err := f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("ACME Inc."), Domain: salestest.Str("other.com")})
	if e, ok := service.AsError(err); !ok || e.Status != http.StatusConflict {
		t.Fatalf("same name with a legal suffix: %v", err)
	}
	salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("A"), LinkedIn: salestest.Str("https://www.linkedin.com/in/a/")}))
	if _, err := f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("A again"), LinkedIn: salestest.Str("linkedin.com/in/A")}); err == nil {
		t.Fatal("the same LinkedIn profile twice")
	}
}

func TestMovePersonKeepsHistoryAndMakesAlumni(t *testing.T) {
	f := salestest.New(t)
	a := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	b := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Beta")}))
	p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), Title: salestest.Str("CTO"), CompanyID: &a.ID}))
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: p.ID}))

	gone := salestest.Must[model.Person](t)(f.Svc.MovePerson("tim", p.ID, service.MoveInput{Employer: "NVIDIA", Title: "Director"}))
	if !gone.Alumni || gone.CompanyID != "" || gone.Employer != "NVIDIA" || gone.Title != "Director" ||
		len(gone.History) != 1 || gone.History[0] != (model.Employment{CompanyID: a.ID, CompanyName: "Acme", Title: "CTO", Until: "2026-12-01"}) {
		t.Fatalf("moved to an untracked company: %+v", gone)
	}
	v := f.Svc.View()
	for _, c := range v.Companies {
		if c.ID == a.ID && (c.CanPush || c.PeopleCount != 0) {
			t.Fatalf("Acme lost its only commercial contact: %+v", c)
		}
	}
	back := salestest.Must[model.Person](t)(f.Svc.MovePerson("tim", p.ID, service.MoveInput{CompanyID: b.ID}))
	if back.Alumni || back.CompanyID != b.ID || len(back.History) != 2 || back.History[1].CompanyName != "NVIDIA" {
		t.Fatalf("joined a tracked company: %+v", back)
	}
}

func TestAddSignalsSkipsDuplicatesAndInvalid(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	in := []service.SignalInput{
		{CompanyID: co.ID, Category: "news", Title: "Acme exits VMware", URL: "https://news/1", Relevance: 3, At: "2026-11-28"},
		{CompanyID: co.ID, Category: "news", Title: "Same story again", URL: "https://news/1/"},
		{CompanyID: co.ID, Category: "gossip", Title: "Bad category"},
		{CompanyID: "nope", Category: "news", Title: "Unknown company"},
		{CompanyID: co.ID, Category: "appearance", Title: "KubeCon talk", URL: "https://kubecon/1"},
	}
	res := salestest.Must[service.SignalResult](t)(f.Svc.AddSignals("claude", "agent", in))
	if len(res.Added) != 2 || len(res.Skipped) != 3 {
		t.Fatalf("added %d skipped %v", len(res.Added), res.Skipped)
	}
	if res.Added[1].Format != "talk" || res.Added[0].Source != "agent" {
		t.Fatalf("appearance defaults to a talk, source is kept: %+v", res.Added)
	}
	again := salestest.Must[service.SignalResult](t)(f.Svc.AddSignals("claude", "agent", in[:1]))
	if len(again.Added) != 0 {
		t.Fatal("re-running a batch must not duplicate")
	}
}

func TestImportCSVDryRunWritesNothing(t *testing.T) {
	f := salestest.New(t)
	csv := "First Name,Last Name,Title,Company,Website\nAnna,Berg,CTO,Acme,acme.com\n"
	plan := salestest.Must[model.ImportPlan](t)(f.Svc.ImportCSV("tim", csv, "integrator", 2, true))
	if plan.Created.People != 1 || len(f.Store.Data().People) != 0 {
		t.Fatalf("dry run: %+v, people on file %d", plan.Created, len(f.Store.Data().People))
	}
	salestest.Must[model.ImportPlan](t)(f.Svc.ImportCSV("tim", csv, "integrator", 2, false))
	d := f.Store.Data()
	if len(d.People) != 1 || len(d.Companies) != 1 || d.Companies[0].Segment != model.SegmentIntegrator {
		t.Fatalf("imported %+v", d)
	}
	if _, err := f.Svc.ImportCSV("tim", csv, "vip", 0, true); err == nil {
		t.Fatal("an unknown segment is refused")
	}
}

func TestPushWaitsForACommercialAnswer(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), Email: salestest.Str("anna@acme.com"), CompanyID: &co.ID}))
	bo := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bo"), CompanyID: &co.ID}))
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "replied", PersonID: anna.ID, Note: "interested"}))

	_, err := f.Svc.Push(context.Background(), "tim", co.ID, nil)
	if e, ok := service.AsError(err); !ok || e.Code != "notReadyForPipedrive" || len(f.PD.SentOrgs) != 0 {
		t.Fatalf("a reply is not a commercial answer: %v", err)
	}
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: anna.ID}))
	f.Svc.PipedriveReadOnly = true
	if _, err := f.Svc.Push(context.Background(), "tim", co.ID, nil); err == nil || len(f.PD.SentOrgs) != 0 {
		t.Fatalf("a read-only server creates nothing in Pipedrive: %v", err)
	}
	f.Svc.PipedriveReadOnly = false
	res := salestest.Must[service.PushResult](t)(f.Svc.Push(context.Background(), "tim", co.ID, nil))
	if res.DealID != 7 || len(f.PD.SentPersons) != 1 || f.PD.SentPersons[0].Email != "anna@acme.com" || f.PD.SentDeals[0].PersonID != 101 {
		t.Fatalf("pushed %+v persons %+v deals %+v — only Anna answered, and she is the contact", res, f.PD.SentPersons, f.PD.SentDeals)
	}
	if f.PD.SentDeals[0].Title != "Acme — Cozystack" || !strings.Contains(f.PD.SentNotes[0], "interested") {
		t.Fatalf("deal %+v note %q", f.PD.SentDeals[0], f.PD.SentNotes[0])
	}
	if _, err := f.Svc.Push(context.Background(), "tim", co.ID, []string{bo.ID}); err == nil {
		t.Fatal("a company is pushed once")
	}
	for _, c := range f.Svc.View().Companies {
		if c.ID == co.ID && c.Stage != model.CompanyPipedrive {
			t.Fatalf("stage after the push = %s", c.Stage)
		}
	}
}

func TestWritesDuringPushesAllLand(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 40; i++ {
			if err := f.Store.Sync(context.Background()); err != nil {
				t.Errorf("sync %d: %v", i, err)
				return
			}
		}
	}()
	for i := 0; i < 40; i++ {
		salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_company_post", CompanyID: co.ID}))
	}
	<-done
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(salestest.OpenAt(t, f.Remote).Data().Touches); n != 40 {
		t.Fatalf("touches on the remote = %d, want 40", n)
	}
}
