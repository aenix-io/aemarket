package sales

import (
	"math"
	"sort"
	"strings"
	"time"
)

// The second set of dashboard blocks (docs/design/dashboards-v2.md): what a
// founder who sells asks every day or week, built from the records a CRM
// imported from Pipedrive really has. They lean on dates and links that are
// always present (when a deal was created, moved, won or lost; what was done,
// written or noted on it) rather than on the amount, probability and close
// date most deals lack.
//
// What is a snapshot and what follows the period:
//   - Contact, Aging, Gaps, Accounts, Breakdown and Funnel are as of now;
//   - Movement counts what happened within the period, and its weeks, like
//     Work and Inbound, are the dashTrendWeeks weeks that end with the
//     period's last day, so a short period still shows its trend.
//
// The filters select deals as everywhere else; Work follows the owner
// filter and the deals' filters for items linked to a deal; Funnel reads the
// outreach segments and follows no filter.

// dashTrendWeeks is how many weeks the trend charts cover: a quarter.
const dashTrendWeeks = 13

// The contact buckets: days since the last activity on an open deal.
const (
	ContactWeek    = "week"    // within 7 days
	ContactMonth   = "month"   // 8–30 days
	ContactQuarter = "quarter" // 31–90 days
	ContactOlder   = "older"   // more than 90 days
	ContactNever   = "never"   // nothing recorded
)

// ContactBuckets are the contact buckets in display order.
var ContactBuckets = []string{ContactWeek, ContactMonth, ContactQuarter, ContactOlder, ContactNever}

// AgeBuckets are the days-in-stage buckets of the aging block.
var AgeBuckets = []string{"0-14", "15-30", "31-90", "90+"}

// stuckDays is how long an open deal may stand in one stage before the
// aging block calls it stuck, when the stage sets no rotting days.
const stuckDays = 90

// coldDays is how long an open deal may go without activity before it
// counts as going cold.
const coldDays = 30

// DashMoveList is one kind of movement within the period.
type DashMoveList struct {
	Count   int      `json:"count"`
	Amount  float64  `json:"amount"`
	DealIDs []string `json:"deal_ids"`
}

// DashMoveWeek is the movement of one week.
type DashMoveWeek struct {
	Week      string   `json:"week"`
	WeekStart string   `json:"week_start"`
	Created   int      `json:"created"`
	Advanced  int      `json:"advanced"`
	Slipped   int      `json:"slipped"`
	Won       int      `json:"won"`
	Lost      int      `json:"lost"`
	DealIDs   []string `json:"deal_ids"`
}

// DashMovement is how the pipeline moved: deals and leads created, deals
// that ended the period on a later stage of their pipeline than they began it
// (advanced) or an earlier one (slipped), won and lost; and the same per week.
type DashMovement struct {
	Created  DashMoveList   `json:"created"`
	Advanced DashMoveList   `json:"advanced"`
	Slipped  DashMoveList   `json:"slipped"`
	Won      DashMoveList   `json:"won"`
	Lost     DashMoveList   `json:"lost"`
	Weeks    []DashMoveWeek `json:"weeks"`
}

// DashContactDeal is an open deal with its last activity.
type DashContactDeal struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Owner      string  `json:"owner,omitempty"`
	Pipeline   string  `json:"pipeline,omitempty"`
	Stage      string  `json:"stage,omitempty"`
	StageRank  float64 `json:"stage_rank"` // the stage's place in its pipeline, 0..1
	Amount     float64 `json:"amount"`
	Last       string  `json:"last,omitempty"`      // the day of the last activity
	LastKind   string  `json:"last_kind,omitempty"` // call, meeting, task, email, note, touch
	Days       *int    `json:"days"`                // days since it; null when there is none
	NoNextStep bool    `json:"no_next_step,omitempty"`
}

// DashContactBucket is the open deals whose last activity falls in one
// bucket.
type DashContactBucket struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	Amount  float64  `json:"amount"`
	DealIDs []string `json:"deal_ids"`
}

// DashContact is the open deals by the days since anything was done,
// written or noted on them or their company, and the deals going cold (no
// activity for more than coldDays, or none at all), the furthest stage first.
type DashContact struct {
	Buckets []DashContactBucket `json:"buckets"`
	Cold    []DashContactDeal   `json:"cold"`
	// Plan is the open deals without a next step, the furthest stage first,
	// for the one-click planning list.
	Plan []DashContactDeal `json:"plan"`
}

// DashAgeBucket is the open deals of a stage that have stood in it for a
// number of days.
type DashAgeBucket struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	DealIDs []string `json:"deal_ids"`
}

// DashAgingStage is one open stage: its deals, the median days they have
// stood in it, the buckets of those days, and the stuck ones (longer than
// the stage's rotting days, or stuckDays when it sets none).
type DashAgingStage struct {
	StageID    string          `json:"stage_id"`
	Name       string          `json:"name"`
	Count      int             `json:"count"`
	Amount     float64         `json:"amount"`
	MedianDays *float64        `json:"median_days"`
	Buckets    []DashAgeBucket `json:"buckets"`
	Stuck      int             `json:"stuck"`
	StuckIDs   []string        `json:"stuck_ids"`
	Limit      int             `json:"limit"` // the days after which a deal is stuck here
}

// DashAging is the open deals of one pipeline by how long they have stood
// in their stage.
type DashAging struct {
	PipelineID string           `json:"pipeline_id"`
	Name       string           `json:"name"`
	Count      int              `json:"count"`
	Stuck      int              `json:"stuck"`
	Stages     []DashAgingStage `json:"stages"`
}

// DashWorkWeek is what was done in one week: activities done by kind, mail
// messages sent and received, notes written, outreach touches and replies,
// and the deals any of it was on.
type DashWorkWeek struct {
	Week          string   `json:"week"`
	WeekStart     string   `json:"week_start"`
	Calls         int      `json:"calls"`
	Meetings      int      `json:"meetings"`
	Tasks         int      `json:"tasks"`
	EmailsSent    int      `json:"emails_sent"`
	EmailsIn      int      `json:"emails_in"`
	Notes         int      `json:"notes"`
	Touches       int      `json:"touches"`
	Replies       int      `json:"replies"`
	DealIDs       []string `json:"deal_ids"`
	ActivityCount int      `json:"activity_count"`
}

// DashFunnelStep is one step of an outreach segment's way to revenue: the
// companies that reached it, and for the deal steps the deals.
type DashFunnelStep struct {
	Key        string   `json:"key"`
	Count      int      `json:"count"`
	CompanyIDs []string `json:"company_ids"`
	DealIDs    []string `json:"deal_ids"`
}

// DashFunnel is one outreach segment from the list to won deals: companies
// in work, researched, with a person engaged, connected, in conversation,
// commercial, with an open deal, with a won deal; the people waiting in
// Start warming; and the touches and replies of the period.
type DashFunnel struct {
	Segment Segment          `json:"segment"`
	Steps   []DashFunnelStep `json:"steps"`
	Queued  int              `json:"queued"`
	Touches int              `json:"touches"`
	Replies int              `json:"replies"`
}

// DashGap is one field missing on open deals, which a block needs to show
// anything: Count of Total open deals lack it.
type DashGap struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	Total   int      `json:"total"`
	Amount  float64  `json:"amount"`
	DealIDs []string `json:"deal_ids"`
}

// DashAccount is a company with open deals: their number and value, the
// furthest stage, the last activity and how much happened in the last 30
// days.
type DashAccount struct {
	CompanyID string   `json:"company_id"`
	Name      string   `json:"name"`
	Segment   Segment  `json:"segment"`
	Open      int      `json:"open"`
	Amount    float64  `json:"amount"`
	Stage     string   `json:"stage,omitempty"`
	StageRank float64  `json:"stage_rank"`
	Last      string   `json:"last,omitempty"`
	Days      *int     `json:"days"`
	Recent    int      `json:"recent"` // activities, messages, notes and touches in 30 days
	DealIDs   []string `json:"deal_ids"`
}

// DashBreakRow is the open pipeline of one value of a breakdown.
type DashBreakRow struct {
	Key     string   `json:"key"`
	Count   int      `json:"count"`
	Amount  float64  `json:"amount"`
	DealIDs []string `json:"deal_ids"`
}

// DashBreakdown is the open pipeline by source, region and segment.
type DashBreakdown struct {
	BySource  []DashBreakRow `json:"by_source"`
	ByRegion  []DashBreakRow `json:"by_region"`
	BySegment []DashBreakRow `json:"by_segment"`
}

// DashInboundWeek is the deals and leads created in one week, by source.
type DashInboundWeek struct {
	Week      string         `json:"week"`
	WeekStart string         `json:"week_start"`
	Total     int            `json:"total"`
	Leads     int            `json:"leads"`
	BySource  map[string]int `json:"by_source"`
	DealIDs   []string       `json:"deal_ids"`
}

// trendWeek is one week of the trend window, [start, end).
type trendWeek struct {
	week, startDay string
	start, end     time.Time
}

// trendWeeks is the dashTrendWeeks weeks ending with the one the period's
// last day falls in, oldest first.
func (b *dashBuilder) trendWeeks() []trendWeek {
	last := b.end.AddDate(0, 0, -1)
	_, s := b.week(last)
	lastStart, _ := b.day(s)
	out := make([]trendWeek, 0, dashTrendWeeks)
	for i := dashTrendWeeks - 1; i >= 0; i-- {
		st := lastStart.AddDate(0, 0, -7*i)
		w, sd := b.week(st)
		out = append(out, trendWeek{week: w, startDay: sd, start: st, end: st.AddDate(0, 0, 7)})
	}
	return out
}

// addMove adds a deal to a movement list.
func (l *DashMoveList) add(x dashDeal) {
	l.Count++
	l.Amount += x.amount
	l.DealIDs = append(l.DealIDs, x.d.ID)
}

func newMoveList() DashMoveList { return DashMoveList{DealIDs: []string{}} }

// stageMove says whether a deal ended [from, end) on a later stage of its
// pipeline than it began it (+1), an earlier one (-1), or neither (0). The
// stage it began with is the last entry before from, else its first entry;
// a move to a won or lost stage, or to another pipeline, is no step: the
// close counts as won or lost.
func (b *dashBuilder) stageMove(x dashDeal, from, end time.Time) int {
	h := x.d.StageHistory
	if len(h) < 2 {
		return 0
	}
	before, last := -1, -1
	for k, e := range h {
		t, ok := b.moment(e.At)
		if !ok {
			continue
		}
		if t.Before(from) {
			before = k
		} else if t.Before(end) {
			last = k
		}
	}
	if last < 0 {
		return 0
	}
	if before < 0 {
		before = 0
	}
	if before == last {
		return 0
	}
	pa, pb := h[before].PipelineID, h[last].PipelineID
	if pa == "" {
		pa = x.d.PipelineID
	}
	if pb == "" {
		pb = x.d.PipelineID
	}
	if pa != pb {
		return 0
	}
	p, ok := b.ds.CRM.Config.Pipeline(pa)
	if !ok {
		return 0
	}
	sa, ia, oka := p.Stage(h[before].StageID)
	sb, ib, okb := p.Stage(h[last].StageID)
	if !oka || !okb || !sa.IsKind(StageOpen) || !sb.IsKind(StageOpen) {
		return 0
	}
	switch {
	case ib > ia:
		return 1
	case ib < ia:
		return -1
	}
	return 0
}

// movement counts what happened to the selected deals within the period and
// in each trend week.
func (b *dashBuilder) movement() DashMovement {
	m := DashMovement{Created: newMoveList(), Advanced: newMoveList(), Slipped: newMoveList(), Won: newMoveList(),
		Lost: newMoveList(), Weeks: []DashMoveWeek{}}
	for _, x := range b.deals {
		if b.inPeriod(x.created, x.createdOK) {
			m.Created.add(x)
		}
		if x.d.Status == DealWon && b.inPeriod(x.won, x.wonOK) {
			m.Won.add(x)
		}
		if x.d.Status == DealLost && b.inPeriod(x.lost, x.lostOK) {
			m.Lost.add(x)
		}
		switch b.stageMove(x, b.from, b.end) {
		case 1:
			m.Advanced.add(x)
		case -1:
			m.Slipped.add(x)
		}
	}
	for _, w := range b.trendWeeks() {
		mw := DashMoveWeek{Week: w.week, WeekStart: w.startDay, DealIDs: []string{}}
		for _, x := range b.deals {
			hit := false
			if within(x.created, x.createdOK, w.start, w.end) {
				mw.Created++
				hit = true
			}
			if x.d.Status == DealWon && within(x.won, x.wonOK, w.start, w.end) {
				mw.Won++
				hit = true
			}
			if x.d.Status == DealLost && within(x.lost, x.lostOK, w.start, w.end) {
				mw.Lost++
				hit = true
			}
			switch b.stageMove(x, w.start, w.end) {
			case 1:
				mw.Advanced++
				hit = true
			case -1:
				mw.Slipped++
				hit = true
			}
			if hit {
				mw.DealIDs = append(mw.DealIDs, x.d.ID)
			}
		}
		m.Weeks = append(m.Weeks, mw)
	}
	return m
}

// lastSeen is the latest activity on a record and what it was.
type lastSeen struct {
	at   time.Time
	kind string
}

func (l *lastSeen) see(t time.Time, kind string) {
	if t.After(l.at) {
		l.at, l.kind = t, kind
	}
}

// contactIndex is, per deal and per company, the latest activity and how
// many happened since a day: done activities, mail threads, notes and
// touches.
type contactIndex struct {
	deal, company map[string]*lastSeen
	recent        map[string]int // company → items since recentFrom
	recentDeal    map[string]int
}

func (b *dashBuilder) contacts() contactIndex {
	ix := contactIndex{deal: map[string]*lastSeen{}, company: map[string]*lastSeen{}, recent: map[string]int{},
		recentDeal: map[string]int{}}
	recentFrom := b.today.AddDate(0, 0, -30)
	note := func(dealID, companyID string, t time.Time, kind string) {
		if t.After(b.now) {
			return
		}
		if dealID != "" {
			if ix.deal[dealID] == nil {
				ix.deal[dealID] = &lastSeen{}
			}
			ix.deal[dealID].see(t, kind)
			if !t.Before(recentFrom) {
				ix.recentDeal[dealID]++
			}
		}
		if companyID != "" {
			if ix.company[companyID] == nil {
				ix.company[companyID] = &lastSeen{}
			}
			ix.company[companyID].see(t, kind)
			if !t.Before(recentFrom) {
				ix.recent[companyID]++
			}
		}
	}
	for _, a := range b.ds.CRM.Activities {
		if !a.Done {
			continue
		}
		t, ok := b.moment(a.DoneAt)
		if !ok {
			t, ok = b.day(a.Due)
		}
		if ok {
			note(a.DealID, a.CompanyID, t, activityWord(a.Kind))
		}
	}
	for _, th := range b.ds.CRM.Mail {
		if t, ok := b.moment(th.At); ok {
			note(th.DealID, th.CompanyID, t, "email")
		}
	}
	for _, n := range b.ds.CRM.Notes {
		if t, ok := b.moment(n.At); ok {
			note(n.DealID, n.CompanyID, t, "note")
		}
	}
	for _, t := range b.ds.Touches {
		if at, ok := b.moment(t.At); ok {
			note("", t.CompanyID, at, "touch")
		}
	}
	return ix
}

// activityWord is the kind of an activity as the contact block names it.
func activityWord(k ActivityKind) string {
	switch k {
	case ActivityCall:
		return "call"
	case ActivityMeeting, ActivityLunch:
		return "meeting"
	case ActivityEmail:
		return "email"
	}
	return "task"
}

// lastOf is a deal's last activity: on it, or on its company.
func (ix contactIndex) lastOf(d Deal) lastSeen {
	var l lastSeen
	if s := ix.deal[d.ID]; s != nil {
		l.see(s.at, s.kind)
	}
	if s := ix.company[d.CompanyID]; s != nil && d.CompanyID != "" {
		l.see(s.at, s.kind)
	}
	return l
}

// stageRank is a stage's place among its pipeline's open stages, 0..1.
func stageRank(x dashDeal) float64 {
	if !x.stageOK || !x.pipelineOK {
		return 0
	}
	n, at := 0, -1
	for _, s := range x.pipeline.Stages {
		if !s.IsKind(StageOpen) {
			continue
		}
		if s.ID == x.stage.ID {
			at = n
		}
		n++
	}
	if at < 0 || n <= 1 {
		return 0
	}
	return float64(at) / float64(n-1)
}

// plannedDeals is the deals with an open activity: they have a next step.
func (b *dashBuilder) plannedDeals() map[string]bool {
	planned := map[string]bool{}
	for _, a := range b.ds.CRM.Activities {
		if !a.Done && a.DealID != "" {
			planned[a.DealID] = true
		}
	}
	return planned
}

func (b *dashBuilder) contactDeal(x dashDeal, l lastSeen, planned map[string]bool) DashContactDeal {
	cd := DashContactDeal{ID: x.d.ID, Title: x.d.Title, Owner: x.d.Owner, Amount: x.amount, StageRank: stageRank(x),
		NoNextStep: x.d.NextStep == "" && !planned[x.d.ID]}
	if x.pipelineOK {
		cd.Pipeline = x.pipeline.Name
	}
	if x.stageOK {
		cd.Stage = x.stage.Name
	}
	if !l.at.IsZero() {
		d := calendarDays(dayOf(l.at.In(b.loc)), b.today)
		cd.Days, cd.Last, cd.LastKind = &d, l.at.In(b.loc).Format(pdDayLayout), l.kind
	}
	return cd
}

// byStageThenDays puts the furthest stage first, then the largest value,
// then the longest silence, then the id.
func byStageThenDays(xs []DashContactDeal) {
	sort.SliceStable(xs, func(i, j int) bool {
		a, c := xs[i], xs[j]
		if a.StageRank != c.StageRank {
			return a.StageRank > c.StageRank
		}
		if a.Amount != c.Amount {
			return a.Amount > c.Amount
		}
		da, dc := math.MaxInt32, math.MaxInt32
		if a.Days != nil {
			da = *a.Days
		}
		if c.Days != nil {
			dc = *c.Days
		}
		if da != dc {
			return da > dc
		}
		return a.ID < c.ID
	})
}

// contact is the open deals by the days since their last activity.
func (b *dashBuilder) contact(ix contactIndex) DashContact {
	out := DashContact{Buckets: make([]DashContactBucket, len(ContactBuckets)), Cold: []DashContactDeal{}, Plan: []DashContactDeal{}}
	at := map[string]int{}
	for i, k := range ContactBuckets {
		out.Buckets[i] = DashContactBucket{Key: k, DealIDs: []string{}}
		at[k] = i
	}
	planned := b.plannedDeals()
	for _, x := range b.deals {
		if x.d.Status != DealOpen {
			continue
		}
		cd := b.contactDeal(x, ix.lastOf(x.d), planned)
		k := ContactNever
		if cd.Days != nil {
			switch d := *cd.Days; {
			case d <= 7:
				k = ContactWeek
			case d <= 30:
				k = ContactMonth
			case d <= 90:
				k = ContactQuarter
			default:
				k = ContactOlder
			}
		}
		bk := &out.Buckets[at[k]]
		bk.Count++
		bk.Amount += x.amount
		bk.DealIDs = append(bk.DealIDs, x.d.ID)
		if cd.Days == nil || *cd.Days > coldDays {
			out.Cold = append(out.Cold, cd)
		}
		if cd.NoNextStep {
			out.Plan = append(out.Plan, cd)
		}
	}
	byStageThenDays(out.Cold)
	byStageThenDays(out.Plan)
	return out
}

// aging is the open deals per pipeline and stage by the days they have stood
// in it.
func (b *dashBuilder) aging() []DashAging {
	out := []DashAging{}
	for _, p := range b.orderedPipelines() {
		da := DashAging{PipelineID: p.ID, Name: p.Name, Stages: []DashAgingStage{}}
		at := map[string]int{}
		daysOf := map[string][]float64{}
		for _, s := range p.Stages {
			if !s.IsKind(StageOpen) {
				continue
			}
			limit := s.RottingDays
			if limit <= 0 {
				limit = stuckDays
			}
			st := DashAgingStage{StageID: s.ID, Name: s.Name, Buckets: make([]DashAgeBucket, len(AgeBuckets)), StuckIDs: []string{}, Limit: limit}
			for i, k := range AgeBuckets {
				st.Buckets[i] = DashAgeBucket{Key: k, DealIDs: []string{}}
			}
			at[s.ID] = len(da.Stages)
			da.Stages = append(da.Stages, st)
		}
		for _, x := range b.deals {
			if x.d.Status != DealOpen || x.d.PipelineID != p.ID || !x.lastStageOK {
				continue
			}
			i, ok := at[x.d.StageID]
			if !ok {
				continue
			}
			st := &da.Stages[i]
			d := int(math.Floor(days(x.lastStage, b.now)))
			if d < 0 {
				d = 0
			}
			bi := 3
			switch {
			case d <= 14:
				bi = 0
			case d <= 30:
				bi = 1
			case d <= 90:
				bi = 2
			}
			st.Count++
			st.Amount += x.amount
			st.Buckets[bi].Count++
			st.Buckets[bi].DealIDs = append(st.Buckets[bi].DealIDs, x.d.ID)
			daysOf[x.d.StageID] = append(daysOf[x.d.StageID], float64(d))
			if d > st.Limit {
				st.Stuck++
				st.StuckIDs = append(st.StuckIDs, x.d.ID)
			}
			da.Count++
		}
		for i := range da.Stages {
			st := &da.Stages[i]
			st.MedianDays = median(daysOf[st.StageID])
			da.Stuck += st.Stuck
		}
		if da.Count == 0 {
			continue
		}
		out = append(out, da)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Count > out[j].Count })
	return out
}

// workAcc gathers the work of the trend weeks.
type workAcc struct {
	b          *dashBuilder
	out        []DashWorkWeek
	deals      []map[string]bool
	first, end time.Time
}

// slot is the trend week t falls in, -1 outside them.
func (w *workAcc) slot(t time.Time, ok bool) int {
	if !ok || t.Before(w.first) || !t.Before(w.end) {
		return -1
	}
	return int(days(w.first, t) / 7)
}

// mark counts a selected deal as worked on in week i.
func (w *workAcc) mark(i int, dealID string) {
	if dealID != "" && w.b.dealByID[dealID].d.ID != "" && !w.deals[i][dealID] {
		w.deals[i][dealID] = true
		w.out[i].DealIDs = append(w.out[i].DealIDs, dealID)
	}
}

// keep applies the filters to an item by its deal and its owner: an item
// on a deal follows the deal's filters, every one the owner filter.
func (w *workAcc) keep(dealID, owner string) bool {
	b := w.b
	if len(b.q.Owners) > 0 && !inList(b.q.Owners, owner) {
		return false
	}
	if dealID == "" || !b.allDealByID[dealID] {
		return true
	}
	_, ok := b.dealByID[dealID]
	return ok
}

func (w *workAcc) activities() {
	for _, a := range w.b.ds.CRM.Activities {
		if !a.Done || !w.b.activitySelected(a) {
			continue
		}
		t, ok := w.b.moment(a.DoneAt)
		if !ok {
			t, ok = w.b.day(a.Due)
		}
		i := w.slot(t, ok)
		if i < 0 {
			continue
		}
		switch a.Kind {
		case ActivityCall:
			w.out[i].Calls++
		case ActivityMeeting, ActivityLunch:
			w.out[i].Meetings++
		case ActivityEmail:
			w.out[i].EmailsSent++
		default:
			w.out[i].Tasks++
		}
		w.out[i].ActivityCount++
		w.mark(i, a.DealID)
	}
}

func (w *workAcc) mail() {
	for _, th := range w.b.ds.CRM.Mail {
		if !w.keep(th.DealID, th.Owner) {
			continue
		}
		for _, msg := range th.Messages {
			i := w.slot(w.b.moment(msg.At))
			if i < 0 {
				continue
			}
			if msg.Sent {
				w.out[i].EmailsSent++
			} else {
				w.out[i].EmailsIn++
			}
			w.mark(i, th.DealID)
		}
	}
}

func (w *workAcc) notes() {
	for _, n := range w.b.ds.CRM.Notes {
		if !w.keep(n.DealID, n.By) {
			continue
		}
		if i := w.slot(w.b.moment(n.At)); i >= 0 {
			w.out[i].Notes++
			w.mark(i, n.DealID)
		}
	}
}

func (w *workAcc) touches() {
	for _, t := range w.b.ds.Touches {
		if !w.keep("", t.By) {
			continue
		}
		i := w.slot(w.b.moment(t.At))
		if i < 0 {
			continue
		}
		switch {
		case t.Kind == TouchReplied || t.Kind == TouchCommercialReply:
			w.out[i].Replies++
		case outreachTouch(t.Kind):
			w.out[i].Touches++
		}
	}
}

// outreachTouch is a touch we made: public, a connection request, a
// message, an offer or an email.
func outreachTouch(k TouchKind) bool {
	return k.public() || k == TouchConnectSent || k == TouchMessage || k == TouchOffer || k == TouchEmail
}

// work is what was done per trend week: activities, mail, notes, touches.
func (b *dashBuilder) work() []DashWorkWeek {
	ws := b.trendWeeks()
	w := &workAcc{b: b, out: make([]DashWorkWeek, len(ws)), deals: make([]map[string]bool, len(ws))}
	for i, tw := range ws {
		w.out[i] = DashWorkWeek{Week: tw.week, WeekStart: tw.startDay, DealIDs: []string{}}
		w.deals[i] = map[string]bool{}
	}
	if len(ws) == 0 {
		return w.out
	}
	w.first, w.end = ws[0].start, ws[len(ws)-1].end
	w.activities()
	w.mail()
	w.notes()
	w.touches()
	return w.out
}

// outreachSegments are the segments the funnel block follows.
var outreachSegments = []Segment{SegmentDream100, SegmentIntegrator}

// FunnelSteps are the steps of the outreach funnel in order.
var FunnelSteps = []string{"listed", "researched", "engaged", "connected", "conversation", "commercial", "deal", "won"}

// funnel follows each outreach segment from the list to won deals.
func (b *dashBuilder) funnel() []DashFunnel {
	out := []DashFunnel{}
	for _, seg := range outreachSegments {
		sd := segmentOnly(b.ds, string(seg))
		v, _ := deriveCore(sd, b.today.Format(pdDayLayout))
		f := DashFunnel{Segment: seg, Steps: make([]DashFunnelStep, len(FunnelSteps))}
		for i, k := range FunnelSteps {
			f.Steps[i] = DashFunnelStep{Key: k, CompanyIDs: []string{}, DealIDs: []string{}}
		}
		inWork := map[string]bool{}
		add := func(i int, id string) {
			f.Steps[i].Count++
			f.Steps[i].CompanyIDs = append(f.Steps[i].CompanyIDs, id)
		}
		for _, c := range v.Companies {
			if c.Parked {
				continue
			}
			inWork[c.ID] = true
			add(0, c.ID)
			if c.ResearchedAt != "" {
				add(1, c.ID)
			}
			if c.EngagedCount > 0 {
				add(2, c.ID)
			}
			rank := map[CompanyStage]int{CompanyConnected: 3, CompanyConversation: 4, CompanyCommercial: 5, CompanyPipedrive: 5}[c.Stage]
			for i := 3; i <= rank; i++ {
				add(i, c.ID)
			}
		}
		b.funnelDeals(&f, inWork, add)
		b.funnelOutreach(&f, sd, inWork)
		for i := range f.Steps {
			sort.Strings(f.Steps[i].CompanyIDs)
		}
		out = append(out, f)
	}
	return out
}

// funnelDeals adds the open and won deals of the companies in work.
func (b *dashBuilder) funnelDeals(f *DashFunnel, inWork map[string]bool, add func(int, string)) {
	dealCo, wonCo := map[string]bool{}, map[string]bool{}
	for _, x := range b.allDeals() {
		if !inWork[x.CompanyID] {
			continue
		}
		switch x.Status {
		case DealOpen:
			f.Steps[6].DealIDs = append(f.Steps[6].DealIDs, x.ID)
			if !dealCo[x.CompanyID] {
				dealCo[x.CompanyID] = true
				add(6, x.CompanyID)
			}
		case DealWon:
			f.Steps[7].DealIDs = append(f.Steps[7].DealIDs, x.ID)
			if !wonCo[x.CompanyID] {
				wonCo[x.CompanyID] = true
				add(7, x.CompanyID)
			}
		}
	}
}

// funnelOutreach counts the people waiting in Start warming and the
// touches and replies of the period.
func (b *dashBuilder) funnelOutreach(f *DashFunnel, sd Dataset, inWork map[string]bool) {
	for _, p := range sd.People {
		if p.StartQueued != "" && inWork[p.CompanyID] {
			f.Queued++
		}
	}
	for _, t := range sd.Touches {
		at, ok := b.moment(t.At)
		if !b.inPeriod(at, ok) {
			continue
		}
		switch {
		case t.Kind == TouchReplied || t.Kind == TouchCommercialReply:
			f.Replies++
		case outreachTouch(t.Kind):
			f.Touches++
		}
	}
}

// allDeals is every deal by id, the filters aside.
func (b *dashBuilder) allDeals() []Deal {
	ds := append([]Deal(nil), b.ds.CRM.Deals...)
	sort.SliceStable(ds, func(i, j int) bool { return ds[i].ID < ds[j].ID })
	return ds
}

// The gaps, in the order the block lists them.
const (
	GapAmount      = "amount"
	GapClose       = "expected_close"
	GapProbability = "probability"
	GapCompany     = "company"
	GapRegion      = "region"
	GapSource      = "source"
)

// gaps counts the open deals that lack what the forecast and the breakdowns
// need.
func (b *dashBuilder) gaps() []DashGap {
	keys := []string{GapAmount, GapClose, GapProbability, GapCompany, GapRegion, GapSource}
	out := make([]DashGap, len(keys))
	for i, k := range keys {
		out[i] = DashGap{Key: k, DealIDs: []string{}}
	}
	open := 0
	for _, x := range b.deals {
		if x.d.Status != DealOpen {
			continue
		}
		open++
		miss := []bool{
			!x.hasAmount,
			!x.expectedOK,
			x.p <= 0,
			x.d.CompanyID == "" || b.companies[x.d.CompanyID].ID == "",
			b.region(x.d) == RegionUnknown,
			x.d.Source == "" || x.d.Source == "other",
		}
		for i, m := range miss {
			if m {
				out[i].Count++
				out[i].Amount += x.amount
				out[i].DealIDs = append(out[i].DealIDs, x.d.ID)
			}
		}
	}
	for i := range out {
		out[i].Total = open
	}
	return out
}

// accounts is the companies with open deals, the largest value first, then
// the most recent activity.
func (b *dashBuilder) accounts(ix contactIndex) []DashAccount {
	at := map[string]int{}
	out := []DashAccount{}
	for _, x := range b.deals {
		if x.d.Status != DealOpen || x.d.CompanyID == "" {
			continue
		}
		c, ok := b.companies[x.d.CompanyID]
		if !ok {
			continue
		}
		i, seen := at[c.ID]
		if !seen {
			i = len(out)
			at[c.ID] = i
			a := DashAccount{CompanyID: c.ID, Name: c.Name, Segment: c.Segment, DealIDs: []string{}, Recent: ix.recent[c.ID]}
			if s := ix.company[c.ID]; s != nil {
				d := calendarDays(dayOf(s.at.In(b.loc)), b.today)
				a.Days, a.Last = &d, s.at.In(b.loc).Format(pdDayLayout)
			}
			out = append(out, a)
		}
		a := &out[i]
		a.Open++
		a.Amount += x.amount
		a.DealIDs = append(a.DealIDs, x.d.ID)
		a.Recent += ix.recentDeal[x.d.ID]
		if r := stageRank(x); x.stageOK && (a.Stage == "" || r > a.StageRank) {
			a.Stage, a.StageRank = x.stage.Name, r
		}
		if s := ix.deal[x.d.ID]; s != nil {
			d := calendarDays(dayOf(s.at.In(b.loc)), b.today)
			if a.Days == nil || d < *a.Days {
				a.Days, a.Last = &d, s.at.In(b.loc).Format(pdDayLayout)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, c := out[i], out[j]
		if a.Amount != c.Amount {
			return a.Amount > c.Amount
		}
		if a.Recent != c.Recent {
			return a.Recent > c.Recent
		}
		if a.StageRank != c.StageRank {
			return a.StageRank > c.StageRank
		}
		return a.Name < c.Name
	})
	return out
}

// breakdown is the open pipeline by source, region and segment, the largest
// count first, the unknown value last.
func (b *dashBuilder) breakdown() DashBreakdown {
	type grouping struct {
		key  func(dashDeal) string
		rows []DashBreakRow
		at   map[string]int
	}
	gs := []*grouping{
		{key: func(x dashDeal) string { return sourceKey(x.d) }},
		{key: func(x dashDeal) string { return b.region(x.d) }},
		{key: func(x dashDeal) string { return string(x.segment) }},
	}
	for _, g := range gs {
		g.rows, g.at = []DashBreakRow{}, map[string]int{}
	}
	for _, x := range b.deals {
		if x.d.Status != DealOpen {
			continue
		}
		for _, g := range gs {
			k := g.key(x)
			i, ok := g.at[k]
			if !ok {
				i = len(g.rows)
				g.at[k] = i
				g.rows = append(g.rows, DashBreakRow{Key: k, DealIDs: []string{}})
			}
			r := &g.rows[i]
			r.Count++
			r.Amount += x.amount
			r.DealIDs = append(r.DealIDs, x.d.ID)
		}
	}
	unknown := func(k string) bool { return k == "none" || k == RegionUnknown || k == string(SegmentNone) }
	for _, g := range gs {
		sort.SliceStable(g.rows, func(i, j int) bool {
			a, c := g.rows[i], g.rows[j]
			if unknown(a.Key) != unknown(c.Key) {
				return !unknown(a.Key)
			}
			if a.Count != c.Count {
				return a.Count > c.Count
			}
			if a.Amount != c.Amount {
				return a.Amount > c.Amount
			}
			return a.Key < c.Key
		})
	}
	return DashBreakdown{BySource: gs[0].rows, ByRegion: gs[1].rows, BySegment: gs[2].rows}
}

// inbound is the deals and leads created per trend week, by source.
func (b *dashBuilder) inbound() []DashInboundWeek {
	ws := b.trendWeeks()
	out := make([]DashInboundWeek, len(ws))
	for i, w := range ws {
		out[i] = DashInboundWeek{Week: w.week, WeekStart: w.startDay, BySource: map[string]int{}, DealIDs: []string{}}
	}
	for _, x := range b.deals {
		if !x.createdOK {
			continue
		}
		for i, w := range ws {
			if !within(x.created, true, w.start, w.end) {
				continue
			}
			out[i].Total++
			if x.d.Status == DealLead {
				out[i].Leads++
			}
			out[i].BySource[sourceKey(x.d)]++
			out[i].DealIDs = append(out[i].DealIDs, x.d.ID)
			break
		}
	}
	return out
}

// The regions of the breakdown.
const (
	RegionEurope       = "europe"
	RegionNorthAmerica = "north_america"
	RegionCIS          = "cis"
	RegionMiddleEast   = "middle_east"
	RegionAsiaPacific  = "asia_pacific"
	RegionLatinAmerica = "latin_america"
	RegionAfrica       = "africa"
	RegionUnknown      = "unknown"
)

// regionOf is the region of an ISO 3166 alpha-2 code.
var regionOf = func() map[string]string {
	m := map[string]string{}
	put := func(region string, codes string) {
		for _, c := range strings.Fields(codes) {
			m[c] = region
		}
	}
	put(RegionEurope, "AD AL AT BA BE BG CH CY CZ DE DK EE ES FI FR GB GR HR HU IE IS IT LI LT LU LV MC ME MK MT NL NO PL PT RO RS SE SI SK SM UA VA XK")
	put(RegionNorthAmerica, "US CA")
	put(RegionCIS, "RU BY KZ UZ KG TJ TM AM AZ GE MD MN")
	put(RegionMiddleEast, "AE SA QA KW BH OM IL JO LB IQ IR SY TR YE EG")
	put(RegionAsiaPacific, "AU NZ JP KR CN HK MO TW SG MY TH VN ID PH IN PK BD LK NP KH LA BT MM")
	put(RegionLatinAmerica, "MX BR AR CL CO PE EC BO PY UY VE CR PA GT HN NI SV DO CU PR JM BS BB BZ")
	put(RegionAfrica, "ZA NG KE GH ET TZ MA DZ TN LY SN CI CM RW MZ NA BW AO MG MU")
	return m
}()

var countryCode map[string]string

// countryAlpha2 is the ISO 3166 alpha-2 code of a country's name or code,
// "" when it is none.
func countryAlpha2(s string) string {
	if countryCode == nil {
		m := map[string]string{}
		for _, c := range countries {
			names := strings.Split(c, "|")
			for _, n := range names {
				m[strings.ToLower(n)] = names[0]
			}
		}
		countryCode = m
	}
	k := strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), ".")))
	return countryCode[k]
}

// RegionOfCountry is the region of a country's name or code.
func RegionOfCountry(s string) string {
	if r, ok := regionOf[countryAlpha2(s)]; ok {
		return r
	}
	return RegionUnknown
}

// region is a deal's region: its company's country, else the last part of
// its main person's location ("Berlin, Germany").
func (b *dashBuilder) region(d Deal) string {
	if c, ok := b.companies[d.CompanyID]; ok && c.Country != "" {
		if r := RegionOfCountry(c.Country); r != RegionUnknown {
			return r
		}
	}
	pid := d.PrimaryPersonID
	if pid == "" && len(d.PersonIDs) > 0 {
		pid = d.PersonIDs[0]
	}
	if p, ok := b.people[pid]; ok && p.Location != "" {
		parts := strings.Split(p.Location, ",")
		if r := RegionOfCountry(parts[len(parts)-1]); r != RegionUnknown {
			return r
		}
	}
	return RegionUnknown
}
