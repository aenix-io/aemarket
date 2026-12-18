package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestMailTemplates(t *testing.T) {
	f := salestest.New(t)
	if _, err := f.Svc.PutMailTemplate("tim", model.MailTemplate{Name: " ", Body: "x"}); err == nil {
		t.Fatal("a template without a name")
	}
	if _, err := f.Svc.PutMailTemplate("tim", model.MailTemplate{Name: "x", Body: "\n "}); err == nil {
		t.Fatal("a template without a body")
	}
	a := salestest.Must[model.MailTemplate](t)(f.Svc.PutMailTemplate("tim", model.MailTemplate{Name: "Recap", Subject: "Recap of our call", Body: "Hi {{first_name}},\n"}))
	if a.ID == "" || a.CreatedBy != "tim" || a.Body != "Hi {{first_name}}," {
		t.Fatalf("created %+v", a)
	}
	b := salestest.Must[model.MailTemplate](t)(f.Svc.PutMailTemplate("kvaps", model.MailTemplate{Name: "Agenda", Body: "The agenda"}))
	if got := f.Svc.MailTemplates(); len(got) != 2 || got[0].Name != "Agenda" || got[1].Name != "Recap" {
		t.Fatalf("by name %+v", got)
	}
	a.Body = "Hello {{first_name}}"
	edited := salestest.Must[model.MailTemplate](t)(f.Svc.PutMailTemplate("kvaps", a))
	if edited.CreatedBy != "tim" || edited.Body != "Hello {{first_name}}" {
		t.Fatalf("an edit keeps the author %+v", edited)
	}
	if _, err := f.Svc.PutMailTemplate("tim", model.MailTemplate{ID: "nope", Name: "x", Body: "y"}); err == nil {
		t.Fatal("editing a missing template")
	}
	if err := f.Svc.DeleteMailTemplate("tim", b.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.Svc.DeleteMailTemplate("tim", b.ID); err == nil {
		t.Fatal("deleting it twice")
	}
	// The templates survive a reload of the store.
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := salestest.NewService(salestest.OpenAt(t, f.Remote), f.PD)
	if got := again.MailTemplates(); len(got) != 1 || got[0].Body != "Hello {{first_name}}" {
		t.Fatalf("after a reload %+v", got)
	}
}

func TestImportPipedriveTemplates(t *testing.T) {
	f := salestest.New(t)
	r, err := f.Svc.ImportPipedriveTemplates(context.Background(), "tim")
	if err != nil || r.Added != 2 || r.Already != 0 {
		t.Fatalf("first import %+v %v", r, err)
	}
	got := f.Svc.MailTemplates()
	if len(got) != 2 || got[0].Name != "Follow up" || got[0].PipedriveID != 1 || got[0].Subject != "Follow up to our meeting" ||
		!strings.Contains(got[0].Body, "Hi {{first_name}},") || strings.Contains(got[0].Body, "<div>") {
		t.Fatalf("imported %+v", got)
	}
	// An edit made here stays: the next import adds nothing.
	got[0].Body = "Mine"
	salestest.Must[model.MailTemplate](t)(f.Svc.PutMailTemplate("tim", got[0]))
	r, err = f.Svc.ImportPipedriveTemplates(context.Background(), "tim")
	if err != nil || r.Added != 0 || r.Already != 2 {
		t.Fatalf("second import %+v %v", r, err)
	}
	if f.Svc.MailTemplates()[0].Body != "Mine" {
		t.Fatal("the edit was overwritten")
	}
	f.PD.ConfiguredOff = true
	if _, err := f.Svc.ImportPipedriveTemplates(context.Background(), "tim"); err == nil {
		t.Fatal("without Pipedrive")
	}
}

func TestPipedriveMerge(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hi [first name],", "Hi {{first_name}},"},
		{"Hi [Имя], from [Sender name]", "Hi {{first_name}}, from {{my_name}}"},
		{"One week to go — ![field={deal};placeholder={Tour city};name={Tour city};key={81b7};value={};]", "One week to go — [Tour city]"},
		{"[field={person};placeholder={First name};name={First name};key={x};value={};] at [Organization name]", "{{first_name}} at {{company}}"},
		{"[Feature #1] stays", "[Feature #1] stays"},
	}
	for _, c := range cases {
		if got := service.PipedriveMerge(c.in); got != c.want {
			t.Errorf("PipedriveMerge(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
