package sales

import (
	"regexp"
	"sort"
	"strings"
	"time"
)

// The lead map: every deal of the CRM (talk proposals aside), leads with no
// pipeline included, with its channel, the cohorts it falls into and why,
// and the highest level of the plan's ladder it ever reached; then the same
// deals, or their companies, counted by channel, cohort, month of creation,
// region and kind of event, as a flow from channel through cohort to level,
// by week, and as the overlaps of the cohorts' companies. Pure: the plan's
// section, the dataset and the filters go in, the map comes out.
//
// The highest level is read from the stage history and the current stage;
// a won deal reached the top of the ladder. In the company unit a company
// stands at the best level of any of its deals, also those that came later
// through another channel or are outside the filters: that is where a
// workshop's attendee whose company signed through a partner shows up.

// The units of the lead map.
const (
	LeadUnitDeals     = "deals"
	LeadUnitCompanies = "companies"
)

// LeadNone is the key of the deals in no cohort, with no month or no
// pipeline, in the groups and the filters.
const LeadNone = "none"

// The reasons a deal falls into a cohort.
const (
	ReasonPersonTag = "person_tag"
	ReasonDealLabel = "deal_label"
	ReasonForm      = "form"
	ReasonUTM       = "utm"
	ReasonNote      = "note"
	ReasonTitle     = "title"
)

// LeadMapQuery are the filters of the map; empty lists select everything.
type LeadMapQuery struct {
	// From and To bound the day the deal was created, YYYY-MM-DD.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	// Cohorts, Regions, Kinds and Pipelines take LeadNone for a deal in no
	// cohort or with no pipeline.
	Channels  []string `json:"channels,omitempty"`
	Cohorts   []string `json:"cohorts,omitempty"`
	Regions   []string `json:"regions,omitempty"`
	Kinds     []string `json:"kinds,omitempty"`
	Pipelines []string `json:"pipelines,omitempty"`
	Statuses  []string `json:"statuses,omitempty"`
	// Levels select by the highest level reached, of the unit counted.
	Levels []int `json:"levels,omitempty"`
	// Unit is deals (the default) or companies.
	Unit string `json:"unit"`
}

// LeadMapInput is what the map is made of.
type LeadMapInput struct {
	Map      StrategyLeadMap
	Data     Dataset
	Query    LeadMapQuery
	Now      time.Time
	Location *time.Location
}

// LeadCell is a count with the deals or the companies behind it; the ids
// are left out for those who may not read the CRM.
type LeadCell struct {
	Count      int      `json:"count"`
	DealIDs    []string `json:"deal_ids,omitempty"`
	CompanyIDs []string `json:"company_ids,omitempty"`
}

// LeadGroup is a channel, a cohort, a month, a region or a kind of event
// with its deals or companies by level.
type LeadGroup struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Kind   string `json:"kind,omitempty"`
	Region string `json:"region,omitempty"`
	// Reach[n] are those whose highest level is n or above; Reach[0] all.
	Reach []LeadCell `json:"reach"`
	// Entry[n] is Reach[n] over Reach[0]; Step[n] over Reach[n-1]; nil
	// where the base is zero, and Step[0] always.
	Entry      []*float64 `json:"entry"`
	Step       []*float64 `json:"step"`
	Won        LeadCell   `json:"won"`
	Open       LeadCell   `json:"open"`
	Lost       LeadCell   `json:"lost"`
	OpenAmount float64    `json:"open_amount"`
	// Deals is the number of deals behind the group: in the company unit,
	// every deal of its companies.
	Deals int `json:"deals"`
	// Reasons count the deals of a cohort by why they fall into it.
	Reasons map[string]int `json:"reasons,omitempty"`
	// Elsewhere are a cohort's companies whose best level was reached by a
	// deal outside the cohort (company unit).
	Elsewhere *LeadCell  `json:"elsewhere,omitempty"`
	TimeTo    []LeadTime `json:"time_to"`
}

// LeadTime is the median days the group's deals took to reach a level.
type LeadTime struct {
	Level int `json:"level"`
	// From is "created" or "event_end".
	From       string   `json:"from"`
	MedianDays *float64 `json:"median_days,omitempty"`
	// Deals is how many deals the median reads: those whose history dates
	// the level.
	Deals int `json:"deals"`
}

// LeadLink is a band of the flow: from a channel to a cohort, or from a
// cohort to the highest level ("none" is no cohort).
type LeadLink struct {
	FromKind string `json:"from_kind"`
	From     string `json:"from"`
	ToKind   string `json:"to_kind"`
	To       string `json:"to"`
	LeadCell
}

// LeadWeek is the deals created in a week (from its Monday), by channel.
type LeadWeek struct {
	Week     string              `json:"week"`
	Channels map[string]LeadCell `json:"channels"`
}

// LeadOverlaps are the companies two cohorts share: Cells[i][j] for the
// cohorts i and j of Cohorts, the diagonal a cohort's own companies.
type LeadOverlaps struct {
	Cohorts []string     `json:"cohorts"`
	Cells   [][]LeadCell `json:"cells"`
}

// LeadTouches are the companies the outreach touched in the period: how
// many have a deal, and the best level their deals reached.
type LeadTouches struct {
	Companies LeadCell   `json:"companies"`
	WithDeal  LeadCell   `json:"with_deal"`
	Reach     []LeadCell `json:"reach"`
}

// LeadReason is why a deal falls into a cohort: the kind and what matched.
type LeadReason struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

// LeadCohortHit is a cohort of a deal with its reasons.
type LeadCohortHit struct {
	Cohort  string       `json:"cohort"`
	Reasons []LeadReason `json:"reasons"`
}

// LeadDealRow is a deal as the map reads it.
type LeadDealRow struct {
	ID         string          `json:"id"`
	Title      string          `json:"title"`
	CompanyID  string          `json:"company_id,omitempty"`
	Company    string          `json:"company,omitempty"`
	Channel    string          `json:"channel"`
	Cohorts    []LeadCohortHit `json:"cohorts"`
	Level      int             `json:"level"`
	Status     DealStatus      `json:"status"`
	Amount     float64         `json:"amount"`
	HasAmount  bool            `json:"has_amount"`
	Created    string          `json:"created,omitempty"`
	Pipeline   string          `json:"pipeline,omitempty"`
	Stage      string          `json:"stage,omitempty"`
	Source     string          `json:"source,omitempty"`
	LostReason string          `json:"lost_reason,omitempty"`
}

// LeadLevelInfo, LeadChannelInfo, LeadCohortInfo and LeadPipelineInfo
// name what the filters and the groups use.
type LeadLevelInfo struct {
	Level int    `json:"level"`
	Title string `json:"title"`
}

type LeadChannelInfo struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Fallback bool   `json:"fallback,omitempty"`
}

type LeadCohortInfo struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Kind   string `json:"kind"`
	Region string `json:"region"`
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	URL    string `json:"url,omitempty"`
}

type LeadPipelineInfo struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// StrategyLeadMapView is the lead map.
type StrategyLeadMapView struct {
	HistoryNote string             `json:"history_note,omitempty"`
	Query       LeadMapQuery       `json:"query"`
	Currency    string             `json:"currency"`
	Levels      []LeadLevelInfo    `json:"levels"`
	Channels    []LeadChannelInfo  `json:"channels"`
	Cohorts     []LeadCohortInfo   `json:"cohorts"`
	Regions     []string           `json:"regions"`
	Pipelines   []LeadPipelineInfo `json:"pipelines"`
	// AllDeals are the deals before the filters; Deals those selected,
	// Companies their companies and NoCompany the selected deals without
	// one, which the company unit leaves out.
	AllDeals  int `json:"all_deals"`
	Deals     int `json:"deals"`
	Companies int `json:"companies"`
	NoCompany int `json:"no_company"`
	// First and Last are the days of the earliest and the latest deal.
	First     string      `json:"first,omitempty"`
	Last      string      `json:"last,omitempty"`
	ByChannel []LeadGroup `json:"by_channel"`
	ByCohort  []LeadGroup `json:"by_cohort"`
	ByMonth   []LeadGroup `json:"by_month"`
	ByRegion  []LeadGroup `json:"by_region"`
	ByKind    []LeadGroup `json:"by_kind"`
	Flow      []LeadLink  `json:"flow"`
	// AtLevel[n] are those whose highest level is n, of the unit counted.
	AtLevel      []LeadCell       `json:"at_level"`
	Weeks        []LeadWeek       `json:"weeks"`
	Overlaps     LeadOverlaps     `json:"overlaps"`
	Unattributed LeadUnattributed `json:"unattributed"`
	Touches      LeadTouches      `json:"touches"`
	// Rows are the selected deals, newest first; nil without the right
	// to read the CRM.
	Rows []LeadDealRow `json:"rows,omitempty"`
	// Redacted says the titles and ids are left out.
	Redacted bool     `json:"redacted,omitempty"`
	Notes    []string `json:"notes"`
}

// LeadUnattributed are the selected deals of the fallback channel, whose
// source nobody marked.
type LeadUnattributed struct {
	Channel string `json:"channel,omitempty"`
	LeadCell
	Share *float64 `json:"share,omitempty"`
}

// leadDeal is a deal as the map reads it.
type leadDeal struct {
	dashDeal
	company string
	channel string
	cohorts []LeadCohortHit
	level   int
	// reached[n] is the first dated moment of level n or above.
	reached []time.Time
}

func (x *leadDeal) inCohort(id string) bool {
	for _, h := range x.cohorts {
		if h.Cohort == id {
			return true
		}
	}
	return false
}

// leadItem is what a group counts: a deal, or a company with the deals of
// it the filters select.
type leadItem struct {
	id     string
	deals  []*leadDeal // the selected deals
	all    []*leadDeal // every deal of the company (the deal itself)
	level  int
	best   *leadDeal // the deal that holds the level
	status DealStatus
	open   float64
}

type cohortRule struct {
	c        StrategyLeadCohort
	detail   []*regexp.Regexp
	utm      []*regexp.Regexp
	notes    []*regexp.Regexp
	excludes []*regexp.Regexp
}

type leadBuilder struct {
	in       LeadMapInput
	m        StrategyLeadMap
	db       *dashBuilder
	levels   map[string]int
	top      int
	rules    []cohortRule
	deals    []*leadDeal
	byComp   map[string][]*leadDeal
	people   map[string]Person
	notes    map[string][]string
	compName map[string]string
	unit     string
	out      *StrategyLeadMapView
}

// BuildStrategyLeadMap derives the lead map. Pure.
func BuildStrategyLeadMap(in LeadMapInput) StrategyLeadMapView {
	loc := in.Location
	if loc == nil {
		loc = time.UTC
	}
	m := in.Map
	b := &leadBuilder{in: in, m: m, levels: map[string]int{}, byComp: map[string][]*leadDeal{}, people: map[string]Person{},
		notes: map[string][]string{}, compName: map[string]string{}, unit: in.Query.Unit}
	if b.unit != LeadUnitCompanies {
		b.unit = LeadUnitDeals
	}
	q := in.Query
	q.Unit = b.unit
	out := &StrategyLeadMapView{HistoryNote: m.HistoryNote, Query: q, Currency: in.Data.Settings.Normalized().Currency,
		Levels: []LeadLevelInfo{}, Channels: []LeadChannelInfo{}, Cohorts: []LeadCohortInfo{}, Regions: []string{}, Pipelines: []LeadPipelineInfo{},
		Weeks: []LeadWeek{}, Flow: []LeadLink{}, Notes: []string{}}
	b.out = out
	b.describe()
	b.resolve(loc)
	sel := b.selected()
	out.AllDeals, out.Deals = len(b.deals), len(sel)
	items := b.items(sel)
	b.groups(sel, items)
	b.flow(items)
	b.weeks(sel)
	b.overlaps(sel)
	b.unattributed(sel)
	b.touches(loc)
	for _, x := range sel {
		out.Rows = append(out.Rows, b.row(x))
	}
	sort.SliceStable(out.Rows, func(i, j int) bool { return out.Rows[i].Created > out.Rows[j].Created })
	return *out
}

// describe names the levels, channels, cohorts, regions and pipelines.
func (b *leadBuilder) describe() {
	out := b.out
	for _, l := range b.m.Levels {
		out.Levels = append(out.Levels, LeadLevelInfo{Level: l.Level, Title: l.Title})
		for _, s := range l.Stages {
			b.levels[s] = l.Level
		}
	}
	b.top = len(b.m.Levels) - 1
	for _, c := range b.m.Channels {
		out.Channels = append(out.Channels, LeadChannelInfo{ID: c.ID, Title: c.Title, Fallback: c.Match.Fallback})
	}
	for _, c := range b.m.Cohorts {
		out.Cohorts = append(out.Cohorts, LeadCohortInfo{ID: c.ID, Title: c.Title, Kind: c.Kind, Region: c.Region, Starts: c.Starts, Ends: c.Ends, URL: c.URL})
		if !contains(out.Regions, c.Region) {
			out.Regions = append(out.Regions, c.Region)
		}
		r := cohortRule{c: c}
		r.detail = compileAll(c.Match.SourceDetailPatterns, compilePattern)
		r.utm = compileAll(c.Match.UTMCampaignPatterns, compilePattern)
		r.notes = compileAll(c.Match.NotePatterns, compilePattern)
		r.excludes = compileAll(c.Match.NoteExcludePatterns, compileAnchored)
		b.rules = append(b.rules, r)
	}
	known := map[string]bool{}
	for _, p := range b.in.Data.CRM.Config.Pipelines {
		if p.Kind == PipelineCFP {
			continue
		}
		out.Pipelines = append(out.Pipelines, LeadPipelineInfo{ID: p.ID, Name: p.Name})
		for _, s := range p.Stages {
			known[s.ID] = true
		}
	}
	var missing []string
	for _, l := range b.m.Levels {
		for _, s := range l.Stages {
			if !known[s] {
				missing = append(missing, s)
			}
		}
	}
	if len(missing) > 0 && len(out.Pipelines) > 0 {
		out.Notes = append(out.Notes, "The ladder lists stages no pipeline has: "+strings.Join(missing, ", ")+".")
	}
}

// resolve reads every deal: its company, channel, cohorts and level.
func (b *leadBuilder) resolve(loc *time.Location) {
	d := b.in.Data
	now := b.in.Now.In(loc)
	db := &dashBuilder{ds: d, currency: d.Settings.Normalized().Currency, now: now, today: dayOf(now), loc: loc,
		unknown: map[string]bool{}, missing: map[string][]string{}, rates: map[string]*DashRate{},
		companies: map[string]Company{}, people: map[string]Person{}, dealByID: map[string]dashDeal{}, allDealByID: map[string]bool{}}
	db.ds.Settings = d.Settings.Normalized()
	for _, c := range d.Companies {
		db.companies[c.ID] = c
		b.compName[c.ID] = c.Name
	}
	for _, p := range d.People {
		db.people[p.ID] = p
		b.people[p.ID] = p
	}
	db.resolve()
	b.db = db
	for _, n := range d.CRM.Notes {
		if n.DealID != "" && n.Body != "" {
			b.notes[n.DealID] = append(b.notes[n.DealID], n.Body)
		}
	}
	unplaced := 0
	for _, x := range db.deals {
		ld := &leadDeal{dashDeal: x, company: b.companyOf(x.d)}
		ld.cohorts = b.cohortsOf(x.d)
		ld.channel = b.channelOf(x.d, len(ld.cohorts) > 0)
		if !b.ladder(ld) {
			unplaced++
		}
		b.deals = append(b.deals, ld)
		if ld.company != "" {
			b.byComp[ld.company] = append(b.byComp[ld.company], ld)
		}
		if x.createdOK {
			day := x.created.Format(time.DateOnly)
			if b.out.First == "" || day < b.out.First {
				b.out.First = day
			}
			if day > b.out.Last {
				b.out.Last = day
			}
		}
	}
	if unplaced > 0 {
		b.out.Notes = append(b.out.Notes, plural(unplaced, "deal stands", "deals stand")+" in a pipeline whose stages no level lists; they count as the first level.")
	}
	if len(db.unknown) > 0 {
		b.out.Notes = append(b.out.Notes, "Some deals are in a currency with no exchange rate in the settings, so their amounts count as zero.")
	}
}

// companyOf is the deal's company, else the company of its first person.
func (b *leadBuilder) companyOf(d Deal) string {
	if d.CompanyID != "" {
		return d.CompanyID
	}
	for _, id := range append([]string{d.PrimaryPersonID}, d.PersonIDs...) {
		if p, ok := b.people[id]; ok && p.CompanyID != "" {
			return p.CompanyID
		}
	}
	return ""
}

// tagsOf are the tags of every person on the deal.
func (b *leadBuilder) tagsOf(d Deal) []string {
	var out []string
	seen := map[string]bool{}
	for _, id := range append([]string{d.PrimaryPersonID}, d.PersonIDs...) {
		if seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, b.people[id].Tags...)
	}
	return out
}

// sharedFold reports a value of want among have, case and spaces aside.
func sharedFold(have, want []string) (string, bool) {
	for _, w := range want {
		for _, h := range have {
			if strings.EqualFold(strings.TrimSpace(h), strings.TrimSpace(w)) {
				return h, true
			}
		}
	}
	return "", false
}

// cohortsOf are the cohorts a deal falls into, with the reasons.
func (b *leadBuilder) cohortsOf(d Deal) []LeadCohortHit {
	var out []LeadCohortHit
	tags := b.tagsOf(d)
	notes := b.notes[d.ID]
	for _, r := range b.rules {
		var why []LeadReason
		if v, ok := sharedFold(tags, r.c.Match.PersonTags); ok {
			why = append(why, LeadReason{Kind: ReasonPersonTag, Value: v})
		}
		if v, ok := sharedFold(d.Labels, r.c.Match.DealLabels); ok {
			why = append(why, LeadReason{Kind: ReasonDealLabel, Value: v})
		}
		if v, ok := firstMatch(r.detail, nil, d.SourceDetail); ok {
			why = append(why, LeadReason{Kind: ReasonForm, Value: v})
		}
		if v, ok := firstMatch(r.utm, nil, d.UTM.Campaign); ok {
			why = append(why, LeadReason{Kind: ReasonUTM, Value: v})
		}
		found := false
		for _, n := range notes {
			if v, ok := firstMatch(r.notes, r.excludes, n); ok {
				why = append(why, LeadReason{Kind: ReasonNote, Value: v})
				found = true
				break
			}
		}
		if !found {
			if v, ok := firstMatch(r.notes, r.excludes, d.Title); ok {
				why = append(why, LeadReason{Kind: ReasonTitle, Value: v})
			}
		}
		if len(why) > 0 {
			out = append(out, LeadCohortHit{Cohort: r.c.ID, Reasons: why})
		}
	}
	return out
}

// channelOf is the first channel whose rule takes the deal; "" when none.
func (b *leadBuilder) channelOf(d Deal, inCohort bool) string {
	tags := b.tagsOf(d)
	for _, c := range b.m.Channels {
		r := c.Match
		_, tag := sharedFold(tags, r.PersonTags)
		_, label := sharedFold(d.Labels, r.DealLabels)
		if r.Fallback || r.AnyCohort && inCohort || tag || label ||
			d.Source != "" && contains(r.Sources, d.Source) || d.PipelineID != "" && contains(r.Pipelines, d.PipelineID) {
			return c.ID
		}
	}
	return ""
}

// ladder sets the deal's highest level and the moments it reached each;
// false when the deal is in a pipeline and none of its stages is placed.
func (b *leadBuilder) ladder(x *leadDeal) bool {
	x.reached = make([]time.Time, b.top+1)
	placed := x.d.StageID == "" && len(x.d.StageHistory) == 0
	for _, e := range x.d.StageHistory {
		l, ok := b.levels[e.StageID]
		if !ok {
			continue
		}
		placed = true
		x.level = max(x.level, l)
		t, ok := b.db.moment(e.At)
		if !ok {
			continue
		}
		for n := 0; n <= l; n++ {
			if x.reached[n].IsZero() || t.Before(x.reached[n]) {
				x.reached[n] = t
			}
		}
	}
	if l, ok := b.levels[x.d.StageID]; ok {
		placed = true
		x.level = max(x.level, l)
	}
	if x.d.Status == DealWon && b.top >= 0 {
		x.level = b.top
		placed = true
		if x.wonOK {
			for n := 0; n <= b.top; n++ {
				if x.reached[n].IsZero() {
					x.reached[n] = x.won
				}
			}
		}
	}
	if x.createdOK && (x.reached[0].IsZero() || x.created.Before(x.reached[0])) && b.top >= 0 {
		x.reached[0] = x.created
	}
	return placed
}

// selected are the deals the filters take, before the level filter of
// the company unit.
func (b *leadBuilder) selected() []*leadDeal {
	q := b.in.Query
	from, okF := b.db.day(q.From)
	to, okT := b.db.day(q.To)
	var out []*leadDeal
	for _, x := range b.deals {
		if (okF || okT) && !x.createdOK {
			continue
		}
		if okF && x.created.Before(from) || okT && !x.created.Before(to.AddDate(0, 0, 1)) {
			continue
		}
		if len(q.Channels) > 0 && !contains(q.Channels, x.channel) {
			continue
		}
		if len(q.Pipelines) > 0 && !contains(q.Pipelines, orNone(x.d.PipelineID)) {
			continue
		}
		if len(q.Statuses) > 0 && !contains(q.Statuses, string(x.d.Status)) {
			continue
		}
		if !b.cohortSelected(x) {
			continue
		}
		if b.unit == LeadUnitDeals && len(q.Levels) > 0 && !inList(q.Levels, x.level) {
			continue
		}
		out = append(out, x)
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return LeadNone
	}
	return s
}

// cohortSelected applies the cohort, region and kind filters.
func (b *leadBuilder) cohortSelected(x *leadDeal) bool {
	q := b.in.Query
	if len(q.Cohorts) > 0 && !anyIn(q.Cohorts, b.cohortKeys(x)) {
		return false
	}
	if len(q.Regions) > 0 && !anyIn(q.Regions, b.cohortAttr(x, func(c StrategyLeadCohort) string { return c.Region })) {
		return false
	}
	if len(q.Kinds) > 0 && !anyIn(q.Kinds, b.cohortAttr(x, func(c StrategyLeadCohort) string { return c.Kind })) {
		return false
	}
	return true
}

func anyIn(want, have []string) bool {
	for _, h := range have {
		if contains(want, h) {
			return true
		}
	}
	return false
}

// cohortKeys are a deal's cohorts, or LeadNone.
func (b *leadBuilder) cohortKeys(x *leadDeal) []string {
	if len(x.cohorts) == 0 {
		return []string{LeadNone}
	}
	out := make([]string, 0, len(x.cohorts))
	for _, h := range x.cohorts {
		out = append(out, h.Cohort)
	}
	return out
}

// cohortAttr is a property of the deal's cohorts, each once, or LeadNone.
func (b *leadBuilder) cohortAttr(x *leadDeal, f func(StrategyLeadCohort) string) []string {
	var out []string
	for _, r := range b.rules {
		if x.inCohort(r.c.ID) && !contains(out, f(r.c)) {
			out = append(out, f(r.c))
		}
	}
	if len(out) == 0 {
		return []string{LeadNone}
	}
	return out
}

// items are what the groups count: the deals, or their companies.
func (b *leadBuilder) items(sel []*leadDeal) []*leadItem {
	var out []*leadItem
	if b.unit == LeadUnitDeals {
		comps := map[string]bool{}
		for _, x := range sel {
			it := &leadItem{id: x.d.ID, deals: []*leadDeal{x}, all: []*leadDeal{x}, level: x.level, best: x, status: x.d.Status}
			if x.d.Status == DealOpen || x.d.Status == DealLead {
				it.open = x.amount
			}
			out = append(out, it)
			if x.company != "" {
				comps[x.company] = true
			} else {
				b.out.NoCompany++
			}
		}
		b.out.Companies = len(comps)
		return out
	}
	at := map[string]*leadItem{}
	for _, x := range sel {
		if x.company == "" {
			b.out.NoCompany++
			continue
		}
		it, ok := at[x.company]
		if !ok {
			it = &leadItem{id: x.company, all: b.byComp[x.company]}
			b.companyState(it)
			at[x.company] = it
			out = append(out, it)
		}
		it.deals = append(it.deals, x)
	}
	b.out.Companies = len(out)
	if q := b.in.Query.Levels; len(q) > 0 {
		kept := out[:0]
		for _, it := range out {
			if inList(q, it.level) {
				kept = append(kept, it)
			}
		}
		out = kept
	}
	return out
}

// companyState is a company's best level, status and open amount from
// every deal it has.
func (b *leadBuilder) companyState(it *leadItem) {
	rank := map[DealStatus]int{DealLost: 1, DealLead: 2, DealOpen: 3, DealWon: 4}
	it.level = -1
	for _, x := range it.all {
		if x.level > it.level {
			it.level, it.best = x.level, x
		}
		if rank[x.d.Status] > rank[it.status] {
			it.status = x.d.Status
		}
		if x.d.Status == DealOpen || x.d.Status == DealLead {
			it.open += x.amount
		}
	}
}

// cellOf adds an item to a cell.
func (b *leadBuilder) add(c *LeadCell, it *leadItem) {
	c.Count++
	if b.unit == LeadUnitCompanies {
		c.CompanyIDs = append(c.CompanyIDs, it.id)
	} else {
		c.DealIDs = append(c.DealIDs, it.id)
	}
}

// groupKey is how a grouping reads an item: its keys.
type groupKey func(it *leadItem) []string

// groups fills the five groupings.
func (b *leadBuilder) groups(sel []*leadDeal, items []*leadItem) {
	out := b.out
	var chIDs, coIDs, monthIDs, kindIDs []string
	titles := map[string]string{}
	for _, c := range b.m.Channels {
		chIDs = append(chIDs, c.ID)
		titles["ch:"+c.ID] = c.Title
	}
	for _, c := range b.m.Cohorts {
		coIDs = append(coIDs, c.ID)
		titles["co:"+c.ID] = c.Title
	}
	coIDs = append(coIDs, LeadNone)
	for _, x := range sel {
		m := LeadNone
		if x.createdOK {
			m = x.created.Format("2006-01")
		}
		if !contains(monthIDs, m) {
			monthIDs = append(monthIDs, m)
		}
	}
	sort.Strings(monthIDs)
	if len(monthIDs) > 0 && monthIDs[len(monthIDs)-1] == LeadNone {
		// "none" sorts after the digits; it stays last.
		monthIDs = append(monthIDs[:len(monthIDs)-1], LeadNone)
	}
	for _, k := range cohortKinds {
		for _, c := range b.m.Cohorts {
			if c.Kind == k && !contains(kindIDs, k) {
				kindIDs = append(kindIDs, k)
			}
		}
	}
	kindIDs = append(kindIDs, LeadNone)
	regionIDs := append(append([]string{}, out.Regions...), LeadNone)

	keysOf := func(f func(x *leadDeal) []string) groupKey {
		return func(it *leadItem) []string {
			var ks []string
			for _, x := range it.deals {
				for _, k := range f(x) {
					if !contains(ks, k) {
						ks = append(ks, k)
					}
				}
			}
			return ks
		}
	}
	out.ByChannel = b.group(items, chIDs, keysOf(func(x *leadDeal) []string { return []string{x.channel} }), func(id string) string { return titles["ch:"+id] }, "")
	out.ByCohort = b.group(items, coIDs, keysOf(b.cohortKeys), func(id string) string { return titles["co:"+id] }, "cohort")
	out.ByMonth = b.group(items, monthIDs, keysOf(func(x *leadDeal) []string {
		if !x.createdOK {
			return []string{LeadNone}
		}
		return []string{x.created.Format("2006-01")}
	}), func(id string) string { return id }, "")
	out.ByRegion = b.group(items, regionIDs, keysOf(func(x *leadDeal) []string {
		return b.cohortAttr(x, func(c StrategyLeadCohort) string { return c.Region })
	}), func(id string) string { return id }, "")
	out.ByKind = b.group(items, kindIDs, keysOf(func(x *leadDeal) []string {
		return b.cohortAttr(x, func(c StrategyLeadCohort) string { return c.Kind })
	}), func(id string) string { return id }, "")
	for i := range out.ByCohort {
		g := &out.ByCohort[i]
		for _, c := range b.m.Cohorts {
			if c.ID == g.ID {
				g.Kind, g.Region = c.Kind, c.Region
			}
		}
	}
	for i := range out.ByChannel {
		if out.ByChannel[i].Title == "" {
			out.ByChannel[i].Title = out.ByChannel[i].ID
		}
	}
}

// group counts the items under each id of a grouping; an item may stand in
// several groups. cohort marks the grouping by cohort.
func (b *leadBuilder) group(items []*leadItem, ids []string, keys groupKey, title func(string) string, cohort string) []LeadGroup {
	at := map[string]int{}
	out := make([]LeadGroup, 0, len(ids))
	members := make([][]*leadItem, len(ids))
	for i, id := range ids {
		at[id] = i
		out = append(out, LeadGroup{ID: id, Title: title(id), Reach: make([]LeadCell, b.top+1)})
	}
	for _, it := range items {
		for _, k := range keys(it) {
			i, ok := at[k]
			if !ok {
				continue
			}
			members[i] = append(members[i], it)
		}
	}
	for i := range out {
		b.fill(&out[i], members[i], cohort != "" && out[i].ID != LeadNone)
	}
	return out
}

// fill counts a group's items by level and state.
func (b *leadBuilder) fill(g *LeadGroup, items []*leadItem, isCohort bool) {
	var deals []*leadDeal
	for _, it := range items {
		for n := 0; n <= it.level && n <= b.top; n++ {
			b.add(&g.Reach[n], it)
		}
		switch it.status {
		case DealWon:
			b.add(&g.Won, it)
		case DealLost:
			b.add(&g.Lost, it)
		default:
			b.add(&g.Open, it)
		}
		g.OpenAmount += it.open
		if b.unit == LeadUnitCompanies {
			g.Deals += len(it.all)
		} else {
			g.Deals++
		}
		for _, x := range it.deals {
			if !isCohort || x.inCohort(g.ID) {
				deals = append(deals, x)
			}
		}
		if isCohort && b.unit == LeadUnitCompanies && it.best != nil && !it.best.inCohort(g.ID) {
			if g.Elsewhere == nil {
				g.Elsewhere = &LeadCell{}
			}
			b.add(g.Elsewhere, it)
		}
	}
	g.Entry = make([]*float64, len(g.Reach))
	g.Step = make([]*float64, len(g.Reach))
	for n := range g.Reach {
		g.Entry[n] = ratio(g.Reach[n].Count, g.Reach[0].Count)
		if n > 0 {
			g.Step[n] = ratio(g.Reach[n].Count, g.Reach[n-1].Count)
		}
	}
	if isCohort {
		g.Reasons = map[string]int{}
		for _, x := range deals {
			for _, h := range x.cohorts {
				if h.Cohort != g.ID {
					continue
				}
				seen := map[string]bool{}
				for _, r := range h.Reasons {
					if !seen[r.Kind] {
						seen[r.Kind] = true
						g.Reasons[r.Kind]++
					}
				}
			}
		}
	}
	g.TimeTo = b.timeTo(deals, g.ID, isCohort)
}

// timeTo is the median days the deals took to reach each level of the
// plan's time_to: from the creation, or for a cohort from its end.
func (b *leadBuilder) timeTo(deals []*leadDeal, cohort string, isCohort bool) []LeadTime {
	out := []LeadTime{}
	var end time.Time
	if isCohort {
		for _, c := range b.m.Cohorts {
			if c.ID == cohort {
				if _, e, ok := c.span(); ok {
					end = time.Date(e.Year(), e.Month(), e.Day(), 0, 0, 0, 0, b.db.loc).AddDate(0, 0, 1)
				}
			}
		}
	}
	for _, l := range b.m.TimeTo {
		if l < 0 || l > b.top {
			continue
		}
		lt := LeadTime{Level: l, From: "created"}
		if isCohort {
			lt.From = "event_end"
		}
		var days []float64
		for _, x := range deals {
			at := x.reached[l]
			start, ok := x.created, x.createdOK
			if isCohort {
				start, ok = end, !end.IsZero()
			}
			if at.IsZero() || !ok {
				continue
			}
			d := at.Sub(start).Hours() / 24
			days = append(days, max(0, d))
		}
		lt.Deals = len(days)
		lt.MedianDays = median(days)
		out = append(out, lt)
	}
	return out
}

// flow is the bands from channel to cohort and from cohort to level.
func (b *leadBuilder) flow(items []*leadItem) {
	at := map[string]int{}
	band := func(fk, f, tk, t string, it *leadItem) {
		k := fk + "\x00" + f + "\x00" + tk + "\x00" + t
		i, ok := at[k]
		if !ok {
			i = len(b.out.Flow)
			at[k] = i
			b.out.Flow = append(b.out.Flow, LeadLink{FromKind: fk, From: f, ToKind: tk, To: t})
		}
		b.add(&b.out.Flow[i].LeadCell, it)
	}
	b.out.AtLevel = make([]LeadCell, b.top+1)
	for _, it := range items {
		if it.level >= 0 && it.level <= b.top {
			b.add(&b.out.AtLevel[it.level], it)
		}
		var chs, cos []string
		for _, x := range it.deals {
			if !contains(chs, x.channel) {
				chs = append(chs, x.channel)
			}
			for _, k := range b.cohortKeys(x) {
				if !contains(cos, k) {
					cos = append(cos, k)
				}
			}
		}
		if len(cos) > 1 {
			cos = removeString(cos, LeadNone)
		}
		for _, ch := range chs {
			for _, co := range cos {
				band("channel", ch, "cohort", co, it)
			}
		}
		for _, co := range cos {
			band("cohort", co, "level", itoa(it.level), it)
		}
	}
}

func removeString(xs []string, x string) []string {
	out := xs[:0]
	for _, v := range xs {
		if v != x {
			out = append(out, v)
		}
	}
	return out
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}

// weeks are the selected deals created by week and channel.
func (b *leadBuilder) weeks(sel []*leadDeal) {
	at := map[string]int{}
	for _, x := range sel {
		if !x.createdOK {
			continue
		}
		d := dayOf(x.created)
		wd := (int(d.Weekday()) + 6) % 7 // Monday is 0
		w := d.AddDate(0, 0, -wd).Format(time.DateOnly)
		i, ok := at[w]
		if !ok {
			i = len(b.out.Weeks)
			at[w] = i
			b.out.Weeks = append(b.out.Weeks, LeadWeek{Week: w, Channels: map[string]LeadCell{}})
		}
		c := b.out.Weeks[i].Channels[x.channel]
		c.Count++
		c.DealIDs = append(c.DealIDs, x.d.ID)
		b.out.Weeks[i].Channels[x.channel] = c
	}
	sort.Slice(b.out.Weeks, func(i, j int) bool { return b.out.Weeks[i].Week < b.out.Weeks[j].Week })
}

// overlaps are the companies each two cohorts share among the selected
// deals.
func (b *leadBuilder) overlaps(sel []*leadDeal) {
	n := len(b.m.Cohorts)
	ov := LeadOverlaps{Cohorts: make([]string, 0, n), Cells: make([][]LeadCell, n)}
	sets := make([]map[string]bool, n)
	for i, c := range b.m.Cohorts {
		ov.Cohorts = append(ov.Cohorts, c.ID)
		sets[i] = map[string]bool{}
		for _, x := range sel {
			if x.company != "" && x.inCohort(c.ID) {
				sets[i][x.company] = true
			}
		}
	}
	for i := range n {
		ov.Cells[i] = make([]LeadCell, n)
		for j := range n {
			var ids []string
			for c := range sets[i] {
				if sets[j][c] {
					ids = append(ids, c)
				}
			}
			sort.Strings(ids)
			ov.Cells[i][j] = LeadCell{Count: len(ids), CompanyIDs: ids}
		}
	}
	b.out.Overlaps = ov
}

// unattributed are the selected deals of the fallback channel, or of none.
func (b *leadBuilder) unattributed(sel []*leadDeal) {
	fb := ""
	for _, c := range b.m.Channels {
		if c.Match.Fallback {
			fb = c.ID
		}
	}
	u := LeadUnattributed{Channel: fb}
	for _, x := range sel {
		if x.channel == fb {
			u.Count++
			u.DealIDs = append(u.DealIDs, x.d.ID)
		}
	}
	u.Share = ratio(u.Count, len(sel))
	b.out.Unattributed = u
}

// touches are the companies the outreach touched in the period.
func (b *leadBuilder) touches(loc *time.Location) {
	q := b.in.Query
	from, okF := b.db.day(q.From)
	to, okT := b.db.day(q.To)
	t := LeadTouches{Reach: make([]LeadCell, b.top+1)}
	seen := map[string]bool{}
	for _, x := range b.in.Data.Touches {
		d, ok := Day(x.At)
		if !ok {
			continue
		}
		d = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, loc)
		if okF && d.Before(from) || okT && d.After(to) {
			continue
		}
		c := x.CompanyID
		if c == "" {
			c = b.people[x.PersonID].CompanyID
		}
		if c == "" || seen[c] {
			continue
		}
		seen[c] = true
		t.Companies.Count++
		t.Companies.CompanyIDs = append(t.Companies.CompanyIDs, c)
		deals := b.byComp[c]
		if len(deals) == 0 {
			continue
		}
		t.WithDeal.Count++
		t.WithDeal.CompanyIDs = append(t.WithDeal.CompanyIDs, c)
		best := 0
		for _, x := range deals {
			best = max(best, x.level)
		}
		for n := 0; n <= best && n <= b.top; n++ {
			t.Reach[n].Count++
			t.Reach[n].CompanyIDs = append(t.Reach[n].CompanyIDs, c)
		}
	}
	sort.Strings(t.Companies.CompanyIDs)
	sort.Strings(t.WithDeal.CompanyIDs)
	b.out.Touches = t
}

// row is a deal as the list shows it.
func (b *leadBuilder) row(x *leadDeal) LeadDealRow {
	r := LeadDealRow{ID: x.d.ID, Title: x.d.Title, CompanyID: x.company, Company: b.compName[x.company], Channel: x.channel,
		Cohorts: x.cohorts, Level: x.level, Status: x.d.Status, Amount: x.amount, HasAmount: x.hasAmount, Pipeline: x.d.PipelineID,
		Source: x.d.Source, LostReason: x.d.LostReason}
	if r.Cohorts == nil {
		r.Cohorts = []LeadCohortHit{}
	}
	if x.stageOK {
		r.Stage = x.stage.Name
	}
	if x.pipelineOK {
		r.Pipeline = x.pipeline.Name
	}
	if x.createdOK {
		r.Created = x.created.Format(time.DateOnly)
	}
	return r
}

// Redact leaves out every title and id, for a reader of the strategy who
// may not read the CRM: the counts stay.
func (v *StrategyLeadMapView) Redact() {
	v.Rows = nil
	v.Redacted = true
	wipe := func(c *LeadCell) { c.DealIDs, c.CompanyIDs = nil, nil }
	groups := [][]LeadGroup{v.ByChannel, v.ByCohort, v.ByMonth, v.ByRegion, v.ByKind}
	for _, gs := range groups {
		for i := range gs {
			g := &gs[i]
			for n := range g.Reach {
				wipe(&g.Reach[n])
			}
			wipe(&g.Won)
			wipe(&g.Open)
			wipe(&g.Lost)
			if g.Elsewhere != nil {
				wipe(g.Elsewhere)
			}
		}
	}
	for i := range v.Flow {
		wipe(&v.Flow[i].LeadCell)
	}
	for i := range v.AtLevel {
		wipe(&v.AtLevel[i])
	}
	for i := range v.Weeks {
		for k, c := range v.Weeks[i].Channels {
			wipe(&c)
			v.Weeks[i].Channels[k] = c
		}
	}
	for i := range v.Overlaps.Cells {
		for j := range v.Overlaps.Cells[i] {
			wipe(&v.Overlaps.Cells[i][j])
		}
	}
	wipe(&v.Unattributed.LeadCell)
	wipe(&v.Touches.Companies)
	wipe(&v.Touches.WithDeal)
	for n := range v.Touches.Reach {
		wipe(&v.Touches.Reach[n])
	}
}
