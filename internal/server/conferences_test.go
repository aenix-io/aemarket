package server

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestConferencesBlindOverRESTAndMCP: while the review of a call for papers
// is open, no answer about its conference names a speaker, over REST or MCP,
// not even to an admin; the reviewer role reaches the list and the
// conference that names them, and nothing else of the section.
func TestConferencesBlindOverRESTAndMCP(t *testing.T) {
	w := newMCPWorld(t)
	pipes := []model.Pipeline{{ID: "pd-16", Name: "Proposals", Kind: model.PipelineCFP, Stages: []model.Stage{{ID: "pd-94", Name: "New"}}}}
	if err := w.f.Store.Apply("root", "seed", store.Change{
		People: []model.Person{{ID: "zz", Name: "Zelda Quist", Email: "zelda@quistco.dev"}},
		CRM: store.CRMChange{Pipelines: &pipes, Deals: []model.Deal{{ID: "dz", Title: "Ceph by hand", Status: model.DealOpen, PipelineID: "pd-16", StageID: "pd-94",
			PersonIDs: []string{"zz"}, CreatedAt: "2026-11-01T10:00:00Z"}}}}); err != nil {
		t.Fatal(err)
	}
	form := salestest.Must[service.FormView](t)(w.f.Svc.CreateForm("root", model.Form{Slug: "cfp", Title: "CFP", Active: true, Review: true, Reviewers: []string{"rev"},
		Fields: []model.FormField{{Key: "name", Label: "Name", Type: model.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "talk", Label: "Talk title", Type: model.FieldText, Required: true, MapsTo: "deal.title"}},
		Target: model.FormTarget{Kind: model.TargetDeal, PipelineID: "pd-16", StageID: "pd-94"}})).Form
	if _, err := w.f.Svc.Submit(context.Background(), form, map[string]any{"name": "Yara Prim", "email": "yara@primco.dev", "talk": "Etcd"}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	blind := func(what, text string) {
		t.Helper()
		for _, s := range []string{"Yara", "Prim", "primco", "Zelda", "Quist", "quistco"} {
			if strings.Contains(text, s) {
				t.Errorf("%s names a speaker: %s", what, text)
			}
		}
	}
	w.refused("editor", "crm_conference_save", map[string]any{"action": "create", "name": "Summit"}, "adminRequired")
	made := w.ok("root", "crm_conference_save", map[string]any{"action": "create", "name": "Summit", "form_ids": []any{"cfp"}, "notes": "PRIVATE-note"})
	if made["slug"] != "summit" || made["talks"] != 1.0 {
		t.Fatalf("created: %v", made)
	}
	w.refused("editor", "crm_import_proposals", map[string]any{"form": "cfp", "pipeline_id": "pd-16"}, "adminRequired")
	_, text, failed := w.tool("root", "crm_import_proposals", map[string]any{"form": "cfp", "pipeline_id": "pd-16", "dry_run": true})
	if failed || !strings.Contains(text, "Ceph by hand") {
		t.Fatalf("dry run: %s", text)
	}
	blind("the dry run", text)
	if _, text, failed = w.tool("root", "crm_import_proposals", map[string]any{"form": "cfp", "deal_ids": []any{"dz"}}); failed {
		t.Fatal(text)
	}
	blind("the import", text)
	for _, user := range []string{"root", "editor", "viewer"} {
		for _, what := range []string{"list", "conference", "speakers", "schedule", "calendar"} {
			in := map[string]any{"what": what}
			if what != "list" {
				in["conference"] = "summit"
			}
			_, text, failed := w.tool(user, "crm_conferences", in)
			if failed {
				t.Fatalf("%s as %s: %s", what, user, text)
			}
			blind(what+" as "+user, text)
		}
		_, text, _ := w.tool(user, "crm_submissions", map[string]any{"conference": "summit"})
		if !strings.Contains(text, "Etcd") || !strings.Contains(text, "Ceph by hand") {
			t.Fatalf("the talks of the conference: %s", text)
		}
		blind("crm_submissions as "+user, text)
	}
	w.refused("root", "crm_conference_delete", map[string]any{"conference": "summit"}, "confirmed: true")

	rev := w.tokens["rev"]
	for _, path := range []string{"/api/crm/conferences", "/api/crm/conferences/summit", "/api/crm/submissions?conference=summit"} {
		rec := w.rest(rev, "GET", path, "")
		if rec.Code != 200 || strings.Contains(rec.Body.String(), "PRIVATE-note") {
			t.Errorf("%s as a reviewer: %d %s", path, rec.Code, rec.Body)
		}
		blind(path+" as a reviewer", rec.Body.String())
	}
	for _, path := range []string{"/speakers", "/schedule", "/schedule.ics"} {
		if rec := w.rest(rev, "GET", "/api/crm/conferences/summit"+path, ""); rec.Code != 403 {
			t.Errorf("%s as a reviewer: %d", path, rec.Code)
		}
	}
	if rec := w.rest(rev, "POST", "/api/crm/conferences", `{"name":"x"}`); rec.Code != 403 {
		t.Errorf("a reviewer creates nothing: %d", rec.Code)
	}
}
