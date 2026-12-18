package service_test

import (
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestTaskInbox(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, anna := acme(t, f)
	deal := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Acme PoC"), CompanyID: &co.ID, PipelineID: p.ID,
		NextStep: salestest.Str("Send the offer"), NextStepAt: salestest.Str("2026-12-03")}))
	act := func(owner, subject, kind, due string) model.Activity {
		in := service.ActivityInput{Subject: salestest.Str(subject), Kind: salestest.Str(kind), Owner: salestest.Str(owner), PersonIDs: sp(anna.ID), DealID: &deal.ID}
		if due != "" {
			in.Due = salestest.Str(due)
		}
		return salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", in))
	}
	late := act("tim", "Call Anna", "call", "2026-11-28")
	today := act("tim", "Write", "task", "2026-12-01")
	undated := act("tim", "Think", "task", "")
	theirs := act("kvaps", "Meet", "meeting", "2026-12-02")
	done := act("tim", "Old", "task", "2026-11-20")
	salestest.Must[model.Activity](t)(f.Svc.CompleteActivity("tim", done.ID, true, ""))
	// Snoozed to the 4th: listed on the 4th, no longer overdue.
	snoozed := salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", late.ID, service.ActivityInput{RemindAt: salestest.Str("2026-12-04T09:00:00Z")}))

	list := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Owner: "tim"}))
	if list.Today != "2026-12-01" || len(list.Tasks) != 3 || list.Total != 3 {
		t.Fatalf("tim's open tasks: %+v", list)
	}
	order := []string{today.ID, snoozed.ID, undated.ID}
	for i, id := range order {
		if list.Tasks[i].ID != id {
			t.Fatalf("by the day listed, undated last: %d %+v", i, list.Tasks)
		}
	}
	s := list.Tasks[1]
	if s.ShowOn != "2026-12-04" || s.SnoozedUntil != "2026-12-04T09:00:00Z" || s.Overdue || s.DealTitle != "Acme PoC" || s.CompanyName != "Acme" ||
		len(s.People) != 1 || s.People[0].Name != "Anna" {
		t.Fatalf("snoozed view %+v", s)
	}
	if len(list.NextSteps) != 1 || list.NextSteps[0].Subject != "Send the offer" || list.NextSteps[0].StageName != "Qualified" || list.NextSteps[0].Overdue {
		t.Fatalf("next steps %+v", list.NextSteps)
	}
	if len(list.Owners) != 2 || list.Owners[0] != "kvaps" || list.Owners[1] != "tim" {
		t.Fatalf("owners %v", list.Owners)
	}

	// A reminder moved earlier than the due morning is no snooze.
	early := salestest.Must[model.Activity](t)(f.Svc.UpdateActivity("tim", theirs.ID, service.ActivityInput{RemindAt: salestest.Str("2026-12-01T12:00:00Z")}))
	all := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{}))
	for _, v := range all.Tasks {
		if v.ID == early.ID && (v.SnoozedUntil != "" || v.ShowOn != "2026-12-02") {
			t.Fatalf("an early reminder %+v", v)
		}
	}
	if len(all.Tasks) != 4 {
		t.Fatalf("everyone's open tasks: %d", len(all.Tasks))
	}
	// A snooze that has come is over: the task is overdue again.
	f.Svc.Now = func() time.Time { return time.Date(2026, 12, 5, 8, 0, 0, 0, time.UTC) }
	again := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Owner: "tim", Kinds: []string{"call"}}))
	if len(again.Tasks) != 1 || again.Tasks[0].SnoozedUntil != "" || !again.Tasks[0].Overdue || again.Tasks[0].ShowOn != "2026-11-28" {
		t.Fatalf("snooze over %+v", again.Tasks)
	}
	if !again.NextSteps[0].Overdue {
		t.Fatal("the next step is overdue on the 5th")
	}

	doneList := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Done: true}))
	if len(doneList.Tasks) != 1 || doneList.Tasks[0].ID != done.ID || len(doneList.NextSteps) != 0 {
		t.Fatalf("done %+v", doneList)
	}
	if q := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Query: "anna"})); len(q.Tasks) != 4 {
		t.Fatalf("a linked person's name matches: %d", len(q.Tasks))
	}
	if q := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Query: "write"})); len(q.Tasks) != 1 || len(q.NextSteps) != 0 {
		t.Fatalf("by subject %+v", q)
	}
	if _, err := f.Svc.Tasks(service.TaskFilter{Kinds: []string{"party"}}); err == nil {
		t.Fatal("an unknown kind")
	}
	if lim := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Done: true, Limit: 1})); lim.Total != 1 {
		t.Fatalf("total %d", lim.Total)
	}
}

func TestTaskInboxCare(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, _ := acme(t, f)
	mk := func(title string) model.DealView {
		return salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str(title), CompanyID: &co.ID, PipelineID: p.ID}))
	}
	bare := mk("Bare")
	planned := mk("Planned")
	named := mk("Named")
	salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Call"), Kind: salestest.Str("call"),
		Due: salestest.Str("2026-12-02"), DealID: &planned.ID}))
	salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", named.ID, service.DealInput{NextStep: salestest.Str("Send the offer")}))

	list := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Owner: "tim"}))
	if len(list.Care) != 1 || list.Care[0].DealID != bare.ID || !list.Care[0].NoStep || list.Care[0].Rotting || list.Care[0].CompanyName != "Acme" {
		t.Fatalf("only the deal with nothing planned: %+v", list.Care)
	}
	// Qualified rots after 10 days: twenty days on, every deal rots, and
	// the one without a plan stays first.
	f.Svc.Now = func() time.Time { return time.Date(2026, 12, 21, 8, 0, 0, 0, time.UTC) }
	later := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Owner: "tim"}))
	if len(later.Care) != 3 || later.Care[0].DealID != bare.ID || !later.Care[1].Rotting || later.Care[1].NoStep {
		t.Fatalf("rotting deals join the list: %+v", later.Care)
	}
	if other := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Owner: "kvaps"})); len(other.Care) != 0 {
		t.Fatalf("another owner's deals: %+v", other.Care)
	}
	if done := salestest.Must[service.TaskList](t)(f.Svc.Tasks(service.TaskFilter{Done: true})); len(done.Care) != 0 {
		t.Fatalf("the done list carries no care: %+v", done.Care)
	}
}

func TestDealsByIDs(t *testing.T) {
	f := salestest.New(t)
	p := pipeline(t, f)
	co, _ := acme(t, f)
	var ids []string
	for _, title := range []string{"A", "B", "C"} {
		x := salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str(title), CompanyID: &co.ID, PipelineID: p.ID}))
		ids = append(ids, x.ID)
	}
	got := salestest.Must[[]model.DealView](t)(f.Svc.Deals(service.DealFilter{IDs: []string{ids[0], ids[2], "nope"}}))
	if len(got) != 2 {
		t.Fatalf("by ids: %+v", got)
	}
}
