package sequences_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// deals records the intents the executor hands over.
type deals struct{ got []model.Intent }

func (d *deals) CreateDeal(_ context.Context, in model.Intent) error {
	d.got = append(d.got, in)
	return nil
}

// graphWorld is the world with a graph playbook in place of the linear
// one: both people of Acme at once, an email each, a schedule.
func graphWorld(t *testing.T, sched *model.Schedule) (*world, *deals) {
	t.Helper()
	w := setup(t, nil, false)
	yes := true
	pb := model.Playbook{ID: "multi", Name: "Multithread", AppliesTo: model.AppliesTo{Segment: model.SegmentDream100},
		People:   &model.PeopleRule{Roles: []model.Role{model.RoleChampion, model.RoleTechnical}, MaxParallel: 2},
		Schedule: sched,
		Steps: []model.Step{
			{ID: "hello", Email: "intro"},
			{ID: "wait", Branch: []model.BranchArm{{When: model.Condition{NoReplyAfter: "4d"}, Goto: model.TargetEnd}}},
		},
		OnAccount: &model.AccountReactions{Meeting: &model.AccountReaction{StopAll: &yes, CreateDeal: true}},
	}
	if err := w.f.Store.Apply("tim", "graph", store.Change{Playbooks: []model.Playbook{pb}, DeletePlaybooks: []string{"warm"}}); err != nil {
		t.Fatal(err)
	}
	d := &deals{}
	w.exec.Hooks = d
	return w, d
}

func TestGraphDraftsForEveryone(t *testing.T) {
	w, _ := graphWorld(t, nil)
	r := w.tick(t)
	if r.Drafts != 2 || len(w.hub.Sent) != 0 {
		t.Fatalf("both people get a draft, nothing goes unapproved: %+v", r)
	}
	q := w.seq(t)
	if len(q.People) != 2 || q.People[0].PersonID != "p1" || q.People[1].PersonID != "p2" {
		t.Fatalf("both people are in the work: %+v", q.People)
	}
	for _, e := range q.History {
		if e.Kind == "draft" && e.DraftID != w.draft(t, e.PersonID).ID {
			t.Fatalf("each draft event names its own draft: %+v", e)
		}
	}
	if a, b := w.draft(t, "p1"), w.draft(t, "p2"); a.Visit != 1 || b.Visit != 1 || a.ThreadOf != "" {
		t.Fatalf("drafts carry the visit and start their own thread: %+v %+v", a, b)
	}
	w.approve(t, w.draft(t, "p1").ID)
	w.approve(t, w.draft(t, "p2").ID)
	r = w.tick(t)
	if len(r.Sent) != 2 {
		t.Fatalf("approved drafts go: %+v", r)
	}
	for _, p := range w.seq(t).People {
		if p.Step != "wait" || p.LastSentAt != "2026-12-01" {
			t.Fatalf("each person moves on after their email: %+v", p)
		}
	}
}

func TestGraphSendsInTheWindowAndUnderTheCap(t *testing.T) {
	w, _ := graphWorld(t, &model.Schedule{Window: "11:00-17:00", MailboxCap: 1})
	w.tick(t)
	w.approve(t, w.draft(t, "p1").ID)
	w.approve(t, w.draft(t, "p2").ID)
	r := w.tick(t) // 10:00 UTC: before the window
	if len(r.Sent) != 0 || !strings.Contains(r.Held[w.draft(t, "p1").ID], "waits for 11:00-17:00 in UTC") {
		t.Fatalf("nothing goes before the window: %+v", r)
	}
	w.exec.Now = func() time.Time { return salestest.Today.Add(2 * time.Hour) }
	r = w.tick(t)
	if len(r.Sent) != 1 || len(r.Held) != 1 {
		t.Fatalf("in the window, one email under the playbook's cap of one: %+v", r)
	}
	for _, why := range r.Held {
		if !strings.Contains(why, "cap") {
			t.Fatalf("the other waits for the cap: %q", why)
		}
	}
}

func TestGraphMeetingCreatesTheDealOnce(t *testing.T) {
	w, d := graphWorld(t, nil)
	w.tick(t)
	meet := model.Touch{ID: "t1", At: "2026-12-01", Kind: model.TouchMeeting, PersonID: "p2", CompanyID: "c1", By: "tim"}
	if err := w.f.Store.Apply("tim", "meeting", store.Change{Touches: []model.Touch{meet}}); err != nil {
		t.Fatal(err)
	}
	w.tick(t)
	w.tick(t)
	if len(d.got) != 1 || d.got[0].Kind != model.IntentCreateDeal || d.got[0].CompanyID != "c1" || d.got[0].PersonID != "p2" {
		t.Fatalf("the meeting hands the deal over once: %+v", d.got)
	}
	if q := w.seq(t); q.Status != model.SeqStopped {
		t.Fatalf("and stops everyone: %+v", q)
	}
}

func TestNoHooksIsTheDefault(t *testing.T) {
	var h interface {
		CreateDeal(context.Context, model.Intent) error
	} = setup(t, nil, false).exec.Hooks
	if h == nil || h.CreateDeal(context.Background(), model.Intent{}) != nil {
		t.Fatal("the executor has a no-op hook until the CRM sets one")
	}
}
