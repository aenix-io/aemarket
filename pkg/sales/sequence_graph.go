package sales

import (
	"fmt"
	"sort"
	"strings"
	"time"
	_ "time/tzdata" // the people's time zones, wherever the server runs
)

// Graph playbooks (version 2): a company's sequence works on several of
// its people at once, each with their own position in a graph of steps —
// LinkedIn actions done by hand, emails through the approval queue, tasks,
// waits, branches on what happened, jumps. advanceGraph is Advance for
// them: pure, the day (and, for the schedule, the moment) given.
// Design: docs/design/crm.md, "Outreach: branching multi-person sequences".

// SeqTask is a manual step waiting for a person: a LinkedIn action or a
// task, with its text ready and the touch its button logs.
type SeqTask struct {
	PersonID string `json:"person_id"`
	Step     string `json:"step"`
	// Kind is linkedin or task; Action the LinkedIn action (view_profile
	// … inmail) or the task's kind (call, meeting, other).
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Label  string `json:"label"`
	Text   string `json:"text"`
	// Touch is what the button logs; empty logs nothing and only marks the
	// step done.
	Touch TouchKind `json:"touch,omitempty"`
	// Missing are placeholders the person's record could not fill.
	Missing []string `json:"missing,omitempty"`
}

// The intents a sequence hands to the rest of the system: the deal in the
// CRM on a meeting, and a CRM task to answer a person who replied.
const (
	IntentCreateDeal = "create_deal"
	IntentReplyTask  = "reply_task"
)

// Intent is something a sequence's decision asks the executor to do
// outside the sequence: create the deal in the CRM on a meeting, or a task
// to answer the person who replied.
type Intent struct {
	Kind      string `json:"kind"`
	CompanyID string `json:"company_id"`
	PersonID  string `json:"person_id,omitempty"`
	Playbook  string `json:"playbook"`
	Reason    string `json:"reason"`
}

// LinkedInTouch is the touch a LinkedIn action logs when it is done.
func LinkedInTouch(action string) TouchKind {
	switch action {
	case LinkedInViewProfile:
		return TouchProfileView
	case LinkedInCommentPost:
		return TouchCommentPost
	case LinkedInConnect:
		return TouchConnectSent
	case LinkedInInMail:
		return TouchInMail
	}
	return TouchMessage
}

// TaskTouch is the touch a task step logs: a call or a meeting is a met;
// another task logs nothing. A step's own touch wins.
func TaskTouch(s Step) TouchKind {
	if s.Touch != "" {
		return s.Touch
	}
	switch s.GraphKind() {
	case StepLinkedIn:
		return LinkedInTouch(s.LinkedIn)
	case StepTask:
		if s.Task == TaskCall || s.Task == TaskMeeting {
			return TouchMet
		}
	}
	return ""
}

var linkedInWords = map[string]string{
	LinkedInViewProfile: "view the profile",
	LinkedInCommentPost: "comment on a post",
	LinkedInConnect:     "send a connection request",
	LinkedInMessage:     "send a message",
	LinkedInInMail:      "send an InMail",
}

// GraphStepLabel says a graph step in words.
func GraphStepLabel(s Step) string {
	switch s.GraphKind() {
	case StepLinkedIn:
		return "LinkedIn: " + linkedInWords[s.LinkedIn]
	case StepEmail:
		if len(s.Variants) > 0 {
			return "Email: " + strings.Join(s.Variants, " or ")
		}
		return "Email: " + s.Email
	case StepTask:
		return "Task: " + s.Task
	case StepBranch:
		return "Branch"
	case StepGoto:
		return "Go to " + s.Goto
	case StepWait:
		return "Wait " + s.Wait
	case StepSwitch:
		return "Switch to the next person"
	case StepNote:
		return "Note"
	}
	return s.ID
}

// ---- the schedule ----

var weekdayKeys = map[string]time.Weekday{"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday}

// ParseWindow reads "09:00-17:00" as minutes of the day.
func ParseWindow(w string) (from, to int, ok bool) {
	a, b, found := strings.Cut(strings.TrimSpace(w), "-")
	if !found {
		return 0, 0, false
	}
	parse := func(s string) (int, bool) {
		t, err := time.Parse("15:04", strings.TrimSpace(s))
		if err != nil {
			return 0, false
		}
		return t.Hour()*60 + t.Minute(), true
	}
	f, ok1 := parse(a)
	t, ok2 := parse(b)
	return f, t, ok1 && ok2 && f < t
}

// tzHints map words of a location to a time zone, for people without one.
var tzHints = []struct{ words, zone string }{
	{"berlin|munich|hamburg|frankfurt|cologne|stuttgart|germany|deutschland", "Europe/Berlin"},
	{"london|manchester|edinburgh|united kingdom|uk|england|scotland", "Europe/London"},
	{"paris|lyon|france", "Europe/Paris"},
	{"amsterdam|rotterdam|netherlands", "Europe/Amsterdam"},
	{"zurich|zürich|geneva|bern|basel|lausanne|switzerland", "Europe/Zurich"},
	{"vienna|austria", "Europe/Vienna"},
	{"brussels|belgium", "Europe/Brussels"},
	{"prague|brno|czechia|czech republic", "Europe/Prague"},
	{"warsaw|krakow|poland", "Europe/Warsaw"},
	{"lisbon|porto|portugal", "Europe/Lisbon"},
	{"madrid|barcelona|spain", "Europe/Madrid"},
	{"milan|rome|italy", "Europe/Rome"},
	{"stockholm|sweden", "Europe/Stockholm"},
	{"oslo|norway", "Europe/Oslo"},
	{"copenhagen|denmark", "Europe/Copenhagen"},
	{"helsinki|finland", "Europe/Helsinki"},
	{"dublin|ireland", "Europe/Dublin"},
	{"tel aviv|israel", "Asia/Jerusalem"},
	{"dubai|abu dhabi|united arab emirates|uae", "Asia/Dubai"},
	{"almaty|astana|kazakhstan", "Asia/Almaty"},
	{"tashkent|uzbekistan", "Asia/Tashkent"},
	{"bangalore|bengaluru|mumbai|delhi|india", "Asia/Kolkata"},
	{"singapore", "Asia/Singapore"},
	{"tokyo|japan", "Asia/Tokyo"},
	{"sydney|melbourne|australia", "Australia/Sydney"},
	{"new york|boston|washington|atlanta|miami|toronto", "America/New_York"},
	{"chicago|austin|dallas|texas", "America/Chicago"},
	{"denver", "America/Denver"},
	{"san francisco|seattle|los angeles|california|bay area|vancouver", "America/Los_Angeles"},
}

// PersonZone is a person's time zone: their own, else guessed from the
// location's words, else the fallback; with its name.
func PersonZone(p Person, fallback *time.Location) *time.Location {
	if fallback == nil {
		fallback = time.UTC
	}
	if p.Timezone != "" {
		if loc, err := time.LoadLocation(p.Timezone); err == nil {
			return loc
		}
	}
	norm := " " + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r == 'ü' {
			return r
		}
		return ' '
	}, strings.ToLower(p.Location)) + " "
	norm = strings.Join(strings.Fields(norm), " ")
	norm = " " + norm + " "
	for _, h := range tzHints {
		for _, w := range strings.Split(h.words, "|") {
			if strings.Contains(norm, " "+w+" ") {
				if loc, err := time.LoadLocation(h.zone); err == nil {
					return loc
				}
			}
		}
	}
	return fallback
}

// ScheduleAllows says whether a schedule lets a step act for a person: on
// one of its days in the person's zone, and, when window is asked for,
// within the window of their local time. now zero checks the day of today
// alone.
func ScheduleAllows(sc *Schedule, loc *time.Location, now time.Time, today string, window bool) (bool, string) {
	if sc == nil {
		return true, ""
	}
	if loc == nil {
		loc = time.UTC
	}
	var local time.Time
	if now.IsZero() {
		d, ok := Day(today)
		if !ok {
			return true, ""
		}
		local = d
	} else {
		local = now.In(loc)
	}
	if len(sc.Days) > 0 {
		ok := false
		for _, d := range sc.Days {
			if weekdayKeys[strings.ToLower(d)] == local.Weekday() {
				ok = true
			}
		}
		if !ok {
			return false, "waits for a day of the schedule (" + strings.Join(sc.Days, ", ") + ")"
		}
	}
	if window && sc.Window != "" && !now.IsZero() {
		from, to, ok := ParseWindow(sc.Window)
		m := local.Hour()*60 + local.Minute()
		if ok && (m < from || m >= to) {
			return false, fmt.Sprintf("waits for %s in %s (it is %s there)", sc.Window, loc.String(), local.Format("15:04"))
		}
	}
	return true, ""
}

// ---- the people ----

func (pb Playbook) peopleRule() PeopleRule {
	r := PeopleRule{}
	if pb.People != nil {
		r = *pb.People
	}
	if len(r.Roles) == 0 {
		r.Roles = pb.Roles
	}
	if r.MaxParallel < 1 {
		r.MaxParallel = 1
	}
	return r
}

// GraphCandidates are the people a graph sequence may still add, in order:
// SwitchOrder by the rule's roles, without the people it had, the declined
// and the bounced, and without known levels below min_seniority.
func GraphCandidates(pb Playbook, st Sequence, people []PersonView, companyID string) []PersonView {
	rule := pb.peopleRule()
	var had []string
	for _, p := range st.People {
		had = append(had, p.PersonID)
	}
	var out []PersonView
	for _, p := range SwitchOrder(rule.Roles, people, companyID, had, st.Declined, st.Bounced) {
		if p.Excluded != nil {
			continue
		}
		if rule.MinSeniority != "" && p.Level != "" && levelRank(p.Level) > levelRank(rule.MinSeniority) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// accountReaction is the graph playbook's reaction to an event: its
// on_account entry, else the linear `on` read the same way; stop_all is
// on by default for replies and meetings.
func (pb Playbook) accountReaction(event string) AccountReaction {
	var r *AccountReaction
	var lin *Reaction
	if pb.OnAccount != nil {
		r = map[string]*AccountReaction{"replied": pb.OnAccount.Replied, "meeting": pb.OnAccount.Meeting, "signal": pb.OnAccount.Signal}[event]
	}
	lin = map[string]*Reaction{"replied": pb.On.Replied, "meeting": pb.On.Meeting, "signal": pb.On.Signal}[event]
	out := AccountReaction{}
	switch {
	case r != nil:
		out = *r
	case lin != nil:
		stop := lin.Stop
		out = AccountReaction{StopAll: &stop, RelevanceAtLeast: lin.RelevanceAtLeast, RestartAt: lin.RestartAt, Reason: lin.Reason}
	}
	if out.StopAll == nil {
		yes := event != "signal"
		out.StopAll = &yes
	}
	return out
}

// ---- advancing ----

type grapher struct {
	in    SeqInput
	pb    Playbook
	today string
	st    Sequence
	res   SeqResult
}

func cloneSeq(st Sequence) Sequence {
	st.Tried = append([]string(nil), st.Tried...)
	st.History = append([]SeqEvent(nil), st.History...)
	people := make([]SeqPerson, len(st.People))
	for i, p := range st.People {
		if p.Variants != nil {
			m := map[string]string{}
			for k, v := range p.Variants {
				m[k] = v
			}
			p.Variants = m
		}
		people[i] = p
	}
	if st.People != nil {
		st.People = people
	}
	return st
}

// advanceGraph moves a graph sequence as far as today allows. Edges, each
// in a table test:
//   - a new sequence chooses its people by the rule: up to max_parallel,
//     each next one starting stagger later; nobody is done at once;
//   - paused and stopped sequences do not move;
//   - a meeting or a commercial answer at the company since the start
//     stops everyone when on_account.meeting says stop_all (the default)
//     and asks for the deal once when it says create_deal; a reply of
//     anyone there this round stops everyone the same way;
//   - news strong enough restarts the people who finished or were
//     switched at restart_at, in a new round;
//   - each person walks their own position: after holds a step, a wait
//     waits, a branch takes the first arm that holds and waits while none
//     does, goto jumps, next leads elsewhere, end finishes the person and
//     switch hands their place to the next;
//   - LinkedIn and task steps are manual: they wait until their button
//     marks them done or a touch of the kind is logged since the step
//     began, and only on the schedule's days;
//   - an email step makes one draft per visit (variants split evenly,
//     thread replies in an earlier step's thread) and moves on when it is
//     sent or skipped; a bounced address ends the person;
//   - a person who left the company is ended (a branch may route first);
//   - a place freed is taken by the next candidate, never more than
//     max_parallel at once; nobody left is done.
func advanceGraph(in SeqInput) SeqResult {
	g := &grapher{in: in, pb: in.Playbook, today: in.Today, st: cloneSeq(in.State)}
	g.res.PersonWaiting = map[string]string{}
	if g.st.Status == SeqPaused || g.st.Status == SeqStopped {
		return SeqResult{State: g.st, Waiting: g.st.StatusReason}
	}
	if g.st.Status == "" && !g.start() {
		return g.done()
	}
	if g.accountStop() {
		return g.done()
	}
	g.restart()
	if g.st.Status == SeqDone {
		return g.done()
	}
	for i := range g.st.People {
		g.runPerson(i)
	}
	g.fill(true)
	if g.live() == 0 {
		g.finish(SeqDone, "no one left to work through")
	}
	return g.done()
}

// StartGraph opens a graph sequence without running its steps: the people
// chosen and the first ones started. false when there is nobody.
func StartGraph(in SeqInput) (Sequence, bool) {
	g := &grapher{in: in, pb: in.Playbook, today: in.Today, st: cloneSeq(in.State)}
	g.res.PersonWaiting = map[string]string{}
	g.st.Status = ""
	if !g.start() {
		return g.st, false
	}
	g.fill(false)
	g.lead()
	return g.st, true
}

func (g *grapher) log(kind, step, person, reason string) {
	g.st.History = append(g.st.History, SeqEvent{At: g.today, Kind: kind, Step: step, PersonID: person, Reason: reason})
	g.res.Changed = true
}

func (g *grapher) finish(status, reason string) {
	g.st.Status, g.st.StatusReason = status, reason
	g.log(status, "", "", reason)
}

func (g *grapher) live() int {
	n := 0
	for _, p := range g.st.People {
		if p.Live() {
			n++
		}
	}
	return n
}

// lead names the first active (else scheduled) person on the sequence
// itself, for the map and the company's row.
func (g *grapher) lead() {
	st := &g.st
	st.PersonID, st.Step, st.StepSince = "", "", ""
	for _, want := range []string{PersonActive, PersonScheduled} {
		for _, p := range st.People {
			if p.Status == want {
				st.PersonID, st.Step, st.StepSince = p.PersonID, p.Step, p.StepSince
				return
			}
		}
	}
}

func (g *grapher) done() SeqResult {
	g.lead()
	g.res.State = g.st
	var lines []string
	for _, p := range g.st.People {
		if _, ok := g.res.PersonWaiting[p.PersonID]; !ok && p.Status == PersonScheduled {
			g.res.PersonWaiting[p.PersonID] = "starts on " + p.StartAt
		}
		if w, ok := g.res.PersonWaiting[p.PersonID]; ok && p.Live() {
			lines = append(lines, nameOf(g.in.People, p.PersonID)+": "+w)
		}
	}
	if g.res.Waiting == "" {
		g.res.Waiting = strings.Join(lines, "; ")
	}
	if g.st.Status != SeqActive && g.res.Waiting == "" {
		g.res.Waiting = g.st.StatusReason
	}
	return g.res
}

func (g *grapher) start() bool {
	st := &g.st
	st.CompanyID, st.Playbook, st.Status = g.in.Company.ID, g.pb.ID, SeqActive
	st.StartedAt, st.RoundSince = g.today, g.today
	if len(g.pb.Steps) == 0 || len(GraphCandidates(g.pb, *st, g.in.People, g.in.Company.ID)) == 0 {
		g.finish(SeqDone, "nobody to work through at "+g.in.Company.Name)
		return false
	}
	return true
}

// fill gives free places to the next candidates: each starts stagger
// after the latest start, today at the earliest; run moves the ones
// starting today through their steps.
func (g *grapher) fill(run bool) {
	rule := g.pb.peopleRule()
	stagger, _ := ParseDays(rule.Stagger)
	for g.live() < rule.MaxParallel {
		cands := GraphCandidates(g.pb, g.st, g.in.People, g.in.Company.ID)
		if len(cands) == 0 {
			return
		}
		next := cands[0]
		startAt := g.today
		latest := ""
		for _, p := range g.st.People {
			if p.StartAt > latest {
				latest = p.StartAt
			}
		}
		if d, ok := Day(latest); ok && len(g.st.People) > 0 {
			if s := d.AddDate(0, 0, stagger).Format("2006-01-02"); s > startAt {
				startAt = s
			}
		}
		g.st.People = append(g.st.People, SeqPerson{PersonID: next.ID, Status: PersonScheduled, StartAt: startAt})
		i := len(g.st.People) - 1
		if startAt > g.today {
			g.log("choose", "", next.ID, fmt.Sprintf("chose %s (%s), starts on %s", next.Name, roleWords(next.Role), startAt))
			continue
		}
		if run {
			g.runPerson(i)
		} else {
			g.activate(i)
		}
	}
}

func (g *grapher) activate(i int) {
	p := &g.st.People[i]
	p.Status, p.StartedAt = PersonActive, g.today
	p.Step, p.StepSince, p.Visit = g.pb.Steps[0].ID, g.today, p.Visit+1
	if !contains(g.st.Tried, p.PersonID) {
		g.st.Tried = append(g.st.Tried, p.PersonID)
	}
	cur, _ := personView(g.in.People, p.PersonID)
	g.log("start", p.Step, p.PersonID, "started with "+cur.Name+" ("+roleWords(cur.Role)+")")
}

// end takes a person out: done, switched, left, bounced, declined.
func (g *grapher) end(i int, status, reason string) {
	p := &g.st.People[i]
	p.Status, p.Reason = status, reason
	kind := map[string]string{PersonDone: "end", PersonSwitched: "switch", PersonLeft: "left", PersonBounced: "bounce",
		PersonDeclined: "negative", PersonStopped: "stopped"}[status]
	g.log(kind, p.Step, p.PersonID, reason)
}

// accountStop stops everyone on an answer at the company: a meeting or a
// commercial reply since the start, or a reply this round.
func (g *grapher) accountStop() bool {
	ofCompany := map[string]bool{}
	for _, p := range g.in.People {
		if p.CompanyID == g.in.Company.ID {
			ofCompany[p.ID] = true
		}
	}
	for _, t := range g.in.Touches {
		if dayKey(t.At) < g.st.StartedAt || (t.CompanyID != g.in.Company.ID && !ofCompany[t.PersonID]) {
			continue
		}
		switch t.Kind {
		case TouchMeeting, TouchCommercialReply:
			r := g.pb.accountReaction("meeting")
			if r.CreateDeal && !g.hasEvent("create_deal", g.st.StartedAt) {
				reason := "a meeting or a commercial answer from " + nameOf(g.in.People, t.PersonID)
				g.res.Intents = append(g.res.Intents, Intent{Kind: IntentCreateDeal, CompanyID: g.in.Company.ID, PersonID: t.PersonID,
					Playbook: g.pb.ID, Reason: reason})
				g.log("create_deal", "", t.PersonID, "create the deal: "+reason)
			}
			if *r.StopAll {
				g.stopAll("a meeting or a commercial answer: hand the company over")
				return true
			}
		case TouchReplied:
			if dayKey(t.At) >= g.st.RoundSince && *g.pb.accountReaction("replied").StopAll {
				g.res.Intents = append(g.res.Intents, replyTask(g.in.Company.ID, g.pb, t))
				g.stopAll(nameOf(g.in.People, t.PersonID) + " replied")
				return true
			}
			// A reply that does not stop everyone still asks for an
			// answer: one task per person and round.
			if dayKey(t.At) >= g.st.RoundSince && !g.hasPersonEvent("reply_task", t.PersonID, g.st.RoundSince) {
				g.res.Intents = append(g.res.Intents, replyTask(g.in.Company.ID, g.pb, t))
				g.log("reply_task", "", t.PersonID, "a task to answer "+nameOf(g.in.People, t.PersonID))
			}
		}
	}
	return false
}

// replyTask is the intent to answer the person whose reply stopped the
// sequence: a task in the CRM, so the answer is not left to memory.
func replyTask(companyID string, pb Playbook, t Touch) Intent {
	reason := "replied"
	if t.Note != "" {
		reason = t.Note
	}
	return Intent{Kind: IntentReplyTask, CompanyID: companyID, PersonID: t.PersonID, Playbook: pb.ID, Reason: reason}
}

func (g *grapher) hasPersonEvent(kind, person, since string) bool {
	for _, e := range g.st.History {
		if e.Kind == kind && e.PersonID == person && e.At >= since {
			return true
		}
	}
	return false
}

func (g *grapher) hasEvent(kind, since string) bool {
	for _, e := range g.st.History {
		if e.Kind == kind && e.At >= since {
			return true
		}
	}
	return false
}

func (g *grapher) stopAll(reason string) {
	for i := range g.st.People {
		if g.st.People[i].Live() {
			g.st.People[i].Status, g.st.People[i].Reason = PersonStopped, reason
		}
	}
	g.finish(SeqStopped, reason)
}

// restart takes the people who finished or were switched back to
// restart_at on news strong enough, dated after the start and the latest
// restart, in a new round; up to max_parallel of them.
func (g *grapher) restart() {
	r := g.pb.accountReaction("signal")
	if r.RestartAt == "" {
		return
	}
	since := g.st.StartedAt
	if g.st.RestartedAt > since {
		since = g.st.RestartedAt
	}
	for _, x := range g.in.Signals {
		if x.CompanyID != g.in.Company.ID || x.Relevance < max(r.RelevanceAtLeast, 1) || dayKey(x.At) <= since {
			continue
		}
		st := &g.st
		st.Status, st.StatusReason, st.RestartedAt = SeqActive, "", g.today
		st.Round++
		st.RoundSince = g.today
		reason := r.Reason
		if reason == "" {
			reason = "news"
		}
		g.log("restart", r.RestartAt, "", reason+": "+x.Title)
		room := g.pb.peopleRule().MaxParallel - g.live()
		for i := range st.People {
			p := &st.People[i]
			if room <= 0 {
				break
			}
			if p.Status == PersonDone || p.Status == PersonSwitched {
				p.Status, p.Reason, p.Step, p.StepSince = PersonActive, "", r.RestartAt, g.today
				p.Visit++
				room--
				g.log("restart", r.RestartAt, p.PersonID, "back at "+r.RestartAt+" with "+nameOf(g.in.People, p.PersonID))
			}
		}
		return
	}
}

// runPerson moves one person as far as today allows.
func (g *grapher) runPerson(i int) {
	p := &g.st.People[i]
	if p.Status == PersonScheduled && p.StartAt <= g.today {
		g.activate(i)
	}
	if g.st.People[i].Status != PersonActive {
		if p.Status == PersonScheduled {
			g.res.PersonWaiting[p.PersonID] = "starts on " + p.StartAt
		}
		return
	}
	for range 3*len(g.pb.Steps) + 3 {
		if !g.stepPerson(i) {
			return
		}
	}
}

// hold stops this person here, saying what they wait for.
func (g *grapher) hold(i int, why string) bool {
	g.res.PersonWaiting[g.st.People[i].PersonID] = why
	return false
}

// jump moves a person to a target: a step, end or switch.
func (g *grapher) jump(i int, target, since, why string) bool {
	p := &g.st.People[i]
	switch target {
	case TargetEnd:
		g.end(i, PersonDone, "finished with "+nameOf(g.in.People, p.PersonID)+orWhy(why))
		return false
	case TargetSwitch:
		g.end(i, PersonSwitched, "the next person takes the place of "+nameOf(g.in.People, p.PersonID)+orWhy(why))
		return false
	}
	if _, s := g.pb.step(target); s == nil {
		g.end(i, PersonDone, "no step "+target)
		return false
	}
	p.Step, p.StepSince = target, since
	p.Visit++
	g.res.Changed = true
	return true
}

func orWhy(why string) string {
	if why == "" {
		return ""
	}
	return ": " + why
}

// next moves past a step: its next, else the step after it, else the end.
func (g *grapher) next(i, idx int, step *Step, since string) bool {
	target := step.Next
	if target == "" {
		if idx+1 < len(g.pb.Steps) {
			target = g.pb.Steps[idx+1].ID
		} else {
			target = TargetEnd
		}
	}
	return g.jump(i, target, since, "")
}

func (g *grapher) ctx(p SeqPerson, cur PersonView, left bool) condCtx {
	base := Sequence{RoundSince: g.st.RoundSince, LastSentAt: p.LastSentAt, StepSince: p.StepSince, Bounced: g.st.Bounced}
	if p.StartedAt > base.RoundSince {
		base.RoundSince = p.StartedAt
	}
	return condCtx{st: base, cur: cur, left: left, touches: g.in.Touches, today: g.today, signals: g.in.Signals, companyID: g.in.Company.ID}
}

func (g *grapher) schedule(cur PersonView) (bool, string) {
	return ScheduleAllows(g.pb.Schedule, PersonZone(cur.Person, g.in.Location), g.in.Now, g.today, false)
}

// stepPerson runs a person's current step; true when they moved and the
// next step should run today too.
func (g *grapher) stepPerson(i int) bool {
	p := g.st.People[i]
	idx, step := g.pb.step(p.Step)
	if step == nil {
		g.end(i, PersonDone, "finished with "+nameOf(g.in.People, p.PersonID))
		return false
	}
	cur, found := personView(g.in.People, p.PersonID)
	left := !found || cur.Alumni || cur.CompanyID != g.in.Company.ID
	kind := step.GraphKind()
	if contains(g.st.Declined, p.PersonID) {
		g.end(i, PersonDeclined, nameOf(g.in.People, p.PersonID)+" answered no")
		return false
	}
	ctx := g.ctx(p, cur, left)
	if kind == StepBranch {
		for _, arm := range step.Branch {
			if ctx.holds(arm.When) {
				why := describe(arm.When)
				g.log("branch", step.ID, p.PersonID, fmt.Sprintf("%s: %s, so %s", step.ID, why, targetWords(arm.Goto)))
				return g.jump(i, arm.Goto, g.today, why)
			}
		}
		if left {
			g.end(i, PersonLeft, nameOf(g.in.People, p.PersonID)+" left the company")
			return false
		}
		var alts []string
		for _, arm := range step.Branch {
			alts = append(alts, describe(arm.When))
		}
		return g.hold(i, "waits until "+strings.Join(alts, ", or "))
	}
	if left {
		g.end(i, PersonLeft, nameOf(g.in.People, p.PersonID)+" left the company")
		return false
	}
	if step.After != "" && !ctx.daysPassed(p.StepSince, step.After) {
		days, _ := ParseDays(step.After)
		since, _ := Day(p.StepSince)
		return g.hold(i, "waits until "+since.AddDate(0, 0, days).Format("2006-01-02"))
	}
	if step.Unless != nil && ctx.holds(*step.Unless) {
		g.log("skip", step.ID, p.PersonID, "skipped: "+describe(*step.Unless))
		return g.next(i, idx, step, g.today)
	}
	if step.When != nil && !ctx.holds(*step.When) {
		return g.hold(i, "waits until "+describe(*step.When))
	}
	switch kind {
	case StepWait:
		if !ctx.daysPassed(p.StepSince, step.Wait) {
			days, _ := ParseDays(step.Wait)
			since, _ := Day(p.StepSince)
			return g.hold(i, "waits until "+since.AddDate(0, 0, days).Format("2006-01-02"))
		}
		return g.next(i, idx, step, g.today)
	case StepGoto:
		return g.jump(i, step.Goto, g.today, "")
	case StepSwitch:
		g.end(i, PersonSwitched, "the next person takes the place of "+cur.Name)
		return false
	case StepNote:
		g.log("note", step.ID, p.PersonID, step.Note)
		return g.next(i, idx, step, g.today)
	case StepLinkedIn, StepTask:
		return g.manual(i, idx, step, cur)
	case StepEmail:
		return g.email(i, idx, step, cur)
	}
	return g.hold(i, "the step "+step.ID+" does nothing")
}

func targetWords(t string) string {
	switch t {
	case TargetEnd:
		return "the person is done"
	case TargetSwitch:
		return "the next person takes over"
	}
	return "go to " + t
}

// manual is a LinkedIn or task step: done by its button or by a touch of
// its kind since it began; else a task, on the schedule's days.
func (g *grapher) manual(i, idx int, step *Step, cur PersonView) bool {
	p := g.st.People[i]
	touch := TaskTouch(*step)
	ctx := g.ctx(p, cur, false)
	if (p.DoneStep == step.ID && p.DoneVisit == p.Visit) || (touch != "" && ctx.kindSince(touch, p.StepSince)) {
		g.log("task", step.ID, p.PersonID, GraphStepLabel(*step)+": done with "+cur.Name)
		return g.next(i, idx, step, g.today)
	}
	if ok, why := g.schedule(cur); !ok {
		return g.hold(i, why)
	}
	task := g.task(step, cur)
	g.res.Tasks = append(g.res.Tasks, task)
	return g.hold(i, task.Label)
}

// task is a manual step with its text ready for the person.
func (g *grapher) task(step *Step, cur PersonView) SeqTask {
	t := SeqTask{PersonID: cur.ID, Step: step.ID, Kind: step.GraphKind(), Label: GraphStepLabel(*step), Touch: TaskTouch(*step)}
	if t.Kind == StepLinkedIn {
		t.Action = step.LinkedIn
	} else {
		t.Action = step.Task
	}
	vars := TemplateVars(cur, g.in.Company, g.in.Vars)
	var text string
	switch {
	case step.Template != "":
		if tpl, ok := g.in.Templates[step.Template]; ok {
			_, body, missing := FillTemplate(tpl, vars)
			text, t.Missing = body, missing
		} else {
			text = "no template " + step.Template
		}
	case step.Note != "":
		_, body, missing := FillTemplate(Template{Body: step.Note}, vars)
		text, t.Missing = body, missing
	}
	text = strings.TrimSpace(RenderDraft(Draft{Body: text}))
	if text == "" {
		text = defaultTaskText(step, cur)
	}
	t.Text = text
	return t
}

func defaultTaskText(step *Step, cur PersonView) string {
	first := strings.Fields(cur.Name + " ")
	who := cur.Name
	if len(first) > 0 {
		who = first[0]
	}
	switch step.LinkedIn {
	case LinkedInViewProfile:
		return "Open " + cur.Name + "'s profile and read the recent activity."
	case LinkedInCommentPost:
		return "Comment on a recent post of " + who + " with something of substance."
	case LinkedInConnect:
		return "Send " + cur.Name + " a connection request with a personal note."
	case LinkedInMessage:
		return "Write " + who + " a message."
	case LinkedInInMail:
		return "Write " + who + " an InMail."
	}
	switch step.Task {
	case TaskCall:
		return "Call " + cur.Name + "."
	case TaskMeeting:
		return "Meet " + cur.Name + "."
	}
	return "Task with " + cur.Name + ": " + step.Task
}

// variant is the A/B template a person gets at a step: theirs if chosen,
// else the one fewest people of the playbook got there (the first on a
// tie), recorded on the person.
func (g *grapher) variant(i int, step *Step) string {
	p := &g.st.People[i]
	if v := p.Variants[step.ID]; v != "" {
		return v
	}
	count := map[string]int{}
	for _, d := range g.in.Drafts {
		if d.Playbook == g.pb.ID && d.Step == step.ID && d.Variant != "" && d.CompanyID != g.in.Company.ID {
			count[d.Variant]++
		}
	}
	for _, q := range g.st.People {
		if v := q.Variants[step.ID]; v != "" {
			count[v]++
		}
	}
	best := step.Variants[0]
	for _, v := range step.Variants[1:] {
		if count[v] < count[best] {
			best = v
		}
	}
	if p.Variants == nil {
		p.Variants = map[string]string{}
	}
	p.Variants[step.ID] = best
	return best
}

// email runs an email step for a person: one draft per visit, held until
// it is sent or skipped.
func (g *grapher) email(i, idx int, step *Step, cur PersonView) bool {
	p := g.st.People[i]
	var mine *Draft
	for j := range g.in.Drafts {
		d := &g.in.Drafts[j]
		if d.CompanyID == g.in.Company.ID && d.Step == step.ID && d.Round == g.st.Round && d.PersonID == p.PersonID && d.Visit == p.Visit {
			mine = d
		}
	}
	if mine != nil {
		switch mine.Status {
		case DraftSent:
			sent := dayKey(mine.SentAt)
			if sent == "" {
				sent = g.today
			}
			g.st.People[i].LastSentAt = sent
			return g.next(i, idx, step, sent)
		case DraftSkipped:
			g.log("skip", step.ID, p.PersonID, "the owner skipped the draft")
			return g.next(i, idx, step, g.today)
		case DraftFailed:
			return g.hold(i, "the email to "+cur.Name+" failed: "+mine.Error)
		}
		return g.hold(i, "a draft to "+cur.Name+" waits for approval")
	}
	// Nothing more goes to a person who asked not to be mailed (an
	// opt-out reply, an unsubscribe: the executor marks them declined).
	if contains(g.st.Declined, p.PersonID) {
		g.end(i, PersonDeclined, cur.Name+" asked not to be mailed")
		return false
	}
	// Nothing more can be mailed to an address that bounced.
	if contains(g.st.Bounced, p.PersonID) {
		g.end(i, PersonBounced, "the address of "+cur.Name+" bounced")
		return false
	}
	if strings.TrimSpace(cur.Email) == "" {
		g.log("skip", step.ID, p.PersonID, cur.Name+" has no email address")
		return g.next(i, idx, step, g.today)
	}
	if ok, why := g.schedule(cur); !ok {
		return g.hold(i, why)
	}
	tplID, variant := step.Email, ""
	if len(step.Variants) > 0 {
		variant = g.variant(i, step)
		tplID = variant
	}
	tpl, ok := g.in.Templates[tplID]
	if !ok {
		return g.hold(i, "no template "+tplID)
	}
	subject, body, missing := FillTemplate(tpl, TemplateVars(cur, g.in.Company, g.in.Vars))
	d := Draft{CompanyID: g.in.Company.ID, PersonID: cur.ID, Playbook: g.pb.ID, Step: step.ID, Round: g.st.Round, Visit: p.Visit,
		Variant: variant, Template: tpl.ID, To: cur.Email, Subject: subject, Body: body, Missing: missing,
		Auto: step.Auto && tpl.Approved() && len(missing) == 0, Status: DraftWaiting, ThreadOf: g.threadOf(p, step.Thread)}
	g.res.Drafts = append(g.res.Drafts, d)
	why := "a draft to " + cur.Name + " from " + tpl.ID
	if variant != "" {
		why += " (variant " + variant + ")"
	}
	if d.ThreadOf != "" {
		why += ", in the thread of " + step.Thread
	}
	g.log("draft", step.ID, cur.ID, why)
	return g.hold(i, "a draft to "+cur.Name+" waits for approval")
}

// threadOf is the thread of the person's sent email of an earlier step in
// this round: the reply goes there.
func (g *grapher) threadOf(p SeqPerson, stepID string) string {
	if stepID == "" {
		return ""
	}
	var last Draft
	for _, d := range g.in.Drafts {
		if d.CompanyID == g.in.Company.ID && d.PersonID == p.PersonID && d.Step == stepID && d.Round == g.st.Round &&
			d.Status == DraftSent && d.ThreadID != "" && d.SentAt >= last.SentAt {
			last = d
		}
	}
	return last.ThreadID
}

// MarkTaskDone marks a person's manual step done in a graph sequence (its
// button), so the next Advance moves them on even when no touch is logged.
func MarkTaskDone(st Sequence, personID string) (Sequence, bool) {
	st = cloneSeq(st)
	for i := range st.People {
		p := &st.People[i]
		if p.PersonID == personID && p.Status == PersonActive {
			p.DoneStep, p.DoneVisit = p.Step, p.Visit
			return st, true
		}
	}
	return st, false
}

// GraphSwitch hands a person's place in a graph sequence to the next
// candidate by hand: the person named when they are in the work, else the
// first active one; when the person named is a candidate, they take the
// place at once. The answer is the new state and the person who left the
// work; "" with a message when nothing can switch.
func GraphSwitch(in SeqInput, personID, reason, by string) (Sequence, string, string) {
	g := &grapher{in: in, pb: in.Playbook, today: in.Today, st: cloneSeq(in.State)}
	g.res.PersonWaiting = map[string]string{}
	out := -1
	for i, p := range g.st.People {
		if p.Live() && (p.PersonID == personID || (out < 0 && p.Status == PersonActive)) {
			out = i
			if p.PersonID == personID {
				break
			}
		}
	}
	var newcomer *PersonView
	if personID != "" && (out < 0 || g.st.People[out].PersonID != personID) {
		for _, c := range GraphCandidates(g.pb, g.st, g.in.People, g.in.Company.ID) {
			if c.ID == personID {
				c := c
				newcomer = &c
			}
		}
		if newcomer == nil {
			return g.st, "", "that person cannot join this sequence"
		}
	}
	if out < 0 {
		return g.st, "", "nobody is in the work to switch from"
	}
	gone := g.st.People[out].PersonID
	g.st.People[out].Status, g.st.People[out].Reason = PersonSwitched, "switched by hand: "+reason
	g.st.History = append(g.st.History, SeqEvent{At: g.today, Kind: "switch", Step: g.st.People[out].Step, PersonID: gone,
		Reason: "switched by hand from " + nameOf(g.in.People, gone) + ": " + reason, By: by})
	if g.st.Status == SeqDone || g.st.Status == SeqStopped {
		g.st.Status, g.st.StatusReason = SeqActive, ""
	}
	if newcomer != nil {
		g.st.People = append(g.st.People, SeqPerson{PersonID: newcomer.ID, Status: PersonScheduled, StartAt: g.today})
		g.activate(len(g.st.People) - 1)
		g.st.History[len(g.st.History)-1].By = by
	}
	g.lead()
	return g.st, gone, ""
}

// ---- the A/B report ----

// VariantStat is how one variant of an email step did: people sent to and
// those who replied.
type VariantStat struct {
	Playbook string  `json:"playbook"`
	Step     string  `json:"step"`
	Variant  string  `json:"variant"`
	Sent     int     `json:"sent"`
	Replied  int     `json:"replied"`
	Rate     float64 `json:"rate"`
}

// VariantReport counts, per playbook, step and variant, the drafts sent
// and the replies to them (a reply or a negative one), with the rate.
func VariantReport(drafts []Draft) []VariantStat {
	type key struct{ pb, step, v string }
	m := map[key]*VariantStat{}
	for _, d := range drafts {
		if d.Variant == "" || d.Status != DraftSent {
			continue
		}
		k := key{d.Playbook, d.Step, d.Variant}
		s := m[k]
		if s == nil {
			s = &VariantStat{Playbook: d.Playbook, Step: d.Step, Variant: d.Variant}
			m[k] = s
		}
		s.Sent++
		if d.Reply == ReplyReply || d.Reply == ReplyNegative {
			s.Replied++
		}
	}
	out := make([]VariantStat, 0, len(m))
	for _, s := range m {
		s.Rate = float64(s.Replied) / float64(s.Sent)
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Playbook != b.Playbook {
			return a.Playbook < b.Playbook
		}
		if a.Step != b.Step {
			return a.Step < b.Step
		}
		return a.Variant < b.Variant
	})
	return out
}
