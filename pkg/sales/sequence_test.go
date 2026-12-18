package sales

import (
	"reflect"
	"strings"
	"testing"
)

// The playbook of the design document, with its edges spelled out below.
func warmIntro() Playbook {
	yes, no := true, false
	_ = no
	return Playbook{
		ID: "warm-intro", Name: "Dream 100 — warm intro",
		AppliesTo: AppliesTo{Segment: SegmentDream100},
		Roles:     []Role{RoleChampion, RoleTechnical, RoleDecisionMaker},
		Steps: []Step{
			{ID: "intro", Send: StepEmail, To: "current", Template: "intro", When: &Condition{StageAtLeast: StageConnected}},
			{ID: "wait1", Wait: "5d"},
			{ID: "follow", Send: StepEmail, Template: "follow-up", Unless: &Condition{Replied: &yes}},
			{ID: "switch", Switch: "next_role", When: &Condition{Any: []Condition{{NoReplyAfter: "10d"}, {Bounced: &yes}, {PersonLeft: &yes}}}},
		},
		On: Reactions{
			Replied: &Reaction{Stop: true, Log: "replied"},
			Meeting: &Reaction{Stop: true},
			Signal:  &Reaction{RelevanceAtLeast: 3, RestartAt: "intro", Reason: "news"},
		},
	}
}

func seqTemplates() map[string]Template {
	return map[string]Template{
		"intro":     {ID: "intro", Subject: "{{company}} and Cozystack", Body: "Hi {{first_name}},\n{{personal}}\nBest, {{sender_name}}", ApprovedBy: "tim", ApprovedAt: "2026-11-30"},
		"follow-up": {ID: "follow-up", Subject: "Re: {{company}}", Body: "Hi {{first_name}}, a short follow-up."},
	}
}

var acme = Company{ID: "c1", Name: "Acme", Segment: SegmentDream100}

func pv(id, name string, role Role, level Seniority, stage PersonStage) PersonView {
	return PersonView{Person: Person{ID: id, Name: name, CompanyID: "c1", Role: role, Email: id + "@acme.com"}, Stage: stage, Level: level}
}

func acmePeople() []PersonView {
	return []PersonView{
		pv("p-cto", "Carl Cto", RoleDecisionMaker, SeniorityCSuite, StageConnected),
		pv("p-eng", "Eve Eng", RoleTechnical, SenioritySenior, StageConnected),
		pv("p-ch2", "Zed Champion", RoleChampion, SeniorityManager, StageConnected),
		pv("p-ch1", "Ann Champion", RoleChampion, SeniorityDirector, StageConnected),
		pv("p-none", "Bob Norole", "", SeniorityVP, StageConnected),
	}
}

func advance(in SeqInput) SeqResult {
	if in.Playbook.ID == "" {
		in.Playbook = warmIntro()
	}
	if in.Company.ID == "" {
		in.Company = acme
	}
	if in.People == nil {
		in.People = acmePeople()
	}
	if in.Templates == nil {
		in.Templates = seqTemplates()
	}
	return Advance(in)
}

func names(xs []PersonView) []string {
	out := []string{}
	for _, x := range xs {
		out = append(out, x.ID)
	}
	return out
}

func TestSwitchOrder(t *testing.T) {
	people := append(acmePeople(),
		PersonView{Person: Person{ID: "p-alum", Name: "Al Umni", CompanyID: "c1", Role: RoleChampion, Alumni: true}},
		PersonView{Person: Person{ID: "p-other", Name: "Other Co", CompanyID: "c2", Role: RoleChampion}},
	)
	cases := []struct {
		name    string
		roles   []Role
		exclude []string
		want    []string
	}{
		{"by roles in order, the most senior first within a role, then the rest by seniority",
			[]Role{RoleChampion, RoleTechnical, RoleDecisionMaker}, nil,
			[]string{"p-ch1", "p-ch2", "p-eng", "p-cto", "p-none"}},
		{"no roles: by seniority alone", nil, nil, []string{"p-cto", "p-none", "p-ch1", "p-ch2", "p-eng"}},
		{"the excluded (tried, declined, bounced, current) are skipped",
			[]Role{RoleChampion}, []string{"p-ch1", "p-cto"}, []string{"p-ch2", "p-none", "p-eng"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := names(SwitchOrder(c.roles, people, "c1", c.exclude))
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v, want %v (alumni and people of other companies never appear)", got, c.want)
			}
		})
	}
}

func TestAdvanceStartsAndDrafts(t *testing.T) {
	r := advance(SeqInput{Today: "2026-12-01", Vars: map[string]string{"sender_name": "Timur"}})
	if r.State.Status != SeqActive || r.State.PersonID != "p-ch1" || r.State.Step != "intro" || r.State.StartedAt != "2026-12-01" {
		t.Fatalf("a new sequence starts with the first champion at the first step: %+v", r.State)
	}
	if r.Draft == nil || r.Draft.To != "p-ch1@acme.com" || r.Draft.Subject != "Acme and Cozystack" || r.Draft.Status != DraftWaiting {
		t.Fatalf("the first email step makes a draft: %+v", r.Draft)
	}
	if !strings.Contains(r.Draft.Body, "Hi Ann,") || !strings.Contains(r.Draft.Body, "{{personal}}") || !strings.Contains(r.Draft.Body, "Best, Timur") {
		t.Fatalf("the template is filled, {{personal}} kept for the paragraph: %q", r.Draft.Body)
	}
	if r.Draft.Auto {
		t.Fatal("a step not marked auto never sends on its own")
	}
	if len(r.State.History) != 2 || r.State.History[0].Kind != "start" || r.State.History[1].Kind != "draft" {
		t.Fatalf("the start and the draft are logged: %+v", r.State.History)
	}
}

func TestAdvanceNobodyIsDone(t *testing.T) {
	r := advance(SeqInput{Today: "2026-12-01", People: []PersonView{}})
	if r.State.Status != SeqDone || !strings.Contains(r.State.StatusReason, "nobody") {
		t.Fatalf("a company without people is done at once: %+v", r.State)
	}
}

func started(step string, extra ...func(*Sequence)) Sequence {
	s := Sequence{CompanyID: "c1", Playbook: "warm-intro", PersonID: "p-ch1", Step: step, StepSince: "2026-12-01",
		Status: SeqActive, StartedAt: "2026-12-01", RoundSince: "2026-12-01"}
	for _, f := range extra {
		f(&s)
	}
	return s
}

func TestAdvanceSteps(t *testing.T) {
	sent := Draft{CompanyID: "c1", PersonID: "p-ch1", Step: "intro", Status: DraftSent, SentAt: "2026-12-01T09:00:00Z"}
	cases := []struct {
		name        string
		in          SeqInput
		wantStep    string
		wantStatus  string
		wantDraft   string // the step of the draft made, "" for none
		wantWaiting string // a substring
	}{
		{"when false holds the step and says why",
			SeqInput{Today: "2026-12-01", State: started("intro"), People: func() []PersonView {
				p := acmePeople()
				p[3].Stage = StageWarming
				return p
			}()},
			"intro", SeqActive, "", "waits until the person is connected or further"},
		{"a waiting draft holds the step",
			SeqInput{Today: "2026-12-03", State: started("intro"), Drafts: []Draft{{CompanyID: "c1", PersonID: "p-ch1", Step: "intro", Status: DraftWaiting}}},
			"intro", SeqActive, "", "waits for approval"},
		{"an approved draft holds the step until it goes",
			SeqInput{Today: "2026-12-03", State: started("intro"), Drafts: []Draft{{CompanyID: "c1", PersonID: "p-ch1", Step: "intro", Status: DraftApproved}}},
			"intro", SeqActive, "", "waits for approval"},
		{"a sent draft moves to the wait, which holds five days from the day it went",
			SeqInput{Today: "2026-12-03", State: started("intro"), Drafts: []Draft{sent}},
			"wait1", SeqActive, "", "waits until 2026-12-06"},
		{"a skipped draft moves on too",
			SeqInput{Today: "2026-12-01", State: started("intro"), Drafts: []Draft{{CompanyID: "c1", PersonID: "p-ch1", Step: "intro", Status: DraftSkipped}}},
			"wait1", SeqActive, "", "waits until 2026-12-06"},
		{"a draft of an earlier round does not count",
			SeqInput{Today: "2026-12-01", State: started("intro", func(s *Sequence) { s.Round = 1 }), Drafts: []Draft{sent}},
			"intro", SeqActive, "intro", "waits for approval"},
		{"the wait is over on its fifth day: the follow-up is drafted",
			SeqInput{Today: "2026-12-06", State: started("wait1", func(s *Sequence) { s.LastSentAt = "2026-12-01" })},
			"follow", SeqActive, "follow", "waits for approval"},
		{"unless replied skips the follow-up (with on.replied not stopping)",
			SeqInput{Today: "2026-12-06", State: started("follow", func(s *Sequence) { s.LastSentAt = "2026-12-01" }),
				Playbook: func() Playbook { p := warmIntro(); p.On.Replied = &Reaction{Stop: false}; return p }(),
				Touches:  []Touch{{At: "2026-12-04", Kind: TouchReplied, PersonID: "p-ch1", CompanyID: "c1"}}},
			"switch", SeqActive, "", "waits until no reply 10d after our email"},
		{"the switch waits for ten days of silence after our email",
			SeqInput{Today: "2026-12-10", State: started("switch", func(s *Sequence) { s.LastSentAt = "2026-12-01" })},
			"switch", SeqActive, "", "no reply 10d"},
		{"ten silent days switch to the next person, back at the first step, and draft",
			SeqInput{Today: "2026-12-11", State: started("switch", func(s *Sequence) { s.LastSentAt = "2026-12-01" })},
			"intro", SeqActive, "intro", "Zed Champion"},
		{"a bounce switches at once",
			SeqInput{Today: "2026-12-02", State: started("switch", func(s *Sequence) { s.Bounced = []string{"p-ch1"}; s.LastSentAt = "2026-12-01" })},
			"intro", SeqActive, "intro", ""},
		{"a bounce during a wait goes straight to the switch",
			SeqInput{Today: "2026-12-02", State: started("wait1", func(s *Sequence) { s.Bounced = []string{"p-ch1"}; s.LastSentAt = "2026-12-01" })},
			"intro", SeqActive, "intro", "skipped to switch: the address bounced"},
		{"a person who left switches at once, and an email to them is skipped",
			SeqInput{Today: "2026-12-02", State: started("follow"), People: func() []PersonView {
				p := acmePeople()
				p[3].Alumni = true
				return p
			}()},
			"intro", SeqActive, "intro", ""},
		{"a person without an email skips the email step",
			SeqInput{Today: "2026-12-01", State: started("intro"), People: func() []PersonView {
				p := acmePeople()
				p[3].Email = ""
				return p
			}()},
			"wait1", SeqActive, "", "waits until 2026-12-06"},
		{"nobody left after a switch is done",
			SeqInput{Today: "2026-12-11", State: started("switch", func(s *Sequence) {
				s.LastSentAt = "2026-12-01"
				s.Tried = []string{"p-ch2", "p-eng", "p-cto"}
				s.Declined = []string{"p-none"}
			})},
			"switch", SeqDone, "", "no one left"},
		{"past the last step the playbook is finished",
			SeqInput{Today: "2026-12-11", State: started("follow"),
				Playbook: func() Playbook { p := warmIntro(); p.Steps = p.Steps[:3]; return p }(),
				Drafts:   []Draft{{CompanyID: "c1", PersonID: "p-ch1", Step: "follow", Status: DraftSent, SentAt: "2026-12-06"}}},
			"", SeqDone, "", "finished"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := advance(c.in)
			if r.State.Step != c.wantStep || r.State.Status != c.wantStatus {
				t.Fatalf("step %q status %q (%s), want %q %q; history %+v", r.State.Step, r.State.Status, r.State.StatusReason, c.wantStep, c.wantStatus, r.State.History)
			}
			got := ""
			if r.Draft != nil {
				got = r.Draft.Step
			}
			if got != c.wantDraft {
				t.Fatalf("draft for step %q, want %q", got, c.wantDraft)
			}
			text := r.Waiting + " " + r.State.StatusReason
			for _, e := range r.State.History {
				text += " " + e.Reason
			}
			if !strings.Contains(text, c.wantWaiting) {
				t.Fatalf("waiting %q / reasons %q, want %q", r.Waiting, text, c.wantWaiting)
			}
		})
	}
}

func TestAdvanceSwitchIsLoggedWithReason(t *testing.T) {
	r := advance(SeqInput{Today: "2026-12-11", State: started("switch", func(s *Sequence) { s.LastSentAt = "2026-12-01" })})
	var sw *SeqEvent
	for i := range r.State.History {
		if r.State.History[i].Kind == "switch" {
			sw = &r.State.History[i]
		}
	}
	if sw == nil || sw.PersonID != "p-ch2" || !strings.Contains(sw.Reason, "no reply 10d after our email") {
		t.Fatalf("a switch names the next person and the reason: %+v", r.State.History)
	}
	if r.State.Round != 1 || r.State.RoundSince != "2026-12-11" || r.State.LastSentAt != "" || !reflect.DeepEqual(r.State.Tried, []string{"p-ch1"}) {
		t.Fatalf("a switch opens a new round and remembers who was tried: %+v", r.State)
	}
}

func TestAdvanceStops(t *testing.T) {
	cases := []struct {
		name    string
		touches []Touch
		status  string
		reason  string
	}{
		{"a reply of the current person stops it", []Touch{{At: "2026-12-03", Kind: TouchReplied, PersonID: "p-ch1", CompanyID: "c1"}}, SeqStopped, "Ann Champion replied"},
		{"a reply of anyone at the company stops it", []Touch{{At: "2026-12-03", Kind: TouchReplied, PersonID: "p-cto", CompanyID: "c1"}}, SeqStopped, "Carl Cto replied"},
		{"a meeting stops it for the hand-over", []Touch{{At: "2026-12-03", Kind: TouchMeeting, PersonID: "p-eng", CompanyID: "c1"}}, SeqStopped, "hand the company over"},
		{"a commercial answer too", []Touch{{At: "2026-12-03", Kind: TouchCommercialReply, PersonID: "p-eng"}}, SeqStopped, "commercial"},
		{"a reply before the start does not", []Touch{{At: "2026-11-20", Kind: TouchReplied, PersonID: "p-ch1", CompanyID: "c1"}}, SeqActive, ""},
		{"a reply at another company does not", []Touch{{At: "2026-12-03", Kind: TouchReplied, PersonID: "x", CompanyID: "c2"}}, SeqActive, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := advance(SeqInput{Today: "2026-12-04", State: started("wait1"), Touches: c.touches})
			if r.State.Status != c.status || !strings.Contains(r.State.StatusReason, c.reason) {
				t.Fatalf("got %s (%s), want %s (%s)", r.State.Status, r.State.StatusReason, c.status, c.reason)
			}
			task := c.touches[0].Kind == TouchReplied && c.status == SeqStopped
			if got := len(r.Intents) == 1 && r.Intents[0].Kind == IntentReplyTask && r.Intents[0].PersonID == c.touches[0].PersonID; got != task {
				t.Fatalf("a reply that stops the sequence asks for a task to answer it (want %v): %+v", task, r.Intents)
			}
		})
	}
}

func TestAdvancePausedAndStoppedStandStill(t *testing.T) {
	for _, status := range []string{SeqPaused, SeqStopped} {
		st := started("wait1", func(s *Sequence) { s.Status, s.StatusReason = status, "by hand" })
		r := advance(SeqInput{Today: "2026-12-30", State: st, Signals: []Signal{{CompanyID: "c1", At: "2026-12-20", Relevance: 3, Title: "big news"}}})
		if r.Changed || r.State.Status != status || r.Draft != nil {
			t.Fatalf("%s does not move, not even on news: %+v", status, r)
		}
	}
}

func TestAdvanceRestartsOnSignal(t *testing.T) {
	cases := []struct {
		name    string
		state   Sequence
		signals []Signal
		restart bool
	}{
		{"strong news after the start restarts at intro", started("wait1"),
			[]Signal{{CompanyID: "c1", At: "2026-12-02", Relevance: 3, Title: "Acme raises"}}, true},
		{"a finished sequence restarts too", started("", func(s *Sequence) { s.Status = SeqDone }),
			[]Signal{{CompanyID: "c1", At: "2026-12-02", Relevance: 3, Title: "Acme raises"}}, true},
		{"weaker news does not", started("wait1"), []Signal{{CompanyID: "c1", At: "2026-12-02", Relevance: 2, Title: "minor"}}, false},
		{"news of the start day does not", started("wait1"), []Signal{{CompanyID: "c1", At: "2026-12-01", Relevance: 3, Title: "old"}}, false},
		{"news before the latest restart does not", started("wait1", func(s *Sequence) { s.RestartedAt = "2026-12-03" }),
			[]Signal{{CompanyID: "c1", At: "2026-12-02", Relevance: 3, Title: "seen"}}, false},
		{"news of another company does not", started("wait1"), []Signal{{CompanyID: "c2", At: "2026-12-02", Relevance: 3, Title: "x"}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := advance(SeqInput{Today: "2026-12-04", State: c.state, Signals: c.signals})
			restarted := r.State.RestartedAt == "2026-12-04"
			if restarted != c.restart {
				t.Fatalf("restarted %v, want %v: %+v", restarted, c.restart, r.State)
			}
			if c.restart && (r.State.Step != "intro" || r.State.Status != SeqActive || r.Draft == nil || r.State.Round != 1) {
				t.Fatalf("a restart goes back to intro in a new round and drafts: %+v %+v", r.State, r.Draft)
			}
		})
	}
}

func TestAdvanceLinkedInTask(t *testing.T) {
	pb := Playbook{ID: "li", Name: "LinkedIn", Steps: []Step{
		{ID: "connect", Send: StepLinkedInTask, Task: "Send a connection request", Touch: TouchConnectSent},
		{ID: "wait", Wait: "3d"},
	}}
	r := advance(SeqInput{Today: "2026-12-02", Playbook: pb, State: started("connect")})
	if r.State.Step != "connect" || !strings.Contains(r.Waiting, "LinkedIn task for Ann Champion") {
		t.Fatalf("a task holds until it is done: %+v %q", r.State, r.Waiting)
	}
	r = advance(SeqInput{Today: "2026-12-02", Playbook: pb, State: started("connect"),
		Touches: []Touch{{At: "2026-11-30", Kind: TouchConnectSent, PersonID: "p-ch1"}}})
	if r.State.Step != "connect" {
		t.Fatal("a touch before the task began does not close it")
	}
	r = advance(SeqInput{Today: "2026-12-02", Playbook: pb, State: started("connect"),
		Touches: []Touch{{At: "2026-12-02", Kind: TouchConnectSent, PersonID: "p-ch1"}}})
	if r.State.Step != "wait" {
		t.Fatalf("a touch of ours on or after the day closes it: %+v", r.State)
	}
}

func TestAutoDraft(t *testing.T) {
	pb := warmIntro()
	pb.Steps[0].Auto = true
	r := advance(SeqInput{Today: "2026-12-01", Playbook: pb, Vars: map[string]string{"sender_name": "Tim"}})
	if !r.Draft.Auto || !CanAutoSend(*r.Draft, seqTemplates()["intro"]) {
		t.Fatalf("an approved template on an auto step makes an auto draft: %+v", r.Draft)
	}
	r = advance(SeqInput{Today: "2026-12-01", Playbook: pb})
	if r.Draft.Auto || !reflect.DeepEqual(r.Draft.Missing, []string{"sender_name"}) {
		t.Fatalf("a fill with a missing placeholder is never auto: %+v", r.Draft)
	}
	d := Draft{Auto: true}
	tpl := seqTemplates()["intro"]
	for name, c := range map[string]struct {
		d Draft
		t Template
	}{
		"edited":                {Draft{Auto: true, Edited: true}, tpl},
		"personal":              {Draft{Auto: true, Personal: "Saw your talk"}, tpl},
		"not approved":          {d, Template{ID: "x"}},
		"not an auto step":      {Draft{}, tpl},
		"missing a placeholder": {Draft{Auto: true, Missing: []string{"title"}}, tpl},
	} {
		if CanAutoSend(c.d, c.t) {
			t.Errorf("%s: must go through the queue", name)
		}
	}
	if !CanAutoSend(d, tpl) {
		t.Error("an unedited fill of an approved template on an auto step goes")
	}
}

func TestTemplates(t *testing.T) {
	front, body := ParseTemplate("---\nsubject: Hi\napproved_by: tim\n---\nHello {{first_name}}\n")
	if front != "subject: Hi\napproved_by: tim\n" || body != "Hello {{first_name}}\n" {
		t.Fatalf("front %q body %q", front, body)
	}
	if f, b := ParseTemplate("Just a body"); f != "" || b != "Just a body" {
		t.Fatal("a file without front matter is all body")
	}
	s, b, missing := FillTemplate(Template{Subject: "{{ company }}", Body: "{{first_name}} {{unknown}} {{personal}}"}, map[string]string{"company": "Acme", "first_name": "Ann"})
	if s != "Acme" || b != "Ann {{unknown}} {{personal}}" || !reflect.DeepEqual(missing, []string{"unknown"}) {
		t.Fatalf("%q %q %v", s, b, missing)
	}
	out := RenderDraft(Draft{Body: "Hi Ann,\n{{personal}}\nBest"})
	if out != "Hi Ann,\nBest\n" {
		t.Fatalf("without a paragraph its line goes: %q", out)
	}
	out = RenderDraft(Draft{Body: "Hi Ann,\n{{personal}}\nBest", Personal: "Loved your KubeCon talk."})
	if out != "Hi Ann,\nLoved your KubeCon talk.\nBest\n" {
		t.Fatalf("%q", out)
	}
}

func TestValidatePlaybook(t *testing.T) {
	if msg := ValidatePlaybook(warmIntro(), seqTemplates()); msg != "" {
		t.Fatalf("the design's playbook is sound: %s", msg)
	}
	cases := map[string]func(*Playbook){
		"needs a name":            func(p *Playbook) { p.Name = "" },
		"used twice":              func(p *Playbook) { p.Steps[1].ID = "intro" },
		"exactly one of":          func(p *Playbook) { p.Steps[1].Send = StepEmail },
		"number of days":          func(p *Playbook) { p.Steps[1].Wait = "soon" },
		"no template \"nope\"":    func(p *Playbook) { p.Steps[0].Template = "nope" },
		"restart_at \"gone\"":     func(p *Playbook) { p.On.Signal.RestartAt = "gone" },
		"unknown role":            func(p *Playbook) { p.Roles = []Role{"boss"} },
		"only an email step":      func(p *Playbook) { p.Steps[1].Auto = true },
		"unknown stage":           func(p *Playbook) { p.Steps[0].When.StageAtLeast = "friend" },
		"switch is next_role":     func(p *Playbook) { p.Steps[3].Switch = "random" },
		"send is email, linkedin": func(p *Playbook) { p.Steps[0].Send = "fax" },
	}
	for want, mutate := range cases {
		pb := warmIntro()
		mutate(&pb)
		if msg := ValidatePlaybook(pb, seqTemplates()); !strings.Contains(msg, want) {
			t.Errorf("%s: got %q", want, msg)
		}
	}
}

func TestApplies(t *testing.T) {
	pb := warmIntro()
	cases := []struct {
		c    Company
		want bool
	}{
		{Company{Segment: SegmentDream100}, true},
		{Company{Segment: SegmentIntegrator}, false},
		{Company{Segment: SegmentDream100, Parked: true}, false},
		{Company{Segment: SegmentDream100, Pipedrive: &PipedriveLink{DealID: 1}}, false},
	}
	for _, c := range cases {
		if got := pb.Applies(c.c); got != c.want {
			t.Errorf("%+v: %v", c.c, got)
		}
	}
	pb.AppliesTo.Tier = 1
	if pb.Applies(Company{Segment: SegmentDream100, Tier: 2}) || !pb.Applies(Company{Segment: SegmentDream100, Tier: 1}) {
		t.Error("a tier narrows it")
	}
	pb.AppliesTo.Manual = true
	if pb.Applies(Company{Segment: SegmentDream100, Tier: 1}) {
		t.Error("a manual playbook enrols nobody on its own")
	}
}

func TestClassifyReply(t *testing.T) {
	cases := []struct{ from, subject, snippet, auto, want string }{
		{"Mail Delivery Subsystem <mailer-daemon@googlemail.com>", "Delivery Status Notification (Failure)", "", "auto-replied", ReplyBounce},
		{"postmaster@acme.com", "Undeliverable: Acme and Cozystack", "", "", ReplyBounce},
		{"ann@acme.com", "Automatic reply: Acme and Cozystack", "I am away", "", ReplyOutOfOffice},
		{"ann@acme.com", "Re: Acme", "thanks", "auto-replied", ReplyOutOfOffice},
		{"ann@acme.com", "Re: Acme", "Thanks, but we are not interested.", "", ReplyNegative},
		{"ann@acme.com", "Re: Acme", "Sounds good, let's talk next week", "no", ReplyReply},
	}
	for _, c := range cases {
		if got := ClassifyReply(c.from, c.subject, c.snippet, c.auto); got != c.want {
			t.Errorf("%q / %q: %s, want %s", c.subject, c.snippet, got, c.want)
		}
	}
}

func TestDailyCapRamps(t *testing.T) {
	ms := MailSettings{DailyCap: 40, RampStart: 5, RampPerDay: 3}
	m := Mailbox{ConnectedAt: "2026-12-01T10:00:00Z"}
	for today, want := range map[string]int{"2026-12-01": 5, "2026-12-02": 8, "2026-12-11": 35, "2026-12-13": 40, "2027-02-01": 40, "2026-11-30": 5} {
		if got := DailyCap(m, ms, today); got != want {
			t.Errorf("%s: %d, want %d", today, got, want)
		}
	}
	m.DailyCap = 20
	if got := DailyCap(m, ms, "2027-02-01"); got != 20 {
		t.Errorf("a mailbox's own cap wins: %d", got)
	}
	if got := DailyCap(Mailbox{ConnectedAt: "2026-12-01"}, MailSettings{DailyCap: 40}, "2026-12-01"); got != 40 {
		t.Errorf("no ramp: the cap at once, got %d", got)
	}
}

func TestPickMailbox(t *testing.T) {
	ms := MailSettings{DailyCap: 2, WarmupFloor: 70}
	low, high := 50.0, 90.0
	a := Mailbox{ID: "a", Email: "a@aenix.io", Token: "x"}
	b := Mailbox{ID: "b", Email: "b@aenix.io", Token: "x"}
	sent := func(mb, co, at string) Draft {
		return Draft{Status: DraftSent, MailboxID: mb, CompanyID: co, SentAt: at}
	}
	cases := []struct {
		name   string
		boxes  []Mailbox
		drafts []Draft
		want   string
		why    string
	}{
		{"none connected", nil, nil, "", "no mailbox"},
		{"the least used today", []Mailbox{a, b}, []Draft{sent("a", "c9", "2026-12-01T08:00:00Z")}, "b", ""},
		{"a tie goes by address", []Mailbox{b, a}, nil, "a", ""},
		{"the one that wrote to the company before", []Mailbox{a, b}, []Draft{sent("a", "c9", "2026-12-01T08:00:00Z"), sent("a", "c1", "2026-11-20T08:00:00Z")}, "a", ""},
		{"that one at its cap: tomorrow, not another mailbox", []Mailbox{a, b},
			[]Draft{sent("a", "c1", "2026-11-20T08:00:00Z"), sent("a", "c8", "2026-12-01T08:00:00Z"), sent("a", "c9", "2026-12-01T09:00:00Z")}, "", "goes tomorrow"},
		{"that one paused: the least used", []Mailbox{{ID: "a", Email: "a@aenix.io", Token: "x", Paused: true}, b},
			[]Draft{sent("a", "c1", "2026-11-20T08:00:00Z")}, "b", ""},
		{"a paused one never", []Mailbox{{ID: "a", Email: "a@aenix.io", Token: "x", Paused: true}}, nil, "", "paused"},
		{"a score below the floor never", []Mailbox{{ID: "a", Email: "a@aenix.io", Token: "x", WarmupScore: &low}}, nil, "", "warms up"},
		{"a score above the floor does", []Mailbox{{ID: "a", Email: "a@aenix.io", Token: "x", WarmupScore: &high}}, nil, "a", ""},
		{"all at their caps", []Mailbox{a}, []Draft{sent("a", "c8", "2026-12-01T08:00:00Z"), sent("a", "c9", "2026-12-01T09:00:00Z")}, "", "cap"},
		{"a mailbox not signed in never", []Mailbox{{ID: "a", Email: "a@aenix.io"}}, nil, "", "not signed in"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, why := PickMailbox(c.boxes, c.drafts, "c1", "2026-12-01", ms)
			if got != c.want || !strings.Contains(why, c.why) {
				t.Fatalf("got %q (%s), want %q (%s)", got, why, c.want, c.why)
			}
		})
	}
}

func TestCredits(t *testing.T) {
	ledger := []Credit{{At: "2026-12-01", Credits: 30}, {At: "2026-12-15", Credits: 10}, {At: "2026-11-30", Credits: 500}}
	if got := CreditsSpent(ledger, "2026-12-20"); got != 40 {
		t.Fatalf("only this month counts: %d", got)
	}
	if ok, _ := CreditsAllowed(50, 40, 10); !ok {
		t.Fatal("exactly the budget is allowed")
	}
	if ok, why := CreditsAllowed(50, 40, 11); ok || !strings.Contains(why, "10 of the month's 50 are left") {
		t.Fatalf("past the budget is refused and said: %s", why)
	}
	if ok, _ := CreditsAllowed(0, 0, 0); !ok {
		t.Fatal("a free call needs no budget")
	}
	p := Stamp(nil, "apollo", "2026-12-01", "email", "title")
	if p["email"] != (Provenance{Source: "apollo", At: "2026-12-01"}) || len(p) != 2 {
		t.Fatalf("%+v", p)
	}
}

func TestParseDays(t *testing.T) {
	for in, want := range map[string]int{"5d": 5, "2w": 14, "10": 10, "3D": 3} {
		if got, ok := ParseDays(in); !ok || got != want {
			t.Errorf("%q: %d", in, got)
		}
	}
	for _, bad := range []string{"", "soon", "-1d"} {
		if _, ok := ParseDays(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}
