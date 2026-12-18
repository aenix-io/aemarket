package service_test

import (
	"bytes"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func ip(n int) *int             { return &n }
func fp(x float64) *float64     { return &x }
func sp(xs ...string) *[]string { return &xs }

func code(t *testing.T, err error, want string) {
	t.Helper()
	e, ok := service.AsError(err)
	if !ok || e.Code != want {
		t.Fatalf("want a %s refusal, got %v", want, err)
	}
}

// pipeline adds "Sales": Qualified (20%, rots after 10 days), Proposal
// (60%), Client (won), Lost (lost).
func pipeline(t *testing.T, f *salestest.Fixture) model.Pipeline {
	t.Helper()
	return salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Sales"), Stages: &[]service.StageInput{
		{Name: salestest.Str("Qualified"), Probability: ip(20), RottingDays: ip(10)},
		{Name: salestest.Str("Proposal"), Probability: ip(60)},
		{Name: salestest.Str("Client"), Probability: ip(100), Kind: salestest.Str("won")},
		{Name: salestest.Str("Lost"), Kind: salestest.Str("lost")},
	}}))
}

func acme(t *testing.T, f *salestest.Fixture) (model.Company, model.Person) {
	t.Helper()
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	return co, anna
}

func TestPipelinesAndStages(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	if len(p.Stages) != 4 || p.Stages[2].Kind != model.StageWon || p.Stages[0].Kind != "" {
		t.Fatalf("pipeline %+v", p)
	}
	if _, err := f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Empty")}); err == nil {
		t.Fatal("a pipeline without stages")
	}
	if _, err := f.Svc.AddStage("tim", p.ID, service.StageInput{Name: salestest.Str("Bad"), Probability: ip(120)}, -1); err == nil {
		t.Fatal("a probability above 100")
	}
	demo := salestest.Must[model.Stage](t)(f.Svc.AddStage("tim", p.ID, service.StageInput{Name: salestest.Str("Demo"), Probability: ip(40)}, 1))
	if got := f.Store.Data().CRM.Config.Pipelines[0].Stages[1]; got.ID != demo.ID {
		t.Fatalf("the stage went to %+v", got)
	}
	salestest.Must[model.Stage](t)(f.Svc.UpdateStage("tim", p.ID, demo.ID, service.StageInput{Name: salestest.Str("Demo done")}))
	co, _ := acme(t, f)
	for range 2 {
		salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A"), CompanyID: &co.ID, PipelineID: p.ID, StageID: demo.ID}))
	}
	err := f.Svc.DeleteStage("tim", p.ID, demo.ID)
	code(t, err, "stageHasDeals")
	if !strings.Contains(err.Error(), "2 deals") {
		t.Fatalf("the refusal counts the deals: %v", err)
	}
	// Leaving the stage out of a new order is refused the same way.
	var keep []service.StageInput
	for _, st := range f.Store.Data().CRM.Config.Pipelines[0].Stages {
		if st.ID != demo.ID {
			keep = append(keep, service.StageInput{ID: st.ID})
		}
	}
	_, err = f.Svc.UpdatePipeline("tim", p.ID, service.PipelineInput{Stages: &keep})
	code(t, err, "stageHasDeals")
	code(t, f.Svc.DeletePipeline("tim", p.ID), "pipelineHasDeals")
	// A reorder keeps the ids.
	rev := []service.StageInput{}
	for _, st := range f.Store.Data().CRM.Config.Pipelines[0].Stages {
		rev = append([]service.StageInput{{ID: st.ID}}, rev...)
	}
	got := salestest.Must[model.Pipeline](t)(f.Svc.UpdatePipeline("tim", p.ID, service.PipelineInput{Stages: &rev, Archived: new(bool)}))
	if got.Stages[0].Name != "Lost" || got.Stages[4].Name != "Qualified" {
		t.Fatalf("reordered %+v", got.Stages)
	}
	empty := salestest.Must[model.Stage](t)(f.Svc.AddStage("tim", p.ID, service.StageInput{Name: salestest.Str("Spare")}, -1))
	if err := f.Svc.DeleteStage("tim", p.ID, empty.ID); err != nil {
		t.Fatal(err)
	}
}

func TestDealLifecycle(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, anna := acme(t, f)

	lead := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Inbound"), PersonIDs: sp(anna.ID)}))
	if lead.Status != model.DealLead || lead.PipelineID != "" || lead.PrimaryPersonID != anna.ID || lead.Owner != "tim" {
		t.Fatalf("a deal without a pipeline is a lead: %+v", lead)
	}
	if _, err := f.Svc.MoveDeal("tim", lead.ID, service.DealMoveInput{StageID: p.Stages[3].ID}); err == nil {
		t.Fatal("a move to a lost stage without a reason")
	}
	open := salestest.Must[model.DealView](t)(f.Svc.ConvertLead("tim", lead.ID, "", ""))
	if open.Status != model.DealOpen || open.PipelineID != p.ID || open.StageID != p.Stages[0].ID || len(open.StageHistory) != 1 {
		t.Fatalf("converted into the first pipeline's first stage: %+v", open)
	}

	// Line items make the amount; the products list, when not empty, names them.
	d := salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", open.ID, service.DealInput{CompanyID: &co.ID, Currency: salestest.Str("eur"),
		Items: &[]model.LineItem{{Product: "Support", Quantity: 2, UnitPrice: 1000, DiscountPct: 10, Billing: model.BillingAnnual}}, Amount: fp(5)}))
	if d.Amount != 1800 || d.Currency != "EUR" || d.ARR != 1944 || d.EffectiveProbability != 20 || d.Weighted != 388.8 {
		t.Fatalf("deal %+v", d)
	}
	lists := model.DefaultLists()
	lists.Products = []model.Product{{Name: "Edition"}}
	salestest.Must[model.Lists](t)(f.Svc.PutLists("tim", lists))
	if _, err := f.Svc.UpdateDeal("tim", d.ID, service.DealInput{Items: &[]model.LineItem{{Product: "Support", Quantity: 1, UnitPrice: 1}}}); err == nil {
		t.Fatal("a product outside the list")
	}
	for name, in := range map[string]service.DealInput{
		"deal type off the list":      {DealType: salestest.Str("barter")},
		"primary not on the deal":     {PrimaryPersonID: salestest.Str("nobody")},
		"a probability above 100":     {Probability: ip(101)},
		"an expected close not a day": {ExpectedClose: salestest.Str("soon")},
		"a stage change by an edit":   {StageID: p.Stages[1].ID},
	} {
		if _, err := f.Svc.UpdateDeal("tim", d.ID, in); err == nil {
			t.Fatalf("%s is accepted", name)
		}
	}

	moved := salestest.Must[model.DealView](t)(f.Svc.MoveDeal("tim", d.ID, service.DealMoveInput{StageID: p.Stages[1].ID}))
	if len(moved.StageHistory) != 2 || moved.StageHistory[1].By != "tim" || moved.EffectiveProbability != 60 {
		t.Fatalf("moved %+v", moved)
	}
	_, err := f.Svc.LoseDeal("tim", d.ID, service.LoseInput{Reason: "Bored"})
	if err == nil || !strings.Contains(err.Error(), "No response") {
		t.Fatalf("a reason off the list: %v", err)
	}
	lost := salestest.Must[model.DealView](t)(f.Svc.LoseDeal("tim", d.ID, service.LoseInput{Reason: "Timing", Note: "next year"}))
	if lost.Status != model.DealLost || lost.LostAt == "" || lost.StageID != p.Stages[3].ID || lost.LostReason != "Timing" {
		t.Fatalf("lost into the lost stage: %+v", lost)
	}
	back := salestest.Must[model.DealView](t)(f.Svc.ReopenDeal("tim", d.ID))
	if back.Status != model.DealOpen || back.StageID != p.Stages[1].ID || back.LostReason != "" || back.LostAt != "" {
		t.Fatalf("reopened into the last working stage: %+v", back)
	}
	won := salestest.Must[model.DealView](t)(f.Svc.MoveDeal("tim", d.ID, service.DealMoveInput{StageID: p.Stages[2].ID}))
	if won.Status != model.DealWon || won.WonAt == "" {
		t.Fatalf("a won stage wins the deal: %+v", won)
	}
	if _, err := f.Svc.WinDeal("tim", d.ID); err == nil {
		t.Fatal("a won deal is won again")
	}
	list := salestest.Must[[]model.DealView](t)(f.Svc.Deals(service.DealFilter{Status: "won", CompanyID: co.ID}))
	if len(list) != 1 {
		t.Fatalf("filtered %+v", list)
	}
	a := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Kick-off"), DealID: &d.ID}))
	if a.CompanyID != co.ID {
		t.Fatalf("the activity takes the deal's company: %+v", a)
	}
	if err := f.Svc.DeleteDeal("tim", d.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.Store.Data().CRM.Activities[0]; got.DealID != "" || got.CompanyID != co.ID {
		t.Fatalf("the activity stays on the company: %+v", got)
	}
}

func TestAnOpenDealNeedsAPipeline(t *testing.T) {
	f := salestest.New(t)
	co, _ := acme(t, f)
	_, err := f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A"), CompanyID: &co.ID, Status: "open"})
	code(t, err, "noPipeline")
	if _, err := f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A")}); err == nil {
		t.Fatal("a deal on nobody")
	}
}

func TestActivitiesRemindAndLogMeetings(t *testing.T) {
	f := salestest.New(t)
	f.Svc.Location = time.FixedZone("CET", 3600)
	co, anna := acme(t, f)
	snoozed := salestest.Must[model.Person](t)(f.Svc.SnoozePerson("tim", anna.ID, service.SnoozeInput{Days: 14}))
	if snoozed.Snoozed == nil {
		t.Fatal("not snoozed")
	}
	call := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Kind: salestest.Str("call"), Subject: salestest.Str("Discovery"),
		Due: salestest.Str("2026-12-01"), PersonIDs: sp(anna.ID)}))
	if call.RemindAt != "2026-12-01T08:00:00Z" || call.CompanyID != co.ID || call.Owner != "tim" {
		t.Fatalf("09:00 in the server's zone, the person's company: %+v", call)
	}
	early := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Early"), Due: salestest.Str("2026-12-03"), DueTime: salestest.Str("07:30")}))
	if early.RemindAt != "2026-12-03T06:30:00Z" {
		t.Fatalf("an earlier activity reminds at its time: %s", early.RemindAt)
	}
	moved := salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", early.ID, service.ActivityInput{DueTime: salestest.Str("")}))
	if moved.RemindAt != "2026-12-03T08:00:00Z" {
		t.Fatalf("the reminder follows the day: %s", moved.RemindAt)
	}
	byHand := salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", early.ID, service.ActivityInput{RemindAt: salestest.Str("2026-12-02T15:00:00+01:00")}))
	byHand = salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", byHand.ID, service.ActivityInput{Due: salestest.Str("2026-12-04")}))
	if byHand.RemindAt != "2026-12-02T14:00:00Z" {
		t.Fatalf("a reminder set by hand stays: %s", byHand.RemindAt)
	}
	if _, err := f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("x"), Kind: salestest.Str("party")}); err == nil {
		t.Fatal("an unknown kind")
	}

	// The fixture's clock is 2026-12-01 10:00 UTC: the call's reminder rang.
	rem := f.Svc.Reminders("tim")
	if len(rem) != 1 || rem[0].ActivityID != call.ID || rem[0].Overdue || rem[0].Seen {
		t.Fatalf("reminders %+v", rem)
	}
	if len(f.Svc.Reminders("kvaps")) != 0 {
		t.Fatal("someone else's reminder")
	}
	salestest.Must[model.Activity](t)(f.Svc.MarkReminded("tim", call.ID))
	if rem := f.Svc.Reminders("tim"); !rem[0].Seen {
		t.Fatalf("seen %+v", rem)
	}

	done := salestest.Must[model.Activity](t)(f.Svc.CompleteActivity("tim", call.ID, true, "went well"))
	d := f.Store.Data()
	if !done.Done || len(done.TouchIDs) != 1 || len(d.Touches) != 1 || d.Touches[0].Kind != model.TouchMet || d.Touches[0].PersonID != anna.ID {
		t.Fatalf("a done call logs a met touch: %+v %+v", done, d.Touches)
	}
	if p := d.People[0]; p.Snoozed != nil {
		t.Fatal("meeting a snoozed person brings them back")
	}
	if len(f.Svc.Reminders("tim")) != 0 {
		t.Fatal("a done activity reminds no more")
	}
	undone := salestest.Must[model.Activity](t)(f.Svc.CompleteActivity("tim", call.ID, false, ""))
	if undone.Done || len(f.Store.Data().Touches) != 0 {
		t.Fatalf("opening it again removes the touch: %+v", undone)
	}
	task := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Write"), Due: salestest.Str("2026-11-30"), PersonIDs: sp(anna.ID)}))
	salestest.Must[model.Activity](t)(f.Svc.CompleteActivity("tim", task.ID, true, ""))
	if len(f.Store.Data().Touches) != 0 {
		t.Fatal("a task is no meeting")
	}
}

func TestDealNextStepsRemind(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, _ := acme(t, f)
	salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A"), CompanyID: &co.ID, PipelineID: p.ID,
		NextStep: salestest.Str("Send the offer"), NextStepAt: salestest.Str("2026-11-28")}))
	rem := f.Svc.Reminders("tim")
	if len(rem) != 1 || rem[0].Kind != "next_step" || !rem[0].Overdue || rem[0].Subject != "Send the offer" {
		t.Fatalf("reminders %+v", rem)
	}
	groups := f.Svc.View().Actions
	for _, g := range groups {
		if g.Kind == model.ActionDealDue && len(g.Items) != 1 {
			t.Fatalf("actions %+v", g)
		}
	}
}

func TestNotes(t *testing.T) {
	f := salestest.New(t)
	co, _ := acme(t, f)
	if _, err := f.Svc.CreateNote("tim", service.NoteInput{Body: salestest.Str("floating")}); err == nil {
		t.Fatal("a note on nothing")
	}
	n := salestest.Must[model.Note](t)(f.Svc.CreateNote("tim", service.NoteInput{Body: salestest.Str("**hi**"), CompanyID: &co.ID}))
	n = salestest.Must[model.Note](t)(f.Svc.UpdateNote("tim", n.ID, service.NoteInput{Pinned: new(bool), Body: salestest.Str("edited")}))
	if n.Body != "edited" || n.By != "tim" {
		t.Fatalf("note %+v", n)
	}
	if v := f.Svc.CRM(); v.Counts[co.ID].Notes != 1 {
		t.Fatalf("counts %+v", v.Counts)
	}
	if err := f.Svc.DeleteNote("tim", n.ID); err != nil || len(f.Store.Data().CRM.Notes) != 0 {
		t.Fatal(err)
	}
}

func TestCustomFields(t *testing.T) {
	f := salestest.New(t)
	co, _ := acme(t, f)
	tier := salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "company", service.FieldInput{Label: salestest.Str("Client status"), Type: salestest.Str("select"),
		Options: &[]model.Option{{Label: "Active"}, {Label: "Churned"}}}))
	if tier.Key != "client_status" || tier.Options[0].Value != "active" {
		t.Fatalf("field %+v", tier)
	}
	again := salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "company", service.FieldInput{Label: salestest.Str("Client status"), Type: salestest.Str("text")}))
	name := salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "company", service.FieldInput{Label: salestest.Str("Name"), Type: salestest.Str("text")}))
	if again.Key != "client_status_2" || name.Key != "name_2" {
		t.Fatalf("keys stay unique, builtins included: %s %s", again.Key, name.Key)
	}
	for _, tc := range []struct {
		typ string
		ok  any
		bad any
	}{
		{"number", 3.5, "three"},
		{"percent", 40.0, 140.0},
		{"date", "2026-12-01", "tomorrow"},
		{"url", "https://acme.com", "acme.com"},
		{"email", "a@acme.com", "Anna <a@acme.com>"},
		{"checkbox", true, "yes"},
		{"phone", "+1 (555) 010-2030", "call me"},
		{"company", co.ID, "nope"},
		{"text", "one line", "two\nlines"},
	} {
		def := salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: salestest.Str("f " + tc.typ), Type: &tc.typ}))
		if _, err := f.Svc.SetFields("tim", "company", co.ID, map[string]any{def.Key: tc.ok}); err == nil {
			t.Fatal("a deal field set on a company")
		}
		cf := salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "company", service.FieldInput{Label: salestest.Str("c " + tc.typ), Type: &tc.typ}))
		if _, err := f.Svc.SetFields("tim", "company", co.ID, map[string]any{cf.Key: tc.ok}); err != nil {
			t.Fatalf("%s %v: %v", tc.typ, tc.ok, err)
		}
		if _, err := f.Svc.SetFields("tim", "company", co.ID, map[string]any{cf.Key: tc.bad}); err == nil {
			t.Fatalf("%s accepts %v", tc.typ, tc.bad)
		}
	}
	vals := salestest.Must[map[string]any](t)(f.Svc.SetFields("tim", "company", co.ID, map[string]any{"client_status": "active"}))
	if vals["client_status"] != "active" {
		t.Fatalf("values %+v", vals)
	}
	if _, err := f.Svc.SetFields("tim", "company", co.ID, map[string]any{"client_status": "gone"}); err == nil {
		t.Fatal("a value off the options")
	}
	_, err := f.Svc.UpdateField("tim", "company", "client_status", service.FieldInput{Type: salestest.Str("text"), Options: &[]model.Option{}})
	code(t, err, "fieldHasValues")
	_, err = f.Svc.UpdateField("tim", "company", "client_status", service.FieldInput{Options: &[]model.Option{{Label: "Churned"}}})
	code(t, err, "optionInUse")
	code(t, f.Svc.DeleteField("tim", "company", "client_status"), "fieldHasValues")
	salestest.Must[model.FieldDef](t)(f.Svc.UpdateField("tim", "company", "client_status", service.FieldInput{Archived: ip2b(true)}))
	if _, err := f.Svc.SetFields("tim", "company", co.ID, map[string]any{"client_status": "active"}); err == nil {
		t.Fatal("an archived field is set")
	}
	if err := f.Svc.DeleteField("tim", "company", "client_status_2"); err != nil {
		t.Fatal(err)
	}
	// A required deal field is asked for on creation.
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: salestest.Str("Budget"), Type: salestest.Str("money"), Required: ip2b(true)}))
	if _, err := f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A"), CompanyID: &co.ID}); err == nil || !strings.Contains(err.Error(), "Budget") {
		t.Fatalf("missing a required field: %v", err)
	}
	x := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("A"), CompanyID: &co.ID, Fields: map[string]any{"budget": 1000.0}}))
	if _, err := f.Svc.SetFields("tim", "deal", x.ID, map[string]any{"budget": nil}); err == nil {
		t.Fatal("a required field is cleared")
	}
}

func ip2b(b bool) *bool { return &b }

func TestLayoutsAndLists(t *testing.T) {
	f := salestest.New(t)
	salestest.Must[model.FieldDef](t)(f.Svc.CreateField("tim", "deal", service.FieldInput{Label: salestest.Str("Budget"), Type: salestest.Str("money")}))
	good := model.Layout{Entity: model.EntityDeal, Sections: []model.LayoutSection{{Title: "Money", Fields: []string{"budget", "amount"}, Hidden: []string{"utm"}}}}
	salestest.Must[model.Layout](t)(f.Svc.PutLayout("tim", good))
	l := f.Svc.CRM().Layouts[model.EntityDeal]
	if l.Sections[0].Fields[0] != "budget" || len(l.Sections) != 1 || len(l.Sections[0].Fields) < 10 {
		t.Fatalf("the rest goes to the end of the last section: %+v", l)
	}
	for name, bad := range map[string]model.Layout{
		"an unknown key":          {Entity: model.EntityDeal, Sections: []model.LayoutSection{{Title: "A", Fields: []string{"nope"}}}},
		"a key twice":             {Entity: model.EntityDeal, Sections: []model.LayoutSection{{Title: "A", Fields: []string{"amount"}}, {Title: "B", Hidden: []string{"amount"}}}},
		"a section without title": {Entity: model.EntityDeal, Sections: []model.LayoutSection{{Fields: []string{"amount"}}}},
		"no section":              {Entity: model.EntityDeal},
		"an unknown entity":       {Entity: "lead", Sections: []model.LayoutSection{{Title: "A"}}},
	} {
		if _, err := f.Svc.PutLayout("tim", bad); err == nil {
			t.Fatalf("%s is accepted", name)
		}
	}
	if _, err := f.Svc.PutLists("tim", model.Lists{LostReasons: []string{"Timing", "timing"}}); err == nil {
		t.Fatal("a duplicate lost reason")
	}
	if _, err := f.Svc.PutLists("tim", model.Lists{Products: []model.Product{{Name: "X", Currency: "euro"}}}); err == nil {
		t.Fatal("a currency that is no code")
	}
}

func TestCreateDealReplacesTheHandOver(t *testing.T) {
	f := salestest.New(t)
	other := pipeline(t, f)
	d100 := salestest.Must[model.Pipeline](t)(f.Svc.CreatePipeline("tim", service.PipelineInput{Name: salestest.Str("Dream 100"), Stages: &[]service.StageInput{
		{Name: salestest.Str("Contacted")}, {Name: salestest.Str("Meeting booked"), Probability: ip(30)}}}))
	salestest.Must[model.Settings](t)(f.Svc.SetCRMTargets("tim", map[string]model.CRMTarget{"dream100": {PipelineID: d100.ID, StageID: d100.Stages[1].ID}}))
	if _, err := f.Svc.SetCRMTargets("tim", map[string]model.CRMTarget{"dream100": {PipelineID: "nope"}}); err == nil {
		t.Fatal("a target in no pipeline")
	}
	co, anna := acme(t, f)
	bo := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bo"), CompanyID: &co.ID}))
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "replied", PersonID: anna.ID, Note: "interested"}))
	_, err := f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{})
	code(t, err, "notReadyForDeal")
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: anna.ID}))
	if _, err := f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{PersonIDs: []string{"stranger"}}); err == nil {
		t.Fatal("someone from elsewhere on the deal")
	}
	x := salestest.Must[model.DealView](t)(f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{}))
	if x.PipelineID != d100.ID || x.StageID != d100.Stages[1].ID || x.Title != "Acme — Cozystack" || x.Source != "dream100" ||
		x.DealType != "new_business" || len(x.PersonIDs) != 1 || x.PrimaryPersonID != anna.ID || x.Status != model.DealOpen || len(x.StageHistory) != 1 {
		t.Fatalf("deal %+v", x)
	}
	d := f.Store.Data()
	if len(d.CRM.Notes) != 1 || !strings.Contains(d.CRM.Notes[0].Body, "interested") || d.CRM.Notes[0].DealID != x.ID || !d.CRM.Notes[0].Pinned {
		t.Fatalf("notes %+v", d.CRM.Notes)
	}
	v := f.Svc.View()
	for _, c := range v.Companies {
		if c.ID == co.ID && (c.CanPush || c.Stage != model.CompanyPipedrive || c.Pipedrive.CRMDealID != x.ID || c.PushBlocker != "A deal is already open") {
			t.Fatalf("the company leaves the rotation: %+v", c)
		}
	}
	if _, err := f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{PersonIDs: []string{bo.ID}}); err == nil {
		t.Fatal("a second deal by the hand-over")
	}
	if len(f.PD.SentDeals) != 0 {
		t.Fatal("nothing goes to Pipedrive")
	}
	// Without a target the first pipeline takes it.
	_ = other
	if err := f.Svc.DeleteDeal("tim", x.ID); err != nil {
		t.Fatal(err)
	}
	if c, _ := findCompany(f, co.ID); c.Pipedrive != nil {
		t.Fatalf("deleting the deal brings the company back: %+v", c.Pipedrive)
	}
	salestest.Must[model.Settings](t)(f.Svc.SetCRMTargets("tim", nil))
	y := salestest.Must[model.DealView](t)(f.Svc.CreateCompanyDeal("tim", co.ID, service.HandoverInput{Title: "Big", PersonIDs: []string{bo.ID, anna.ID}}))
	if y.PipelineID != other.ID || y.StageID != other.Stages[0].ID || y.Title != "Big" || y.PrimaryPersonID != anna.ID {
		t.Fatalf("deal %+v", y)
	}
}

func findCompany(f *salestest.Fixture, id string) (model.Company, bool) {
	for _, c := range f.Store.Data().Companies {
		if c.ID == id {
			return c, true
		}
	}
	return model.Company{}, false
}

func TestFilesAndTimeline(t *testing.T) {
	f := salestest.New(t)
	co, anna := acme(t, f)
	if _, err := f.Svc.UploadFile("tim", "a.pdf", strings.NewReader("x"), service.FileLinks{CompanyID: co.ID}); err == nil {
		t.Fatal("an upload without a store")
	}
	bs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	if _, err := f.Svc.UploadFile("tim", "a.pdf", strings.NewReader("x"), service.FileLinks{}); err == nil {
		t.Fatal("a file on nothing")
	}
	file := salestest.Must[model.File](t)(f.Svc.UploadFile("tim", `C:\docs\offer "v2".pdf`, strings.NewReader("%PDF-1.4 hello"), service.FileLinks{PersonIDs: []string{anna.ID}}))
	if file.Name != "offer v2.pdf" || file.Type != "application/pdf" || file.Size != 14 || file.CompanyID != co.ID {
		t.Fatalf("file %+v", file)
	}
	png := salestest.Must[model.File](t)(f.Svc.UploadFile("tim", "noext", bytes.NewReader([]byte("\x89PNG\r\n\x1a\n0000")), service.FileLinks{CompanyID: co.ID}))
	if png.Type != "image/png" {
		t.Fatalf("sniffed %s", png.Type)
	}
	_, rd, err := f.Svc.OpenFile(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(rd)
	_ = rd.Close()
	if string(b) != "%PDF-1.4 hello" {
		t.Fatalf("read %q", b)
	}
	big := io.LimitReader(zeros{}, service.MaxFileSize+1)
	_, err = f.Svc.UploadFile("tim", "big.bin", big, service.FileLinks{CompanyID: co.ID})
	if e, ok := service.AsError(err); !ok || e.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large: %v", err)
	}

	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: anna.ID, At: "2026-11-20"}))
	salestest.Must[model.Note](t)(f.Svc.CreateNote("tim", service.NoteInput{Body: salestest.Str("n"), PersonIDs: sp(anna.ID)}))
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("a"), Due: salestest.Str("2026-12-05"), CompanyID: &co.ID}))
	tl := salestest.Must[[]service.TimelineEntry](t)(f.Svc.Timeline(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, co.ID, "", ""))
	var kinds []string
	for _, e := range tl {
		kinds = append(kinds, e.Kind)
	}
	if strings.Join(kinds, ",") != "activity,note,file,file,touch" && strings.Join(kinds, ",") != "activity,file,file,note,touch" {
		t.Fatalf("company timeline %v", kinds)
	}
	tl = salestest.Must[[]service.TimelineEntry](t)(f.Svc.Timeline(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, "", anna.ID, ""))
	if len(tl) != 3 {
		t.Fatalf("person timeline %+v", tl)
	}
	if _, err := f.Svc.Timeline(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, co.ID, anna.ID, ""); err == nil {
		t.Fatal("two records at once")
	}
	if err := f.Svc.DeleteFile(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, file.ID); err != nil {
		t.Fatal(err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}
