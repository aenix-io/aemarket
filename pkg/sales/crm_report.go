package sales

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// The CRM dashboards: every block of docs/design/crm.md "Dashboards",
// derived in memory from the dataset like the pipeline report. Amounts are
// converted to the report currency with the fx table of the settings; a
// currency without a rate counts at par and is flagged. Every list item
// carries the ids of the deals behind its number, so the screen can link.
//
// What is a snapshot and what follows the period:
//   - the open pipeline, the forecast, the hygiene lists, the overdue tasks
//     and the pipeline value of the outreach block are as of now;
//   - bookings, win rate, lost reasons and the won value of the outreach
//     block count deals closed within the period;
//   - conversion counts the stages entered within the period;
//   - sources and campaigns count the deals and leads created within it;
//   - activity counts what was done within it, forms the submissions.
//
// The filters (pipelines, owners, segments, sources) select deals; an
// activity linked to a deal follows its deal, an activity without one only
// the owner filter; submissions follow none of them.

// SegmentNone is the segment of a deal whose company and people have none.
const SegmentNone Segment = "none"

// dashboardDefaultMonths is the period when the query names none: this month
// and the five before it.
const dashboardDefaultMonths = 6

// DashboardQuery selects the period and the deals of the dashboards. From and
// To are days (YYYY-MM-DD), both included; empty To is today, empty From the
// first day of the month five months before To. Empty filters select all.
type DashboardQuery struct {
	From        string    `json:"from,omitempty"`
	To          string    `json:"to,omitempty"`
	PipelineIDs []string  `json:"pipeline_ids,omitempty"`
	Owners      []string  `json:"owners,omitempty"`
	Segments    []Segment `json:"segments,omitempty"`
	Sources     []string  `json:"sources,omitempty"`
}

// Dashboard is every block of the Dashboards screen.
type Dashboard struct {
	GeneratedAt           string             `json:"generated_at"`
	Currency              string             `json:"currency"`
	From                  string             `json:"from"`
	To                    string             `json:"to"`
	UnconvertedCurrencies []string           `json:"unconverted_currencies"`
	Pipelines             []DashPipeline     `json:"pipelines"`
	Forecast              []DashForecast     `json:"forecast"`
	Bookings              DashBookings       `json:"bookings"`
	WinRate               DashWinRate        `json:"win_rate"`
	Conversion            []DashConversion   `json:"conversion"`
	LostReasons           []DashLostReason   `json:"lost_reasons"`
	Sources               DashSources        `json:"sources"`
	Hygiene               DashHygiene        `json:"hygiene"`
	Activity              DashActivity       `json:"activity"`
	Forms                 []DashForm         `json:"forms"`
	Outreach              []DashOutreachLine `json:"outreach"`
}

// DashStage is one stage of the funnel: the open deals standing in it.
type DashStage struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Probability int      `json:"probability"`
	Count       int      `json:"count"`
	Amount      float64  `json:"amount"`
	Weighted    float64  `json:"weighted"`
	DealIDs     []string `json:"deal_ids"`
}

// DashPipeline is the open pipeline of one sales process, its open stages in
// order. A deal on a stage the pipeline no longer has counts in the totals
// only.
type DashPipeline struct {
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Count    int         `json:"count"`
	Amount   float64     `json:"amount"`
	Weighted float64     `json:"weighted"`
	DealIDs  []string    `json:"deal_ids"`
	Stages   []DashStage `json:"stages"`
}

// DashForecast is the open pipeline expected to close in one bucket:
// "overdue", a month (YYYY-MM, this one and the next five), "later" or
// "undated". Pipeline, BestCase and Commit split Amount by forecast
// category; Omitted is the value its owners left out of the forecast, which
// is not in Amount or Weighted.
type DashForecast struct {
	Bucket   string   `json:"bucket"`
	Count    int      `json:"count"`
	Amount   float64  `json:"amount"`
	Weighted float64  `json:"weighted"`
	Pipeline float64  `json:"pipeline"`
	BestCase float64  `json:"best_case"`
	Commit   float64  `json:"commit"`
	Omitted  float64  `json:"omitted"`
	DealIDs  []string `json:"deal_ids"`
}

// DashBooking is what was won in one month (or the period, Month "total"):
// the won value split by deal type, and the annual recurring revenue the
// recurring deals among them add (monthly × 12, annual as is).
type DashBooking struct {
	Month            string   `json:"month"`
	Count            int      `json:"count"`
	Won              float64  `json:"won"`
	NewBusiness      float64  `json:"new_business"`
	ExpansionRenewal float64  `json:"expansion_renewal"`
	Other            float64  `json:"other"`
	NewARR           float64  `json:"new_arr"`
	DealIDs          []string `json:"deal_ids"`
}

// DashBookings is the bookings per month of the period and their total.
type DashBookings struct {
	Months []DashBooking `json:"months"`
	Total  DashBooking   `json:"total"`
}

// DashWinGroup is the win rate of one group of closed deals: won against won
// and lost, and the median days from creation to a win. Rate and
// MedianDaysToWin are null without the deals to compute them.
type DashWinGroup struct {
	Key             string   `json:"key"`
	Won             int      `json:"won"`
	Lost            int      `json:"lost"`
	Rate            *float64 `json:"rate"`
	WonAmount       float64  `json:"won_amount"`
	MedianDaysToWin *float64 `json:"median_days_to_win"`
	DealIDs         []string `json:"deal_ids"`
}

// DashWinRate is the win rate over the period, per month, per source and per
// segment.
type DashWinRate struct {
	Period    DashWinGroup   `json:"period"`
	Months    []DashWinGroup `json:"months"`
	BySource  []DashWinGroup `json:"by_source"`
	BySegment []DashWinGroup `json:"by_segment"`
}

// DashStageConversion is one open stage: the deals that entered it within the
// period, how many of them went on to a later stage or were won, and the
// median days a deal stayed in it before moving on or closing.
type DashStageConversion struct {
	StageID    string   `json:"stage_id"`
	Name       string   `json:"name"`
	Entered    int      `json:"entered"`
	Advanced   int      `json:"advanced"`
	Rate       *float64 `json:"rate"`
	MedianDays *float64 `json:"median_days"`
	DealIDs    []string `json:"deal_ids"`
}

// DashConversion is the stage conversion of one pipeline.
type DashConversion struct {
	PipelineID string                `json:"pipeline_id"`
	Name       string                `json:"name"`
	Stages     []DashStageConversion `json:"stages"`
}

// DashLostReason is one reason deals were lost within the period; "none"
// collects the deals lost without one.
type DashLostReason struct {
	Reason  string   `json:"reason"`
	Count   int      `json:"count"`
	Amount  float64  `json:"amount"`
	DealIDs []string `json:"deal_ids"`
}

// DashSourceRow is what one source, campaign or form brought within the
// period: leads, deals (qualified, any status), the value still open and
// the value won among them.
type DashSourceRow struct {
	Key      string   `json:"key"`
	Name     string   `json:"name,omitempty"`
	Leads    int      `json:"leads"`
	Deals    int      `json:"deals"`
	Pipeline float64  `json:"pipeline"`
	Won      float64  `json:"won"`
	DealIDs  []string `json:"deal_ids"`
}

// DashSources groups the created deals and leads by source, UTM campaign and
// form; "none" collects those without one.
type DashSources struct {
	BySource   []DashSourceRow `json:"by_source"`
	ByCampaign []DashSourceRow `json:"by_campaign"`
	ByForm     []DashSourceRow `json:"by_form"`
}

// DashDealRef is one open deal on a hygiene list. Days is how long it has
// been in its stage (rotting) or past its expected close (past close).
type DashDealRef struct {
	ID            string  `json:"id"`
	Title         string  `json:"title"`
	Owner         string  `json:"owner,omitempty"`
	PipelineID    string  `json:"pipeline_id,omitempty"`
	StageID       string  `json:"stage_id,omitempty"`
	Amount        float64 `json:"amount"`
	ExpectedClose string  `json:"expected_close,omitempty"`
	Days          int     `json:"days,omitempty"`
}

// DashHygieneList is one hygiene list with its count and value.
type DashHygieneList struct {
	Count   int           `json:"count"`
	Amount  float64       `json:"amount"`
	DealIDs []string      `json:"deal_ids"`
	Deals   []DashDealRef `json:"deals"`
}

// DashHygiene is the open deals that need care.
type DashHygiene struct {
	NoNextStep        DashHygieneList `json:"no_next_step"`
	PastExpectedClose DashHygieneList `json:"past_expected_close"`
	Rotting           DashHygieneList `json:"rotting"`
	NoAmount          DashHygieneList `json:"no_amount"`
}

// DashActivityWeek is what one owner did in one ISO week (2026-W51):
// tasks, calls, meetings (lunches included) and the rest (emails,
// deadlines).
type DashActivityWeek struct {
	Week        string   `json:"week"`
	WeekStart   string   `json:"week_start"`
	Owner       string   `json:"owner"`
	Tasks       int      `json:"tasks"`
	Calls       int      `json:"calls"`
	Meetings    int      `json:"meetings"`
	Other       int      `json:"other"`
	ActivityIDs []string `json:"activity_ids"`
	DealIDs     []string `json:"deal_ids"`
}

// DashOverdue is one activity not done by its day.
type DashOverdue struct {
	ActivityID  string       `json:"activity_id"`
	Kind        ActivityKind `json:"kind"`
	Subject     string       `json:"subject"`
	Owner       string       `json:"owner,omitempty"`
	Due         string       `json:"due"`
	DaysOverdue int          `json:"days_overdue"`
	DealIDs     []string     `json:"deal_ids"`
}

// DashActivity is the activity block: done per week and owner, and what is
// overdue now.
type DashActivity struct {
	Weeks   []DashActivityWeek `json:"weeks"`
	Overdue []DashOverdue      `json:"overdue"`
}

// DashFormWeek is one form's submissions in one ISO week and how many of
// them became a deal or lead.
type DashFormWeek struct {
	Week        string   `json:"week"`
	WeekStart   string   `json:"week_start"`
	Submissions int      `json:"submissions"`
	WithDeal    int      `json:"with_deal"`
	DealIDs     []string `json:"deal_ids"`
}

// DashForm is one form's submissions within the period; spam is counted
// apart and not in Submissions.
type DashForm struct {
	FormID      string         `json:"form_id"`
	Title       string         `json:"title"`
	Submissions int            `json:"submissions"`
	WithDeal    int            `json:"with_deal"`
	Spam        int            `json:"spam"`
	DealIDs     []string       `json:"deal_ids"`
	Weeks       []DashFormWeek `json:"weeks"`
}

// DashOutreachLine is one segment of the outreach next to its revenue: the
// companies tracked in it, those with a deal (not a lead), the open pipeline
// of their deals now and the value won within the period.
type DashOutreachLine struct {
	Segment           Segment  `json:"segment"`
	Companies         int      `json:"companies"`
	CompaniesWithDeal int      `json:"companies_with_deal"`
	OpenDeals         int      `json:"open_deals"`
	Pipeline          float64  `json:"pipeline"`
	WonDeals          int      `json:"won_deals"`
	Won               float64  `json:"won"`
	CompanyIDs        []string `json:"company_ids"`
	DealIDs           []string `json:"deal_ids"`
}

// dashDeal is a deal with what the blocks read already resolved.
type dashDeal struct {
	d                  Deal
	amount             float64 // in the report currency
	arr                float64 // annual recurring revenue, report currency
	p                  int     // effective probability
	segment            Segment
	created, won, lost time.Time
	createdOK          bool
	wonOK, lostOK      bool
	expected           time.Time
	expectedOK         bool
	pipeline           Pipeline
	pipelineOK         bool
	stage              Stage
	stageIdx           int
	stageOK            bool
	hasAmount          bool
	lastStage          time.Time // the last stage entry, else the creation
	lastStageOK        bool
}

func (x dashDeal) weighted() float64 { return x.amount * float64(x.p) / 100 }

func (x dashDeal) forecast() Forecast {
	if x.d.Forecast != "" {
		return x.d.Forecast
	}
	return ForecastFor(x.p)
}

type dashBuilder struct {
	ds          Dataset
	q           DashboardQuery
	currency    string
	now, today  time.Time
	from, end   time.Time // the period is [from, end)
	unknown     map[string]bool
	companies   map[string]Company
	people      map[string]Person
	deals       []dashDeal // the deals the filters select, by id
	dealByID    map[string]dashDeal
	allDealByID map[string]bool
}

// BuildCRMDashboard derives the Dashboards screen from the dataset as of now.
// Pure.
func BuildCRMDashboard(d Dataset, q DashboardQuery, now time.Time) Dashboard {
	now = now.UTC()
	b := &dashBuilder{
		ds:          d,
		q:           q,
		currency:    d.Settings.Currency,
		now:         now,
		today:       dayStart(now),
		unknown:     map[string]bool{},
		companies:   make(map[string]Company, len(d.Companies)),
		people:      make(map[string]Person, len(d.People)),
		dealByID:    map[string]dashDeal{},
		allDealByID: map[string]bool{},
	}
	if b.currency == "" {
		b.currency = "USD"
	}
	b.period()
	for _, c := range d.Companies {
		b.companies[c.ID] = c
	}
	for _, p := range d.People {
		b.people[p.ID] = p
	}
	b.resolve()

	out := Dashboard{
		GeneratedAt:           now.Format(time.RFC3339),
		Currency:              b.currency,
		From:                  b.from.Format(pdDayLayout),
		To:                    b.end.AddDate(0, 0, -1).Format(pdDayLayout),
		UnconvertedCurrencies: []string{},
	}
	out.Pipelines = b.pipelines()
	out.Forecast = b.forecastBlock()
	out.Bookings = b.bookings()
	out.WinRate = b.winRate()
	out.Conversion = b.conversion()
	out.LostReasons = b.lostReasons()
	out.Sources = b.sources()
	out.Hygiene = b.hygiene()
	out.Activity = b.activity()
	out.Forms = b.forms()
	out.Outreach = b.outreach()
	for c := range b.unknown {
		out.UnconvertedCurrencies = append(out.UnconvertedCurrencies, c)
	}
	sort.Strings(out.UnconvertedCurrencies)
	return out
}

// period reads From and To; an unreadable or reversed From falls back to the
// default.
func (b *dashBuilder) period() {
	to := b.today
	if t, ok := parsePDDay(b.q.To); ok {
		to = t
	}
	from := monthStart(to).AddDate(0, -(dashboardDefaultMonths - 1), 0)
	if t, ok := parsePDDay(b.q.From); ok && !t.After(to) {
		from = t
	}
	b.from, b.end = from, to.AddDate(0, 0, 1)
}

func (b *dashBuilder) inPeriod(t time.Time, ok bool) bool { return within(t, ok, b.from, b.end) }

// crmMoment reads a CRM moment: RFC 3339 as the application stamps it,
// Pipedrive's "YYYY-MM-DD HH:MM:SS" as imported, or a plain day.
func crmMoment(s string) (time.Time, bool) {
	if t, ok := parsePDTime(s); ok {
		return t, true
	}
	return parsePDDay(s)
}

// convert puts an amount of a currency into the report currency, the way the
// pipeline report does: by the fx rate, at par and flagged without one.
func (b *dashBuilder) convert(v float64, currency string) float64 {
	if currency == "" || currency == b.currency {
		return v
	}
	if rate, ok := b.ds.Settings.FX[currency]; ok {
		return v * rate
	}
	b.unknown[currency] = true
	return v
}

// annualFactor is how many times a year a billing is paid; one-time revenue
// is not recurring.
func annualFactor(bl Billing) float64 {
	switch bl {
	case BillingMonthly:
		return 12
	case BillingAnnual:
		return 1
	}
	return 0
}

// dealSegment is the company's segment, else the main person's (the first
// person's without one), else their company's, else none.
func (b *dashBuilder) dealSegment(d Deal) Segment {
	if c, ok := b.companies[d.CompanyID]; ok && c.Segment != "" {
		return c.Segment
	}
	pid := d.PrimaryPersonID
	if pid == "" && len(d.PersonIDs) > 0 {
		pid = d.PersonIDs[0]
	}
	if p, ok := b.people[pid]; ok {
		if p.Segment != "" {
			return p.Segment
		}
		if c, ok := b.companies[p.CompanyID]; ok && c.Segment != "" {
			return c.Segment
		}
	}
	return SegmentNone
}

func inList[T comparable](list []T, v T) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (b *dashBuilder) selected(x dashDeal) bool {
	q := b.q
	if len(q.PipelineIDs) > 0 && !inList(q.PipelineIDs, x.d.PipelineID) {
		return false
	}
	if len(q.Owners) > 0 && !inList(q.Owners, x.d.Owner) {
		return false
	}
	if len(q.Segments) > 0 && !inList(q.Segments, x.segment) {
		return false
	}
	if len(q.Sources) > 0 && !inList(q.Sources, x.d.Source) {
		return false
	}
	return true
}

// resolve converts and parses every deal and keeps those the filters select.
func (b *dashBuilder) resolve() {
	deals := append([]Deal(nil), b.ds.CRM.Deals...)
	sort.SliceStable(deals, func(i, j int) bool { return deals[i].ID < deals[j].ID })
	for _, d := range deals {
		b.allDealByID[d.ID] = true
		x := dashDeal{d: d, segment: b.dealSegment(d), stageIdx: -1}
		if !b.selected(x) {
			continue
		}
		raw := d.Amount
		if t, ok := d.ItemsTotal(); ok {
			raw = t
			for _, li := range d.Items {
				bl := li.Billing
				if bl == "" {
					bl = d.Billing
				}
				x.arr += li.Total() * annualFactor(bl)
			}
		} else {
			x.arr = d.Amount * annualFactor(d.Billing)
		}
		x.hasAmount = raw != 0
		x.amount = b.convert(raw, d.Currency)
		x.arr = b.convert(x.arr, d.Currency)
		x.pipeline, x.pipelineOK = b.ds.CRM.Config.Pipeline(d.PipelineID)
		if x.pipelineOK {
			x.stage, x.stageIdx, x.stageOK = x.pipeline.Stage(d.StageID)
		}
		if d.Probability != nil {
			x.p = *d.Probability
		} else {
			x.p = x.stage.Probability
		}
		x.created, x.createdOK = crmMoment(d.CreatedAt)
		x.won, x.wonOK = crmMoment(d.WonAt)
		x.lost, x.lostOK = crmMoment(d.LostAt)
		x.expected, x.expectedOK = parsePDDay(d.ExpectedClose)
		x.lastStage, x.lastStageOK = x.created, x.createdOK
		if n := len(d.StageHistory); n > 0 {
			if t, ok := crmMoment(d.StageHistory[n-1].At); ok {
				x.lastStage, x.lastStageOK = t, true
			}
		}
		b.deals = append(b.deals, x)
		b.dealByID[d.ID] = x
	}
}

// median of the values rounded to a tenth; nil without values.
func median(vs []float64) *float64 {
	if len(vs) == 0 {
		return nil
	}
	s := append([]float64(nil), vs...)
	sort.Float64s(s)
	m := s[len(s)/2]
	if len(s)%2 == 0 {
		m = (s[len(s)/2-1] + s[len(s)/2]) / 2
	}
	m = math.Round(m*10) / 10
	return &m
}

func ratio(a, total int) *float64 {
	if total == 0 {
		return nil
	}
	r := float64(a) / float64(total)
	return &r
}

func days(from, to time.Time) float64 { return to.Sub(from).Hours() / 24 }

// isoWeek names t's ISO week and the Monday it starts on.
func isoWeek(t time.Time) (string, string) {
	y, w := t.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w), weekStart(t).Format(pdDayLayout)
}

// orderedPipelines is the configured pipelines by order, then the ids of
// pipelines open deals stand on that the configuration no longer has.
func (b *dashBuilder) orderedPipelines() []Pipeline {
	ps := append([]Pipeline(nil), b.ds.CRM.Config.Pipelines...)
	sort.SliceStable(ps, func(i, j int) bool { return ps[i].Order < ps[j].Order })
	known := map[string]bool{}
	for _, p := range ps {
		known[p.ID] = true
	}
	for _, x := range b.deals {
		if x.d.PipelineID != "" && !known[x.d.PipelineID] {
			known[x.d.PipelineID] = true
			ps = append(ps, Pipeline{ID: x.d.PipelineID, Name: x.d.PipelineID})
		}
	}
	var out []Pipeline
	for _, p := range ps {
		if len(b.q.PipelineIDs) > 0 && !inList(b.q.PipelineIDs, p.ID) {
			continue
		}
		out = append(out, p)
	}
	return out
}

// pipelines is the open pipeline per pipeline and open stage. An archived
// pipeline shows only while open deals stand on it.
func (b *dashBuilder) pipelines() []DashPipeline {
	out := []DashPipeline{}
	for _, p := range b.orderedPipelines() {
		dp := DashPipeline{ID: p.ID, Name: p.Name, DealIDs: []string{}, Stages: []DashStage{}}
		at := map[string]int{}
		for _, s := range p.Stages {
			if !s.IsKind(StageOpen) {
				continue
			}
			at[s.ID] = len(dp.Stages)
			dp.Stages = append(dp.Stages, DashStage{ID: s.ID, Name: s.Name, Probability: s.Probability, DealIDs: []string{}})
		}
		for _, x := range b.deals {
			if x.d.Status != DealOpen || x.d.PipelineID != p.ID {
				continue
			}
			dp.Count++
			dp.Amount += x.amount
			dp.Weighted += x.weighted()
			dp.DealIDs = append(dp.DealIDs, x.d.ID)
			if i, ok := at[x.d.StageID]; ok {
				s := &dp.Stages[i]
				s.Count++
				s.Amount += x.amount
				s.Weighted += x.weighted()
				s.DealIDs = append(s.DealIDs, x.d.ID)
			}
		}
		if p.Archived && dp.Count == 0 {
			continue
		}
		out = append(out, dp)
	}
	return out
}

// forecastBlock is the open pipeline by expected close, split by forecast
// category.
func (b *dashBuilder) forecastBlock() []DashForecast {
	out := []DashForecast{{Bucket: "overdue"}}
	at := map[string]int{}
	for i := 0; i < forecastMonths; i++ {
		k := monthStart(b.now).AddDate(0, i, 0).Format("2006-01")
		at[k] = len(out)
		out = append(out, DashForecast{Bucket: k})
	}
	later := len(out)
	out = append(out, DashForecast{Bucket: "later"}, DashForecast{Bucket: "undated"})
	for i := range out {
		out[i].DealIDs = []string{}
	}
	for _, x := range b.deals {
		if x.d.Status != DealOpen {
			continue
		}
		var i int
		switch {
		case !x.expectedOK:
			i = later + 1
		case x.expected.Before(b.today):
			i = 0
		default:
			var ok bool
			if i, ok = at[x.expected.Format("2006-01")]; !ok {
				i = later
			}
		}
		f := &out[i]
		f.DealIDs = append(f.DealIDs, x.d.ID)
		cat := x.forecast()
		if cat == ForecastOmitted {
			f.Omitted += x.amount
			continue
		}
		f.Count++
		f.Amount += x.amount
		f.Weighted += x.weighted()
		switch cat {
		case ForecastCommit:
			f.Commit += x.amount
		case ForecastBestCase:
			f.BestCase += x.amount
		default:
			f.Pipeline += x.amount
		}
	}
	return out
}

// periodMonths is every month the period touches, oldest first.
func (b *dashBuilder) periodMonths() []string {
	var out []string
	last := b.end.AddDate(0, 0, -1)
	for m := monthStart(b.from); !m.After(last); m = m.AddDate(0, 1, 0) {
		out = append(out, m.Format("2006-01"))
	}
	return out
}

func addBooking(bk *DashBooking, x dashDeal) {
	bk.Count++
	bk.Won += x.amount
	switch x.d.DealType {
	case "new_business":
		bk.NewBusiness += x.amount
	case "expansion", "renewal":
		bk.ExpansionRenewal += x.amount
	default:
		bk.Other += x.amount
	}
	bk.NewARR += x.arr
	bk.DealIDs = append(bk.DealIDs, x.d.ID)
}

// bookings is the value won per month of the period.
func (b *dashBuilder) bookings() DashBookings {
	out := DashBookings{Total: DashBooking{Month: "total", DealIDs: []string{}}, Months: []DashBooking{}}
	at := map[string]int{}
	for _, m := range b.periodMonths() {
		at[m] = len(out.Months)
		out.Months = append(out.Months, DashBooking{Month: m, DealIDs: []string{}})
	}
	for _, x := range b.deals {
		if x.d.Status != DealWon || !b.inPeriod(x.won, x.wonOK) {
			continue
		}
		addBooking(&out.Months[at[x.won.Format("2006-01")]], x)
		addBooking(&out.Total, x)
	}
	return out
}

// winAcc gathers one group of the win rate.
type winAcc struct {
	g    DashWinGroup
	days []float64
}

func (a *winAcc) add(x dashDeal, won bool) {
	a.g.DealIDs = append(a.g.DealIDs, x.d.ID)
	if !won {
		a.g.Lost++
		return
	}
	a.g.Won++
	a.g.WonAmount += x.amount
	if x.createdOK {
		a.days = append(a.days, days(x.created, x.won))
	}
}

func (a *winAcc) done() DashWinGroup {
	a.g.Rate = ratio(a.g.Won, a.g.Won+a.g.Lost)
	a.g.MedianDaysToWin = median(a.days)
	if a.g.DealIDs == nil {
		a.g.DealIDs = []string{}
	}
	return a.g
}

// winRate counts the deals won or lost within the period.
func (b *dashBuilder) winRate() DashWinRate {
	period := &winAcc{g: DashWinGroup{Key: "period"}}
	months := map[string]*winAcc{}
	sources := map[string]*winAcc{}
	segments := map[string]*winAcc{}
	get := func(m map[string]*winAcc, k string) *winAcc {
		if m[k] == nil {
			m[k] = &winAcc{g: DashWinGroup{Key: k}}
		}
		return m[k]
	}
	for _, x := range b.deals {
		var won bool
		var at time.Time
		switch {
		case x.d.Status == DealWon && b.inPeriod(x.won, x.wonOK):
			won, at = true, x.won
		case x.d.Status == DealLost && b.inPeriod(x.lost, x.lostOK):
			at = x.lost
		default:
			continue
		}
		src := x.d.Source
		if src == "" {
			src = "none"
		}
		period.add(x, won)
		get(months, at.Format("2006-01")).add(x, won)
		get(sources, src).add(x, won)
		get(segments, string(x.segment)).add(x, won)
	}
	out := DashWinRate{Period: period.done(), Months: []DashWinGroup{}}
	for _, m := range b.periodMonths() {
		out.Months = append(out.Months, get(months, m).done())
	}
	out.BySource = sortedGroups(sources)
	out.BySegment = sortedGroups(segments)
	return out
}

func sortedGroups(m map[string]*winAcc) []DashWinGroup {
	out := []DashWinGroup{}
	for _, a := range m {
		out = append(out, a.done())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// conversion is, per pipeline and open stage, the share of the deals that
// entered the stage within the period and later entered a stage after it
// (other than a lost one) or were won, and the median days they stayed in
// it: until the next stage entry, else until the close. An archived
// pipeline shows only when a deal entered one of its stages within the
// period.
func (b *dashBuilder) conversion() []DashConversion {
	out := []DashConversion{}
	for _, p := range b.orderedPipelines() {
		if len(p.Stages) == 0 {
			continue
		}
		dc := DashConversion{PipelineID: p.ID, Name: p.Name, Stages: []DashStageConversion{}}
		type acc struct {
			entered, advanced map[string]bool
			ids               []string
			days              []float64
		}
		accs := make([]acc, len(p.Stages))
		for i := range accs {
			accs[i] = acc{entered: map[string]bool{}, advanced: map[string]bool{}}
		}
		for _, x := range b.deals {
			h := x.d.StageHistory
			idx := make([]int, len(h))
			ts := make([]time.Time, len(h))
			oks := make([]bool, len(h))
			for k, e := range h {
				pid := e.PipelineID
				if pid == "" {
					pid = x.d.PipelineID
				}
				idx[k] = -1
				if pid == p.ID {
					_, idx[k], _ = p.Stage(e.StageID)
				}
				ts[k], oks[k] = crmMoment(e.At)
			}
			for k := range h {
				i := idx[k]
				if i < 0 || !p.Stages[i].IsKind(StageOpen) || !b.inPeriod(ts[k], oks[k]) {
					continue
				}
				a := &accs[i]
				if !a.entered[x.d.ID] {
					a.entered[x.d.ID] = true
					a.ids = append(a.ids, x.d.ID)
				}
				adv := x.d.Status == DealWon
				// A later lost stage closes the deal; it is no step forward.
				for l := k + 1; l < len(h) && !adv; l++ {
					adv = idx[l] > i && !p.Stages[idx[l]].IsKind(StageLost)
				}
				if adv {
					a.advanced[x.d.ID] = true
				}
				// The time in the stage: to the next entry, else the close.
				switch {
				case k+1 < len(h):
					if oks[k+1] {
						a.days = append(a.days, days(ts[k], ts[k+1]))
					}
				case x.d.Status == DealWon && x.wonOK:
					a.days = append(a.days, days(ts[k], x.won))
				case x.d.Status == DealLost && x.lostOK:
					a.days = append(a.days, days(ts[k], x.lost))
				}
			}
		}
		entered := 0
		for i, s := range p.Stages {
			if !s.IsKind(StageOpen) {
				continue
			}
			a := accs[i]
			sc := DashStageConversion{StageID: s.ID, Name: s.Name, Entered: len(a.entered), Advanced: len(a.advanced),
				MedianDays: median(a.days), DealIDs: a.ids}
			sc.Rate = ratio(sc.Advanced, sc.Entered)
			if sc.DealIDs == nil {
				sc.DealIDs = []string{}
			}
			entered += sc.Entered
			dc.Stages = append(dc.Stages, sc)
		}
		if p.Archived && entered == 0 {
			continue
		}
		out = append(out, dc)
	}
	return out
}

// lostReasons is the deals lost within the period by reason, most first.
func (b *dashBuilder) lostReasons() []DashLostReason {
	at := map[string]int{}
	out := []DashLostReason{}
	for _, x := range b.deals {
		if x.d.Status != DealLost || !b.inPeriod(x.lost, x.lostOK) {
			continue
		}
		r := x.d.LostReason
		if r == "" {
			r = "none"
		}
		i, ok := at[r]
		if !ok {
			i = len(out)
			at[r] = i
			out = append(out, DashLostReason{Reason: r, DealIDs: []string{}})
		}
		out[i].Count++
		out[i].Amount += x.amount
		out[i].DealIDs = append(out[i].DealIDs, x.d.ID)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Amount != out[j].Amount {
			return out[i].Amount > out[j].Amount
		}
		return out[i].Reason < out[j].Reason
	})
	return out
}

// sources groups the deals and leads created within the period.
func (b *dashBuilder) sources() DashSources {
	type grouping struct {
		key  func(Deal) string
		rows []DashSourceRow
		at   map[string]int
	}
	formTitle := map[string]string{}
	for _, f := range b.ds.CRM.Forms {
		formTitle[f.ID] = f.Title
	}
	gs := []*grouping{
		{key: func(d Deal) string { return d.Source }},
		{key: func(d Deal) string { return d.UTM.Campaign }},
		{key: func(d Deal) string { return d.FormID }},
	}
	for _, g := range gs {
		g.rows, g.at = []DashSourceRow{}, map[string]int{}
	}
	for _, x := range b.deals {
		if !b.inPeriod(x.created, x.createdOK) {
			continue
		}
		for gi, g := range gs {
			k := g.key(x.d)
			if k == "" {
				k = "none"
			}
			i, ok := g.at[k]
			if !ok {
				i = len(g.rows)
				g.at[k] = i
				row := DashSourceRow{Key: k, DealIDs: []string{}}
				if gi == 2 {
					row.Name = formTitle[k]
				}
				g.rows = append(g.rows, row)
			}
			r := &g.rows[i]
			r.DealIDs = append(r.DealIDs, x.d.ID)
			switch x.d.Status {
			case DealLead:
				r.Leads++
				continue
			case DealOpen:
				r.Pipeline += x.amount
			case DealWon:
				r.Won += x.amount
			}
			r.Deals++
		}
	}
	for _, g := range gs {
		sort.SliceStable(g.rows, func(i, j int) bool {
			a, c := g.rows[i], g.rows[j]
			if a.Won != c.Won {
				return a.Won > c.Won
			}
			if a.Pipeline != c.Pipeline {
				return a.Pipeline > c.Pipeline
			}
			if a.Deals+a.Leads != c.Deals+c.Leads {
				return a.Deals+a.Leads > c.Deals+c.Leads
			}
			return a.Key < c.Key
		})
	}
	return DashSources{BySource: gs[0].rows, ByCampaign: gs[1].rows, ByForm: gs[2].rows}
}

func newHygieneList() DashHygieneList {
	return DashHygieneList{DealIDs: []string{}, Deals: []DashDealRef{}}
}

func (l *DashHygieneList) add(x dashDeal, days int) {
	l.Count++
	l.Amount += x.amount
	l.DealIDs = append(l.DealIDs, x.d.ID)
	l.Deals = append(l.Deals, DashDealRef{ID: x.d.ID, Title: x.d.Title, Owner: x.d.Owner, PipelineID: x.d.PipelineID,
		StageID: x.d.StageID, Amount: x.amount, ExpectedClose: x.d.ExpectedClose, Days: days})
}

// sortByDays puts the longest first, then by id.
func (l *DashHygieneList) sortByDays() {
	idx := make([]int, len(l.Deals))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool {
		a, c := l.Deals[idx[i]], l.Deals[idx[j]]
		if a.Days != c.Days {
			return a.Days > c.Days
		}
		return a.ID < c.ID
	})
	deals := make([]DashDealRef, len(idx))
	ids := make([]string, len(idx))
	for k, i := range idx {
		deals[k], ids[k] = l.Deals[i], l.DealIDs[i]
	}
	l.Deals, l.DealIDs = deals, ids
}

// hygiene lists the open deals that need care now.
func (b *dashBuilder) hygiene() DashHygiene {
	h := DashHygiene{NoNextStep: newHygieneList(), PastExpectedClose: newHygieneList(), Rotting: newHygieneList(),
		NoAmount: newHygieneList()}
	for _, x := range b.deals {
		if x.d.Status != DealOpen {
			continue
		}
		if x.d.NextStep == "" {
			h.NoNextStep.add(x, 0)
		}
		if x.expectedOK && x.expected.Before(b.today) {
			h.PastExpectedClose.add(x, int(days(x.expected, b.today)))
		}
		if x.stageOK && x.stage.RottingDays > 0 && x.lastStageOK {
			if d := int(math.Floor(days(x.lastStage, b.now))); d > x.stage.RottingDays {
				h.Rotting.add(x, d)
			}
		}
		if !x.hasAmount {
			h.NoAmount.add(x, 0)
		}
	}
	h.PastExpectedClose.sortByDays()
	h.Rotting.sortByDays()
	return h
}

// activitySelected applies the filters to an activity: the owner filter to
// every one, the deal filters to one linked to a deal.
func (b *dashBuilder) activitySelected(a Activity) bool {
	if len(b.q.Owners) > 0 && !inList(b.q.Owners, a.Owner) {
		return false
	}
	if a.DealID != "" && b.allDealByID[a.DealID] {
		_, ok := b.dealByID[a.DealID]
		return ok
	}
	return true
}

// activity is what was done per ISO week and owner within the period, and
// every activity overdue now.
func (b *dashBuilder) activity() DashActivity {
	out := DashActivity{Weeks: []DashActivityWeek{}, Overdue: []DashOverdue{}}
	at := map[string]int{}
	for _, a := range b.ds.CRM.Activities {
		if !b.activitySelected(a) {
			continue
		}
		if !a.Done {
			if due, ok := parsePDDay(a.Due); ok && due.Before(b.today) {
				o := DashOverdue{ActivityID: a.ID, Kind: a.Kind, Subject: a.Subject, Owner: a.Owner, Due: a.Due,
					DaysOverdue: int(days(due, b.today)), DealIDs: []string{}}
				if a.DealID != "" {
					o.DealIDs = append(o.DealIDs, a.DealID)
				}
				out.Overdue = append(out.Overdue, o)
			}
			continue
		}
		t, ok := crmMoment(a.DoneAt)
		if !ok {
			t, ok = parsePDDay(a.Due)
		}
		if !b.inPeriod(t, ok) {
			continue
		}
		week, start := isoWeek(t)
		k := week + "\x00" + a.Owner
		i, seen := at[k]
		if !seen {
			i = len(out.Weeks)
			at[k] = i
			out.Weeks = append(out.Weeks, DashActivityWeek{Week: week, WeekStart: start, Owner: a.Owner,
				ActivityIDs: []string{}, DealIDs: []string{}})
		}
		w := &out.Weeks[i]
		switch a.Kind {
		case ActivityTask:
			w.Tasks++
		case ActivityCall:
			w.Calls++
		case ActivityMeeting, ActivityLunch:
			w.Meetings++
		default:
			w.Other++
		}
		w.ActivityIDs = append(w.ActivityIDs, a.ID)
		if a.DealID != "" && !inList(w.DealIDs, a.DealID) {
			w.DealIDs = append(w.DealIDs, a.DealID)
		}
	}
	sort.SliceStable(out.Weeks, func(i, j int) bool {
		if out.Weeks[i].Week != out.Weeks[j].Week {
			return out.Weeks[i].Week < out.Weeks[j].Week
		}
		return out.Weeks[i].Owner < out.Weeks[j].Owner
	})
	sort.SliceStable(out.Overdue, func(i, j int) bool {
		if out.Overdue[i].Due != out.Overdue[j].Due {
			return out.Overdue[i].Due < out.Overdue[j].Due
		}
		return out.Overdue[i].ActivityID < out.Overdue[j].ActivityID
	})
	return out
}

// forms is every form's submissions within the period, per ISO week, and how
// many got a deal or lead; a submission of a form no longer defined shows
// under its form id.
func (b *dashBuilder) forms() []DashForm {
	out := []DashForm{}
	at := map[string]int{}
	add := func(id, title string) int {
		if i, ok := at[id]; ok {
			return i
		}
		at[id] = len(out)
		out = append(out, DashForm{FormID: id, Title: title, DealIDs: []string{}, Weeks: []DashFormWeek{}})
		return at[id]
	}
	for _, f := range b.ds.CRM.Forms {
		add(f.ID, f.Title)
	}
	weekAt := map[string]int{}
	for _, s := range b.ds.CRM.Submissions {
		t, ok := crmMoment(s.At)
		if !b.inPeriod(t, ok) {
			continue
		}
		f := &out[add(s.FormID, s.FormID)]
		if s.Status == SubmissionSpam {
			f.Spam++
			continue
		}
		week, start := isoWeek(t)
		k := s.FormID + "\x00" + week
		wi, seen := weekAt[k]
		if !seen {
			wi = len(f.Weeks)
			weekAt[k] = wi
			f.Weeks = append(f.Weeks, DashFormWeek{Week: week, WeekStart: start, DealIDs: []string{}})
		}
		w := &f.Weeks[wi]
		f.Submissions++
		w.Submissions++
		if s.DealID != "" {
			f.WithDeal++
			w.WithDeal++
			f.DealIDs = append(f.DealIDs, s.DealID)
			w.DealIDs = append(w.DealIDs, s.DealID)
		}
	}
	for i := range out {
		ws := out[i].Weeks
		sort.SliceStable(ws, func(a, c int) bool { return ws[a].Week < ws[c].Week })
	}
	return out
}

// outreach is, per segment, the companies tracked and what their deals
// bring: the open pipeline now and the value won within the period.
func (b *dashBuilder) outreach() []DashOutreachLine {
	segs := Segments
	if len(b.q.Segments) > 0 {
		segs = b.q.Segments
	}
	out := []DashOutreachLine{}
	for _, seg := range segs {
		l := DashOutreachLine{Segment: seg, CompanyIDs: []string{}, DealIDs: []string{}}
		withDeal := map[string]bool{}
		for _, c := range b.ds.Companies {
			if c.Segment == seg {
				l.Companies++
			}
		}
		for _, x := range b.deals {
			if x.segment != seg || x.d.Status == DealLead {
				continue
			}
			if c, ok := b.companies[x.d.CompanyID]; ok && c.Segment == seg && !withDeal[c.ID] {
				withDeal[c.ID] = true
				l.CompanyIDs = append(l.CompanyIDs, c.ID)
			}
			switch {
			case x.d.Status == DealOpen:
				l.OpenDeals++
				l.Pipeline += x.amount
			case x.d.Status == DealWon && b.inPeriod(x.won, x.wonOK):
				l.WonDeals++
				l.Won += x.amount
			default:
				continue
			}
			l.DealIDs = append(l.DealIDs, x.d.ID)
		}
		l.CompaniesWithDeal = len(withDeal)
		sort.Strings(l.CompanyIDs)
		out = append(out, l)
	}
	return out
}
