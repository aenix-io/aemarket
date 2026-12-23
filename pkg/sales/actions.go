package sales

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Actions: one prioritised to-do list for today, grouped by kind, each row
// one click to do (the touch it records is named) or to open. A person or a
// company appears once, in the most urgent group it qualifies for; the
// research batch is a group of its own. Design: docs/design/sales.md,
// "Actions".

// The action groups, most urgent first.
const (
	ActionActNow  = "act_now"       // an act-now signal of the last two weeks
	ActionCFP     = "cfp"           // a call for papers closes soon
	ActionPush    = "push"          // create the company's deal in the CRM
	ActionApprove = "approve"       // a sequence's draft waits for approval
	ActionDealDue = "deal_due"      // an activity or a deal's next step is due today or overdue
	ActionStale   = "deal_stale"    // an open deal rots in its stage or is past its expected close
	ActionTask    = "linkedin_task" // a sequence's LinkedIn step, done by hand
	ActionSeqTask = "sequence_task" // a graph sequence's call or other task
	ActionWrite   = "write"         // a reason to write an offer
	ActionConnect = "connect"       // send the connection request
	ActionInvite  = "invite_guest"  // invite on the podcast or into our media
	ActionShare   = "share"         // share the piece made for them
	ActionPing    = "ping"          // they went quiet
	ActionEngage  = "engage"        // like or comment: warming, no public touch for a week
	ActionStart   = "start"         // the first comment: the queue of cold people, then the day's people without a company
	ActionNews    = "news"          // react to company news
	ActionUpdate  = "update"        // today's research batch
)

// engageAfterDays is how long a warming person goes without a public touch
// of ours before a like or a comment is due.
const engageAfterDays = 7

// startPerCompany is how many new people of a company join the start queue
// on one day: the first touch goes to a few people, not to everyone.
const startPerCompany = 3

// ActionItem is one row: who, why in words, and what one click records.
type ActionItem struct {
	PersonID  string     `json:"person_id,omitempty"`
	CompanyID string     `json:"company_id,omitempty"`
	Category  Segment    `json:"category"`
	Owner     string     `json:"owner,omitempty"`
	Reasons   []string   `json:"reasons"`
	Touch     TouchKind  `json:"touch,omitempty"` // what the do-button logs; empty: the row opens instead
	ContentID string     `json:"content_id,omitempty"`
	URL       string     `json:"url,omitempty"` // where to do it: their LinkedIn activity, the piece
	Signal    *SignalRef `json:"signal,omitempty"`
	Warmth    float64    `json:"warmth"`
	Interest  float64    `json:"interest"`
	QuietDays *int       `json:"quiet_days,omitempty"`
	// Research and People say which passes of the update group are due.
	Research bool `json:"research,omitempty"`
	People   bool `json:"people,omitempty"`
	// DraftID is the draft an approve row decides; Sequence the company
	// whose sequence a task row belongs to.
	DraftID  string `json:"draft_id,omitempty"`
	Sequence string `json:"sequence,omitempty"`
	// A graph sequence's manual step: its kind (linkedin or task), the
	// action (connect, call …) and the text ready to paste.
	StepKind string `json:"step_kind,omitempty"`
	Action   string `json:"action,omitempty"`
	Text     string `json:"text,omitempty"`
	// EventID is the event a CFP row is about.
	EventID string `json:"event_id,omitempty"`
	// DealID and ActivityID are the deal and the activity a CRM row is
	// about.
	DealID     string `json:"deal_id,omitempty"`
	ActivityID string `json:"activity_id,omitempty"`
	// Prepared is the row's mark of today (the person's, else the
	// company's); Post the post picked for the row's person.
	Prepared *Prep     `json:"prepared,omitempty"`
	Post     *PostPick `json:"post,omitempty"`
}

// ActionGroup is one kind of action with its rows in order.
type ActionGroup struct {
	Kind  string       `json:"kind"`
	Title string       `json:"title"`
	Items []ActionItem `json:"items"`
	// Note is a line under the group's title, such as Start warming's
	// pool running out.
	Note string `json:"note,omitempty"`
}

var actionTitles = []struct{ kind, title string }{
	{ActionActNow, "Act now"},
	{ActionCFP, "Calls for papers closing"},
	{ActionPush, "Hand over"},
	{ActionApprove, "Approve and send"},
	{ActionDealDue, "Deals: next steps due"},
	{ActionStale, "Deals going stale"},
	{ActionTask, "LinkedIn tasks from sequences"},
	{ActionSeqTask, "Calls and tasks from sequences"},
	{ActionWrite, "Write"},
	{ActionConnect, "Connect"},
	{ActionInvite, "Invite as a guest"},
	{ActionShare, "Share the piece made for them"},
	{ActionPing, "Ping"},
	{ActionEngage, "Like or comment"},
	{ActionStart, "Start warming"},
	{ActionNews, "React to news"},
	{ActionUpdate, "Update data"},
}

// ActivityURL is a LinkedIn profile's activity page ("" without a profile).
func ActivityURL(linkedin string) string {
	l := strings.TrimRight(strings.TrimSpace(linkedin), "/")
	if l == "" {
		return ""
	}
	if !strings.Contains(l, "://") {
		l = "https://" + l
	}
	if strings.Contains(l, "/company/") {
		return l + "/posts/"
	}
	return l + "/recent-activity/all/"
}

// actionBuilder carries one derivation of the list: the view, the
// indexes over it, and who already has a row.
type actionBuilder struct {
	v         View
	now       time.Time
	today     string
	companies map[string]CompanyView
	people    map[string]PersonView
	groups    map[string][]ActionItem
	seen      map[string]bool
	// shownSignals are the signals an act-now row already shows, and
	// shownPeople the people an act-now row is about.
	shownSignals map[string]bool
	shownPeople  map[string]bool
}

// BuildActions derives the to-do list from a derived view.
func BuildActions(v View, now time.Time) []ActionGroup {
	b := &actionBuilder{v: v, now: now, today: now.Format("2006-01-02"), companies: map[string]CompanyView{},
		people: map[string]PersonView{}, groups: map[string][]ActionItem{}, seen: map[string]bool{}, shownSignals: map[string]bool{}, shownPeople: map[string]bool{}}
	for _, c := range v.Companies {
		b.companies[c.ID] = c
	}
	for _, p := range v.People {
		// A snoozed person has no row until the date.
		if !p.SnoozedNow {
			b.people[p.ID] = p
		}
	}
	b.actNow()
	b.cfp()
	b.push()
	b.approve()
	b.dealsDue()
	b.dealsStale()
	b.tasks()
	b.write()
	b.connect()
	b.invite()
	b.share()
	b.ping()
	b.posted()
	b.engage()
	b.start()
	b.news()
	b.update()
	b.attachPrep()
	out := make([]ActionGroup, 0, len(actionTitles))
	for _, g := range actionTitles {
		ag := ActionGroup{Kind: g.kind, Title: g.title, Items: orEmpty(b.groups[g.kind])}
		if g.kind == ActionStart {
			ag.Note = b.startNote()
		}
		out = append(out, ag)
	}
	return out
}

func (b *actionBuilder) add(kind, key string, it ActionItem) {
	if b.seen[key] {
		return
	}
	b.seen[key] = true
	b.groups[kind] = append(b.groups[kind], it)
}

func (b *actionBuilder) parked(p PersonView) bool {
	c, ok := b.companies[p.CompanyID]
	return ok && c.Parked
}

func (b *actionBuilder) personItem(p PersonView, touch TouchKind, reasons ...string) ActionItem {
	owner := p.Owner
	if owner == "" {
		owner = b.companies[p.CompanyID].Owner
	}
	return ActionItem{PersonID: p.ID, CompanyID: p.CompanyID, Category: p.Category, Owner: owner, Reasons: orEmpty(reasons),
		Touch: touch, URL: ActivityURL(p.LinkedIn), Warmth: p.Warmth, Interest: p.Interest, QuietDays: p.QuietDays}
}

func companyItem(c CompanyView, touch TouchKind, reasons ...string) ActionItem {
	return ActionItem{CompanyID: c.ID, Category: c.Segment, Owner: c.Owner, Reasons: orEmpty(reasons), Touch: touch,
		URL: ActivityURL(c.LinkedIn), Warmth: c.Warmth, Interest: c.Interest, QuietDays: c.QuietDays}
}

// sortedPeople is the view's people in an order.
func (b *actionBuilder) sortedPeople(less func(a, c PersonView) bool) []PersonView {
	out := make([]PersonView, 0, len(b.people))
	for _, p := range b.v.People {
		if _, ok := b.people[p.ID]; ok {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

// push: companies ready for Pipedrive, by name.
func (b *actionBuilder) push() {
	for _, c := range sortedCompanies(b.v.Companies, func(a, c CompanyView) bool { return lessName(a.Name, c.Name) }) {
		if !c.CanPush || c.Parked {
			continue
		}
		var who []string
		for _, p := range b.v.People {
			if p.CompanyID == c.ID && p.Stage == StageCommercial {
				who = append(who, p.Name)
			}
		}
		b.add(ActionPush, "c:"+c.ID, companyItem(c, "", "A commercial answer from "+strings.Join(who, ", ")))
	}
	// The people without a company of ours (industry, science) hand over
	// on their own, so a commercial answer never drops out of the queue.
	var commercial []PersonView
	for _, p := range b.v.People {
		if _, ours := b.companies[p.CompanyID]; p.Stage == StageCommercial && !ours {
			commercial = append(commercial, p)
		}
	}
	for _, p := range sortedPeople(commercial) {
		if _, ok, _ := b.v.PersonCanHandOver(p.ID); ok {
			b.add(ActionPush, "p:"+p.ID, b.personItem(p, "", "A commercial answer: create the deal"))
		}
	}
}

// PersonCanHandOver reports whether "Create deal" may open a deal for a
// person on their own: a commercial answer, a category that makes deals,
// no company of ours to hand over instead, and no open or won deal of
// theirs in the CRM yet; else why not.
func (v View) PersonCanHandOver(personID string) (PersonView, bool, string) {
	var p PersonView
	for _, x := range v.People {
		if x.ID == personID {
			p = x
		}
	}
	switch {
	case p.ID == "":
		return p, false, "No such person"
	case p.Alumni:
		return p, false, p.Name + " has left; hand over the company they moved to"
	case p.Stage != StageCommercial:
		return p, false, "Only after a commercial answer: a meeting booked or a price asked"
	case !p.Category.Deals():
		return p, false, "Foundations and communities are relationships, not deals"
	}
	for _, c := range v.Companies {
		if c.ID == p.CompanyID {
			return p, false, "Hand over " + c.Name + ", the company " + p.Name + " works at"
		}
	}
	for _, d := range v.CRM.Deals {
		if d.Status != DealLost && !d.Proposal && (d.PrimaryPersonID == p.ID || containsString(d.PersonIDs, p.ID)) {
			return p, false, p.Name + " already has the deal " + d.Title
		}
	}
	return p, true, ""
}

// approve: the sequences' drafts waiting for the owner, oldest first.
func (b *actionBuilder) approve() {
	drafts := append([]Draft(nil), b.v.Drafts...)
	sort.SliceStable(drafts, func(i, j int) bool { return drafts[i].ID < drafts[j].ID })
	for _, d := range drafts {
		p, ok := b.people[d.PersonID]
		if d.Status != DraftWaiting || !ok {
			continue
		}
		reasons := []string{"“" + d.Subject + "” to " + d.To}
		if d.Auto {
			reasons = append(reasons, "edited or personal: needs your approval")
		}
		if len(d.Missing) > 0 {
			reasons = append(reasons, "fill in: "+strings.Join(d.Missing, ", "))
		}
		it := b.personItem(p, "", reasons...)
		it.DraftID, it.Sequence, it.URL = d.ID, d.CompanyID, ""
		b.add(ActionApprove, "p:"+p.ID, it)
	}
}

// tasks: the sequences' LinkedIn steps, by company name.
func (b *actionBuilder) tasks() {
	seqs := append([]SequenceView(nil), b.v.Sequences...)
	sort.SliceStable(seqs, func(i, j int) bool {
		return lessName(b.companies[seqs[i].CompanyID].Name, b.companies[seqs[j].CompanyID].Name)
	})
	for _, s := range seqs {
		for _, t := range s.Tasks {
			p, ok := b.people[t.PersonID]
			if !ok {
				continue
			}
			reasons := []string{t.Label, s.PlaybookName}
			if len(t.Missing) > 0 {
				reasons = append(reasons, "fill in: "+strings.Join(t.Missing, ", "))
			}
			it := b.personItem(p, t.Touch, reasons...)
			it.Sequence, it.StepKind, it.Action, it.Text = s.CompanyID, t.Kind, t.Action, t.Text
			kind := ActionTask
			if t.Kind == StepTask {
				kind = ActionSeqTask
			}
			b.add(kind, "p:"+p.ID, it)
		}
		p, ok := b.people[s.PersonID]
		if s.Task == "" || !ok {
			continue
		}
		it := b.personItem(p, s.TaskTouch, s.Task, s.PlaybookName)
		it.Sequence = s.CompanyID
		b.add(ActionTask, "p:"+p.ID, it)
	}
}

// write: the most reasons first, then the loudest.
func (b *actionBuilder) write() {
	for _, p := range b.sortedPeople(func(a, c PersonView) bool {
		if len(a.OfferReasons) != len(c.OfferReasons) {
			return len(a.OfferReasons) > len(c.OfferReasons)
		}
		if a.Interest != c.Interest {
			return a.Interest > c.Interest
		}
		return lessName(a.Name, c.Name)
	}) {
		if hasCode(p.Attention, AttentionWrite) {
			b.add(ActionWrite, "p:"+p.ID, b.personItem(p, TouchOffer, p.OfferReasons...))
		}
	}
}

// connect: the most reactions first, as today's list.
func (b *actionBuilder) connect() {
	for _, id := range b.v.Today.Ready {
		p, ok := b.people[id]
		if ok && !b.parked(p) {
			b.add(ActionConnect, "p:"+p.ID, b.personItem(p, TouchConnectSent,
				fmt.Sprintf("%s of ours, %s of theirs", plural(p.OurTouches, "public touch", "public touches"), plural(p.TheirReactions, "reaction", "reactions"))))
		}
	}
}

// invite: the longest connected first.
func (b *actionBuilder) invite() {
	for _, p := range b.sortedPeople(func(a, c PersonView) bool {
		if a.ConnectedAt != c.ConnectedAt {
			return a.ConnectedAt < c.ConnectedAt
		}
		return lessName(a.Name, c.Name)
	}) {
		if hasCode(p.Attention, AttentionInviteGuest) {
			b.add(ActionInvite, "p:"+p.ID, b.personItem(p, TouchPodcastInvite, "Connected on "+p.ConnectedAt+", never invited"))
		}
	}
}

// share: a published piece made for a person and not shared with them, the
// newest piece first.
func (b *actionBuilder) share() {
	shared := map[string]bool{}
	for _, t := range b.v.Touches {
		if t.Kind == TouchContentShared && t.ContentID != "" {
			shared[t.ContentID+"|"+t.PersonID] = true
		}
	}
	pieces := append([]Content(nil), b.v.Content...)
	sort.SliceStable(pieces, func(i, j int) bool { return pieces[i].PublishedAt > pieces[j].PublishedAt })
	for _, c := range pieces {
		k := dayKey(c.PublishedAt)
		if k == "" || k > b.today {
			continue
		}
		for _, pid := range c.PersonIDs {
			p, ok := b.people[pid]
			if !ok || b.parked(p) || shared[c.ID+"|"+pid] {
				continue
			}
			it := b.personItem(p, TouchContentShared, fmt.Sprintf("“%s” was made for them and is not shared with them yet", c.Title))
			it.ContentID, it.URL = c.ID, c.URL
			b.add(ActionShare, "p:"+p.ID, it)
		}
	}
}

// ping: the quietest first, as today's list; a comment before the
// connection, a message after it.
func (b *actionBuilder) ping() {
	for _, id := range b.v.Today.Quiet {
		p, ok := b.people[id]
		if !ok {
			continue
		}
		touch := TouchCommentPost
		if p.Stage.Rank() >= StageConnected.Rank() {
			touch = TouchMessage
		}
		b.add(ActionPing, "p:"+p.ID, b.personItem(p, touch, fmt.Sprintf("Quiet for %d days", derefInt(p.QuietDays))))
	}
}

// posted: a person with a post picked to comment on keeps a row until the
// comment is logged (logging it clears the post), whether or not today's
// batch still lists them: a cold person in Start warming, anyone else in
// Engage, the oldest pick first. The other groups come first, so a person
// already listed there keeps that row, which carries the post too.
func (b *actionBuilder) posted() {
	var ps []PersonView
	for _, p := range b.people {
		if p.Post != nil && !p.Alumni && !b.parked(p) && !b.shownPeople[p.ID] && !b.seen["p:"+p.ID] {
			ps = append(ps, p)
		}
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Post.At != ps[j].Post.At {
			return ps[i].Post.At < ps[j].Post.At
		}
		return lessName(ps[i].Name, ps[j].Name)
	})
	for _, p := range ps {
		kind, why := ActionEngage, "Comment on the post picked for them"
		if p.Stage == StageCold {
			kind, why = ActionStart, "First touch: comment on the post picked for them"
		}
		b.add(kind, "p:"+p.ID, b.personItem(p, TouchCommentPost, why))
	}
}

// engage: warming, no public touch of ours for a week; the loudest first.
func (b *actionBuilder) engage() {
	cutoff := addDays(b.now, -engageAfterDays)
	for _, p := range b.sortedPeople(func(a, c PersonView) bool {
		if a.Interest != c.Interest {
			return a.Interest > c.Interest
		}
		return lessName(a.Name, c.Name)
	}) {
		if p.Stage != StageWarming || b.parked(p) || p.LastPublicAt > cutoff {
			continue
		}
		why := "Comment on their latest post"
		if p.LastPublicAt != "" {
			why += fmt.Sprintf(" — our last public touch was %d days ago", daysBetween(mustDayOf(p.LastPublicAt), b.now))
		}
		b.add(ActionEngage, "p:"+p.ID, b.personItem(p, TouchCommentPost, why))
	}
}

// startRoles is the order the start group picks a company's people in: the
// buying centre's deciders first; any other role after them.
var startRoles = []Role{RoleDecisionMaker, RoleChampion, RoleTechnical, RoleInfluencer}

func startRoleRank(r Role) int {
	for i, x := range startRoles {
		if r == x {
			return i
		}
	}
	return len(startRoles)
}

// tierRank orders the watch tiers, the closest first; no tier last.
func tierRank(t int) int {
	if t <= 0 {
		return 1 << 30
	}
	return t
}

// StartPick is the order the start group picks a company's people in: by
// role (decision maker, champion, technical, influencer, then the rest),
// then by tier when set, then the most senior, then by name. Pure.
func StartPick(people []PersonView) []PersonView {
	out := append([]PersonView(nil), people...)
	sort.SliceStable(out, func(i, j int) bool { return startPickLess(out[i], out[j]) })
	return out
}

// start: the first touch. The queue of company people (Today.Start): those
// who entered it on earlier days and are still not worked, the oldest
// first, then the day's new ones; then the day's people without a company
// (Today.People). A person with a post picked is listed by posted, before.
func (b *actionBuilder) start() {
	for _, id := range b.v.Today.Start {
		p, ok := b.people[id]
		if !ok || b.parked(p) || b.shownPeople[id] {
			continue
		}
		why := "First touch: comment on a recent post"
		if k := dayKey(p.StartQueued); k != "" && k < b.today {
			why += " — waiting since " + k
		}
		b.add(ActionStart, "p:"+p.ID, b.personItem(p, TouchCommentPost, why))
	}
	// Then the day's people without a company.
	for _, id := range b.v.Today.People {
		p, ok := b.people[id]
		if !ok || b.shownPeople[id] {
			continue
		}
		b.add(ActionStart, "p:"+p.ID, b.personItem(p, TouchCommentPost, "First touch: comment on a recent post"))
	}
}

// startNote says, under Start warming, when the cold people never queued
// are fewer than a day's new ones: the pool is running out.
func (b *actionBuilder) startNote() string {
	t, per := b.v.Today, b.v.Settings.Normalized().WarmPerDay
	if t.StartLeft >= per {
		return ""
	}
	if t.StartLeft == 0 {
		return "No cold people left to start warming in the Dream 100 and integrator companies"
	}
	return fmt.Sprintf("%s left to start warming across %s", plural(t.StartLeft, "person", "people"), plural(t.StartLeftCompanies, "company", "companies"))
}

// news: companies with news nobody acted on, the newest news first.
func (b *actionBuilder) news() {
	type row struct {
		c CompanyView
		s Signal
	}
	var rows []row
	for _, c := range b.v.Companies {
		if !hasCode(c.Attention, AttentionNews) {
			continue
		}
		var best *Signal
		for i, s := range b.v.Signals {
			if s.CompanyID == c.ID && s.Relevance >= 2 && (best == nil || dayKey(s.At) > dayKey(best.At)) {
				best = &b.v.Signals[i].Signal
			}
		}
		// News already among the act-now rows is not listed twice.
		if best != nil && !b.shownSignals[best.ID] {
			rows = append(rows, row{c, *best})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].s.At != rows[j].s.At {
			return rows[i].s.At > rows[j].s.At
		}
		return lessName(rows[i].c.Name, rows[j].c.Name)
	})
	for _, n := range rows {
		it := companyItem(n.c, TouchCommentCompanyPost, n.s.Title)
		it.Signal = &SignalRef{ID: n.s.ID, At: dayKey(n.s.At), Title: n.s.Title}
		if n.s.URL != "" {
			it.URL = n.s.URL
		}
		b.add(ActionNews, "c:"+n.c.ID, it)
	}
}

// update: today's batch, the passes not yet made today.
func (b *actionBuilder) update() {
	for _, id := range b.v.Today.Batch {
		c := b.companies[id]
		research := dayKey(c.ResearchedAt) != b.today && passDue(c.ResearchedAt, b.v.Settings, b.now)
		ppl := dayKey(c.PeopleCheckedAt) != b.today && passDue(c.PeopleCheckedAt, b.v.Settings, b.now)
		if !research && !ppl {
			continue
		}
		var why []string
		if research {
			why = append(why, "Research due (the agent's)")
		}
		if ppl {
			why = append(why, "People pass due (ours, on LinkedIn)")
		}
		it := companyItem(c, "", why...)
		it.Research, it.People = research, ppl
		b.groups[ActionUpdate] = append(b.groups[ActionUpdate], it)
	}
}

// sortedPeople are the people by name.
func sortedPeople(ps []PersonView) []PersonView {
	out := append([]PersonView(nil), ps...)
	sort.SliceStable(out, func(i, j int) bool { return lessName(out[i].Name, out[j].Name) })
	return out
}

func sortedCompanies(cs []CompanyView, less func(a, b CompanyView) bool) []CompanyView {
	out := append([]CompanyView(nil), cs...)
	sort.SliceStable(out, func(i, j int) bool { return less(out[i], out[j]) })
	return out
}

func hasCode(list []string, code string) bool {
	for _, x := range list {
		if x == code {
			return true
		}
	}
	return false
}

func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

func mustDayOf(s string) time.Time {
	t, _ := Day(s)
	return t
}
