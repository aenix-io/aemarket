package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Pipeline screen reads the CRM's own deals: no Pipedrive, no refusal
// when it is not connected, the deals of the outreach linked to their
// companies, values in the report currency.
func TestPipelineReportReadsTheCRM(t *testing.T) {
	f := salestest.New(t)
	f.PD.ConfiguredOff = true
	empty := salestest.Must[model.Report](t)(f.Svc.Report(context.Background(), false))
	if empty.Totals.OpenCount != 0 || empty.Currency != "USD" || len(empty.FromSales) != 0 {
		t.Fatalf("an empty CRM: %+v", empty)
	}

	p := pipeline(t, f)
	co, anna := acme(t, f)
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: anna.ID}))
	handed := salestest.Must[model.DealView](t)(f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{}))
	salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Big"), CompanyID: &co.ID, PipelineID: p.ID, StageID: p.Stages[1].ID,
		Amount: fp(1000), Currency: salestest.Str("EUR")}))
	won := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Done"), CompanyID: &co.ID, PipelineID: p.ID, Amount: fp(500)}))
	salestest.Must[model.DealView](t)(f.Svc.MoveDeal("tim", won.ID, service.DealMoveInput{StageID: p.Stages[2].ID}))
	salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Maybe"), CompanyID: &co.ID, Amount: fp(9000)}))

	r := salestest.Must[model.Report](t)(f.Svc.Report(context.Background(), true))
	if r.Totals.OpenCount != 2 || r.Totals.OpenValue != 1080 || r.Totals.WeightedValue != 648 {
		t.Fatalf("open pipeline (leads stay out, EUR at 1.08, Proposal at 60%%): %+v", r.Totals)
	}
	if r.Totals.Won30dCount != 1 || r.Totals.Won30dValue != 500 {
		t.Fatalf("won: %+v", r.Totals)
	}
	if len(r.Pipelines) != 1 || r.Pipelines[0].Name != "Sales" || len(r.Pipelines[0].Stages) != 2 || r.Pipelines[0].Stages[1].Count != 1 {
		t.Fatalf("the working stages of the pipeline: %+v", r.Pipelines)
	}
	if len(r.FromSales) != 1 || r.FromSales[0].CompanyID != co.ID || r.FromSales[0].URL != "/crm/deals/"+handed.ID || r.FromSales[0].Org != "Acme" {
		t.Fatalf("the hand-over links back to the company and the deal: %+v", r.FromSales)
	}
}
