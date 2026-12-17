package service_test

import (
	"strings"
	"testing"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

const multiYAML = `name: Multithread
version: 2
applies_to: {manual: true}
people: {roles: [champion, technical], max_parallel: 2}
steps:
  - id: view
    linkedin: view_profile
  - id: prep
    task: other
    note: "Read the annual report of {{company}}"
  - id: hello
    email: intro
on_account:
  meeting: {stop_all: true, create_deal: true}
`

func group(v model.View, kind string) model.ActionGroup {
	for _, g := range v.Actions {
		if g.Kind == kind {
			return g
		}
	}
	return model.ActionGroup{}
}

func TestGraphSequenceByHand(t *testing.T) {
	f, c, ann, bob := seqWorld(t)
	chk := f.Svc.CheckPlaybook("multi", strings.Replace(multiYAML, "email: intro", "email: nope", 1))
	if len(chk.Problems) != 1 || chk.Problems[0].Line != 12 || chk.Problem != `line 12: step "hello": no template "nope"` {
		t.Fatalf("a graph problem comes with its line: %+v", chk)
	}
	if _, err := f.Svc.SavePlaybook("tim", "multi", multiYAML); err != nil {
		t.Fatal(err)
	}
	q, err := f.Svc.StartSequence("tim", c.ID, "multi")
	if err != nil || len(q.People) != 2 || q.People[0].PersonID != ann.ID || q.People[1].PersonID != bob.ID {
		t.Fatalf("both people start: %+v %v", q, err)
	}

	v := f.Svc.View()
	var seq model.SequenceView
	for _, s := range v.Sequences {
		if s.CompanyID == c.ID {
			seq = s
		}
	}
	if !seq.Graph || len(seq.Positions) != 2 || len(seq.Tasks) != 2 || seq.Positions[0].Task == nil {
		t.Fatalf("the view shows each person's position and task: %+v", seq)
	}
	rows := group(v, model.ActionTask).Items
	if len(rows) != 2 || rows[0].StepKind != model.StepLinkedIn || rows[0].Action != model.LinkedInViewProfile ||
		rows[0].Text != "Open Ann Berg's profile and read the recent activity." || rows[0].Touch != model.TouchProfileView {
		t.Fatalf("Actions lists the LinkedIn steps with their kind and text: %+v", rows)
	}

	touch, err := f.Svc.TaskDone("tim", c.ID, ann.ID)
	if err != nil || touch.Kind != model.TouchProfileView || touch.PersonID != ann.ID {
		t.Fatalf("the button logs the step's touch for the person named: %+v %v", touch, err)
	}
	v = f.Svc.View()
	tasks := group(v, model.ActionSeqTask).Items
	if len(tasks) != 1 || tasks[0].PersonID != ann.ID || tasks[0].Text != "Read the annual report of Acme" || tasks[0].Touch != "" {
		t.Fatalf("the next step is a task row with its text: %+v", tasks)
	}
	touch, err = f.Svc.TaskDone("tim", c.ID, ann.ID)
	if err != nil || touch.ID != "" {
		t.Fatalf("a task without a touch is marked done: %+v %v", touch, err)
	}
	drafts := f.Svc.Drafts("")
	if len(drafts) != 1 || drafts[0].PersonID != ann.ID || drafts[0].Step != "hello" {
		t.Fatalf("Ann moved on to the email: %+v", drafts)
	}
	if _, err := f.Svc.TaskDone("tim", c.ID, ann.ID); err == nil {
		t.Fatal("no task is open for Ann any more")
	}

	q, err = f.Svc.SwitchSequence("tim", c.ID, ann.ID, "Ann is on leave")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range q.People {
		if p.PersonID == ann.ID && p.Status != model.PersonSwitched {
			t.Fatalf("Ann leaves the work: %+v", p)
		}
	}
	if d := f.Store.Data().Drafts; len(d) != 1 || d[0].Status != model.DraftSkipped {
		t.Fatalf("her open draft is skipped: %+v", d)
	}
}
