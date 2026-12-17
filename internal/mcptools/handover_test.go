package mcptools_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// crm_create_deal_from_company is the CRM hand-over of an outreach company;
// the old sales_push_to_pipedrive stays as a deprecated alias that does the
// same and creates nothing in Pipedrive. sales_pipeline reads the CRM.
func TestMCPCreateDealFromCompany(t *testing.T) {
	f := salestest.New(t)
	f.PD.ConfiguredOff = true
	p := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Sales"), Stages: &[]service.StageInput{
		{Name: salestest.Str("Qualified")}, {Name: salestest.Str("Proposal")}}}))
	cs := connectMCP(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := map[string]string{}
	for _, tl := range res.Tools {
		desc[tl.Name] = tl.Description
	}
	if _, ok := desc["crm_create_deal_from_company"]; !ok {
		t.Fatal("crm_create_deal_from_company is missing")
	}
	if !strings.HasPrefix(desc["sales_push_to_pipedrive"], "Deprecated: use crm_create_deal_from_company.") {
		t.Fatalf("the alias says it is deprecated: %q", desc["sales_push_to_pipedrive"])
	}

	for i, tool := range []string{"crm_create_deal_from_company", "sales_push_to_pipedrive"} {
		co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str([]string{"Acme", "Globex"}[i])}))
		anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
		bo := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bo"), CompanyID: &co.ID}))
		if _, isErr := callTool(t, cs, tool, map[string]any{"company_id": co.ID}); !isErr {
			t.Fatalf("%s: refused before a commercial answer", tool)
		}
		salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: anna.ID}))
		d, isErr := callTool(t, cs, tool, map[string]any{"company_id": co.ID, "person_ids": []string{bo.ID}})
		if isErr || d["pipeline_id"] != p.ID || d["company"] != co.Name || len(d["people"].([]any)) != 1 || d["people"].([]any)[0] != "Bo" {
			t.Fatalf("%s: %v", tool, d)
		}
		if _, isErr := callTool(t, cs, tool, map[string]any{"company_id": co.ID}); !isErr {
			t.Fatalf("%s: a second deal for the same company", tool)
		}
	}
	if len(f.PD.SentOrgs) != 0 || len(f.PD.SentDeals) != 0 {
		t.Fatal("nothing goes to Pipedrive")
	}

	rep, isErr := callTool(t, cs, "sales_pipeline", map[string]any{})
	if isErr || rep["totals"].(map[string]any)["open_count"] != 2.0 || len(rep["from_sales"].([]any)) != 2 {
		t.Fatalf("the pipeline report reads the CRM without Pipedrive: %v", rep)
	}
}
