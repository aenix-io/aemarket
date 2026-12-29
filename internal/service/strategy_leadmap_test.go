package service_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A reader of the strategy sees the lead map's counts; the titles and the
// ids of the deals and companies only with the right to read the CRM.
func TestLeadMapRights(t *testing.T) {
	f := salestest.New(t)
	plan, err := os.ReadFile("../../pkg/sales/testdata/strategy/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	admin := service.Visitor{Login: "root", CanRead: true, CanWrite: true, CanAdmin: true}
	if _, err := f.Svc.ImportStrategy(admin, 2027, service.StrategyImportInput{Plan: string(plan)}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Apply("tim", "seed", store.Change{
		Companies: []model.Company{{ID: "acme", Name: "Acme"}},
		People:    []model.Person{{ID: "ann", Name: "Ann", CompanyID: "acme", Tags: []string{"Expo EU"}}},
		CRM: store.CRMChange{Deals: []model.Deal{
			{ID: "secret-deal", Title: "The secret project", PersonIDs: []string{"ann"}, Status: model.DealLead, CreatedAt: "2026-03-30"},
		}},
	}); err != nil {
		t.Fatal(err)
	}

	full, err := f.Svc.StrategyLeadMap(service.Visitor{Login: "planner", CanRead: true, CanStrategyRead: true}, 2027, model.LeadMapQuery{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(full)
	if !strings.Contains(string(raw), "The secret project") || !strings.Contains(string(raw), "secret-deal") || full.Redacted {
		t.Errorf("a reader of the CRM sees no titles or ids: %s", raw)
	}

	counts, err := f.Svc.StrategyLeadMap(service.Visitor{Login: "board", CanStrategyRead: true}, 2027, model.LeadMapQuery{Unit: model.LeadUnitCompanies})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = json.Marshal(counts)
	for _, leak := range []string{"The secret project", "secret-deal", "acme", "Acme"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("without the right to read the CRM the map shows %q", leak)
		}
	}
	if !counts.Redacted || counts.Deals != 1 || counts.ByCohort[0].Reach[0].Count != 1 {
		t.Errorf("the counts go too: %s", raw)
	}

	if _, err := f.Svc.StrategyLeadMap(service.Visitor{Login: "viewer", CanRead: true}, 2027, model.LeadMapQuery{}); err == nil || !strings.Contains(err.Error(), "right to read") {
		t.Errorf("a viewer reads the map: %v", err)
	}
	if _, err := f.Svc.StrategyLeadMap(admin, 2027, model.LeadMapQuery{From: "March"}); err == nil {
		t.Error("a period that is no day is taken")
	}
	if _, err := f.Svc.StrategyLeadMap(admin, 2027, model.LeadMapQuery{Unit: "people"}); err == nil {
		t.Error("an unknown unit is taken")
	}
}
