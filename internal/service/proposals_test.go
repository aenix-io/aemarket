package service_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// proposalWorld is a call for papers and a pipeline of talk proposals as a
// Pipedrive import leaves them: a full one, one without an answer and with
// an option the form does not have, a test, and a second copy of the first.
type proposalWorld struct {
	f        *salestest.Fixture
	form     model.Form
	pipeline model.Pipeline
}

const cfpPipeline = "pd-16"

func proposalDeal(id, title, person, at string, fields map[string]any) model.Deal {
	return model.Deal{ID: id, Title: title, Status: model.DealOpen, PipelineID: cfpPipeline, StageID: "pd-94", PersonIDs: []string{person},
		PrimaryPersonID: person, CreatedAt: at, Owner: "tim", Fields: fields, PipedriveID: len(id) + 100}
}

func newProposals(t *testing.T) *proposalWorld {
	t.Helper()
	f := salestest.New(t)
	f.V3(t)
	w := &proposalWorld{f: f, pipeline: model.Pipeline{ID: cfpPipeline, Name: "Conference proposals", PipedriveID: 16, Kind: model.PipelineCFP,
		Stages: []model.Stage{{ID: "pd-94", Name: "New", Probability: 50, RottingDays: 5}}}}
	defs := []model.FieldDef{
		{Key: "talk_abstract", Entity: model.EntityDeal, Label: "Talk abstract", Type: model.FieldTextarea},
		{Key: "track", Entity: model.EntityDeal, Label: "Track", Type: model.FieldSelect, Options: []model.Option{{Value: "tech", Label: "Technical"}, {Value: "Other"}}},
		{Key: "topic_area", Entity: model.EntityDeal, Label: "Topic area", Type: model.FieldMultiselect, Options: []model.Option{{Value: "Storage"}, {Value: "Networking"}}},
		{Key: "code_of_conduct_accepted", Entity: model.EntityDeal, Label: "Code of Conduct", Type: model.FieldSelect, Options: []model.Option{{Value: "Yes"}}},
		{Key: "co_speakers_panel_guests", Entity: model.EntityDeal, Label: "Co-speakers", Type: model.FieldTextarea},
		{Key: "budget_note", Entity: model.EntityDeal, Label: "Budget note", Type: model.FieldText},
	}
	deals := []model.Deal{
		proposalDeal("d1", "Etcd at scale", "p1", "2026-11-02T09:00:00Z", map[string]any{"talk_abstract": "Raft, watched.", "track": "tech",
			"topic_area": []any{"Storage", "Networking"}, "code_of_conduct_accepted": "Yes", "co_speakers_panel_guests": "Lin Wu\nno", "budget_note": "travel"}),
		proposalDeal("d2", "Cilium in anger", "p2", "2026-11-03T09:00:00Z", map[string]any{"talk_abstract": "eBPF.", "track": "Other", "code_of_conduct_accepted": "Yes"}),
		proposalDeal("d3", "test", "p3", "2026-11-04T09:00:00Z", nil),
		proposalDeal("d4", "Etcd at scale", "p1", "2026-11-05T09:00:00Z", map[string]any{"talk_abstract": "Raft again.", "track": "tech"}),
	}
	pipes := []model.Pipeline{w.pipeline}
	if err := f.Store.Apply("tim", "seed", store.Change{
		Companies: []model.Company{{ID: "c1", Name: "Orbital Labs", Segment: model.SegmentCommunity, Country: "Norway"}},
		People: []model.Person{{ID: "p1", Name: "Ann Berg", Email: "ann@orbital.dev", CompanyID: "c1", Title: "SRE"},
			{ID: "p2", Name: "Cy Dahl", Email: "cy@cyco.dev"}, {ID: "p3", Name: "Test Test", Email: "test@example.com"}},
		CRM: store.CRMChange{Pipelines: &pipes, Fields: &defs, Deals: deals},
	}); err != nil {
		t.Fatal(err)
	}
	w.form = salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", model.Form{Slug: "cfp", Title: "Call for papers", Active: true, Review: true,
		Fields: []model.FormField{
			{Key: "first", Label: "First name", Type: model.FieldText, Required: true, MapsTo: "person.first_name"},
			{Key: "last", Label: "Last name", Type: model.FieldText, Required: true, MapsTo: "person.last_name"},
			{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "company", Label: "Company", Type: model.FieldText, MapsTo: "company.name"},
			{Key: "talk", Label: "Talk title", Type: model.FieldText, Required: true, MapsTo: "deal.title"},
			{Key: "abstract", Label: "Abstract", Type: model.FieldTextarea, Required: true, MapsTo: "deal.talk_abstract"},
			{Key: "track", Label: "Track", Type: model.FieldSelect, Required: true, MapsTo: "deal.track", Options: []model.Option{{Value: "Technical"}, {Value: "Business"}}},
			{Key: "topics", Label: "Topics", Type: model.FieldMultiselect, Required: true, MapsTo: "deal.topic_area", Options: []model.Option{{Value: "storage"}, {Value: "Networking"}}},
			{Key: "co", Label: "Co-speakers", Type: model.FieldSpeakers},
			{Key: "coc", Label: "Code of Conduct", Type: model.FieldConsent, Required: true, MapsTo: "deal.code_of_conduct_accepted"},
		},
		Target: model.FormTarget{Kind: model.TargetDeal, PipelineID: cfpPipeline, StageID: "pd-94"},
		Notify: []string{"tim"}, SourcePipelineID: cfpPipeline,
	})).Form
	return w
}

func (w *proposalWorld) submissions() map[string]model.Submission {
	out := map[string]model.Submission{}
	for _, x := range w.f.Store.Data().CRM.Submissions {
		out[x.DealID] = x
	}
	return out
}

func TestImportProposals(t *testing.T) {
	w := newProposals(t)
	f := w.f
	before := f.Store.Data()
	dry := salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{DryRun: true}))
	if dry.Created != 2 || dry.Held != 2 || len(dry.Items) != 4 || len(w.submissions()) != 0 {
		t.Fatalf("the dry run counts and writes nothing: %+v", dry)
	}
	if it := dry.Items[0]; it.DealID != "d1" || it.Title != "Etcd at scale" || len(it.Missing) != 0 || len(it.Warnings) != 1 || !strings.Contains(it.Warnings[0], "Budget note") {
		t.Fatalf("the full one: %+v", it)
	}
	if it := dry.Items[1]; !slices.Equal(it.Missing, []string{"Topics"}) || !strings.Contains(strings.Join(it.Warnings, " "), "“Other”") {
		t.Fatalf("a missing answer and an unknown option: %+v", it)
	}
	if it := dry.Items[2]; it.Action != service.ProposalHold || it.Suspect[0] != "looks like a test" {
		t.Fatalf("the test: %+v", it)
	}
	if it := dry.Items[3]; it.Action != service.ProposalHold || it.Suspect[0] != "looks like a duplicate" {
		t.Fatalf("the duplicate: %+v", it)
	}

	// Chosen deals first, then the rest: each deal once.
	one := salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{DealIDs: []string{"d1"}}))
	if one.Created != 1 || one.Items[0].SubmissionID == "" {
		t.Fatalf("one deal: %+v", one)
	}
	rest := salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{PipelineID: cfpPipeline}))
	if rest.Created != 1 || rest.Held != 2 || rest.Skipped != 1 {
		t.Fatalf("the rest: %+v", rest)
	}
	again := salestest.Must[service.ProposalImport](t)(f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{}))
	if again.Skipped != 4 || again.Created+again.Held != 0 {
		t.Fatalf("a second run creates nothing: %+v", again)
	}

	x := w.submissions()["d1"]
	if x.At != "2026-11-02T09:00:00Z" || x.PersonID != "p1" || x.CompanyID != "c1" || !x.FromDeal || x.Status != model.SubmissionNew || x.Created != nil {
		t.Fatalf("linked, at the deal's time: %+v", x)
	}
	a := x.Answers
	if a["first"] != "Ann" || a["last"] != "Berg" || a["company"] != "Orbital Labs" || a["track"] != "Technical" || a["coc"] != true || a["abstract"] != "Raft, watched." {
		t.Fatalf("the answers follow maps_to: %+v", a)
	}
	topics, _ := a["topics"].([]string)
	if co := model.CoSpeakersOf(a["co"]); !slices.Equal(topics, []string{"storage", "Networking"}) || len(co) != 1 || co[0].Name != "Lin Wu" {
		t.Fatalf("topics %v, co-speakers %+v", a["topics"], a["co"])
	}
	// The deals, the people and the bell are as they were.
	d := f.Store.Data()
	if len(d.CRM.Notifications) != 0 || len(d.People) != len(before.People) || len(d.CRM.Notes) != 0 {
		t.Fatalf("nobody is notified, nothing else is written: %d", len(d.CRM.Notifications))
	}
	for i := range d.CRM.Deals {
		if model.RecordPrint(d.CRM.Deals[i]) != model.RecordPrint(before.CRM.Deals[i]) {
			t.Fatalf("the deal changed: %+v", d.CRM.Deals[i])
		}
	}
	_, err := f.Svc.ImportProposals("tim", "cfp", service.ProposalImportInput{DealIDs: []string{"nope"}})
	code(t, err, "dealNotFound")
	// The held ones wait for the spam check like any other.
	if v := salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(adminVis("tim"), w.submissions()["d4"].ID, "new", false)); v.Status != model.SubmissionNew {
		t.Fatalf("released: %+v", v)
	}
	if n := len(f.Store.Data().CRM.Deals); n != 4 {
		t.Fatalf("releasing opens no second deal: %d", n)
	}
}

// The deals on record when the pipeline is named are the initial import:
// silent, and only on request. What comes later comes in by itself, once,
// with a notification.
func TestNewProposalsComeInByThemselves(t *testing.T) {
	ctx := context.Background()
	w := newProposals(t)
	f := w.f
	if n := salestest.Must[int](t)(f.Svc.ImportNewProposals()); n != 0 {
		t.Fatalf("the ones already there wait: %d", n)
	}
	if fv := salestest.Must[service.FormView](t)(f.Svc.Form("cfp")); fv.Proposals != 4 {
		t.Fatalf("and are counted: %d", fv.Proposals)
	}
	arrive := func(ds ...model.Deal) {
		t.Helper()
		if err := f.Store.Apply("tim", "import from Pipedrive", store.Change{CRM: store.CRMChange{Deals: ds}}); err != nil {
			t.Fatal(err)
		}
	}
	arrive(proposalDeal("d5", "KubeVirt day two", "p2", "2026-11-30T09:00:00Z", map[string]any{"talk_abstract": "VMs.", "track": "tech"}),
		proposalDeal("d6", "test 2", "p3", "2026-11-30T10:00:00Z", nil))
	if _, err := f.Svc.RemindTick(ctx); err != nil {
		t.Fatal(err)
	}
	if n := salestest.Must[int](t)(f.Svc.ImportNewProposals()); n != 2 {
		t.Fatalf("both new ones: %d", n)
	}
	subs := w.submissions()
	if len(subs) != 2 || subs["d5"].Status != model.SubmissionNew || subs["d6"].Status != model.SubmissionHeld {
		t.Fatalf("in, the test held: %+v", subs)
	}
	bell := f.Svc.Notifications("tim", false)
	if bell.Unseen != 2 {
		t.Fatalf("one notification each: %+v", bell)
	}
	all := bell.Notifications[0].Subject + bell.Notifications[1].Subject + bell.Notifications[0].Body + bell.Notifications[1].Body
	if !strings.Contains(all, "Cy Dahl") || !strings.Contains(all, "needs review") || !strings.Contains(all, "Without an answer: Topics") {
		t.Fatalf("it says who and what to look at: %s", all)
	}
	if n := salestest.Must[int](t)(f.Svc.ImportNewProposals()); n != 0 || f.Svc.Notifications("tim", false).Unseen != 2 {
		t.Fatalf("once: %d", n)
	}
	// Deleting the spam does not bring it back.
	if _, err := f.Svc.SetSubmissionStatus(adminVis("tim"), subs["d6"].ID, "spam", false); err != nil {
		t.Fatal(err)
	}
	if err := f.Svc.DeleteSubmission("tim", subs["d6"].ID); err != nil {
		t.Fatal(err)
	}
	if n := salestest.Must[int](t)(f.Svc.ImportNewProposals()); n != 0 {
		t.Fatalf("a deleted one stays away: %d", n)
	}
	// An edit of the form keeps what it knows; a talk sent through our own
	// form opens a deal in the pipeline and is no proposal to import.
	form := salestest.Must[service.FormView](t)(f.Svc.Form("cfp")).Form
	form.SourceKnown, form.Title = nil, "CFP"
	salestest.Must[service.FormView](t)(f.Svc.UpdateForm("tim", form.ID, form))
	if _, err := f.Svc.Submit(ctx, form, map[string]any{"first": "Eva", "last": "Roe", "email": "eva@roe.dev", "talk": "Flux"}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	if n := salestest.Must[int](t)(f.Svc.ImportNewProposals()); n != 0 {
		t.Fatalf("nothing new: %d", n)
	}
}

// Talk proposals are no sales: the lists, the reports, the reminders and
// the counts leave them out, and they stay reachable by name.
func TestProposalsAreNoSales(t *testing.T) {
	w := newProposals(t)
	f := w.f
	d := f.Store.Data()
	x := d.CRM.Deals[0]
	x.NextStep, x.NextStepAt, x.Amount = "Answer them", "2026-12-01", 500
	if err := f.Store.Apply("tim", "edit", store.Change{CRM: store.CRMChange{Deals: []model.Deal{x}}}); err != nil {
		t.Fatal(err)
	}
	deals := func(q service.DealFilter) int {
		return len(salestest.Must[[]model.DealView](t)(f.Svc.Deals(q)))
	}
	if deals(service.DealFilter{}) != 0 || deals(service.DealFilter{Status: "open"}) != 0 {
		t.Fatal("the deal list leaves them out")
	}
	if deals(service.DealFilter{PipelineID: cfpPipeline}) != 4 || deals(service.DealFilter{Proposals: true}) != 4 || deals(service.DealFilter{PersonID: "p1"}) != 2 {
		t.Fatal("and shows them when asked")
	}
	dash := salestest.Must[model.Dashboard](t)(f.Svc.Dashboard(model.DashboardQuery{}))
	if len(dash.Pipelines) != 0 || len(dash.Hygiene.NoNextStep.DealIDs) != 0 || len(dash.Owners) != 0 {
		t.Fatalf("the dashboard: %+v %+v", dash.Pipelines, dash.Owners)
	}
	if one := salestest.Must[model.Dashboard](t)(f.Svc.Dashboard(model.DashboardQuery{PipelineIDs: []string{cfpPipeline}})); one.Pipelines[0].Count != 4 {
		t.Fatalf("asked for by name: %+v", one.Pipelines)
	}
	if r := salestest.Must[model.Report](t)(f.Svc.Report(context.Background(), false)); len(r.Pipelines) != 0 {
		t.Fatalf("the pipeline report: %+v", r.Pipelines)
	}
	tasks := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{}))
	if len(tasks.NextSteps) != 0 || len(tasks.Care) != 0 {
		t.Fatalf("the tasks: %+v", tasks)
	}
	if res := salestest.Must[service.RemindResult](t)(f.Svc.RemindTick(context.Background())); res.NextSteps != 0 {
		t.Fatalf("no reminder: %+v", res)
	}
	for _, r := range model.AccountRows(f.Store.Data()) {
		if r.OpenDeals != 0 {
			t.Fatalf("the company counts: %+v", r)
		}
	}
	// Back to sales, everything counts again.
	salestest.Must[model.Pipeline](t)(f.Svc.UpdatePipeline("tim", cfpPipeline, service.PipelineInput{Kind: salestest.Str("sales")}))
	if deals(service.DealFilter{}) != 4 {
		t.Fatal("sales again")
	}
	_, err := f.Svc.UpdatePipeline("tim", cfpPipeline, service.PipelineInput{Kind: salestest.Str("events")})
	code(t, err, "invalid")
}

// A notify list takes logins and addresses: a login gets the bell and the
// mail, an address the mail alone; a reviewer never reads who the speaker is.
func TestNotifyLoginsAndAddresses(t *testing.T) {
	ctx := context.Background()
	w := newProposals(t)
	f := w.f
	if err := f.Store.SetPolicy("root", access.Policy{Users: map[string]access.User{"tim": {GitHub: "tim", Emails: []string{"tim@aenix.io"}},
		"rev": {GitHub: "rev", Emails: []string{"rev@aenix.io"}}}, Bindings: []access.Binding{{Role: "admin", Users: []string{"tim"}}, {Role: "reviewer", Users: []string{"rev"}}}}); err != nil {
		t.Fatal(err)
	}
	form := w.form
	form.Reviewers = []string{"rev"}
	form.Notify = []string{" tim ", "cfp@aenix.io", "tim@aenix.io", "rev", "cfp@aenix.io"}
	saved := salestest.Must[service.FormView](t)(f.Svc.UpdateForm("tim", form.ID, form))
	if len(saved.Notify) != 4 {
		t.Fatalf("trimmed, each once: %v", saved.Notify)
	}
	for _, bad := range []string{"cfp@", "two words", "a@b@c"} {
		b := form
		b.Notify = []string{bad}
		_, err := f.Svc.UpdateForm("tim", form.ID, b)
		code(t, err, "invalidForm")
	}
	answers := map[string]any{"first": "Eva", "last": "Roe", "email": "eva@roe.dev", "talk": "Flux", "abstract": "GitOps."}
	form = saved.Form
	// Without a service mailbox an address gets nothing.
	if _, err := f.Svc.Submit(ctx, form, answers, forms.SubmissionMeta{At: salestest.Today.Add(-48 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if ns := f.Store.Data().CRM.Notifications; len(ns) != 2 {
		t.Fatalf("the logins only: %+v", ns)
	}
	connectServiceBox(t, f)
	if _, err := f.Svc.Submit(ctx, form, answers, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	if b := f.Svc.Notifications("cfp@aenix.io", true); len(b.Notifications) != 0 {
		t.Fatalf("no bell for an address: %+v", b)
	}
	if b := f.Svc.Notifications("tim", true); len(b.Notifications) != 2 || !strings.Contains(b.Notifications[0].Subject, "Eva Roe") {
		t.Fatalf("tim's bell: %+v", b)
	}
	rev := f.Svc.Notifications("rev", true)
	if len(rev.Notifications) != 2 {
		t.Fatalf("the reviewer's bell: %+v", rev)
	}
	for _, n := range rev.Notifications {
		if s := n.Subject + n.Body; strings.Contains(s, "Eva") || strings.Contains(s, "Roe") || strings.Contains(s, "roe.dev") || len(n.PersonIDs) != 0 || n.DealID != "" || !strings.Contains(s, "Flux") {
			t.Fatalf("blind: %+v", n)
		}
	}
	if _, err := f.Svc.RemindTick(ctx); err != nil {
		t.Fatal(err)
	}
	var to []string
	for _, m := range f.Svc.V3.FakeHub.Sent {
		to = append(to, m.To)
	}
	slices.Sort(to)
	if !slices.Equal(to, []string{"cfp@aenix.io", "rev@aenix.io", "tim@aenix.io"}) {
		t.Fatalf("each address once: %v", to)
	}
}
