package mcptools_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// rowsOf are the rows of one group of a sales_actions answer.
func rowsOf(t *testing.T, out map[string]any, kind string) []map[string]any {
	t.Helper()
	for _, g := range out["groups"].([]any) {
		g := g.(map[string]any)
		if g["kind"] == kind {
			rows := []map[string]any{}
			for _, r := range g["items"].([]any) {
				rows = append(rows, r.(map[string]any))
			}
			return rows
		}
	}
	t.Fatalf("no group %s in %v", kind, out)
	return nil
}

func TestMCPAssistantPrepares(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	bo := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bo"), CompanyID: &co.ID}))
	gone := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Gone"), CompanyID: &co.ID}))
	leo := connectMCP(t, f, service.Visitor{Login: "leo", CanRead: true, CanWrite: true})
	owner := connectMCP(t, f, service.Visitor{Login: "tym83", CanRead: true, CanWrite: true})

	if out, isErr := callTool(t, leo, "sales_exclude_person", map[string]any{"person_id": gone.ID, "reason": "broken_account", "note": "profile gone"}); isErr || out["excluded"] == nil {
		t.Fatalf("exclude: %v", out)
	}
	if _, isErr := callTool(t, leo, "sales_exclude_person", map[string]any{"person_id": gone.ID, "reason": "bored"}); !isErr {
		t.Fatal("an unknown reason is refused")
	}
	if out, isErr := callTool(t, leo, "sales_set_post", map[string]any{"person_id": anna.ID, "url": "https://li/p/1", "about": "On VMware exits"}); isErr || out["post"] == nil {
		t.Fatalf("post: %v", out)
	}
	if out, isErr := callTool(t, leo, "sales_prepare", map[string]any{"person_ids": []string{anna.ID}, "company_ids": []string{co.ID}}); isErr || len(out["prepared"].([]any)) != 2 {
		t.Fatalf("prepare: %v", out)
	}

	all, _ := callTool(t, leo, "sales_actions", map[string]any{})
	start := rowsOf(t, all, model.ActionStart)
	if len(start) != 2 {
		t.Fatalf("start warming lists Anna and Bo, not the excluded: %v", start)
	}
	for _, r := range start {
		if r["person_id"] == gone.ID {
			t.Fatal("the excluded person is listed")
		}
		if r["person_id"] == anna.ID && (r["post"].(map[string]any)["about"] != "On VMware exits" || r["prepared"].(map[string]any)["for"] != "tym83") {
			t.Fatalf("Anna's row carries the post and the mark: %v", r)
		}
	}
	mine, _ := callTool(t, owner, "sales_actions", map[string]any{"view": "prepared"})
	if s := rowsOf(t, mine, model.ActionStart); len(s) != 1 || s[0]["person_id"] != anna.ID {
		t.Fatalf("prepared for the caller: %v", s)
	}
	if u := rowsOf(t, mine, model.ActionUpdate); len(u) != 1 || u[0]["company_id"] != co.ID {
		t.Fatalf("the company's row is prepared too: %v", u)
	}
	leos, _ := callTool(t, leo, "sales_actions", map[string]any{"view": "prepared"})
	if s := rowsOf(t, leos, model.ActionStart); len(s) != 0 {
		t.Fatalf("nothing is prepared for leo: %v", s)
	}
	forOwner, _ := callTool(t, leo, "sales_actions", map[string]any{"view": "prepared", "for": "tym83"})
	if s := rowsOf(t, forOwner, model.ActionStart); len(s) != 1 {
		t.Fatalf("for named: %v", s)
	}
	if _, isErr := callTool(t, leo, "sales_actions", map[string]any{"view": "mine"}); !isErr {
		t.Fatal("an unknown view is refused")
	}

	today, _ := callTool(t, owner, "sales_today", map[string]any{"view": "prepared"})
	batch := today["batch"].([]any)
	if len(batch) != 1 {
		t.Fatalf("today's batch, prepared: %v", batch)
	}
	people := batch[0].(map[string]any)["people"].([]any)
	if len(people) != 1 || people[0].(map[string]any)["post"] == nil {
		t.Fatalf("only Anna, with her post: %v", people)
	}
	if out, _ := callTool(t, leo, "sales_today", map[string]any{}); len(out["batch"].([]any)[0].(map[string]any)["people"].([]any)) != 2 {
		t.Fatalf("every active person of the batch: %v", out["batch"])
	}

	if out, isErr := callTool(t, leo, "sales_unprepare", map[string]any{"person_ids": []string{anna.ID}}); isErr || len(out["prepared"].([]any)) != 1 {
		t.Fatalf("unprepare: %v", out)
	}
	if out, isErr := callTool(t, leo, "sales_clear_post", map[string]any{"person_id": anna.ID}); isErr || out["post"] != nil {
		t.Fatalf("clear post: %v", out)
	}
	if d, isErr := callTool(t, leo, "sales_dossier", map[string]any{"person_id": gone.ID}); isErr || d["person"].(map[string]any)["excluded"] == nil {
		t.Fatalf("an excluded person's dossier: %v", d)
	}
	if out, isErr := callTool(t, leo, "sales_restore_person", map[string]any{"person_id": gone.ID}); isErr || out["excluded"] != nil {
		t.Fatalf("restore: %v", out)
	}

	up, isErr := callTool(t, leo, "sales_update_company", map[string]any{"company_id": co.ID, "owner": "tym83", "tier": 1, "industry": "Telecom", "parked": false})
	if isErr || up["owner"] != "tym83" || up["tier"].(float64) != 1 || up["industry"] != "Telecom" || up["name"] != "Acme" {
		t.Fatalf("update company: %v", up)
	}
	if _, isErr := callTool(t, leo, "sales_update_company", map[string]any{"company_id": co.ID, "segment": "nope"}); !isErr {
		t.Fatal("an unknown segment is refused")
	}

	reader := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	for name, args := range map[string]map[string]any{
		"sales_exclude_person": {"person_id": bo.ID, "reason": "other"},
		"sales_restore_person": {"person_id": bo.ID},
		"sales_set_post":       {"person_id": bo.ID, "url": "https://x"},
		"sales_clear_post":     {"person_id": bo.ID},
		"sales_prepare":        {"person_ids": []string{bo.ID}},
		"sales_unprepare":      {"person_ids": []string{bo.ID}},
		"sales_update_company": {"company_id": co.ID, "notes": "x"},
	} {
		if _, isErr := callTool(t, reader, name, args); !isErr {
			t.Fatalf("a reader cannot call %s", name)
		}
	}
}
