package sales

import (
	"testing"
	"time"
)

func TestAClosedDealKeepsItsRate(t *testing.T) {
	st := Settings{Currency: "EUR", FX: map[string]float64{"USD": 0.9}}
	d := Deal{ID: "d1", Title: "Acme", Status: DealWon, Amount: 1000, Currency: "USD"}
	FixFX(&d, st)
	if d.ClosedFX == nil || d.ClosedFX.Rate != 0.9 {
		t.Fatalf("fixed: %+v", d.ClosedFX)
	}
	st.FX["USD"] = 0.5
	if v := DeriveDeal(d, CRMConfig{}, st, time.Now()); v.AmountReport != 900 {
		t.Fatalf("won deal moved with the table: %v", v.AmountReport)
	}
	d.Status = DealOpen
	FixFX(&d, st)
	if d.ClosedFX != nil {
		t.Fatal("an open deal keeps a close rate")
	}
	if v := DeriveDeal(d, CRMConfig{}, st, time.Now()); v.AmountReport != 500 {
		t.Fatalf("open deal: %v", v.AmountReport)
	}
}
