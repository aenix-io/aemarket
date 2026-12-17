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
}
