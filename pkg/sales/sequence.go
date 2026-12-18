package sales

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Account sequences: a playbook works through a company's people one at a
// time, step by step. Advance is the one rule: given where a sequence stands
// and what has happened since, it says where it stands now and which draft
// to make. No I/O, no clock but the day it is given; the executor
// (internal/sequences) applies its answer. Design: docs/design/sales.md, "v3".

// ParseDays reads a duration in days: "5d", "2w", "10" (days).
func ParseDays(s string) (int, bool) {
	s = strings.TrimSpace(strings.ToLower(s))
	mul := 1
	switch {
	case strings.HasSuffix(s, "w"):
		mul, s = 7, strings.TrimSuffix(s, "w")
	case strings.HasSuffix(s, "d"):
		s = strings.TrimSuffix(s, "d")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0, false
	}
	return n * mul, true
}

// ValidatePlaybook names the first thing wrong with a playbook, "" when it
// is sound: step ids unique, each step one kind, templates named, durations
// readable, the restart target a step.
func ValidatePlaybook(pb Playbook, templates map[string]Template) string {
	if strings.TrimSpace(pb.Name) == "" {
		return "a playbook needs a name"
	}
	if pb.AppliesTo.Segment != "" && !pb.AppliesTo.Segment.Valid() {
		return fmt.Sprintf("applies_to: unknown segment %q", pb.AppliesTo.Segment)
	}
	for _, r := range pb.Roles {
		if r == "" || !r.Valid() {
			return fmt.Sprintf("roles: unknown role %q", r)
		}
	}
	if len(pb.Steps) == 0 {
		return "a playbook needs at least one step"
	}
	ids := map[string]bool{}
	for i, s := range pb.Steps {
		where := fmt.Sprintf("step %d", i+1)
		if s.ID == "" {
			return where + ": needs an id"
		}
		where = fmt.Sprintf("step %q", s.ID)
		if ids[s.ID] {
			return where + ": the id is used twice"
		}
		ids[s.ID] = true
		kinds := 0
		for _, set := range []bool{s.Send != "", s.Wait != "", s.Switch != ""} {
			if set {
				kinds++
			}
		}
		if kinds != 1 {
			return where + ": give exactly one of send, wait or switch"
		}
		switch {
		case s.Wait != "":
			if _, ok := ParseDays(s.Wait); !ok {
				return where + ": wait is a number of days, like 5d or 2w"
			}
		case s.Switch != "":
			if s.Switch != "next_role" {
				return where + ": switch is next_role"
			}
		case s.Send == StepEmail:
			if s.Template == "" {
				return where + ": an email names its template"
			}
			if templates != nil {
				if _, ok := templates[s.Template]; !ok {
					return fmt.Sprintf("%s: no template %q", where, s.Template)
				}
			}
		case s.Send == StepLinkedInTask, s.Send == StepNote:
			if s.Touch != "" && !s.Touch.Valid() {
				return fmt.Sprintf("%s: unknown touch %q", where, s.Touch)
			}
		default:
			return fmt.Sprintf("%s: send is email, linkedin_task or note, not %q", where, s.Send)
		}
		if s.Auto && s.Send != StepEmail {
			return where + ": only an email step is sent automatically"
		}
		for _, c := range []*Condition{s.When, s.Unless} {
			if msg := validCondition(c); msg != "" {
				return where + ": " + msg
			}
		}
	}
	if r := pb.On.Signal; r != nil && r.RestartAt != "" && !ids[r.RestartAt] {
		return fmt.Sprintf("on.signal: restart_at %q is not a step", r.RestartAt)
	}
	return ""
}

func validCondition(c *Condition) string {
	if c == nil {
		return ""
	}
	if c.StageAtLeast != "" && c.StageAtLeast.Rank() < 0 {
		return fmt.Sprintf("unknown stage %q", c.StageAtLeast)
	}
	if c.NoReplyAfter != "" {
		if _, ok := ParseDays(c.NoReplyAfter); !ok {
			return "no_reply_after is a number of days, like 10d"
		}
	}
	if c.NoChangeAfter != "" {
		if _, ok := ParseDays(c.NoChangeAfter); !ok {
			return "no_change_after is a number of days, like 5d"
		}
	}
	if c.Signal < 0 || c.Signal > 3 {
		return "signal is a relevance from 1 to 3"
	}
	if m := validCondition(c.Not); m != "" {
		return m
	}
	for i := range c.Any {
		if m := validCondition(&c.Any[i]); m != "" {
			return m
		}
	}
	for i := range c.All {
		if m := validCondition(&c.All[i]); m != "" {
			return m
		}
	}
	return ""
}

// Applies reports a company a playbook enrols on its own: of its segment
// (and tier), not parked, not handed over, not manual.
func (pb Playbook) Applies(c Company) bool {
	if pb.AppliesTo.Manual || c.Parked || c.Pipedrive != nil {
		return false
	}
	if pb.AppliesTo.Segment != "" && c.Segment != pb.AppliesTo.Segment {
		return false
	}
	return pb.AppliesTo.Tier == 0 || c.Tier == pb.AppliesTo.Tier
}

func (pb Playbook) step(id string) (int, *Step) {
	for i := range pb.Steps {
		if pb.Steps[i].ID == id {
			return i, &pb.Steps[i]
		}
	}
	return -1, nil
}

// levelRank orders seniority, most senior first; unknown last.
func levelRank(s Seniority) int {
	for i, x := range Seniorities {
		if s == x {
			return i
		}
	}
	return len(Seniorities)
}

// SwitchOrder is the order a sequence works through a company's people: by
// the playbook's roles in order, then everyone else; within each, the most
// senior first, then by name. Alumni, people who left, the snoozed and the
// excluded (tried, declined, bounced, the current one) are skipped.
func SwitchOrder(roles []Role, people []PersonView, companyID string, exclude ...[]string) []PersonView {
	skip := map[string]bool{}
	for _, xs := range exclude {
		for _, x := range xs {
			skip[x] = true
		}
	}
	var pool []PersonView
	for _, p := range people {
		if p.CompanyID == companyID && !p.Alumni && !p.SnoozedNow && !skip[p.ID] {
			pool = append(pool, p)
		}
	}
	bySeniority := func(xs []PersonView) {
		sort.SliceStable(xs, func(i, j int) bool {
			a, b := levelRank(xs[i].Level), levelRank(xs[j].Level)
			if a != b {
				return a < b
			}
			return lessName(xs[i].Name, xs[j].Name)
		})
	}
	var out []PersonView
	used := map[string]bool{}
	for _, r := range roles {
		var group []PersonView
		for _, p := range pool {
			if p.Role == r && !used[p.ID] {
				group = append(group, p)
				used[p.ID] = true
			}
		}
		bySeniority(group)
		out = append(out, group...)
	}
	var rest []PersonView
	for _, p := range pool {
		if !used[p.ID] {
			rest = append(rest, p)
		}
	}
	bySeniority(rest)
	return append(out, rest...)
}

// SeqInput is everything Advance reads.
type SeqInput struct {
	Today     string
	Playbook  Playbook
	State     Sequence
	Company   Company
	People    []PersonView
	Touches   []Touch
	Signals   []Signal
	Drafts    []Draft
	Templates map[string]Template
	// Vars fill the templates' placeholders that are not the person's:
	// sender_name.
	Vars map[string]string
	// Now is the moment of a graph playbook's schedule (zero: the day of
	// Today alone); Location the zone of people without one of their own.
	Now      time.Time
	Location *time.Location
}

// SeqResult is Advance's answer: the new state, a draft to make (its id,
// mailbox and creation time are the executor's), and what the sequence
// waits for now, in words.
type SeqResult struct {
	State   Sequence
	Draft   *Draft
	Waiting string
	Changed bool
	// Graph playbooks: the drafts to make for several people, the manual
	// steps waiting with their text, the intents for outside the sequence
	// and what each person waits for.
	Drafts        []Draft
	Tasks         []SeqTask
	Intents       []Intent
	PersonWaiting map[string]string
}

// AllDrafts are the drafts a result makes, linear or graph.
func (r SeqResult) AllDrafts() []Draft {
	out := append([]Draft(nil), r.Drafts...)
	if r.Draft != nil {
		out = append([]Draft{*r.Draft}, out...)
	}
	return out
}

// The replies a mailbox reads.
const (
	ReplyReply       = "reply"
	ReplyNegative    = "negative"
	ReplyOutOfOffice = "out_of_office"
	ReplyBounce      = "bounce"
)

// Advance moves a sequence as far as today allows. Edges, each in a test:
//   - a new sequence starts with the first person in SwitchOrder; nobody
//     to work through is done at once;
//   - paused and stopped sequences do not move;
//   - a meeting or a commercial answer at the company on or after the
//     start stops it (the hand-over follows); a reply of anyone there
//     stops it too, unless on.replied says stop: false;
//   - a done or active sequence restarts at on.signal.restart_at when a
//     signal of the company at least that relevant is dated after the
//     start and the latest restart; a stopped one is a person's answer and
//     never restarts;
//   - unless true skips a step; when false holds it (and says why);
//   - an email step makes one draft per round and waits for it: sent moves
//     on, skipped moves on, waiting or approved holds;
//   - a person without an email skips the email step;
//   - a wait moves on once its days have passed since the step began (a
//     step after a sent email begins the day the email went);
//   - a LinkedIn task holds until a touch of ours with the person is
//     logged on or after the day it began;
//   - a person who left or whose address bounced skips every step up to
//     the next switch;
//   - a switch moves to the next person in SwitchOrder and back to the
//     first step, in a new round; nobody left is done;
//   - past the last step the sequence is done.
func Advance(in SeqInput) SeqResult {
	if in.Playbook.IsGraph() {
		return advanceGraph(in)
	}
	a := &advancer{in: in, pb: in.Playbook, today: in.Today, st: in.State}
	a.st.Tried = append([]string(nil), a.st.Tried...)
	a.st.History = append([]SeqEvent(nil), a.st.History...)
	if a.st.Status == SeqPaused || a.st.Status == SeqStopped {
		return SeqResult{State: a.st, Waiting: a.st.StatusReason}
	}
	if a.st.Status == "" && !a.start() {
		return a.done()
	}
	if a.stopped() {
		return a.done()
	}
	a.restart()
	if a.st.Status == SeqDone {
		return a.done()
	}
	for range 3*len(a.pb.Steps) + 3 {
		if !a.step() {
			break
		}
	}
	if a.st.Step == "" && a.st.Status == SeqActive {
		a.finish(SeqDone, "the playbook is finished")
	}
	return a.done()
}

// advancer carries one Advance through its steps.
type advancer struct {
	in    SeqInput
	pb    Playbook
	today string
	st    Sequence
	res   SeqResult
}

func (a *advancer) log(kind, step, person, reason string) {
	a.st.History = append(a.st.History, SeqEvent{At: a.today, Kind: kind, Step: step, PersonID: person, Reason: reason})
	a.res.Changed = true
}

func (a *advancer) finish(status, reason string) {
	a.st.Status, a.st.StatusReason = status, reason
	a.log(status, a.st.Step, a.st.PersonID, reason)
}

func (a *advancer) done() SeqResult {
	a.res.State = a.st
	return a.res
}

// start opens a new sequence with the first person; false when there is
// nobody to work through (the sequence is then done).
func (a *advancer) start() bool {
	st := &a.st
	st.CompanyID, st.Playbook, st.Status = a.in.Company.ID, a.pb.ID, SeqActive
	st.StartedAt, st.RoundSince = a.today, a.today
	order := SwitchOrder(a.pb.Roles, a.in.People, a.in.Company.ID)
	if len(order) == 0 || len(a.pb.Steps) == 0 {
		a.finish(SeqDone, "nobody to work through at "+a.in.Company.Name)
		return false
	}
	st.PersonID, st.Step, st.StepSince = order[0].ID, a.pb.Steps[0].ID, a.today
	a.log("start", st.Step, st.PersonID, "started with "+order[0].Name+" ("+roleWords(order[0].Role)+")")
	return true
}

// stopped stops the sequence on an answer: a meeting or a commercial reply
// at the company since the start, or a reply of its people this round.
func (a *advancer) stopped() bool {
	ofCompany := map[string]bool{}
	for _, p := range a.in.People {
		if p.CompanyID == a.in.Company.ID {
			ofCompany[p.ID] = true
		}
	}
	for _, t := range a.in.Touches {
		if dayKey(t.At) < a.st.StartedAt || (t.CompanyID != a.in.Company.ID && !ofCompany[t.PersonID]) {
			continue
		}
		switch t.Kind {
		case TouchMeeting, TouchCommercialReply:
			if a.pb.On.Meeting == nil || a.pb.On.Meeting.Stop {
				a.finish(SeqStopped, "a meeting or a commercial answer: hand the company over")
				return true
			}
		case TouchReplied:
			if dayKey(t.At) >= a.st.RoundSince && (a.pb.On.Replied == nil || a.pb.On.Replied.Stop) {
				a.res.Intents = append(a.res.Intents, replyTask(a.in.Company.ID, a.pb, t))
				a.finish(SeqStopped, nameOf(a.in.People, t.PersonID)+" replied")
				return true
			}
		}
	}
	return false
}

// restart goes back to on.signal.restart_at on news strong enough, dated
// after the start and the latest restart.
func (a *advancer) restart() {
	r := a.pb.On.Signal
	if r == nil || r.RestartAt == "" {
		return
	}
	since := a.st.StartedAt
	if a.st.RestartedAt > since {
		since = a.st.RestartedAt
	}
	for _, x := range a.in.Signals {
		if x.CompanyID != a.in.Company.ID || x.Relevance < max(r.RelevanceAtLeast, 1) || dayKey(x.At) <= since {
			continue
		}
		st := &a.st
		st.Status, st.StatusReason, st.RestartedAt = SeqActive, "", a.today
		st.Step, st.StepSince = r.RestartAt, a.today
		st.Round++
		st.RoundSince = a.today
		reason := r.Reason
		if reason == "" {
			reason = "news"
		}
		a.log("restart", st.Step, st.PersonID, reason+": "+x.Title)
		return
	}
}

// next moves past the current step, logging a skip when a reason is given.
func (a *advancer) next(i int, reason string) {
	if reason != "" {
		a.log("skip", a.pb.Steps[i].ID, a.st.PersonID, reason)
	}
	if i+1 >= len(a.pb.Steps) {
		a.st.Step = ""
	} else {
		a.st.Step = a.pb.Steps[i+1].ID
	}
	a.st.StepSince = a.today
	a.res.Changed = true
}

// hold stops this Advance at the current step, saying what it waits for.
func (a *advancer) hold(why string) bool {
	a.res.Waiting = why
	return false
}

// step runs the current step; true when the sequence moved and the next
// step should run today too.
func (a *advancer) step() bool {
	i, step := a.pb.step(a.st.Step)
	if step == nil {
		return false
	}
	cur, found := personView(a.in.People, a.st.PersonID)
	left := !found || cur.Alumni || cur.CompanyID != a.in.Company.ID
	ctx := condCtx{st: a.st, cur: cur, left: left, touches: a.in.Touches, today: a.today, signals: a.in.Signals, companyID: a.in.Company.ID}
	// Nothing more can reach a person who left or whose address bounced:
	// go straight to the next switch.
	if gone := left || contains(a.st.Bounced, a.st.PersonID); gone && step.Kind() != StepSwitch {
		for j := i + 1; j < len(a.pb.Steps); j++ {
			if a.pb.Steps[j].Kind() == StepSwitch {
				why := "the address bounced"
				if left {
					why = nameOf(a.in.People, a.st.PersonID) + " left the company"
				}
				a.log("skip", step.ID, a.st.PersonID, "skipped to "+a.pb.Steps[j].ID+": "+why)
				a.st.Step, a.st.StepSince = a.pb.Steps[j].ID, a.today
				return true
			}
		}
	}
	if step.Unless != nil && ctx.holds(*step.Unless) {
		a.next(i, "skipped: "+describe(*step.Unless))
		return true
	}
	if step.When != nil && !ctx.holds(*step.When) {
		return a.hold("waits until " + describe(*step.When))
	}
	switch step.Kind() {
	case StepWait:
		days, _ := ParseDays(step.Wait)
		since, _ := Day(a.st.StepSince)
		if due := since.AddDate(0, 0, days).Format("2006-01-02"); a.today < due {
			return a.hold("waits until " + due)
		}
		a.next(i, "")
	case StepNote:
		a.log("note", step.ID, a.st.PersonID, step.Note)
		a.next(i, "")
	case StepSwitch:
		return a.switchPerson(ctx.why(step.When))
	case StepLinkedInTask:
		switch {
		case left:
			a.next(i, nameOf(a.in.People, a.st.PersonID)+" left the company")
		case ctx.oursSince(a.st.StepSince):
			a.next(i, "")
		default:
			return a.hold("a LinkedIn task for " + cur.Name)
		}
	default:
		return a.email(i, step, cur, left)
	}
	return true
}

// switchPerson moves to the next person in SwitchOrder, back to the first
// step in a new round; nobody left is done.
func (a *advancer) switchPerson(why string) bool {
	st := &a.st
	order := SwitchOrder(a.pb.Roles, a.in.People, a.in.Company.ID, st.Tried, st.Declined, st.Bounced, []string{st.PersonID})
	if st.PersonID != "" && !contains(st.Tried, st.PersonID) {
		st.Tried = append(st.Tried, st.PersonID)
	}
	if len(order) == 0 {
		a.finish(SeqDone, "no one left to work through ("+why+")")
		return false
	}
	st.PersonID, st.Step, st.StepSince, st.LastSentAt = order[0].ID, a.pb.Steps[0].ID, a.today, ""
	st.Round++
	st.RoundSince = a.today
	a.log("switch", st.Step, st.PersonID, fmt.Sprintf("switched to %s (%s): %s", order[0].Name, roleWords(order[0].Role), why))
	return true
}

// email runs an email step: one draft per round, held until it is sent
// or skipped.
func (a *advancer) email(i int, step *Step, cur PersonView, left bool) bool {
	if left {
		a.next(i, nameOf(a.in.People, a.st.PersonID)+" left the company")
		return true
	}
	// A person who asked not to be mailed (an opt-out reply, an
	// unsubscribe, a complaint: the executor marks them declined) gets
	// nothing more; the sequence moves to the next person.
	if contains(a.st.Declined, a.st.PersonID) {
		return a.switchPerson(cur.Name + " asked not to be mailed")
	}
	var mine *Draft
	for j := range a.in.Drafts {
		d := &a.in.Drafts[j]
		if d.CompanyID == a.in.Company.ID && d.Step == step.ID && d.Round == a.st.Round && d.PersonID == a.st.PersonID {
			mine = d
		}
	}
	if mine != nil {
		switch mine.Status {
		case DraftSent:
			// The next step counts from the day the email went, not the
			// day this run noticed it.
			a.st.LastSentAt = dayKey(mine.SentAt)
			a.next(i, "")
			if a.st.LastSentAt != "" {
				a.st.StepSince = a.st.LastSentAt
			}
			return true
		case DraftSkipped:
			a.next(i, "the owner skipped the draft")
			return true
		case DraftFailed:
			return a.hold("the email to " + cur.Name + " failed: " + mine.Error)
		}
		return a.hold("a draft to " + cur.Name + " waits for approval")
	}
	if strings.TrimSpace(cur.Email) == "" {
		a.next(i, cur.Name+" has no email address")
		return true
	}
	tpl, ok := a.in.Templates[step.Template]
	if !ok {
		return a.hold("no template " + step.Template)
	}
	subject, body, missing := FillTemplate(tpl, TemplateVars(cur, a.in.Company, a.in.Vars))
	a.res.Draft = &Draft{CompanyID: a.in.Company.ID, PersonID: cur.ID, Playbook: a.pb.ID, Step: step.ID, Round: a.st.Round,
		Template: tpl.ID, To: cur.Email, Subject: subject, Body: body, Missing: missing,
		Auto: step.Auto && tpl.Approved() && len(missing) == 0, Status: DraftWaiting}
	a.log("draft", step.ID, cur.ID, "a draft to "+cur.Name+" from "+tpl.ID)
	return a.hold("a draft to " + cur.Name + " waits for approval")
}

func personView(people []PersonView, id string) (PersonView, bool) {
	for _, p := range people {
		if p.ID == id {
			return p, true
		}
	}
	return PersonView{}, false
}

func nameOf(people []PersonView, id string) string {
	if p, ok := personView(people, id); ok {
		return p.Name
	}
	return "the person"
}

func roleWords(r Role) string {
	if r == "" {
		return "no role"
	}
	return strings.ReplaceAll(string(r), "_", " ")
}

// condCtx is what a condition reads. st carries the person's baseline:
// RoundSince (since when a reply counts), LastSentAt and StepSince.
type condCtx struct {
	st        Sequence
	cur       PersonView
	left      bool
	touches   []Touch
	today     string
	signals   []Signal
	companyID string
}

// kindSince reports a touch of a kind with the person on or after a day.
func (c condCtx) kindSince(k TouchKind, day string) bool {
	for _, t := range c.touches {
		if t.PersonID == c.cur.ID && t.Kind == k && dayKey(t.At) >= day {
			return true
		}
	}
	return false
}

// daysPassed reports a duration passed since a day.
func (c condCtx) daysPassed(since, dur string) bool {
	days, _ := ParseDays(dur)
	d, ok := Day(since)
	return ok && c.today >= d.AddDate(0, 0, days).Format("2006-01-02")
}

func (c condCtx) repliedSince(day string) bool {
	for _, t := range c.touches {
		if t.PersonID == c.cur.ID && t.Kind == TouchReplied && dayKey(t.At) >= day {
			return true
		}
	}
	return false
}

func (c condCtx) oursSince(day string) bool {
	for _, t := range c.touches {
		if t.PersonID == c.cur.ID && t.Kind.Ours() && dayKey(t.At) >= day {
			return true
		}
	}
	return false
}

func (c condCtx) holds(x Condition) bool {
	if x.StageAtLeast != "" && c.cur.Stage.Rank() < x.StageAtLeast.Rank() {
		return false
	}
	if x.Replied != nil && c.repliedSince(c.st.RoundSince) != *x.Replied {
		return false
	}
	if x.NoReplyAfter != "" {
		days, _ := ParseDays(x.NoReplyAfter)
		sent, ok := Day(c.st.LastSentAt)
		if !ok || c.today < sent.AddDate(0, 0, days).Format("2006-01-02") || c.repliedSince(c.st.LastSentAt) {
			return false
		}
	}
	if x.Bounced != nil && contains(c.st.Bounced, c.cur.ID) != *x.Bounced {
		return false
	}
	if x.PersonLeft != nil && c.left != *x.PersonLeft {
		return false
	}
	if x.Connected != nil && (c.cur.ConnectedAt != "" || c.kindSince(TouchConnectAccepted, "")) != *x.Connected {
		return false
	}
	if x.Accepted != nil && c.kindSince(TouchConnectAccepted, c.st.RoundSince) != *x.Accepted {
		return false
	}
	if x.OpenedProfile != nil && c.kindSince(TouchProfileViewed, c.st.RoundSince) != *x.OpenedProfile {
		return false
	}
	if x.NoChangeAfter != "" && !c.daysPassed(c.st.StepSince, x.NoChangeAfter) {
		return false
	}
	if x.Signal > 0 && !c.signalSince(x.Signal, c.st.RoundSince) {
		return false
	}
	if x.Not != nil && c.holds(*x.Not) {
		return false
	}
	for _, a := range x.All {
		if !c.holds(a) {
			return false
		}
	}
	if len(x.Any) > 0 {
		for _, a := range x.Any {
			if c.holds(a) {
				return true
			}
		}
		return false
	}
	return true
}

// signalSince reports a signal of the company at least that relevant
// dated on or after a day.
func (c condCtx) signalSince(relevance int, day string) bool {
	for _, x := range c.signals {
		if x.CompanyID == c.companyID && x.Relevance >= relevance && dayKey(x.At) >= day {
			return true
		}
	}
	return false
}

// why names the part of a switch's condition that holds.
func (c condCtx) why(x *Condition) string {
	if x == nil {
		return "the next person"
	}
	for _, a := range x.Any {
		if c.holds(a) {
			return describe(a)
		}
	}
	return describe(*x)
}

// describe says a condition in words.
func describe(x Condition) string {
	var parts []string
	if x.StageAtLeast != "" {
		parts = append(parts, "the person is "+string(x.StageAtLeast)+" or further")
	}
	if x.Replied != nil {
		parts = append(parts, map[bool]string{true: "they replied", false: "they have not replied"}[*x.Replied])
	}
	if x.NoReplyAfter != "" {
		parts = append(parts, "no reply "+x.NoReplyAfter+" after our email")
	}
	if x.Bounced != nil && *x.Bounced {
		parts = append(parts, "the address bounced")
	}
	if x.PersonLeft != nil && *x.PersonLeft {
		parts = append(parts, "the person left")
	}
	if x.Bounced != nil && !*x.Bounced {
		parts = append(parts, "the address did not bounce")
	}
	if x.PersonLeft != nil && !*x.PersonLeft {
		parts = append(parts, "the person is still there")
	}
	if x.Connected != nil {
		parts = append(parts, map[bool]string{true: "we are connected", false: "we are not connected"}[*x.Connected])
	}
	if x.Accepted != nil {
		parts = append(parts, map[bool]string{true: "they accepted the request", false: "they have not accepted the request"}[*x.Accepted])
	}
	if x.OpenedProfile != nil {
		parts = append(parts, map[bool]string{true: "they opened our profile", false: "they have not opened our profile"}[*x.OpenedProfile])
	}
	if x.NoChangeAfter != "" {
		parts = append(parts, "nothing changed for "+x.NoChangeAfter)
	}
	if x.Signal > 0 {
		parts = append(parts, fmt.Sprintf("news of relevance %d or more", x.Signal))
	}
	if x.Not != nil {
		parts = append(parts, "not ("+describe(*x.Not)+")")
	}
	for _, a := range x.All {
		parts = append(parts, describe(a))
	}
	if len(x.Any) > 0 {
		var alt []string
		for _, a := range x.Any {
			alt = append(alt, describe(a))
		}
		parts = append(parts, strings.Join(alt, " or "))
	}
	return strings.Join(parts, " and ")
}

// ---- templates ----

var placeholder = regexp.MustCompile(`\{\{\s*([a-z_]+)\s*\}\}`)

// TemplateVars are the values a template fills for a person at a company:
// first_name, name, title, company, domain, and the extra ones given.
func TemplateVars(p PersonView, c Company, extra map[string]string) map[string]string {
	first := strings.TrimSpace(p.Name)
	if i := strings.IndexByte(first, ' '); i > 0 {
		first = first[:i]
	}
	vars := map[string]string{"first_name": first, "name": p.Name, "title": p.Title, "company": c.Name, "domain": c.Domain}
	for k, v := range extra {
		vars[k] = v
	}
	return vars
}

// FillTemplate replaces the placeholders of a template's subject and body.
// {{personal}} is left in place for the draft's personal paragraph; a
// placeholder without a value is reported as missing and left visible.
func FillTemplate(t Template, vars map[string]string) (subject, body string, missing []string) {
	seen := map[string]bool{}
	fill := func(s string) string {
		return placeholder.ReplaceAllStringFunc(s, func(m string) string {
			k := placeholder.FindStringSubmatch(m)[1]
			if k == "personal" {
				return m
			}
			if v := strings.TrimSpace(vars[k]); v != "" {
				return v
			}
			if !seen[k] {
				seen[k] = true
				missing = append(missing, k)
			}
			return m
		})
	}
	return fill(t.Subject), fill(t.Body), missing
}

// RenderDraft is the text a draft sends: its body with the personal
// paragraph in place of {{personal}} (the line dropped when there is none).
func RenderDraft(d Draft) string {
	var out []string
	for _, line := range strings.Split(d.Body, "\n") {
		if strings.Contains(line, "{{personal}}") || strings.Contains(line, "{{ personal }}") {
			p := strings.TrimSpace(d.Personal)
			if p == "" {
				continue
			}
			line = strings.ReplaceAll(strings.ReplaceAll(line, "{{ personal }}", p), "{{personal}}", p)
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n")) + "\n"
}

// CanAutoSend reports a draft that goes without the queue: its step is
// auto, the template is approved, nothing is missing and nobody edited it.
func CanAutoSend(d Draft, t Template) bool {
	return d.Auto && !d.Edited && t.Approved() && len(d.Missing) == 0 && strings.TrimSpace(d.Personal) == ""
}

// ParseTemplate reads templates/<id>.md: YAML front matter between ---
// lines, then the body. The front matter is decoded by the caller.
func ParseTemplate(raw string) (front, body string) {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	if !strings.HasPrefix(raw, "---\n") {
		return "", raw
	}
	rest := raw[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		if strings.HasSuffix(rest, "\n---") {
			return rest[:len(rest)-4], ""
		}
		return "", raw
	}
	return rest[:end+1], strings.TrimPrefix(rest[end+5:], "\n")
}

// ---- reply classification ----

var (
	bounceWords = []string{"delivery status notification", "undeliverable", "mail delivery failed", "delivery has failed",
		"returned mail", "address not found", "message not delivered", "failure notice"}
	oooWords = []string{"out of office", "out-of-office", "automatic reply", "auto-reply", "autoreply", "auto reply",
		"on vacation", "on holiday", "abwesenheit", "away from the office", "annual leave"}
	negativeWords = []string{"not interested", "unsubscribe", "remove me", "no thanks", "no, thank", "stop emailing",
		"do not contact", "don't contact", "not a fit", "please stop"}
)

// ClassifyReply says what an incoming message is: a bounce (from the mail
// system), an out-of-office (an automatic reply), a negative answer, or a
// reply.
func ClassifyReply(from, subject, snippet, autoSubmitted string) string {
	f, s, b := strings.ToLower(from), strings.ToLower(subject), strings.ToLower(snippet)
	if strings.Contains(f, "mailer-daemon") || strings.Contains(f, "postmaster@") {
		return ReplyBounce
	}
	for _, w := range bounceWords {
		if strings.Contains(s, w) {
			return ReplyBounce
		}
	}
	if a := strings.ToLower(strings.TrimSpace(autoSubmitted)); a != "" && a != "no" {
		return ReplyOutOfOffice
	}
	for _, w := range oooWords {
		if strings.Contains(s, w) || strings.Contains(b, w) {
			return ReplyOutOfOffice
		}
	}
	for _, w := range negativeWords {
		if strings.Contains(b, w) || strings.Contains(s, w) {
			return ReplyNegative
		}
	}
	if IsOptOutReply(subject, snippet) {
		return ReplyNegative
	}
	return ReplyReply
}

// ---- mailboxes ----

// MailDefaults are the sending rules of a fresh sales.yaml.
func MailDefaults() MailSettings {
	return MailSettings{DailyCap: 40, RampStart: 5, RampPerDay: 3, WarmupFloor: 70}
}

// DailyCap is how many emails a mailbox may send on a day: RampStart on
// the day it was connected, RampPerDay more each day after, never above
// its cap (its own, else the settings').
func DailyCap(m Mailbox, ms MailSettings, today string) int {
	top := ms.DailyCap
	if m.DailyCap > 0 {
		top = m.DailyCap
	}
	start, ok := Day(m.ConnectedAt)
	now, ok2 := Day(today)
	if !ok || !ok2 || ms.RampStart <= 0 {
		return top
	}
	days := daysBetween(start, now)
	if days < 0 {
		days = 0
	}
	return min(top, ms.RampStart+days*ms.RampPerDay)
}

// SentToday counts a mailbox's emails sent on the day.
func SentToday(drafts []Draft, mailboxID, today string) int {
	n := 0
	for _, d := range drafts {
		if d.Status == DraftSent && d.MailboxID == mailboxID && dayKey(d.SentAt) == today {
			n++
		}
	}
	return n
}

// MailboxReady says whether a mailbox may send at all, and why not.
func MailboxReady(m Mailbox, ms MailSettings) (bool, string) {
	switch {
	case m.Paused:
		return false, m.Email + " is paused"
	case m.Token == "":
		return false, m.Email + " is not signed in"
	case m.WarmupScore != nil && *m.WarmupScore < ms.WarmupFloor:
		return false, fmt.Sprintf("%s warms up: score %.0f below %.0f", m.Email, *m.WarmupScore, ms.WarmupFloor)
	}
	return true, ""
}

// PickMailbox chooses the mailbox a company's email goes from: the one
// that wrote to the company before, so the conversation stays in one
// place — and when that one is at its cap today the email waits for
// tomorrow rather than switch mailboxes; else the ready mailbox least used
// today, by address on a tie. "" with the reason when none may send.
func PickMailbox(mailboxes []Mailbox, drafts []Draft, companyID, today string, ms MailSettings) (string, string) {
	return PickMailboxCapped(mailboxes, drafts, companyID, today, ms, 0)
}

// PickMailboxCapped is PickMailbox with each mailbox's cap lowered to
// limit (a graph playbook's schedule.mailbox_cap; 0 lowers nothing).
func PickMailboxCapped(mailboxes []Mailbox, drafts []Draft, companyID, today string, ms MailSettings, limit int) (string, string) {
	capOf := func(m Mailbox) int {
		c := DailyCap(m, ms, today)
		if limit > 0 && limit < c {
			return limit
		}
		return c
	}
	byID := map[string]Mailbox{}
	for _, m := range mailboxes {
		byID[m.ID] = m
	}
	var prev Draft
	for _, d := range drafts {
		if d.Status == DraftSent && d.CompanyID == companyID && d.SentAt > prev.SentAt {
			if _, ok := byID[d.MailboxID]; ok {
				prev = d
			}
		}
	}
	if prev.MailboxID != "" {
		m := byID[prev.MailboxID]
		if ok, _ := MailboxReady(m, ms); ok {
			if SentToday(drafts, m.ID, today) >= capOf(m) {
				return "", m.Email + " wrote to this company before and has reached its cap today; the email goes tomorrow"
			}
			return m.ID, ""
		}
	}
	best, bestUsed, why := "", 0, "no mailbox is connected"
	sorted := append([]Mailbox(nil), mailboxes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Email < sorted[j].Email })
	for _, m := range sorted {
		if ok, w := MailboxReady(m, ms); !ok {
			why = w
			continue
		}
		used := SentToday(drafts, m.ID, today)
		if used >= capOf(m) {
			why = m.Email + " has reached its cap today"
			continue
		}
		if best == "" || used < bestUsed {
			best, bestUsed = m.ID, used
		}
	}
	if best == "" {
		return "", why
	}
	return best, ""
}

// ---- enrichment credits ----

// CreditsSpent is what the month (YYYY-MM) of the day spent.
func CreditsSpent(ledger []Credit, today string) int {
	month := today
	if len(month) >= 7 {
		month = month[:7]
	}
	n := 0
	for _, c := range ledger {
		if strings.HasPrefix(c.At, month) {
			n += c.Credits
		}
	}
	return n
}

// CreditsAllowed says whether a spend fits the month's budget, and if not,
// why in words.
func CreditsAllowed(budget, spent, cost int) (bool, string) {
	if cost <= 0 {
		return true, ""
	}
	if spent+cost > budget {
		return false, fmt.Sprintf("this needs %d credits and %d of the month's %d are left: raise enrichment.monthly_credits in the settings or wait for next month", cost, max(budget-spent, 0), budget)
	}
	return true, ""
}

// Stamp records the provenance of the fields an enrichment filled.
func Stamp(prov map[string]Provenance, source, day string, fields ...string) map[string]Provenance {
	if len(fields) == 0 {
		return prov
	}
	if prov == nil {
		prov = map[string]Provenance{}
	}
	for _, f := range fields {
		prov[f] = Provenance{Source: source, At: day}
	}
	return prov
}
