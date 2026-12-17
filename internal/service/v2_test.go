package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestContentPiecesAndTheirTouches(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	if _, err := f.Svc.CreateContent("tim", service.ContentInput{Title: salestest.Str("x"), Kind: salestest.Str("poem")}); err == nil {
		t.Fatal("an unknown kind is refused")
	}
	if _, err := f.Svc.CreateContent("tim", service.ContentInput{Title: salestest.Str("x"), PersonIDs: &[]string{"nobody"}}); err == nil {
		t.Fatal("an unknown target is refused")
	}
	piece := salestest.Must[model.Content](t)(f.Svc.CreateContent("tim", service.ContentInput{
		Title: salestest.Str("VMs on Kubernetes for Acme"), Channel: salestest.Str("Habr"), PublishedAt: salestest.Str("2026-11-30"),
		PersonIDs: &[]string{p.ID}, CompanyIDs: &[]string{co.ID},
	}))
	if piece.Kind != "article" || piece.Channel != "habr" {
		t.Fatalf("piece %+v", piece)
	}
	if got := f.Svc.ContentFor(p.ID); len(got) != 1 {
		t.Fatalf("made for Anna: %+v", got)
	}
	if v := f.Svc.View(); len(actionGroup(v, "share").Items) != 1 || actionGroup(v, "share").Items[0].ContentID != piece.ID {
		t.Fatalf("share it: %+v", actionGroup(v, "share"))
	}
	if _, err := f.Svc.LogTouch("tim", service.TouchInput{Kind: "like", PersonID: p.ID, ContentID: piece.ID}); err == nil {
		t.Fatal("only content touches name a piece")
	}
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "content_shared", PersonID: p.ID, ContentID: piece.ID}))
	if v := f.Svc.View(); len(actionGroup(v, "share").Items) != 0 {
		t.Fatalf("shared: %+v", actionGroup(v, "share"))
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	d := salestest.OpenAt(t, f.Remote).Data()
	if len(d.Content) != 1 || d.Touches[0].ContentID != piece.ID {
		t.Fatalf("the other clone reads %+v", d.Content)
	}
}

func TestFeedbackThread(t *testing.T) {
	f := salestest.New(t)
	if _, err := f.Svc.CreateFeedback("anna", service.FeedbackInput{Element: "map.axis.x", Text: " "}); err == nil {
		t.Fatal("a comment needs a text")
	}
	fb := salestest.Must[model.Feedback](t)(f.Svc.CreateFeedback("anna", service.FeedbackInput{
		Element: "map.axis.x", Route: "/map", Label: "Our relationship →", Text: "Say what 50 means",
	}))
	if fb.Status != model.FeedbackOpen || fb.Author != "anna" {
		t.Fatalf("fb %+v", fb)
	}
	salestest.Must[model.Feedback](t)(f.Svc.ReplyFeedback("tim", fb.ID, "Which ticks?"))
	if _, err := f.Svc.SetFeedbackStatus("tim", fb.ID, "closed", ""); err == nil {
		t.Fatal("an unknown status is refused")
	}
	done := salestest.Must[model.Feedback](t)(f.Svc.SetFeedbackStatus("tim", fb.ID, model.FeedbackDone, "Ticks now say cold, warm, engaged"))
	if done.Status != model.FeedbackDone || len(done.Replies) != 2 || done.Replies[1].By != "tim" {
		t.Fatalf("done %+v", done)
	}
	open := salestest.Must[[]model.Feedback](t)(f.Svc.FeedbackList(model.FeedbackOpen))
	all := salestest.Must[[]model.Feedback](t)(f.Svc.FeedbackList(""))
	if len(open) != 0 || len(all) != 1 {
		t.Fatalf("open %d all %d", len(open), len(all))
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := salestest.OpenAt(t, f.Remote).Data(); len(d.Feedback) != 1 || d.Feedback[0].Status != "done" {
		t.Fatalf("the other clone reads %+v", d.Feedback)
	}
}

func TestPeopleOfTheirOwn(t *testing.T) {
	f := salestest.New(t)
	sci := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{
		Name: salestest.Str("Prof. Ada"), Employer: salestest.Str("A University"), Segment: salestest.Str("science"),
		Seniority: salestest.Str("Director"),
	}))
	if sci.Segment != model.SegmentScience || sci.Seniority != model.SeniorityDirector {
		t.Fatalf("sci %+v", sci)
	}
	if _, err := f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("X"), Segment: salestest.Str("aliens")}); err == nil {
		t.Fatal("an unknown segment is refused")
	}
	if _, err := f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Y"), Seniority: salestest.Str("emperor")}); err == nil {
		t.Fatal("an unknown seniority is refused")
	}
	res, err := f.Svc.AddSignals("tim", "manual", []service.SignalInput{{PersonID: sci.ID, Category: "appearance", Title: "Keynote", URL: "https://k/1", Relevance: 3}})
	if err != nil || len(res.Added) != 1 || res.Added[0].CompanyID != "" {
		t.Fatalf("a signal of a person without a company: %+v %v", res, err)
	}
	res, _ = f.Svc.AddSignals("tim", "manual", []service.SignalInput{{PersonID: sci.ID, Category: "appearance", Title: "Keynote", URL: "https://k/1"}})
	if len(res.Added) != 0 {
		t.Fatalf("the same URL for the same person is a duplicate: %+v", res)
	}
	if res, _ := f.Svc.AddSignals("tim", "manual", []service.SignalInput{{Category: "news", Title: "Nobody's"}}); len(res.Added) != 0 {
		t.Fatalf("a signal names someone: %+v", res)
	}
	h, err := f.Svc.History("", sci.ID, 0)
	if err != nil || len(h) != model.HistoryWeeks || h[len(h)-1].Interest == 0 {
		t.Fatalf("history %v %v", len(h), err)
	}
	if _, err := f.Svc.History("", "", 0); err == nil {
		t.Fatal("history of nobody")
	}
}

func TestPushLandsInTheSegmentsPipeline(t *testing.T) {
	for _, tc := range []struct {
		segment         string
		pipeline, stage int64
	}{{"dream100", 17, 99}, {"integrator", 11, 62}, {"other", 0, 0}} {
		t.Run(tc.segment, func(t *testing.T) {
			f := salestest.New(t)
			co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Segment: salestest.Str(tc.segment)}))
			p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
			salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: p.ID}))
			salestest.Must[service.PushResult](t)(f.Svc.Push(context.Background(), "tim", co.ID, nil))
			if d := f.PD.SentDeals[0]; d.PipelineID != tc.pipeline || d.StageID != tc.stage {
				t.Fatalf("deal %+v", d)
			}
		})
	}
}

// actionGroup is the view's action group of a kind.
func actionGroup(v model.View, kind string) model.ActionGroup {
	for _, g := range v.Actions {
		if g.Kind == kind {
			return g
		}
	}
	return model.ActionGroup{}
}
