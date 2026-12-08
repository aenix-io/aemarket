package mcptools_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestMCPSnoozeAndBatches(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("3M")}))
	var ids []string
	for _, n := range []string{"Anna", "Bo", "Cy", "Di"} {
		ids = append(ids, salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str(n), CompanyID: &co.ID})).ID)
	}
	bobby := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bobby George"), CompanyID: &co.ID, LinkedIn: salestest.Str("https://www.linkedin.com/in/bobbykgeorge")}))
	leo := connectMCP(t, f, service.Visitor{Login: "leo", CanRead: true, CanWrite: true})

	out, isErr := callTool(t, leo, "sales_snooze_person", map[string]any{"person_ids": ids, "days": 30, "note": "quiet"})
	if isErr || len(out["people"].([]any)) != 4 {
		t.Fatalf("snooze: %v", out)
	}
	until := map[string]int{}
	for _, p := range out["people"].([]any) {
		until[p.(map[string]any)["until"].(string)]++
	}
	if until["2026-12-31"] != 3 || until["2027-01-01"] != 1 {
		t.Fatalf("the return dates: %v", until)
	}
	all, _ := callTool(t, leo, "sales_actions", map[string]any{})
	if s := rowsOf(t, all, model.ActionStart); len(s) != 1 || s[0]["person_id"] != bobby.ID {
		t.Fatalf("only Bobby is left to start warming: %v", s)
	}
	today, _ := callTool(t, leo, "sales_today", map[string]any{})
	if people := today["batch"].([]any)[0].(map[string]any)["people"].([]any); len(people) != 1 {
		t.Fatalf("today's batch leaves the snoozed out: %v", people)
	}
	if d, _ := callTool(t, leo, "sales_find", map[string]any{"query": "Anna"}); d["people"].([]any)[0].(map[string]any)["snoozed"] == nil {
		t.Fatalf("find shows the snooze: %v", d)
	}
	if out, isErr = callTool(t, leo, "sales_unsnooze_person", map[string]any{"person_ids": ids[:2]}); isErr || len(out["people"].([]any)) != 2 {
		t.Fatalf("unsnooze: %v", out)
	}

	if out, isErr = callTool(t, leo, "sales_exclude_person", map[string]any{"person_ids": ids[2:], "reason": "not_relevant"}); isErr || len(out["people"].([]any)) != 2 {
		t.Fatalf("exclude a batch: %v", out)
	}
	if out, isErr = callTool(t, leo, "sales_set_post", map[string]any{"posts": []map[string]any{
		{"person_id": ids[0], "url": "https://li/p/1", "about": "On GPUs"},
		{"person_id": ids[1], "url": "https://li/p/2", "about": "On VMware"},
	}}); isErr || len(out["people"].([]any)) != 2 {
		t.Fatalf("posts in a batch: %v", out)
	}
	if out, isErr = callTool(t, leo, "sales_set_post", map[string]any{"person_id": ids[0], "url": "https://li/p/3"}); isErr || out["post"] == nil {
		t.Fatalf("the single form still works: %v", out)
	}

	out, isErr = callTool(t, leo, "sales_add_signals", map[string]any{"signals": []map[string]any{
		{"company_id": co.ID, "category": "post", "title": "Bobby on sovereign AI", "url": "https://www.linkedin.com/posts/bobbykgeorge_x-activity-1", "relevance": 2},
	}})
	if isErr || out["added"].(float64) != 0 || len(out["posts_to_person_rows"].([]any)) != 1 {
		t.Fatalf("a person's post goes to the row: %v", out)
	}

	reader := connectMCP(t, f, service.Visitor{Login: "ro", CanRead: true})
	for name, args := range map[string]map[string]any{
		"sales_snooze_person":   {"person_ids": ids},
		"sales_unsnooze_person": {"person_ids": ids},
	} {
		if _, isErr := callTool(t, reader, name, args); !isErr {
			t.Fatalf("a reader cannot call %s", name)
		}
	}
}
