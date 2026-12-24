package crmbridge_test

import (
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/aenix-io/aemarket/internal/crmbridge"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/sales"
)

type world struct {
	*salestest.Fixture
	crm              crmapi.CRM
	acme, bridgewell crmapi.Company
	pipeline         sales.Pipeline
}

var str = salestest.Str

// setup is a CRM with a customer, a partner and a pipeline.
func setup(t *testing.T) *world {
	t.Helper()
	w := &world{Fixture: salestest.New(t)}
	w.crm = crmbridge.New(w.Svc, w.Store)
	probability := 20
	// The first pipeline holds talk proposals, not sales.
	salestest.Must[sales.Pipeline](t)(w.Svc.CreatePipeline("tim", service.PipelineInput{Name: str("Talks"), Kind: str("cfp"), Stages: &[]service.StageInput{{Name: str("Sent")}}}))
	w.pipeline = salestest.Must[sales.Pipeline](t)(w.Svc.CreatePipeline("tim", service.PipelineInput{Name: str("Sales"), Stages: &[]service.StageInput{
		{Name: str("Qualified"), Probability: &probability}, {Name: str("Won"), Kind: str("won")}, {Name: str("Lost"), Kind: str("lost")}}}))
	w.acme = salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Acme s.r.o.", Domain: "https://www.acme.co.uk/about"}))
	w.bridgewell = salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Bridgewell", Domain: "bridgewell.example"}))
	return w
}

func (w *world) openDeal(t *testing.T, title string) string {
	t.Helper()
	return salestest.Must[sales.DealView](t)(w.Svc.CreateDeal("tim", service.DealInput{Title: &title, CompanyID: &w.acme.ID, PipelineID: w.pipeline.ID})).ID
}

func is(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestCompany(t *testing.T) {
	w := setup(t)
	if got := salestest.Must[crmapi.Company](t)(w.crm.Company(w.acme.ID)); got != w.acme || got.Domain != "acme.co.uk" {
		t.Fatalf("company %+v", got)
	}
	if c := w.Store.Data().Companies; c[0].Segment != sales.SegmentOther || c[1].Segment != sales.SegmentOther {
		t.Fatal("a partner's customer became a target of outreach")
	}
	for _, id := range []string{"", "nobody"} {
		_, err := w.crm.Company(id)
		is(t, err, crmapi.ErrNotFound)
	}
	_, err := w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Acme", Domain: "acme.co.uk"})
	is(t, err, crmapi.ErrConflict)
	_, err = w.crm.CreateCompany("tim", crmapi.NewCompany{Domain: "nameless.example"})
	is(t, err, crmapi.ErrInvalid)
}

// TestMergedCompany: a module that kept the id of a merged company finds
// the survivor and sees that the id is another one.
func TestMergedCompany(t *testing.T) {
	w := setup(t)
	twin := salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Acme UK"}))
	anna := salestest.Must[sales.Person](t)(w.Svc.CreatePerson("tim", service.PersonInput{Name: str("Anna"), CompanyID: &twin.ID}))
	if _, err := w.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: w.acme.ID, OtherID: twin.ID}); err != nil {
		t.Fatal(err)
	}
	if got := salestest.Must[crmapi.Company](t)(w.crm.Company(twin.ID)); got.ID != w.acme.ID {
		t.Fatalf("the merged id finds %+v", got)
	}
	if ps := salestest.Must[[]crmapi.Person](t)(w.crm.People(twin.ID)); len(ps) != 1 || ps[0].ID != anna.ID {
		t.Fatalf("people %+v", ps)
	}
}

func TestPeople(t *testing.T) {
	w := setup(t)
	add := func(name, email, company string) sales.Person {
		return salestest.Must[sales.Person](t)(w.Svc.CreatePerson("tim", service.PersonInput{Name: &name, Email: &email, CompanyID: &company, Title: str("CTO")}))
	}
	boris := add("Boris", "boris@gmail.com", w.acme.ID)
	anna := add("Anna", "anna@acme.co.uk", w.acme.ID)
	add("Carl", "carl@bridgewell.example", w.bridgewell.ID)
	want := []crmapi.Person{
		{ID: anna.ID, Name: "Anna", Title: "CTO", Email: "anna@acme.co.uk", CompanyID: w.acme.ID},
		{ID: boris.ID, Name: "Boris", Title: "CTO", Email: "boris@gmail.com", FreeMail: true, CompanyID: w.acme.ID},
	}
	if got := salestest.Must[[]crmapi.Person](t)(w.crm.People(w.acme.ID)); !slices.Equal(got, want) {
		t.Fatalf("people %+v", got)
	}
	_, err := w.crm.People("nobody")
	is(t, err, crmapi.ErrNotFound)

	// Anna leaves: she works at no company on record.
	if _, err := w.Svc.MovePerson("tim", anna.ID, service.MoveInput{Employer: "Elsewhere"}); err != nil {
		t.Fatal(err)
	}
	if got := salestest.Must[crmapi.Person](t)(w.crm.Person(anna.ID)); got.CompanyID != "" {
		t.Fatalf("she still works at %s", got.CompanyID)
	}
	// Boris is deleted.
	if err := w.Svc.DeletePerson("tim", boris.ID); err != nil {
		t.Fatal(err)
	}
	_, err = w.crm.Person(boris.ID)
	is(t, err, crmapi.ErrNotFound)
}

func TestOverlaps(t *testing.T) {
	w := setup(t)
	open := w.openDeal(t, "Pilot")
	lost := w.openDeal(t, "Old one")
	reason := w.Store.Data().CRM.Config.Lists.LostReasons[0]
	if _, err := w.Svc.LoseDeal("tim", lost, service.LoseInput{Reason: reason}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		q    crmapi.Customer
		want []crmapi.OverlapReason
	}{
		{"a subdomain", crmapi.Customer{Name: "Something", Domain: "app.acme.co.uk"}, []crmapi.OverlapReason{crmapi.OverlapDomain}},
		{"the contact's address", crmapi.Customer{Name: "Something", ContactEmail: "anna@mail.acme.co.uk"}, []crmapi.OverlapReason{crmapi.OverlapContact}},
		{"the name without the legal form", crmapi.Customer{Name: "ACME, Ltd"}, []crmapi.OverlapReason{crmapi.OverlapName}},
		{"everything", crmapi.Customer{Name: "Acme", Domain: "acme.co.uk", ContactEmail: "a@acme.co.uk"},
			[]crmapi.OverlapReason{crmapi.OverlapDomain, crmapi.OverlapContact, crmapi.OverlapName}},
		{"another domain of the same suffix", crmapi.Customer{Name: "Other", Domain: "other.co.uk"}, nil},
		{"a public mail provider", crmapi.Customer{Name: "Other", ContactEmail: "a@gmail.com"}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := salestest.Must[[]crmapi.Overlap](t)(w.crm.Overlaps(c.q))
			if c.want == nil {
				if len(got) != 0 {
					t.Fatalf("overlaps %+v", got)
				}
				return
			}
			if len(got) != 1 || got[0].Company != w.acme || !slices.Equal(got[0].Reasons, c.want) {
				t.Fatalf("overlaps %+v", got)
			}
			if len(got[0].Deals) != 1 || got[0].Deals[0].ID != open {
				t.Fatalf("deals %+v, want only the open one", got[0].Deals)
			}
		})
	}
	_, err := w.crm.Overlaps(crmapi.Customer{ContactEmail: "a@gmail.com"})
	is(t, err, crmapi.ErrInvalid)
}

// TestCreatePartnerDealOnce: a registration approved twice at once makes
// one deal.
func TestCreatePartnerDealOnce(t *testing.T) {
	w := setup(t)
	in := crmapi.PartnerDeal{Registration: "r1", Title: "Acme platform", CompanyID: w.acme.ID, PartnerCompanyID: w.bridgewell.ID,
		Amount: 20000, Currency: "EUR", ExpectedClose: "2027-02-01"}
	ids := make([]string, 4)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			x, err := w.crm.CreatePartnerDeal("tim", in)
			if err != nil {
				t.Error(err)
			}
			ids[i] = x.ID
		})
	}
	wg.Wait()
	deals := w.Store.Data().CRM.Deals
	if len(deals) != 1 || len(slices.Compact(ids)) != 1 || ids[0] != deals[0].ID {
		t.Fatalf("%d deals, ids %v", len(deals), ids)
	}
	x := deals[0]
	if x.Status != sales.DealOpen || x.Source != "partner" || x.PipelineID != w.pipeline.ID || x.PartnerCompanyID != w.bridgewell.ID || x.Amount != 20000 || x.CreatedBy != "tim" {
		t.Fatalf("deal %+v", x)
	}
	if got := salestest.Must[crmapi.Deal](t)(w.crm.Deal(x.ID)); got.Status != crmapi.DealOpen || got.ClosedAt != "" {
		t.Fatalf("deal %+v", got)
	}

	// The same registration for another partner is a mistake, not a retry.
	other := salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Other partner"}))
	in.PartnerCompanyID = other.ID
	_, err := w.crm.CreatePartnerDeal("tim", in)
	is(t, err, crmapi.ErrConflict)
}

func TestCreatePartnerDealRefusals(t *testing.T) {
	w := setup(t)
	good := crmapi.PartnerDeal{Registration: "r1", Title: "Acme platform", CompanyID: w.acme.ID, PartnerCompanyID: w.bridgewell.ID}
	for _, c := range []struct {
		name  string
		spoil func(*crmapi.PartnerDeal)
		want  error
	}{
		{"no registration", func(p *crmapi.PartnerDeal) { p.Registration = "" }, crmapi.ErrInvalid},
		{"no title", func(p *crmapi.PartnerDeal) { p.Title = " " }, crmapi.ErrInvalid},
		{"a negative amount", func(p *crmapi.PartnerDeal) { p.Amount = -1 }, crmapi.ErrInvalid},
		{"an unknown customer", func(p *crmapi.PartnerDeal) { p.CompanyID = "nobody" }, crmapi.ErrNotFound},
		{"an unknown partner", func(p *crmapi.PartnerDeal) { p.PartnerCompanyID = "nobody" }, crmapi.ErrNotFound},
		{"the partner is the customer", func(p *crmapi.PartnerDeal) { p.PartnerCompanyID = p.CompanyID }, crmapi.ErrInvalid},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := good
			c.spoil(&in)
			_, err := w.crm.CreatePartnerDeal("tim", in)
			is(t, err, c.want)
		})
	}
	if n := len(w.Store.Data().CRM.Deals); n != 0 {
		t.Fatalf("%d deals after the refusals", n)
	}
}

func TestLinkPartner(t *testing.T) {
	w := setup(t)
	id := w.openDeal(t, "Pilot")
	for range 2 { // a retry changes nothing
		if got := salestest.Must[crmapi.Deal](t)(w.crm.LinkPartner("tim", id, w.bridgewell.ID)); got.PartnerCompanyID != w.bridgewell.ID {
			t.Fatalf("deal %+v", got)
		}
	}
	other := salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "Other partner"}))
	_, err := w.crm.LinkPartner("tim", id, other.ID)
	is(t, err, crmapi.ErrConflict)

	won := w.openDeal(t, "Won one")
	if _, err := w.Svc.WinDeal("tim", won); err != nil {
		t.Fatal(err)
	}
	_, err = w.crm.LinkPartner("tim", won, w.bridgewell.ID)
	is(t, err, crmapi.ErrConflict)
	if got := salestest.Must[crmapi.Deal](t)(w.crm.Deal(won)); got.Status != crmapi.DealWon || got.ClosedAt == "" {
		t.Fatalf("deal %+v", got)
	}
	_, err = w.crm.LinkPartner("tim", "nobody", w.bridgewell.ID)
	is(t, err, crmapi.ErrNotFound)
}

func TestEmployees(t *testing.T) {
	w := setup(t)
	p := access.Policy{Admins: []string{"tim"}, Users: map[string]access.User{
		"tim": {Name: "Tim Admin", GitHub: "tim"}, "vera": {GitHub: "vera", Emails: []string{"vera@seller.example"}}, "gone": {GitHub: "gone"},
	}, Bindings: []access.Binding{{Role: "portal", Users: []string{"vera"}}}}
	if err := w.Store.SetPolicy("tim", p); err != nil {
		t.Fatal(err)
	}
	want := []crmapi.Employee{{Login: "tim", Name: "Tim Admin", Portal: true, Admin: true}, {Login: "vera", Name: "vera", Email: "vera@seller.example", Portal: true}}
	if got := salestest.Must[[]crmapi.Employee](t)(w.crm.Employees()); !slices.Equal(got, want) {
		t.Errorf("employees %+v, want %+v", got, want)
	}
	for _, login := range []string{"", "gone", "stranger"} {
		_, err := w.crm.Employee(login)
		is(t, err, crmapi.ErrNotFound)
	}
}

func TestOtherDomain(t *testing.T) {
	w := setup(t)
	bare := salestest.Must[crmapi.Company](t)(w.crm.CreateCompany("tim", crmapi.NewCompany{Name: "No domain"}))
	for _, c := range []struct {
		email, company string
		other, free    bool
	}{
		{"a@acme.co.uk", w.acme.ID, false, false},
		{"a@mail.acme.co.uk", w.acme.ID, false, false},
		{"a@acme.uk", w.acme.ID, true, false},
		{"a@other.co.uk", w.acme.ID, true, false},
		{"a@gmail.com", w.acme.ID, false, true},
		{"a@acme.co.uk", bare.ID, true, false},
		{"", w.acme.ID, false, false},
	} {
		p := salestest.Must[sales.Person](t)(w.Svc.CreatePerson("tim", service.PersonInput{Name: str("X " + c.email + c.company), Email: &c.email, CompanyID: &c.company}))
		got := salestest.Must[crmapi.Person](t)(w.crm.Person(p.ID))
		if got.OtherDomain != c.other || got.FreeMail != c.free {
			t.Errorf("%s at %s: %+v", c.email, c.company, got)
		}
		if err := w.Svc.DeletePerson("tim", p.ID); err != nil {
			t.Fatal(err)
		}
	}
}
