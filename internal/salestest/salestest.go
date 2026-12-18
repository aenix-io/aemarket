// Package salestest is the test fixture the sales packages share: a module
// over a real (bare, on-disk) remote with a pinned clock, and a Pipedrive
// fake that records what a hand-over sends.
package salestest

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/connectors/fake"
	"github.com/aenix-io/aemarket/internal/pipedrive"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Today is the day the fixture's clock stands on.
var Today = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// Fixture is a sales module over a bare remote.
type Fixture struct {
	Remote gitstore.Remote
	Store  *store.Store
	Svc    *service.Service
	PD     *FakePD
}

// BareRemote is an empty bare repository in a temporary directory.
func BareRemote(t testing.TB) gitstore.Remote {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "sales.git")
	if _, err := git.PlainInit(dir, true); err != nil {
		t.Fatal(err)
	}
	return gitstore.Remote{URL: dir}
}

// OpenAt opens a fresh clone of remote.
func OpenAt(t testing.TB, remote gitstore.Remote) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "clone"), remote,
		gitstore.Options{Committer: gitstore.Identity{Name: "aeman", Email: "aeman@test"}}, nil)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	return st
}

// NewService is a service over st with the fixture's clock in UTC.
func NewService(st *store.Store, pd service.Pipedrive) *service.Service {
	svc := service.NewService(st, pd)
	svc.Location = time.UTC
	svc.Now = func() time.Time { return Today }
	return svc
}

// New is a module over a fresh bare remote.
func New(t testing.TB) *Fixture {
	t.Helper()
	f := &Fixture{Remote: BareRemote(t), PD: &FakePD{}}
	f.Store = OpenAt(t, f.Remote)
	f.Svc = NewService(f.Store, f.PD)
	return f
}

// Must unwraps a (value, error) pair, failing the test on the error.
func Must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// Str is a pointer to s, for the optional input fields.
func Str(s string) *string { return &s }

// FakePD records what a push sends to Pipedrive.
type FakePD struct {
	ConfiguredOff bool
	SentOrgs      []string
	SentPersons   []pipedrive.NewPerson
	SentDeals     []pipedrive.NewDeal
	SentNotes     []string
}

// Configured is on unless switched off.
func (p *FakePD) Configured() bool { return !p.ConfiguredOff }

// AppURL is the account's address.
func (p *FakePD) AppURL() string { return "https://acme.pipedrive.com" }

// DealURL is the one deal's page.
func (p *FakePD) DealURL(int64) string { return "https://acme.pipedrive.com/deal/7" }

// Pipelines is one pipeline.
func (p *FakePD) Pipelines(context.Context) ([]model.PDPipeline, error) {
	return []model.PDPipeline{{ID: 1, Name: "Sales"}}, nil
}

// Stages is one stage.
func (p *FakePD) Stages(context.Context) ([]model.PDStage, error) {
	return []model.PDStage{{ID: 10, PipelineID: 1, Name: "Qualified", Order: 1, Probability: 20}}, nil
}

// Deals is one open deal.
func (p *FakePD) Deals(context.Context) ([]model.PDDeal, error) {
	return []model.PDDeal{{ID: 7, Title: "Acme — Cozystack", Value: 1000, Status: "open", PipelineID: 1, StageID: 10, AddTime: "2026-11-20 10:00:00"}}, nil
}

// FindOrCreateOrg records the organisation.
func (p *FakePD) FindOrCreateOrg(_ context.Context, name string) (int64, error) {
	p.SentOrgs = append(p.SentOrgs, name)
	return 3, nil
}

// CreatePerson records the person.
func (p *FakePD) CreatePerson(_ context.Context, np pipedrive.NewPerson) (int64, error) {
	p.SentPersons = append(p.SentPersons, np)
	return int64(100 + len(p.SentPersons)), nil
}

// CreateDeal records the deal.
func (p *FakePD) CreateDeal(_ context.Context, d pipedrive.NewDeal) (int64, error) {
	p.SentDeals = append(p.SentDeals, d)
	return 7, nil
}

// AddNote records the note.
func (p *FakePD) AddNote(_ context.Context, _, _ int64, html string) error {
	p.SentNotes = append(p.SentNotes, html)
	return nil
}

// V3 switches on the fake connectors, a secret box and the executor over
// the fixture's clock; the fake mail world is returned.
func (f *Fixture) V3(t testing.TB) *fake.Hub {
	t.Helper()
	hub := fake.NewHub()
	box, err := secretbox.New("the fixture's secret key, long enough")
	if err != nil {
		t.Fatal(err)
	}
	reg := &connectors.Registry{CRM: f.PD, Enrichers: []connectors.Enricher{fake.Enricher{}, fake.Enricher{Source: "clay"}},
		Mail: fake.Mail{Hub: hub}, Warmup: fake.Warmup{Hub: hub}, SecretKey: true, Fake: true}
	exec := sequences.New(f.Store, reg, box)
	exec.Now, exec.Location = f.Svc.Now, time.UTC
	f.Svc.V3 = service.V3{Reg: reg, Box: box, Exec: exec, FakeHub: hub}
	return hub
}

// MailTemplates are the account's two mail templates, one of them deleted
// on the Pipedrive side and so left out as the client leaves it out.
func (p *FakePD) MailTemplates(context.Context) ([]pipedrive.MailTemplate, error) {
	return []pipedrive.MailTemplate{
		{ID: 1, Name: "Follow up", Subject: "Follow up to our meeting", Content: "<div>Hi [first name],</div><br><div>Thank you for the call.</div>"},
		{ID: 4, Name: "Intro template", Subject: "Intro", Content: "<p>Hello</p>"},
	}, nil
}

// RecordLabels labels Pipedrive organization 7 and person 9.
func (p *FakePD) RecordLabels(context.Context) (pipedrive.Labels, error) {
	return pipedrive.Labels{Orgs: map[int64][]string{7: {"Customer", "Hot lead"}}, Persons: map[int64][]string{9: {"Champion"}}}, nil
}
