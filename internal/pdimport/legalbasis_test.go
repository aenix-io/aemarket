package pdimport

import (
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func TestPlanLegalBasis(t *testing.T) {
	r := plan(t)
	for _, p := range r.People {
		if p.LegalBasis == nil || p.LegalBasis.Basis != sales.BasisLegitimateInterest || p.LegalBasis.Source != "pipedrive" {
			t.Errorf("%s has a deal in Pipedrive: %+v", p.Name, p.LegalBasis)
		}
	}
	d := loadFixture(t)
	d.Deals = nil
	r, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range r.People {
		if p.LegalBasis == nil || p.LegalBasis.Basis != sales.BasisNone {
			t.Errorf("%s has no deal: %+v", p.Name, p.LegalBasis)
		}
	}
	// A basis recorded in aemarket stays.
	ds := existing()
	for i := range ds.People {
		ds.People[i].LegalBasis = &sales.LegalBasis{Basis: sales.BasisConsent, Source: "manual:tim"}
	}
	r, _ = Plan(d, ds, opts())
	for _, p := range r.People {
		if p.ID == "P-ALICE" && p.LegalBasis.Basis != sales.BasisConsent {
			t.Errorf("Alice's recorded consent stays: %+v", p.LegalBasis)
		}
	}

	// A record kept apart as a duplicate takes the narrower basis of the
	// record on file, and a re-run (the sync) keeps what is recorded.
	d = loadFixture(t)
	d.Persons = append(d.Persons, PDPerson{ID: 8, Name: "Rex", AddTime: "2026-03-01 10:00:00", OrgID: d.Persons[0].OrgID,
		Emails: []PDEmail{{Value: "alice@acme.io", Primary: true}}})
	ds = existing()
	for i := range ds.People {
		if ds.People[i].ID == "P-ALICE" {
			ds.People[i].LegalBasis = &sales.LegalBasis{Basis: sales.BasisNone, Source: "manual:tim", Note: "asked not to be mailed"}
		}
	}
	r, err = Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	var rex sales.Person
	for _, p := range r.People {
		if p.PipedriveID == 8 {
			rex = p
		}
	}
	if rex.ID == "" || rex.ID == "P-ALICE" || rex.LegalBasis == nil || rex.LegalBasis.Basis != sales.BasisNone {
		t.Fatalf("Rex, kept apart from Alice, takes her basis: %+v", rex)
	}
	again, err := Plan(d, apply(ds, r), opts())
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range again.People {
		if p.ID == rex.ID && (p.LegalBasis == nil || p.LegalBasis.Basis != sales.BasisNone) {
			t.Errorf("a re-run changes Rex's basis: %+v", p.LegalBasis)
		}
	}
}
