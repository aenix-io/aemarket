package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func cfpForm(p model.Pipeline) model.Form {
	return model.Form{Slug: "cfp", Title: "Call for papers", Active: true, Review: true,
		Fields: []model.FormField{
			{Key: "name", Label: "Name", Type: model.FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Email", Type: model.FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "talk", Label: "Talk title", Type: model.FieldText, Required: true, MapsTo: "deal.title"},
		},
		Target: model.FormTarget{Kind: model.TargetDeal, PipelineID: p.ID, StageID: p.Stages[0].ID, Segment: model.SegmentCommunity,
			TitleTemplate: "{person} — {form}"},
		Notify: []string{"tim", "kvaps", "tim"},
	}
}

func TestFormCRUD(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	form := cfpForm(p)
	bad := form
	bad.Target.StageID = "nope"
	_, err := f.Svc.CreateForm("tim", bad)
	code(t, err, "invalidForm")
	if !strings.Contains(err.Error(), `no stage "nope"`) {
		t.Fatalf("the problem is named: %v", err)
	}
	v := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", form))
	if v.ID == "" || v.Path != "/f/cfp" || v.CreatedBy != "tim" {
		t.Fatalf("%+v", v)
	}
	_, err = f.Svc.CreateForm("tim", form)
	code(t, err, "slugTaken")
	other := form
	other.Slug = "cfp-2"
	o := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", other))
	other.Slug = "cfp"
	_, err = f.Svc.UpdateForm("tim", o.ID, other)
	code(t, err, "slugTaken")
	form.Title = "Call for papers 2027"
	u := salestest.Must[service.FormView](t)(f.Svc.UpdateForm("tim", "cfp", form))
	if u.ID != v.ID || u.Title != "Call for papers 2027" || u.CreatedAt != v.CreatedAt {
		t.Fatalf("an edit keeps the id: %+v", u)
	}
	if got, ok := f.Svc.FormBySlug("cfp"); !ok || got.ID != v.ID {
		t.Fatal("found by slug")
	}
	if _, err := f.Svc.Submit(context.Background(), u.Form, map[string]any{"name": "Ann", "email": "ann@example.org", "talk": "Kube"}, forms.SubmissionMeta{}); err != nil {
		t.Fatal(err)
	}
	code(t, f.Svc.DeleteForm("tim", "cfp"), "formHasSubmissions")
	if err := f.Svc.DeleteForm("tim", "cfp-2"); err != nil {
		t.Fatal(err)
	}
	if list := f.Svc.Forms(); len(list) != 1 || list[0].Submissions != 1 || list[0].New != 1 {
		t.Fatalf("%+v", list)
	}
}

func TestSubmissionsAndBlindReviews(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	p := pipeline(t, f)
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", cfpForm(p))).Form
	ann, err := f.Svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@gmail.com", "talk": "Etcd at scale"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := f.Svc.Submit(ctx, form, map[string]any{"name": "Bob Ito", "email": "bob@gmail.com", "talk": "KubeVirt"}, forms.SubmissionMeta{})
	d := f.Store.Data()
	if len(d.Companies) != 0 || len(d.People) != 2 || d.CRM.Deals[0].Title != "Etcd at scale" {
		t.Fatalf("free mail creates no company; deal.title comes from the answer: %+v %+v", d.Companies, d.CRM.Deals)
	}
	if b := f.Svc.Notifications("tim", false); b.Unseen != 2 || b.Notifications[0].Mail {
		t.Fatalf("each notify login once per submission, no mail without a service mailbox: %+v", b)
	}
	if b := f.Svc.Notifications("tim", false); !strings.HasPrefix(b.Notifications[0].Body, "Someone has filled in the form “Call for papers” at ") ||
		!strings.Contains(b.Notifications[0].Body, " UTC.") || strings.Contains(b.Notifications[0].Body, `\"`) {
		t.Fatalf("the notification names the form in plain quotes and the time with its zone: %s", b.Notifications[0].Body)
	}

	// Blind: kvaps sees no score until he reviews.
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("tim"), ann.ID, service.ReviewInput{Score: 5, Comment: "great"}))
	v := salestest.Must[service.SubmissionView](t)(f.Svc.Submission(vis("kvaps"), ann.ID))
	if !v.Blind || len(v.Reviews) != 0 || v.Stats.Count != 1 || v.Stats.Average != nil || v.MyReview != nil {
		t.Fatalf("blind before reviewing: %+v", v)
	}
	v = salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("kvaps"), ann.ID, service.ReviewInput{Score: 2}))
	if v.Blind || len(v.Reviews) != 2 || *v.Stats.Average != 3.5 || !v.Stats.Split || v.MyReview.Score != 2 {
		t.Fatalf("after reviewing: %+v", v)
	}
	v = salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("kvaps"), ann.ID, service.ReviewInput{Score: 4, Comment: "on reread"}))
	if len(v.Reviews) != 2 || *v.Stats.Average != 4.5 || v.Stats.Split {
		t.Fatalf("a second review replaces the first: %+v", v)
	}
	if _, err := f.Svc.ReviewSubmission(vis("kvaps"), ann.ID, service.ReviewInput{Score: 6}); err == nil {
		t.Fatal("score 1 to 5")
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.ReviewSubmission(vis("tim"), bob.ID, service.ReviewInput{Score: 3}))

	list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Form: "cfp", Sort: "score"}))
	if len(list) != 2 || list[0].ID != ann.ID || list[0].FormSlug != "cfp" || list[0].Person != "" || !list[0].SpeakersHidden ||
		list[0].Answers["name"] != nil || list[0].Answers["email"] != nil || list[0].Answers["talk"] != "Etcd at scale" || list[0].PersonID != "" {
		t.Fatalf("by score, the speakers hidden while the review is open: %+v", list)
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(adminVis("tim"), service.SubmissionFilter{Form: "cfp"})); list[0].Person != "" {
		t.Fatalf("even from an admin: %+v", list[0])
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Query: "Ann Berg"})); len(list) != 0 {
		t.Fatal("a blind search finds nothing by the hidden answers")
	}
	list = salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("kvaps"), service.SubmissionFilter{Sort: "score"}))
	if list[0].ID != ann.ID || !list[1].Blind {
		t.Fatalf("kvaps has not reviewed Bob, whose score he cannot see: %+v", list)
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Query: "kubevirt"})); len(list) != 1 || list[0].ID != bob.ID {
		t.Fatalf("q: %+v", list)
	}
	if _, err := f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Status: "odd"}); err == nil {
		t.Fatal("unknown status")
	}

	x := salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), bob.ID, "processed", false))
	if x.Status != model.SubmissionProcessed {
		t.Fatalf("%+v", x)
	}
	if list := salestest.Must[[]service.SubmissionView](t)(f.Svc.Submissions(vis("tim"), service.SubmissionFilter{Status: "new"})); len(list) != 1 {
		t.Fatalf("status filter: %d", len(list))
	}
	if _, err := f.Svc.SetSubmissionStatus(vis("tim"), bob.ID, "done", false); err == nil {
		t.Fatal("unknown status")
	}
	salestest.Must[service.SubmissionView](t)(f.Svc.SetSubmissionStatus(vis("tim"), bob.ID, "spam", false))
	_, err = f.Svc.ReviewSubmission(vis("kvaps"), bob.ID, service.ReviewInput{Score: 3})
	code(t, err, "spamSubmission")

	// A form without reviews refuses them.
	plain := cfpForm(p)
	plain.Slug, plain.Review = "plain", false
	pf := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", plain)).Form
	s, _ := f.Svc.Submit(ctx, pf, map[string]any{"name": "Cy", "email": "cy@example.org", "talk": "x"}, forms.SubmissionMeta{})
	_, err = f.Svc.ReviewSubmission(vis("tim"), s.ID, service.ReviewInput{Score: 3})
	code(t, err, "reviewOff")
}

func TestSubmitKeepsTheLeadWhenTheTargetIsGone(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", cfpForm(p))).Form
	form.Target.PipelineID = "gone"
	form.Target.Source = "not-a-source"
	sub, err := f.Svc.Submit(context.Background(), form, map[string]any{"name": "Ann", "email": "ann@example.org", "talk": "T"}, forms.SubmissionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	x := f.Store.Data().CRM.Deals[0]
	if x.ID != sub.DealID || x.Status != model.DealLead || x.PipelineID != "" || x.Source != "" {
		t.Fatalf("the deal becomes a lead: %+v", x)
	}
}

func TestLoadForms(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	good := cfpForm(p)
	bad := cfpForm(p)
	bad.Slug, bad.Target.PipelineID = "bad", "pd-5"
	dup := cfpForm(p)
	report, err := f.Svc.LoadForms("tim", []model.Form{good, bad, dup}, []string{"cfp.yaml", "bad.yaml", "dup.yaml"}, true)
	if err != nil || len(report) != 3 || report[0].Action != "created" || report[1].Action != "invalid" ||
		!strings.Contains(report[1].Problem, `The pipeline "pd-5" does not exist`) || report[2].Action != "invalid" {
		t.Fatalf("%+v %v", report, err)
	}
	if len(f.Store.Data().CRM.Forms) != 0 {
		t.Fatal("a dry run writes nothing")
	}
	salestest.Must[[]service.FormLoad](t)(f.Svc.LoadForms("tim", []model.Form{good, bad}, nil, false))
	id := f.Store.Data().CRM.Forms[0].ID
	report = salestest.Must[[]service.FormLoad](t)(f.Svc.LoadForms("tim", []model.Form{good}, nil, false))
	if report[0].Action != "unchanged" {
		t.Fatalf("%+v", report)
	}
	good.Title = "CFP 2027"
	report = salestest.Must[[]service.FormLoad](t)(f.Svc.LoadForms("tim", []model.Form{good}, nil, false))
	if fs := f.Store.Data().CRM.Forms; report[0].Action != "updated" || len(fs) != 1 || fs[0].ID != id || fs[0].Title != "CFP 2027" {
		t.Fatalf("upsert by slug: %+v %+v", report, fs)
	}
}

func TestSequenceCreatesTheDeal(t *testing.T) {
	f, c, ann, _ := seqWorld(t)
	pipeline(t, f)
	f.Svc.V3.Exec.Hooks = f.Svc.SequenceHooks()
	if _, err := f.Svc.SavePlaybook("tim", "multi", multiYAML); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.StartSequence("tim", c.ID, "multi"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: ann.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := f.Store.Data()
	if len(d.CRM.Deals) != 1 || d.CRM.Deals[0].CompanyID != c.ID || d.CRM.Deals[0].PrimaryPersonID != ann.ID || d.CRM.Deals[0].CreatedBy != sequences.Actor {
		t.Fatalf("the meeting opened the deal with the person: %+v", d.CRM.Deals)
	}
	// Handed again, the intent opens no second deal.
	if err := f.Svc.SequenceHooks().CreateDeal(context.Background(), model.Intent{Kind: model.IntentCreateDeal, CompanyID: c.ID, PersonID: ann.ID}); err != nil {
		t.Fatal(err)
	}
	if len(f.Store.Data().CRM.Deals) != 1 {
		t.Fatal("one deal")
	}
	if err := f.Svc.SequenceHooks().CreateDeal(context.Background(), model.Intent{CompanyID: "nope"}); err == nil {
		t.Fatal("an unknown company")
	}
}

func TestDashboard(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, _ := acme(t, f)
	salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Acme"), CompanyID: &co.ID, PipelineID: p.ID,
		Amount: fp(1000), Currency: salestest.Str("USD")}))
	out, err := f.Svc.Dashboard(model.DashboardQuery{PipelineIDs: []string{p.ID}})
	if err != nil || len(out.Pipelines) != 1 || out.Pipelines[0].Stages[0].Count != 1 || out.Pipelines[0].Stages[0].Amount != 1000 {
		t.Fatalf("%+v %v", out.Pipelines, err)
	}
	for _, q := range []model.DashboardQuery{{From: "x"}, {From: "2026-12-02", To: "2026-12-01"}, {Segments: []model.Segment{"odd"}}, {PipelineIDs: []string{"nope"}}} {
		if _, err := f.Svc.Dashboard(q); err == nil {
			t.Fatalf("%+v is refused", q)
		}
	}
	if got := service.SplitList([]string{"a,b", " c ", ""}); strings.Join(got, "|") != "a|b|c" {
		t.Fatalf("%v", got)
	}
}

// vis is a user who reads and writes; admin also administers.
func vis(login string) service.Visitor {
	return service.Visitor{Login: login, CanRead: true, CanWrite: true}
}

func adminVis(login string) service.Visitor {
	return service.Visitor{Login: login, CanRead: true, CanWrite: true, CanAdmin: true}
}
