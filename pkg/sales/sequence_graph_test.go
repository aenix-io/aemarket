package sales

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// The graph playbook of docs/design/crm.md, a little shorter: two people
// at once, two days apart, LinkedIn first, then email with A/B variants,
// a follow-up in the same thread and a call.
func multithread() Playbook {
	yes := true
	return Playbook{
		ID: "multi", Name: "Dream 100 — multithread",
		AppliesTo: AppliesTo{Segment: SegmentDream100},
		People:    &PeopleRule{Roles: []Role{RoleDecisionMaker, RoleChampion, RoleTechnical}, MaxParallel: 2, Stagger: "2d", MinSeniority: SeniorityManager},
		Steps: []Step{
			{ID: "view", LinkedIn: LinkedInViewProfile},
			{ID: "connect", LinkedIn: LinkedInConnect, After: "1d", Note: "Hi {{first_name}}, I read your posts about {{company}}."},
			{ID: "branch_connect", Branch: []BranchArm{
				{When: Condition{Connected: &yes}, Goto: "li_message"},
				{When: Condition{NoChangeAfter: "5d"}, Goto: "email1"},
			}},
			{ID: "li_message", LinkedIn: LinkedInMessage, Template: "li-intro", Next: TargetEnd},
			{ID: "email1", Email: "intro", Variants: []string{"intro-a", "intro-b"}},
			{ID: "branch_email", Branch: []BranchArm{
				{When: Condition{Replied: &yes}, Goto: TargetEnd},
				{When: Condition{Bounced: &yes}, Goto: TargetSwitch},
				{When: Condition{NoReplyAfter: "4d"}, Goto: "email2"},
			}},
			{ID: "email2", Email: "follow-up", Thread: "email1"},
			{ID: "call", Task: TaskCall, After: "3d"},
		},
		OnAccount: &AccountReactions{
			Replied: &AccountReaction{StopAll: &yes},
			Meeting: &AccountReaction{StopAll: &yes, CreateDeal: true},
			Signal:  &AccountReaction{RelevanceAtLeast: 3, RestartAt: "view", Reason: "news"},
		},
	}
}

func graphTemplates() map[string]Template {
	t := seqTemplates()
	t["intro-a"] = Template{ID: "intro-a", Subject: "A: {{company}}", Body: "Hi {{first_name}}, variant A."}
	t["intro-b"] = Template{ID: "intro-b", Subject: "B: {{company}}", Body: "Hi {{first_name}}, variant B."}
	t["li-intro"] = Template{ID: "li-intro", Subject: "-", Body: "Thanks for connecting, {{first_name}}.\n{{personal}}"}
	return t
}

func gadv(day string, st Sequence, in SeqInput) SeqResult {
	in.Today = day
	in.State = st
	if in.Playbook.ID == "" {
		in.Playbook = multithread()
	}
	if in.Company.ID == "" {
		in.Company = acme
	}
	if in.People == nil {
		in.People = acmePeople()
	}
	if in.Templates == nil {
		in.Templates = graphTemplates()
	}
	return Advance(in)
}

// at is a running sequence with people at the steps given ("id@step",
// started and at the step since the day).
func at(since string, people ...string) Sequence {
	st := Sequence{CompanyID: "c1", Playbook: "multi", Status: SeqActive, StartedAt: since, RoundSince: since}
	for _, x := range people {
		id, step, _ := strings.Cut(x, "@")
		st.People = append(st.People, SeqPerson{PersonID: id, Status: PersonActive, StartAt: since, StartedAt: since, Step: step, StepSince: since, Visit: 1})
		st.Tried = append(st.Tried, id)
	}
	return st
}

func one() Playbook {
	pb := multithread()
	pb.People.MaxParallel = 1
	return pb
}

func pos(st Sequence, id string) SeqPerson {
	for _, p := range st.People {
		if p.PersonID == id {
			return p
		}
	}
	return SeqPerson{}
}

func kinds(h []SeqEvent) []string {
	out := []string{}
	for _, e := range h {
		out = append(out, e.Kind)
	}
	return out
}

func TestIsGraph(t *testing.T) {
	if warmIntro().IsGraph() {
		t.Fatal("a v3 playbook with send, wait and switch stays linear")
	}
	cases := map[string]Playbook{
		"version":    {Version: 2},
		"people":     {People: &PeopleRule{}},
		"schedule":   {Schedule: &Schedule{}},
		"on_account": {OnAccount: &AccountReactions{}},
		"linkedin":   {Steps: []Step{{ID: "a", LinkedIn: "connect"}}},
		"email":      {Steps: []Step{{ID: "a", Email: "intro"}}},
		"branch":     {Steps: []Step{{ID: "a", Branch: []BranchArm{{Goto: "end"}}}}},
		"goto":       {Steps: []Step{{ID: "a", Goto: "end"}}},
		"next":       {Steps: []Step{{ID: "a", Wait: "1d", Next: "end"}}},
		"after":      {Steps: []Step{{ID: "a", Wait: "1d", After: "1d"}}},
	}
	for name, pb := range cases {
		if !pb.IsGraph() {
			t.Errorf("%s makes a graph playbook", name)
		}
	}
}

func TestGraphStartsPeopleStaggered(t *testing.T) {
	r := gadv("2026-12-01", Sequence{}, SeqInput{})
	st := r.State
	if st.Status != SeqActive || len(st.People) != 2 {
		t.Fatalf("two people are chosen at once: %+v", st)
	}
	if p := st.People[0]; p.PersonID != "p-cto" || p.Status != PersonActive || p.Step != "view" || p.Visit != 1 {
		t.Fatalf("the decision maker comes first by the roles and starts today: %+v", p)
	}
	if p := st.People[1]; p.PersonID != "p-ch1" || p.Status != PersonScheduled || p.StartAt != "2026-12-03" {
		t.Fatalf("the next person starts two days later: %+v", p)
	}
	if st.PersonID != "p-cto" || st.Step != "view" {
		t.Fatalf("the sequence names its first active person: %+v", st)
	}
	if !reflect.DeepEqual(kinds(st.History), []string{"start", "choose"}) {
		t.Fatalf("every decision is in the history: %+v", st.History)
	}
	if len(r.Tasks) != 1 || r.Tasks[0].Action != LinkedInViewProfile || r.Tasks[0].Touch != TouchProfileView ||
		r.Tasks[0].Text != "Open Carl Cto's profile and read the recent activity." {
		t.Fatalf("the first step is a LinkedIn task with its text ready: %+v", r.Tasks)
	}
	if !strings.Contains(r.Waiting, "Carl Cto: LinkedIn: view the profile") || !strings.Contains(r.Waiting, "Ann Champion: starts on 2026-12-03") {
		t.Fatalf("waiting says each person: %q", r.Waiting)
	}

	// Two days on, the second person starts; the first moved on once the
	// profile view was logged and waits a day before the request.
	views := []Touch{{At: "2026-12-01", Kind: TouchProfileView, PersonID: "p-cto", CompanyID: "c1"}}
	r2 := gadv("2026-12-03", st, SeqInput{Touches: views})
	if p := pos(r2.State, "p-ch1"); p.Status != PersonActive || p.Step != "view" || p.StartedAt != "2026-12-03" {
		t.Fatalf("the staggered person starts on their day: %+v", p)
	}
	if p := pos(r2.State, "p-cto"); p.Step != "connect" || p.Visit != 2 {
		t.Fatalf("a logged touch of the step's kind moves the person on: %+v", p)
	}
	if r2.PersonWaiting["p-cto"] != "waits until 2026-12-04" {
		t.Fatalf("after holds the step a day: %q", r2.PersonWaiting["p-cto"])
	}
	if len(r2.Tasks) != 1 || r2.Tasks[0].PersonID != "p-ch1" {
		t.Fatalf("only the person at a manual step has a task: %+v", r2.Tasks)
	}
}

func TestGraphPeopleSelection(t *testing.T) {
	got := names(GraphCandidates(multithread(), Sequence{}, acmePeople(), "c1"))
	if want := []string{"p-cto", "p-ch1", "p-ch2", "p-none"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("by roles, then the rest; the senior engineer is below min_seniority: %v", got)
	}
	got = names(GraphCandidates(multithread(), Sequence{People: []SeqPerson{{PersonID: "p-cto"}}, Declined: []string{"p-ch1"}, Bounced: []string{"p-ch2"}}, acmePeople(), "c1"))
	if want := []string{"p-none"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("people had, declined or bounced are not chosen again: %v", got)
	}

	pb := multithread()
	pb.People.MaxParallel, pb.People.Stagger = 3, ""
	r := gadv("2026-12-01", Sequence{}, SeqInput{Playbook: pb})
	active := 0
	for _, p := range r.State.People {
		if p.Status == PersonActive {
			active++
		}
	}
	if active != 3 || len(r.State.People) != 3 || len(r.Tasks) != 3 {
		t.Fatalf("max_parallel people work at once without a stagger, never more: %+v", r.State.People)
	}

	r = gadv("2026-12-01", Sequence{}, SeqInput{People: []PersonView{}})
	if r.State.Status != SeqDone || !strings.Contains(r.State.StatusReason, "nobody to work through") {
		t.Fatalf("nobody to work through is done at once: %+v", r.State)
	}
}

func TestGraphManualSteps(t *testing.T) {
	st := at("2026-12-01", "p-cto@connect")
	r := gadv("2026-12-02", st, SeqInput{Playbook: one()})
	if len(r.Tasks) != 1 || r.Tasks[0].Text != "Hi Carl, I read your posts about Acme." || r.Tasks[0].Touch != TouchConnectSent || r.Tasks[0].Label != "LinkedIn: send a connection request" {
		t.Fatalf("the connect task carries its note filled: %+v", r.Tasks)
	}
	marked, ok := MarkTaskDone(st, "p-cto")
	if !ok {
		t.Fatal("an active person's step can be marked done")
	}
	r = gadv("2026-12-02", marked, SeqInput{Playbook: one()})
	if p := pos(r.State, "p-cto"); p.Step != "branch_connect" {
		t.Fatalf("the button moves the person on without a touch: %+v", p)
	}
	if _, ok := MarkTaskDone(st, "p-eng"); ok {
		t.Fatal("a person not in the work has no task to mark")
	}

	// A call is a task row; its button logs a met.
	st = at("2026-12-01", "p-cto@call")
	r = gadv("2026-12-03", st, SeqInput{Playbook: one()})
	if len(r.Tasks) != 0 || r.PersonWaiting["p-cto"] != "waits until 2026-12-04" {
		t.Fatalf("the call waits its after: %+v %v", r.Tasks, r.PersonWaiting)
	}
	r = gadv("2026-12-04", st, SeqInput{Playbook: one()})
	if len(r.Tasks) != 1 || r.Tasks[0].Kind != StepTask || r.Tasks[0].Action != TaskCall || r.Tasks[0].Touch != TouchMet || r.Tasks[0].Text != "Call Carl Cto." {
		t.Fatalf("a call task: %+v", r.Tasks)
	}
	r = gadv("2026-12-05", st, SeqInput{Playbook: one(), Touches: []Touch{{At: "2026-12-05", Kind: TouchMet, PersonID: "p-cto"}}})
	if p := pos(r.State, "p-cto"); p.Status != PersonDone {
		t.Fatalf("past the last step the person is done: %+v", p)
	}
	if p := pos(r.State, "p-ch1"); p.Status != PersonActive {
		t.Fatalf("the next person takes the free place at once: %+v", r.State.People)
	}
}

func TestGraphBranches(t *testing.T) {
	cases := []struct {
		name    string
		day     string
		touches []Touch
		people  []PersonView
		step    string
		status  string
		waiting string
		event   string
	}{
		{"connected: the LinkedIn message", "2026-12-03", []Touch{{At: "2026-12-02", Kind: TouchConnectAccepted, PersonID: "p-cto"}},
			nil, "li_message", PersonActive, "LinkedIn: send a message", "branch"},
		{"nothing for five days: the email", "2026-12-06", nil, nil, "email1", PersonActive, "a draft to Carl Cto waits for approval", "branch"},
		{"nothing holds yet: the branch waits", "2026-12-05", nil, nil, "branch_connect", PersonActive,
			"waits until we are connected, or nothing changed for 5d", ""},
		{"a person who left: ended, unless an arm routes them", "2026-12-03", nil,
			[]PersonView{func() PersonView {
				p := pv("p-cto", "Carl Cto", RoleDecisionMaker, SeniorityCSuite, StageConnected)
				p.Alumni = true
				return p
			}()},
			"branch_connect", PersonLeft, "", "left"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			people := c.people
			if people == nil {
				people = acmePeople()
			}
			r := gadv(c.day, at("2026-12-01", "p-cto@branch_connect"), SeqInput{Playbook: one(), Touches: c.touches, People: people})
			p := pos(r.State, "p-cto")
			if p.Step != c.step || p.Status != c.status {
				t.Fatalf("got %+v", p)
			}
			if c.waiting != "" && r.PersonWaiting["p-cto"] != c.waiting {
				t.Fatalf("waiting %q", r.PersonWaiting["p-cto"])
			}
			if c.event != "" && !strings.Contains(strings.Join(kinds(r.State.History), ","), c.event) {
				t.Fatalf("history %+v", r.State.History)
			}
		})
	}
	r := gadv("2026-12-03", at("2026-12-01", "p-cto@branch_connect"), SeqInput{Playbook: one(),
		Touches: []Touch{{At: "2026-12-02", Kind: TouchConnectAccepted, PersonID: "p-cto"}}})
	if len(r.Tasks) != 1 || r.Tasks[0].Text != "Thanks for connecting, Carl." {
		t.Fatalf("the message's text comes from its template, the empty paragraph dropped: %+v", r.Tasks)
	}
	if h := r.State.History[len(r.State.History)-1]; h.Kind != "branch" || h.PersonID != "p-cto" || !strings.Contains(h.Reason, "we are connected, so go to li_message") {
		t.Fatalf("the branch is in the history with the person and the reason: %+v", h)
	}
}

func TestGraphEmailBranches(t *testing.T) {
	sent := func(id string, extra ...Draft) []Draft {
		ds := []Draft{{ID: "d1", CompanyID: "c1", PersonID: id, Playbook: "multi", Step: "email1", Visit: 1, Variant: "intro-a",
			Template: "intro-a", Status: DraftSent, SentAt: "2026-12-06T10:00:00Z", ThreadID: "t-1"}}
		return append(ds, extra...)
	}
	base := func() Sequence { return at("2026-12-01", "p-cto@email1") }

	r := gadv("2026-12-07", base(), SeqInput{Playbook: one(), Drafts: sent("p-cto")})
	if p := pos(r.State, "p-cto"); p.Step != "branch_email" || p.LastSentAt != "2026-12-06" || p.StepSince != "2026-12-06" {
		t.Fatalf("a sent email moves on, counting from the day it went: %+v", p)
	}
	if r.PersonWaiting["p-cto"] != "waits until they replied, or the address bounced, or no reply 4d after our email" {
		t.Fatalf("waiting %q", r.PersonWaiting["p-cto"])
	}

	r = gadv("2026-12-10", base(), SeqInput{Playbook: one(), Drafts: sent("p-cto")})
	if len(r.Drafts) != 1 || r.Drafts[0].Step != "email2" || r.Drafts[0].ThreadOf != "t-1" || r.Drafts[0].Template != "follow-up" || r.Drafts[0].Visit != 3 {
		t.Fatalf("no reply in four days: the follow-up in the first email's thread: %+v", r.Drafts)
	}

	noStop := one()
	no := false
	noStop.OnAccount.Replied = &AccountReaction{StopAll: &no}
	replied := []Touch{{At: "2026-12-08", Kind: TouchReplied, PersonID: "p-cto"}}
	r = gadv("2026-12-08", base(), SeqInput{Playbook: noStop, Drafts: sent("p-cto"), Touches: replied})
	if p := pos(r.State, "p-cto"); p.Status != PersonDone || r.State.Status != SeqActive {
		t.Fatalf("a reply without stop_all ends only that person: %+v", r.State)
	}
	if p := pos(r.State, "p-ch1"); p.Status != PersonActive {
		t.Fatalf("and the next takes the place: %+v", r.State.People)
	}
	if len(r.Intents) != 1 || r.Intents[0].Kind != IntentReplyTask || r.Intents[0].PersonID != "p-cto" {
		t.Fatalf("a reply without stop_all still asks for a task to answer it: %+v", r.Intents)
	}
	again := gadv("2026-12-09", r.State, SeqInput{Playbook: noStop, Drafts: sent("p-cto"), Touches: replied})
	for _, in := range again.Intents {
		if in.Kind == IntentReplyTask {
			t.Fatalf("one task per person and round: %+v", again.Intents)
		}
	}

	r = gadv("2026-12-08", base(), SeqInput{Playbook: one(), Drafts: sent("p-cto"), Touches: replied})
	if r.State.Status != SeqStopped || r.State.StatusReason != "Carl Cto replied" || pos(r.State, "p-cto").Status != PersonStopped {
		t.Fatalf("a reply with stop_all stops everyone: %+v", r.State)
	}
	if len(r.Intents) != 1 || r.Intents[0].Kind != IntentReplyTask || r.Intents[0].PersonID != "p-cto" {
		t.Fatalf("the reply that stops everyone asks for a task to answer it: %+v", r.Intents)
	}

	bounced := base()
	bounced.Bounced = []string{"p-cto"}
	r = gadv("2026-12-07", bounced, SeqInput{Playbook: one(), Drafts: sent("p-cto")})
	if p := pos(r.State, "p-cto"); p.Status != PersonSwitched {
		t.Fatalf("a bounce routes to switch: %+v", p)
	}
	if p := pos(r.State, "p-ch1"); p.Status != PersonActive {
		t.Fatalf("the switch hands the place on: %+v", r.State.People)
	}

	r = gadv("2026-12-07", bounced, SeqInput{Playbook: one()})
	if p := pos(r.State, "p-cto"); p.Status != PersonBounced || len(r.Drafts) != 0 {
		t.Fatalf("an email step with a bounced address ends the person: %+v", p)
	}

	declined := base()
	declined.Declined = []string{"p-cto"}
	r = gadv("2026-12-07", declined, SeqInput{Playbook: noStop})
	if p := pos(r.State, "p-cto"); p.Status != PersonDeclined {
		t.Fatalf("a person who answered no is out: %+v", p)
	}

	noMail := acmePeople()
	noMail[0].Email = ""
	r = gadv("2026-12-07", base(), SeqInput{Playbook: one(), People: noMail})
	if p := pos(r.State, "p-cto"); p.Step != "branch_email" || len(r.Drafts) != 0 {
		t.Fatalf("a person without an address skips the email: %+v", p)
	}

	for _, c := range []struct {
		status, want string
	}{{DraftWaiting, "a draft to Carl Cto waits for approval"}, {DraftApproved, "a draft to Carl Cto waits for approval"}, {DraftFailed, "the email to Carl Cto failed: boom"}} {
		d := sent("p-cto")
		d[0].Status, d[0].Error = c.status, "boom"
		r = gadv("2026-12-07", base(), SeqInput{Playbook: one(), Drafts: d})
		if pos(r.State, "p-cto").Step != "email1" || r.PersonWaiting["p-cto"] != c.want {
			t.Fatalf("%s holds: %q", c.status, r.PersonWaiting["p-cto"])
		}
	}
	d := sent("p-cto")
	d[0].Status = DraftSkipped
	if r = gadv("2026-12-07", base(), SeqInput{Playbook: one(), Drafts: d}); pos(r.State, "p-cto").Step != "branch_email" {
		t.Fatal("a skipped draft moves on")
	}
	d[0].Visit = 7
	if r = gadv("2026-12-07", base(), SeqInput{Playbook: one(), Drafts: d}); len(r.Drafts) != 1 {
		t.Fatal("a draft of another visit is not this one's: a loop drafts again")
	}
}

func TestGraphABSplit(t *testing.T) {
	st := at("2026-12-01", "p-cto@email1", "p-ch1@email1")
	r := gadv("2026-12-02", st, SeqInput{})
	if len(r.Drafts) != 2 || r.Drafts[0].Variant != "intro-a" || r.Drafts[1].Variant != "intro-b" {
		t.Fatalf("two people at once split evenly: %+v", r.Drafts)
	}
	if r.Drafts[0].Subject != "A: Acme" || r.Drafts[1].Subject != "B: Acme" {
		t.Fatalf("each variant's template is filled: %+v", r.Drafts)
	}
	if pos(r.State, "p-cto").Variants["email1"] != "intro-a" || pos(r.State, "p-ch1").Variants["email1"] != "intro-b" {
		t.Fatalf("the variant is recorded per person: %+v", r.State.People)
	}
	if !strings.Contains(r.State.History[len(r.State.History)-1].Reason, "(variant intro-b)") {
		t.Fatalf("the history says the variant: %+v", r.State.History)
	}
	elsewhere := []Draft{
		{CompanyID: "c9", Playbook: "multi", Step: "email1", Variant: "intro-a"},
		{CompanyID: "c9", Playbook: "multi", Step: "email1", Variant: "intro-a"},
		{CompanyID: "c9", Playbook: "multi", Step: "email1", Variant: "intro-a"},
		{CompanyID: "c9", Playbook: "other", Step: "email1", Variant: "intro-b"},
	}
	r = gadv("2026-12-02", st, SeqInput{Drafts: elsewhere})
	if r.Drafts[0].Variant != "intro-b" || r.Drafts[1].Variant != "intro-b" {
		t.Fatalf("the split is even over the whole playbook: %+v", r.Drafts)
	}
	again := r.State
	r = gadv("2026-12-03", again, SeqInput{})
	if r.Drafts[0].Variant != "intro-b" {
		t.Fatalf("a person keeps the variant they got: %+v", r.Drafts)
	}
}

func TestGraphAccountEvents(t *testing.T) {
	st := at("2026-12-01", "p-cto@view", "p-ch1@view")
	meeting := []Touch{{At: "2026-12-05", Kind: TouchMeeting, PersonID: "p-ch1"}}
	r := gadv("2026-12-05", st, SeqInput{Touches: meeting})
	if r.State.Status != SeqStopped || pos(r.State, "p-cto").Status != PersonStopped || pos(r.State, "p-ch1").Status != PersonStopped {
		t.Fatalf("a meeting stops everyone: %+v", r.State)
	}
	if len(r.Intents) != 1 || r.Intents[0] != (Intent{Kind: IntentCreateDeal, CompanyID: "c1", PersonID: "p-ch1", Playbook: "multi",
		Reason: "a meeting or a commercial answer from Ann Champion"}) {
		t.Fatalf("create_deal asks for the deal: %+v", r.Intents)
	}
	if r2 := gadv("2026-12-06", r.State, SeqInput{Touches: meeting}); len(r2.Intents) != 0 || r2.Changed {
		t.Fatalf("a stopped sequence does not move or ask again: %+v", r2)
	}

	pb := multithread()
	no := false
	pb.OnAccount.Meeting = &AccountReaction{StopAll: &no, CreateDeal: true}
	r = gadv("2026-12-05", st, SeqInput{Playbook: pb, Touches: meeting})
	if r.State.Status != SeqActive || len(r.Intents) != 1 {
		t.Fatalf("without stop_all the deal is asked for and the work goes on: %+v", r.State)
	}
	if r2 := gadv("2026-12-06", r.State, SeqInput{Playbook: pb, Touches: meeting}); len(r2.Intents) != 0 {
		t.Fatal("the deal is asked for once")
	}
	pb.OnAccount.Meeting = nil
	if r = gadv("2026-12-05", st, SeqInput{Playbook: pb, Touches: meeting}); r.State.Status != SeqStopped || len(r.Intents) != 0 {
		t.Fatalf("by default a meeting stops without a deal: %+v", r)
	}

	old := []Touch{{At: "2026-11-20", Kind: TouchMeeting, PersonID: "p-ch1"}}
	if r = gadv("2026-12-05", st, SeqInput{Touches: old}); r.State.Status != SeqActive {
		t.Fatal("a meeting before the start does not stop it")
	}
	other := []Touch{{At: "2026-12-05", Kind: TouchReplied, PersonID: "p-x", CompanyID: "c2"}}
	if r = gadv("2026-12-05", st, SeqInput{Touches: other}); r.State.Status != SeqActive {
		t.Fatal("a reply at another company does not stop it")
	}

	paused := st
	paused.Status, paused.StatusReason = SeqPaused, "holidays"
	if r = gadv("2026-12-05", paused, SeqInput{Touches: meeting}); r.State.Status != SeqPaused || r.Waiting != "holidays" || r.Changed {
		t.Fatalf("a paused sequence does not move: %+v", r)
	}
}

func TestGraphRestartOnSignal(t *testing.T) {
	st := at("2026-12-01", "p-cto@call", "p-ch1@call")
	st.People[0].Status, st.People[1].Status = PersonDone, PersonSwitched
	st.Status = SeqDone
	news := []Signal{{CompanyID: "c1", At: "2026-12-09", Relevance: 3, Title: "Acme raises"}}
	r := gadv("2026-12-10", st, SeqInput{Signals: news})
	if r.State.Status != SeqActive || r.State.Round != 1 || r.State.RestartedAt != "2026-12-10" || r.State.RoundSince != "2026-12-10" {
		t.Fatalf("news restarts a finished sequence in a new round: %+v", r.State)
	}
	for _, id := range []string{"p-cto", "p-ch1"} {
		if p := pos(r.State, id); p.Status != PersonActive || p.Step != "view" || p.Visit != 2 {
			t.Fatalf("the people who finished or were switched are back at restart_at: %+v", p)
		}
	}
	if r.State.History[0].Kind != "restart" || r.State.History[0].Reason != "news: Acme raises" {
		t.Fatalf("history %+v", r.State.History)
	}
	if r2 := gadv("2026-12-11", r.State, SeqInput{Signals: news}); r2.State.Round != 1 {
		t.Fatal("the same news restarts once")
	}
	weak := []Signal{{CompanyID: "c1", At: "2026-12-09", Relevance: 2}}
	if r = gadv("2026-12-10", st, SeqInput{Signals: weak}); r.State.Status != SeqDone {
		t.Fatal("weaker news does not restart")
	}
	stopped := st
	stopped.Status = SeqStopped
	if r = gadv("2026-12-10", stopped, SeqInput{Signals: news}); r.State.Status != SeqStopped {
		t.Fatal("a stopped sequence never restarts")
	}
}

func TestGraphSchedule(t *testing.T) {
	pb := one()
	pb.Schedule = &Schedule{Days: []string{"mon", "tue", "wed", "thu"}, Window: "09:00-17:00", MailboxCap: 30}
	r := gadv("2026-12-04", Sequence{}, SeqInput{Playbook: pb})
	if len(r.Tasks) != 0 || r.PersonWaiting["p-cto"] != "waits for a day of the schedule (mon, tue, wed, thu)" {
		t.Fatalf("no task on a Friday: %+v %v", r.Tasks, r.PersonWaiting)
	}
	if r = gadv("2026-12-03", Sequence{}, SeqInput{Playbook: pb}); len(r.Tasks) != 1 {
		t.Fatal("a task on a Thursday")
	}
	if r = gadv("2026-12-04", at("2026-12-01", "p-cto@email1"), SeqInput{Playbook: pb}); len(r.Drafts) != 0 {
		t.Fatal("no draft on a Friday")
	}
	// Thursday 23:30 UTC is Friday morning in Tokyo, the evening in New York.
	now := time.Date(2026, 12, 3, 23, 30, 0, 0, time.UTC)
	tokyo, ny := acmePeople(), acmePeople()
	tokyo[0].Timezone, ny[0].Location = "Asia/Tokyo", "New York, United States"
	if r = gadv("2026-12-03", Sequence{}, SeqInput{Playbook: pb, People: tokyo, Now: now}); len(r.Tasks) != 0 {
		t.Fatal("the day is the person's own")
	}
	if r = gadv("2026-12-03", Sequence{}, SeqInput{Playbook: pb, People: ny, Now: now}); len(r.Tasks) != 1 {
		t.Fatal("Thursday evening in New York is a schedule day")
	}
}

func TestScheduleAllows(t *testing.T) {
	berlin, _ := time.LoadLocation("Europe/Berlin")
	sc := &Schedule{Days: []string{"Mon", "tue", "wed", "thu", "fri"}, Window: "09:00-17:00"}
	cases := []struct {
		name   string
		sc     *Schedule
		now    time.Time
		today  string
		window bool
		ok     bool
		why    string
	}{
		{"no schedule", nil, time.Time{}, "2026-12-05", true, true, ""},
		{"inside the window", sc, time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC), "", true, true, ""},
		{"after the window in their time", sc, time.Date(2026, 12, 3, 16, 30, 0, 0, time.UTC), "", true, false, "waits for 09:00-17:00 in Europe/Berlin (it is 17:30 there)"},
		{"before the window", sc, time.Date(2026, 12, 3, 7, 59, 0, 0, time.UTC), "", true, false, "waits for 09:00-17:00 in Europe/Berlin (it is 08:59 there)"},
		{"the window not asked for", sc, time.Date(2026, 12, 3, 20, 0, 0, 0, time.UTC), "", false, true, ""},
		{"a Saturday", sc, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "", true, false, "waits for a day of the schedule (Mon, tue, wed, thu, fri)"},
		{"the day alone without a moment", sc, time.Time{}, "2026-12-06", true, false, "waits for a day of the schedule (Mon, tue, wed, thu, fri)"},
		{"no days: every day", &Schedule{Window: "09:00-17:00"}, time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC), "", true, true, ""},
	}
	for _, c := range cases {
		ok, why := ScheduleAllows(c.sc, berlin, c.now, c.today, c.window)
		if ok != c.ok || why != c.why {
			t.Errorf("%s: got %v %q", c.name, ok, why)
		}
	}
	for w, ok := range map[string]bool{"09:00-17:00": true, "25:00-26:00": false, "17:00-09:00": false, "x": false} {
		if _, _, got := ParseWindow(w); got != ok {
			t.Errorf("window %q: %v", w, got)
		}
	}
}

func TestPersonZone(t *testing.T) {
	cases := map[string]Person{
		"Asia/Tokyo":          {Timezone: "Asia/Tokyo", Location: "Berlin"},
		"Europe/Berlin":       {Location: "Berlin, Germany"},
		"America/Los_Angeles": {Location: "San Francisco Bay Area"},
		"Europe/London":       {Location: "London, UK"},
		"Asia/Almaty":         {Location: "Almaty"},
		"UTC":                 {Location: "Kyiv, Ukraine"},
	}
	for want, p := range cases {
		if got := PersonZone(p, time.UTC).String(); got != want {
			t.Errorf("%+v: %s, want %s", p, got, want)
		}
	}
	if got := PersonZone(Person{Timezone: "Nowhere/City"}, nil).String(); got != "UTC" {
		t.Errorf("an unknown zone falls back: %s", got)
	}
}

func TestPickMailboxCapped(t *testing.T) {
	ms := MailDefaults()
	boxes := []Mailbox{{ID: "m1", Email: "a@x", Token: "t", ConnectedAt: "2026-01-01"}}
	sent := []Draft{
		{Status: DraftSent, MailboxID: "m1", SentAt: "2026-12-03T09:00:00Z", CompanyID: "c9"},
		{Status: DraftSent, MailboxID: "m1", SentAt: "2026-12-03T10:00:00Z", CompanyID: "c8"},
	}
	if id, _ := PickMailboxCapped(boxes, sent, "c1", "2026-12-03", ms, 0); id != "m1" {
		t.Fatal("no limit: the mailbox's own cap")
	}
	if id, why := PickMailboxCapped(boxes, sent, "c1", "2026-12-03", ms, 2); id != "" || why != "a@x has reached its cap today" {
		t.Fatalf("the playbook's cap lowers the mailbox's: %q", why)
	}
	if id, _ := PickMailboxCapped(boxes, sent, "c1", "2026-12-03", ms, 3); id != "m1" {
		t.Fatal("under the playbook's cap it sends")
	}
	if id, _ := PickMailboxCapped(boxes, sent, "c1", "2026-12-03", ms, 100); id != "m1" {
		t.Fatal("a limit above the mailbox's cap changes nothing")
	}
}

func TestGraphSwitchByHand(t *testing.T) {
	st := at("2026-12-01", "p-cto@view", "p-ch1@view")
	in := SeqInput{Today: "2026-12-05", Playbook: multithread(), State: st, Company: acme, People: acmePeople()}
	next, gone, msg := GraphSwitch(in, "p-ch1", "on leave", "tim")
	if msg != "" || gone != "p-ch1" || pos(next, "p-ch1").Status != PersonSwitched {
		t.Fatalf("the person named leaves the work: %q %+v", msg, next.People)
	}
	if e := next.History[len(next.History)-1]; e.Kind != "switch" || e.By != "tim" || !strings.Contains(e.Reason, "on leave") {
		t.Fatalf("history %+v", e)
	}
	next, gone, msg = GraphSwitch(in, "p-ch2", "she leads the project", "tim")
	if msg != "" || gone != "p-cto" || pos(next, "p-ch2").Status != PersonActive || pos(next, "p-ch2").Step != "view" {
		t.Fatalf("a candidate named takes the first active place at once: %q %+v", msg, next.People)
	}
	if _, _, msg = GraphSwitch(in, "p-eng", "x", "tim"); msg == "" {
		t.Fatal("a person below min_seniority cannot join")
	}
}

func TestVariantReport(t *testing.T) {
	ds := []Draft{
		{Playbook: "multi", Step: "email1", Variant: "intro-a", Status: DraftSent, Reply: ReplyReply},
		{Playbook: "multi", Step: "email1", Variant: "intro-a", Status: DraftSent},
		{Playbook: "multi", Step: "email1", Variant: "intro-b", Status: DraftSent, Reply: ReplyNegative},
		{Playbook: "multi", Step: "email1", Variant: "intro-b", Status: DraftSent, Reply: ReplyBounce},
		{Playbook: "multi", Step: "email1", Variant: "intro-b", Status: DraftWaiting},
		{Playbook: "multi", Step: "email2", Status: DraftSent, Reply: ReplyReply},
	}
	want := []VariantStat{
		{Playbook: "multi", Step: "email1", Variant: "intro-a", Sent: 2, Replied: 1, Rate: 0.5},
		{Playbook: "multi", Step: "email1", Variant: "intro-b", Sent: 2, Replied: 1, Rate: 0.5},
	}
	if got := VariantReport(ds); !reflect.DeepEqual(got, want) {
		t.Fatalf("replies per variant, sent drafts only, a bounce is no reply: %+v", got)
	}
}

func TestPlanWeekGraph(t *testing.T) {
	pb := one()
	d := Dataset{
		Companies: []Company{acme},
		People: []Person{
			{ID: "p-cto", Name: "Carl Cto", CompanyID: "c1", Role: RoleDecisionMaker, Seniority: SeniorityCSuite, Email: "carl@acme.com"},
		},
		Playbooks: []Playbook{pb},
		Templates: []Template{graphTemplates()["intro-a"], graphTemplates()["intro-b"], graphTemplates()["li-intro"], graphTemplates()["follow-up"]},
	}
	plan := PlanWeek(d, "2026-12-01", 16)
	var got []string
	for _, it := range plan {
		got = append(got, it.Date+" "+it.Kind+" "+it.Text)
	}
	joined := strings.Join(got, "\n")
	for _, want := range []string{
		"2026-12-01 start started with Carl Cto (decision maker)",
		"2026-12-01 task LinkedIn: view the profile — Carl Cto",
		"2026-12-03 task LinkedIn: send a connection request — Carl Cto",
		"2026-12-09 branch branch_connect: nothing changed for 5d, so go to email1",
		"2026-12-09 email A: Acme → Carl Cto",
		"2026-12-13 branch branch_email: no reply 4d after our email, so go to email2",
		"2026-12-13 email Re: Acme → Carl Cto",
		"2026-12-16 task Task: call — Carl Cto",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("the plan lacks %q:\n%s", want, joined)
		}
	}
}

func TestDescribeGraphConditions(t *testing.T) {
	yes, no := true, false
	got := describe(Condition{Connected: &yes, Accepted: &no, OpenedProfile: &yes, NoChangeAfter: "5d", Signal: 3, Not: &Condition{Replied: &yes}})
	want := "we are connected and they have not accepted the request and they opened our profile and nothing changed for 5d and news of relevance 3 or more and not (they replied)"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestGraphConditions(t *testing.T) {
	yes, no := true, false
	cur := pv("p-cto", "Carl Cto", RoleDecisionMaker, SeniorityCSuite, StageConnected)
	ctx := condCtx{st: Sequence{RoundSince: "2026-12-01", StepSince: "2026-12-02"}, cur: cur, today: "2026-12-07", companyID: "c1",
		touches: []Touch{
			{At: "2026-11-01", Kind: TouchConnectAccepted, PersonID: "p-cto"},
			{At: "2026-12-03", Kind: TouchProfileViewed, PersonID: "p-cto"},
		},
		signals: []Signal{{CompanyID: "c1", At: "2026-12-04", Relevance: 2}}}
	cases := []struct {
		c    Condition
		want bool
	}{
		{Condition{Connected: &yes}, true},
		{Condition{Accepted: &yes}, false}, // accepted before they entered
		{Condition{Accepted: &no}, true},
		{Condition{OpenedProfile: &yes}, true},
		{Condition{NoChangeAfter: "5d"}, true},
		{Condition{NoChangeAfter: "6d"}, false},
		{Condition{Signal: 2}, true},
		{Condition{Signal: 3}, false},
		{Condition{Not: &Condition{Signal: 3}}, true},
		{Condition{Any: []Condition{{Signal: 3}, {Connected: &yes}}}, true},
		{Condition{All: []Condition{{Signal: 3}, {Connected: &yes}}}, false},
	}
	for i, c := range cases {
		if got := ctx.holds(c.c); got != c.want {
			t.Errorf("%d %s: %v", i, describe(c.c), got)
		}
	}
}
