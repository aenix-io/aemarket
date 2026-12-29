package sales

import (
	"math"
	"sort"
	"strings"
	"time"
)

// The Strategy dashboard: every metric of the plan with its fact, the plan
// for the day and its status; the milestones with their states; the
// products' readiness; the funnel of the directions counted from the
// deals; marketing; resources; and what is behind. Pure: the plan, the
// month's facts and the dataset go in, the dashboard comes out.
//
// A CRM metric is counted from the deals by the plan's crm_rules, as of the
// day asked for. Each number lists the deals behind it and how many deals
// were left out because they lack what the rule reads (an amount, a source,
// a deal type, a partner), the way the CRM's dashboards say what is
// missing (docs/design/dashboards-v2.md).
//
// The plan for a day is the value the plan gives at the end of each
// quarter, interpolated linearly inside the quarter the day falls in. The
// year starts from the baseline, except where a growing metric's baseline
// lies above its first quarter's plan: that baseline is last year's total
// and the year counts from zero. A metric with a limit and no quarters is
// held to its target all year; one with a target and no quarters grows
// linearly to it. A metric counted per month is compared month to date
// with the month's plan times the share of the month gone.

// The statuses of a metric.
const (
	StatusOnPlan     = "on_plan"
	StatusBehind     = "behind"
	StatusAhead      = "ahead"
	StatusNoPlan     = "no_plan"
	StatusNoFact     = "no_fact"
	StatusNotStarted = "not_started"
)

// The states of a milestone.
const (
	MilestoneDone    = "done"
	MilestoneOpen    = "open"
	MilestoneOverdue = "overdue"
)

// aheadBy is how far above the plan for the day a metric is ahead.
const aheadBy = 1.10

// StrategyDashboard is the Strategy section's dashboard.
type StrategyDashboard struct {
	Year   int    `json:"year"`
	Starts string `json:"starts"`
	Ends   string `json:"ends"`
	// At is the day the dashboard is as of; Quarter the plan's quarter it
	// falls in ("" before the year and after it).
	At       string            `json:"at"`
	Quarter  string            `json:"quarter,omitempty"`
	Months   []string          `json:"months"`
	Quarters []StrategyQuarter `json:"quarters"`
	Currency string            `json:"currency"`
	// FactMonths are the months that have facts.
	FactMonths []string       `json:"fact_months"`
	Behind     StrategyBehind `json:"behind"`
	// GoalGroups are the blocks of goals in the plan's order; a goal of no
	// block stands in none.
	GoalGroups []StrategyGoalGroup     `json:"goal_groups"`
	Goals      []StrategyGoalView      `json:"goals"`
	Directions []StrategyDirectionView `json:"directions"`
	Funnel     StrategyFunnel          `json:"funnel"`
	// FunnelGoal is the goal the funnel serves: the first whose directions
	// are named by the rules of crm_rules.
	FunnelGoal string `json:"funnel_goal,omitempty"`
	// LeadMap says the plan has a lead map (GET …/leadmap draws it).
	LeadMap   bool                   `json:"lead_map"`
	Marketing *StrategyMarketingView `json:"marketing,omitempty"`
	Resources *StrategyResourcesView `json:"resources,omitempty"`
	// Notes say what the data lacks for the numbers, in words.
	Notes []string `json:"notes"`
}

// StrategyQuarter is a quarter with its last day.
type StrategyQuarter struct {
	ID  string `json:"id"`
	End string `json:"end"`
}

// StrategyBehind is what is behind: metrics behind their plan for the day
// and milestones past their day.
type StrategyBehind struct {
	Metrics    []StrategyBehindItem `json:"metrics"`
	Milestones []StrategyBehindItem `json:"milestones"`
}

// StrategyBehindItem names a metric or milestone and where it is.
type StrategyBehindItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Where is the title of the goal, direction or block it belongs to.
	Where string `json:"where"`
	// Section and Of locate it as the plan's refs do.
	Section string `json:"section"`
	Of      string `json:"of,omitempty"`
}

// StrategySkipped counts the deals left out of a number for what they lack.
type StrategySkipped struct {
	Amount  int      `json:"amount"`
	Source  int      `json:"source"`
	Type    int      `json:"type"`
	Partner int      `json:"partner"`
	DealIDs []string `json:"deal_ids"`
}

func (s StrategySkipped) total() int { return s.Amount + s.Source + s.Type + s.Partner }

// StrategyPoint is a metric's value at the end of a month (so far, for the
// current month); nil when it has none.
type StrategyPoint struct {
	Month string   `json:"month"`
	Value *float64 `json:"value"`
	Plan  *float64 `json:"plan,omitempty"`
}

// StrategyMetricView is a metric with where it stands.
type StrategyMetricView struct {
	StrategyMetric
	// PlanToday is the plan for the dashboard's day; PlanAtFact the plan
	// for the end of a manual fact's month, which its status is read
	// against.
	PlanToday  *float64 `json:"plan_today,omitempty"`
	PlanAtFact *float64 `json:"plan_at_fact,omitempty"`
	Fact       *float64 `json:"fact,omitempty"`
	// FactMonth is the month a manual fact was entered for, AgeDays the
	// days since that month ended (0 within it).
	FactMonth string `json:"fact_month,omitempty"`
	AgeDays   int    `json:"age_days,omitempty"`
	FactNote  string `json:"fact_note,omitempty"`
	FactBy    string `json:"fact_by,omitempty"`
	Status    string `json:"status"`
	// Progress is how far from the start to the target the fact is, 0 to 1
	// and beyond; nil without a target.
	Progress *float64 `json:"progress,omitempty"`
	// PlanProgress is the same for the plan for the day.
	PlanProgress *float64        `json:"plan_progress,omitempty"`
	Series       []StrategyPoint `json:"series"`
	// DealIDs are the deals behind a CRM metric, CompanyIDs the companies
	// of a count of companies.
	DealIDs    []string         `json:"deal_ids,omitempty"`
	CompanyIDs []string         `json:"company_ids,omitempty"`
	Skipped    *StrategySkipped `json:"skipped,omitempty"`
}

// StrategyMilestoneView is a milestone with its state.
type StrategyMilestoneView struct {
	StrategyMilestone
	State string `json:"state"`
	// Fact is the latest state entered, nil when none is.
	Fact *StrategyMilestoneFact `json:"fact,omitempty"`
	// Month is the month of the facts that hold the state.
	Month string `json:"month,omitempty"`
}

// StrategyGoalView is a goal with its metric and its bridge.
type StrategyGoalView struct {
	ID     string               `json:"id"`
	Title  string               `json:"title"`
	Owner  string               `json:"owner,omitempty"`
	Why    string               `json:"why,omitempty"`
	Group  string               `json:"group,omitempty"`
	Metric StrategyMetricView   `json:"metric"`
	Bridge []StrategyBridgeView `json:"bridge,omitempty"`
	// Metrics are the goal's own metrics; Matrix its products × criteria.
	Metrics []StrategyMetricView `json:"metrics,omitempty"`
	Matrix  *StrategyMatrixView  `json:"matrix,omitempty"`
}

// StrategyMatrixView is a goal's matrix with the state of each cell.
type StrategyMatrixView struct {
	Criteria []StrategyCriterion     `json:"criteria"`
	Products []StrategyMatrixProduct `json:"products"`
}

// StrategyMatrixProduct is a row of the matrix: one cell per criterion, in
// the criteria's order; a criterion that does not apply has no milestone.
type StrategyMatrixProduct struct {
	ID    string               `json:"id"`
	Title string               `json:"title"`
	By    string               `json:"by"`
	Cells []StrategyMatrixCell `json:"cells"`
	// Done and Needed count the cells that apply.
	Done    int  `json:"done"`
	Needed  int  `json:"needed"`
	Ready   bool `json:"ready"`
	Overdue bool `json:"overdue"`
}

// StrategyMatrixCell is a criterion of a product.
type StrategyMatrixCell struct {
	Criterion string                 `json:"criterion"`
	Optional  bool                   `json:"optional,omitempty"`
	Milestone *StrategyMilestoneView `json:"milestone,omitempty"`
}

// StrategyBridgeView is a step of a goal's bridge: the plan and the fact.
type StrategyBridgeView struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Kind is start, loss or gain.
	Kind    string   `json:"kind"`
	Planned float64  `json:"planned"`
	Fact    *float64 `json:"fact,omitempty"`
	// FactMonth is the month of the fact.
	FactMonth string `json:"fact_month,omitempty"`
}

// StrategyDirectionView is a direction with its metrics and milestones.
type StrategyDirectionView struct {
	ID         string                  `json:"id"`
	Goal       string                  `json:"goal"`
	Title      string                  `json:"title"`
	Owner      string                  `json:"owner,omitempty"`
	Note       string                  `json:"note,omitempty"`
	Candidates []string                `json:"candidates,omitempty"`
	Metrics    []StrategyMetricView    `json:"metrics"`
	Milestones []StrategyMilestoneView `json:"milestones"`
	Readiness  *StrategyReadinessView  `json:"readiness,omitempty"`
}

// StrategyReadinessView is the matrix of products and the criteria of
// their kind of readiness.
type StrategyReadinessView struct {
	Criteria map[string][]string   `json:"criteria"`
	Products []StrategyProductView `json:"products"`
}

// StrategyProductView is a product with the state of each criterion.
type StrategyProductView struct {
	StrategyProduct
	Criteria []StrategyMilestoneView `json:"criteria"`
	Done     int                     `json:"done"`
	Ready    bool                    `json:"ready"`
	Overdue  bool                    `json:"overdue"`
}

// StrategyFunnel is the directions' deals by step, and by size.
type StrategyFunnel struct {
	Steps []string `json:"steps"`
	// Rows are one per direction of crm_rules, then "other": the sales
	// deals no rule takes.
	Rows    []StrategyFunnelRow `json:"rows"`
	Sizes   []StrategyFunnelRow `json:"sizes"`
	Skipped StrategySkipped     `json:"skipped"`
}

// The steps of the funnel: the deals that came in this year, those open
// on the day, those that reached a proposal stage this year, and those
// won this year.
const (
	StepEntered  = "entered"
	StepOpen     = "open"
	StepProposal = "proposal"
	StepWon      = "won"
)

// StrategyFunnelRow is a direction's or a size's deals by step.
type StrategyFunnelRow struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Min is a size's smallest amount, in the report currency.
	Min   *float64                      `json:"min,omitempty"`
	Cells map[string]StrategyFunnelCell `json:"cells"`
}

// StrategyFunnelCell is a count of deals with their money; Conversion is
// the share of the row's entered deals (nil for entered and open).
type StrategyFunnelCell struct {
	Count      int      `json:"count"`
	Amount     float64  `json:"amount"`
	NoAmount   int      `json:"no_amount"`
	Conversion *float64 `json:"conversion,omitempty"`
	DealIDs    []string `json:"deal_ids"`
}

// StrategyMarketingView is marketing's metrics by group, and its milestones.
type StrategyMarketingView struct {
	Owner string `json:"owner,omitempty"`
	// Goal is the goal marketing feeds.
	Goal       string                  `json:"goal,omitempty"`
	SourceDoc  string                  `json:"source_doc,omitempty"`
	Groups     []StrategyMetricGroup   `json:"groups"`
	Milestones []StrategyMilestoneView `json:"milestones"`
}

// StrategyMetricGroup is a group of metrics.
type StrategyMetricGroup struct {
	Group   string               `json:"group"`
	Metrics []StrategyMetricView `json:"metrics"`
}

// StrategyResourcesView is the hiring against the ARR and the resources'
// milestones.
type StrategyResourcesView struct {
	Owner string `json:"owner,omitempty"`
	// Group is the block of goals the resources are the means for.
	Group string `json:"group,omitempty"`
	// ARR is the first goal's fact, NewARR what it gained since the start.
	ARR        *float64                `json:"arr,omitempty"`
	NewARR     *float64                `json:"new_arr,omitempty"`
	ARRMonth   string                  `json:"arr_month,omitempty"`
	Hiring     []StrategyHireView      `json:"hiring"`
	Milestones []StrategyMilestoneView `json:"milestones"`
}

// StrategyHireView is a role with who is hired and who is due.
type StrategyHireView struct {
	StrategyHire
	// Hired is the manual count; Milestone the state of a one-person role.
	Hired     *StrategyMetricView    `json:"hired,omitempty"`
	Milestone *StrategyMilestoneView `json:"milestone,omitempty"`
	// Due is how many people the numbers of the trigger call for at the
	// ARR of the day, when the plan gives them.
	Due *int `json:"due,omitempty"`
}

// StrategyInput is what the dashboard is made of.
type StrategyInput struct {
	Plan StrategyPlan
	// Facts are the months' facts, any order.
	Facts []StrategyFacts
	Data  Dataset
	// At is the day asked for; zero is Now's day.
	At       time.Time
	Now      time.Time
	Location *time.Location
}

// stratDeal is a deal as the strategy reads it.
type stratDeal struct {
	dashDeal
	proposalAt time.Time
	proposal   bool
}

type stratBuilder struct {
	in        StrategyInput
	p         StrategyPlan
	loc       *time.Location
	at        time.Time // the end of the day asked for
	day       time.Time // its midnight
	current   bool      // the day is today or later: deals' present state
	starts    time.Time
	ends      time.Time
	deals     []stratDeal
	planned   map[string]bool // deals with an open activity
	companyOf map[string]string
	facts     []StrategyFacts // by month, up to the day's month
	month     string
	notes     []string
}

// BuildStrategyDashboard derives the dashboard. Pure.
func BuildStrategyDashboard(in StrategyInput) StrategyDashboard {
	loc := in.Location
	if loc == nil {
		loc = time.UTC
	}
	now := in.Now.In(loc)
	at := in.At
	if at.IsZero() {
		at = now
	}
	day := dayOf(at.In(loc))
	b := &stratBuilder{in: in, p: in.Plan, loc: loc, day: day, at: day.AddDate(0, 0, 1).Add(-time.Nanosecond),
		current: !day.Before(dayOf(now)), planned: map[string]bool{}, companyOf: map[string]string{}}
	if t, ok := Day(b.p.Starts); ok {
		b.starts = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	}
	if t, ok := Day(b.p.Ends); ok {
		b.ends = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1).Add(-time.Nanosecond)
	}
	b.month = day.Format("2006-01")
	facts := append([]StrategyFacts(nil), in.Facts...)
	sort.Slice(facts, func(i, j int) bool { return facts[i].Month < facts[j].Month })
	out := StrategyDashboard{Year: b.p.Year, Starts: b.p.Starts, Ends: b.p.Ends, At: day.Format(time.DateOnly), Months: b.p.Months(),
		Currency: in.Data.Settings.Normalized().Currency, FactMonths: []string{}, Notes: []string{},
		Behind: StrategyBehind{Metrics: []StrategyBehindItem{}, Milestones: []StrategyBehindItem{}}}
	for _, f := range facts {
		out.FactMonths = append(out.FactMonths, f.Month)
		if f.Month <= b.month {
			b.facts = append(b.facts, f)
		}
	}
	for _, q := range b.p.QuarterOrder() {
		out.Quarters = append(out.Quarters, StrategyQuarter{ID: q, End: b.p.Quarters[q]})
	}
	out.Quarter = b.quarterOf(day)
	b.resolve()
	b.checkRules()

	for _, g := range b.p.Goals {
		out.Goals = append(out.Goals, b.goalView(g, &out.Behind))
	}
	for _, d := range b.p.Directions {
		out.Directions = append(out.Directions, b.directionView(d, &out.Behind))
	}
	out.Funnel = b.funnel()
	out.FunnelGoal = b.funnelGoal()
	out.GoalGroups = append([]StrategyGoalGroup{}, b.p.GoalGroups...)
	out.LeadMap = b.p.LeadMap != nil
	if mk := b.p.Marketing; mk != nil {
		out.Marketing = b.marketingView(mk, &out.Behind)
	}
	if rs := b.p.Resources; rs != nil {
		var arr *StrategyMetricView
		if len(out.Goals) > 0 {
			arr = &out.Goals[0].Metric
		}
		out.Resources = b.resourcesView(rs, arr, &out.Behind)
	}
	out.Notes = append(out.Notes, b.notes...)
	return out
}

// funnelGoal is the first goal one of whose directions is a rule of the
// funnel.
func (b *stratBuilder) funnelGoal() string {
	for _, g := range b.p.Goals {
		for _, d := range b.p.Directions {
			if _, ok := b.p.CRMRules.Rule(d.ID); ok && d.Goal == g.ID {
				return g.ID
			}
		}
	}
	return ""
}

// goalView is a goal with its metrics, matrix and bridge; what is behind
// goes to bh.
func (b *stratBuilder) goalView(g StrategyGoal, bh *StrategyBehind) StrategyGoalView {
	gv := StrategyGoalView{ID: g.ID, Title: g.Title, Owner: g.Owner, Why: g.Why, Group: g.Group}
	m := g.Metric
	if m.Title == "" {
		m.Title = g.Title
	}
	gv.Metric = b.metric(m)
	for _, x := range g.Metrics {
		mv := b.metric(x)
		if mv.Status == StatusBehind {
			bh.Metrics = append(bh.Metrics, StrategyBehindItem{ID: x.ID, Title: x.Title, Where: g.Title, Section: "goal", Of: g.ID})
		}
		gv.Metrics = append(gv.Metrics, mv)
	}
	if len(g.Criteria) > 0 {
		gv.Matrix = &StrategyMatrixView{Criteria: g.Criteria, Products: []StrategyMatrixProduct{}}
		for _, x := range g.Products {
			row := b.matrixRow(g, x, b.month)
			if row.Overdue {
				bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: x.ID, Title: row.Title, Where: g.Title, Section: "matrix", Of: g.ID})
			}
			gv.Matrix.Products = append(gv.Matrix.Products, row)
		}
	}
	for _, s := range g.Bridge {
		bv := StrategyBridgeView{ID: s.ID, Title: s.Title, Planned: s.Planned()}
		switch {
		case s.Value != nil:
			bv.Kind = "start"
		case s.Limit != nil:
			bv.Kind = "loss"
		default:
			bv.Kind = "gain"
		}
		if s.Value == nil {
			if v, f, ok := b.manualFact(BridgeMetricID(g.ID, s.ID)); ok {
				bv.Fact, bv.FactMonth = &v.Value, f
			}
		}
		gv.Bridge = append(gv.Bridge, bv)
	}
	if gv.Metric.Status == StatusBehind {
		bh.Metrics = append(bh.Metrics, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: g.Title, Section: "goal", Of: g.ID})
	}
	return gv
}

// directionView is a direction with its metrics, milestones and products.
func (b *stratBuilder) directionView(d StrategyDirection, bh *StrategyBehind) StrategyDirectionView {
	dv := StrategyDirectionView{ID: d.ID, Goal: d.Goal, Title: d.Title, Owner: d.Owner, Note: d.Note, Candidates: d.Candidates,
		Metrics: []StrategyMetricView{}, Milestones: []StrategyMilestoneView{}}
	for _, m := range d.Metrics {
		mv := b.metric(m)
		if mv.Status == StatusBehind {
			bh.Metrics = append(bh.Metrics, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: d.Title, Section: "direction", Of: d.ID})
		}
		dv.Metrics = append(dv.Metrics, mv)
	}
	for _, m := range d.Milestones {
		mv := b.milestone(m)
		if mv.State == MilestoneOverdue {
			bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: d.Title, Section: "direction", Of: d.ID})
		}
		dv.Milestones = append(dv.Milestones, mv)
	}
	if len(d.Products) > 0 {
		rv := &StrategyReadinessView{Criteria: d.ReadinessCriteria, Products: []StrategyProductView{}}
		for _, x := range d.Products {
			pv := StrategyProductView{StrategyProduct: x, Criteria: []StrategyMilestoneView{}}
			crit := d.ReadinessCriteria[x.Kind]
			for n, c := range crit {
				mv := b.milestone(StrategyMilestone{ID: ReadinessMilestoneID(x.ID, n+1), Title: c, By: x.By})
				if mv.State == MilestoneDone {
					pv.Done++
				}
				pv.Criteria = append(pv.Criteria, mv)
			}
			pv.Ready = len(crit) > 0 && pv.Done == len(crit)
			if by, ok := b.dueDay(x.By); ok && !pv.Ready && by.Before(b.day) {
				pv.Overdue = true
				bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: x.ID, Title: x.Title, Where: d.Title, Section: "product", Of: d.ID})
			}
			rv.Products = append(rv.Products, pv)
		}
		dv.Readiness = rv
	}
	return dv
}

// marketingView is the marketing metrics by group and the milestones.
func (b *stratBuilder) marketingView(mk *StrategyMarketing, bh *StrategyBehind) *StrategyMarketingView {
	mv := &StrategyMarketingView{Owner: mk.Owner, Goal: mk.Goal, SourceDoc: mk.SourceDoc, Groups: []StrategyMetricGroup{}, Milestones: []StrategyMilestoneView{}}
	at := map[string]int{}
	for _, m := range mk.Metrics {
		v := b.metric(m)
		i, ok := at[m.Group]
		if !ok {
			i = len(mv.Groups)
			at[m.Group] = i
			mv.Groups = append(mv.Groups, StrategyMetricGroup{Group: m.Group})
		}
		mv.Groups[i].Metrics = append(mv.Groups[i].Metrics, v)
		if v.Status == StatusBehind {
			bh.Metrics = append(bh.Metrics, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: m.Group, Section: "marketing"})
		}
	}
	for _, m := range mk.Milestones {
		v := b.milestone(m)
		if v.State == MilestoneOverdue {
			bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: "Marketing", Section: "marketing"})
		}
		mv.Milestones = append(mv.Milestones, v)
	}
	return mv
}

// resourcesView is the hiring read against the first goal's metric, arr.
func (b *stratBuilder) resourcesView(rs *StrategyResources, arr *StrategyMetricView, bh *StrategyBehind) *StrategyResourcesView {
	rv := &StrategyResourcesView{Owner: rs.Owner, Group: rs.Group, Hiring: []StrategyHireView{}, Milestones: []StrategyMilestoneView{}}
	if arr != nil && arr.Fact != nil {
		g := *arr
		rv.ARR, rv.ARRMonth = g.Fact, g.FactMonth
		start := b.startValue(g.StrategyMetric)
		gain := *g.Fact - start
		rv.NewARR = &gain
	}
	for _, h := range rs.Hiring {
		hv := StrategyHireView{StrategyHire: h}
		if h.Target != nil {
			m := b.metric(StrategyMetric{ID: h.ID, Title: h.Title, Unit: UnitCount, Target: h.Target})
			hv.Hired = &m
		} else {
			m := b.milestone(StrategyMilestone{ID: h.ID, Title: h.Title, By: h.By})
			hv.Milestone = &m
			if m.State == MilestoneOverdue {
				bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: h.ID, Title: h.Title, Where: "Resources", Section: "hiring"})
			}
		}
		hv.Due = dueHires(h, rv.ARR, rv.NewARR)
		rv.Hiring = append(rv.Hiring, hv)
	}
	for _, m := range rs.Milestones {
		v := b.milestone(m)
		if v.State == MilestoneOverdue {
			bh.Milestones = append(bh.Milestones, StrategyBehindItem{ID: m.ID, Title: m.Title, Where: "Resources", Section: "resources"})
		}
		rv.Milestones = append(rv.Milestones, v)
	}
	return rv
}

// matrixRow is a product of a goal's matrix as of a month's facts.
func (b *stratBuilder) matrixRow(g StrategyGoal, x StrategyGoalProduct, month string) StrategyMatrixProduct {
	row := StrategyMatrixProduct{ID: x.ID, Title: b.p.MatrixTitle(x), By: x.By, Cells: []StrategyMatrixCell{}}
	for _, k := range g.Criteria {
		cell := StrategyMatrixCell{Criterion: k.ID}
		if contains(x.Optional, k.ID) {
			cell.Optional = true
		} else {
			mv := b.milestoneAt(StrategyMilestone{ID: MatrixCellID(g.ID, x.ID, k.ID), Title: k.Title, By: x.By}, month)
			cell.Milestone = &mv
			row.Needed++
			if mv.State == MilestoneDone {
				row.Done++
			}
		}
		row.Cells = append(row.Cells, cell)
	}
	row.Ready = row.Needed > 0 && row.Done == row.Needed
	if by, ok := b.dueDay(x.By); ok && !row.Ready && by.Before(b.day) && month == b.month {
		row.Overdue = true
	}
	return row
}

// matrixCount counts a goal's products ready as of a month's facts.
func (b *stratBuilder) matrixCount(goal, month string) (float64, bool) {
	for _, g := range b.p.Goals {
		if g.ID != goal {
			continue
		}
		n := 0
		for _, x := range g.Products {
			if b.matrixRow(g, x, month).Ready {
				n++
			}
		}
		return float64(n), true
	}
	return 0, false
}

// dueHires is how many people a role's numbers call for; nil without them.
func dueHires(h StrategyHire, arr, gained *float64) *int {
	n, set := 0, false
	if h.ARRStep > 0 && arr != nil {
		n, set = int(math.Floor(*arr/h.ARRStep)), true
	}
	if h.NewARRStep > 0 && gained != nil {
		n, set = max(n, int(math.Floor(math.Max(0, *gained)/h.NewARRStep))), true
	}
	if len(h.ARRAt) > 0 && arr != nil {
		k := 0
		for _, v := range h.ARRAt {
			if *arr >= v {
				k++
			}
		}
		n, set = max(n, k), true
	}
	if !set {
		return nil
	}
	if h.Target != nil {
		n = min(n, int(*h.Target))
	}
	return &n
}

// quarterOf is the plan's quarter a day falls in.
func (b *stratBuilder) quarterOf(t time.Time) string {
	if t.Before(b.starts) || t.After(b.ends) {
		return ""
	}
	for _, q := range b.p.QuarterOrder() {
		if e, ok := b.dueDay(b.p.Quarters[q]); ok && !t.After(e) {
			return q
		}
	}
	return ""
}

// dueDay reads a plan's day in the workspace's zone; "ongoing" is no day.
func (b *stratBuilder) dueDay(s string) (time.Time, bool) {
	t, ok := Day(s)
	if !ok {
		return t, false
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, b.loc), true
}

// resolve reads the deals as the CRM's dashboards do: the amount in the
// report currency, the days, the stage; talk proposals are left out.
func (b *stratBuilder) resolve() {
	d := b.in.Data
	db := &dashBuilder{ds: d, currency: d.Settings.Normalized().Currency, now: b.at, today: b.day, loc: b.loc,
		unknown: map[string]bool{}, missing: map[string][]string{}, rates: map[string]*DashRate{},
		companies: map[string]Company{}, people: map[string]Person{}, dealByID: map[string]dashDeal{}, allDealByID: map[string]bool{}}
	db.ds.Settings = d.Settings.Normalized()
	for _, c := range d.Companies {
		db.companies[c.ID] = c
	}
	for _, p := range d.People {
		db.people[p.ID] = p
		if p.CompanyID != "" {
			b.companyOf[p.ID] = p.CompanyID
		}
	}
	db.resolve()
	stages := map[string]bool{}
	for _, s := range b.p.CRMRules.ProposalStages {
		stages[s] = true
	}
	for _, x := range db.deals {
		sd := stratDeal{dashDeal: x}
		for _, e := range x.d.StageHistory {
			if !stages[e.StageID] {
				continue
			}
			if t, ok := db.moment(e.At); ok && (!sd.proposal || t.Before(sd.proposalAt)) {
				sd.proposal, sd.proposalAt = true, t
			}
		}
		if !sd.proposal && stages[x.d.StageID] && x.createdOK {
			// In a proposal stage with no dated entry: since its creation.
			sd.proposal, sd.proposalAt = true, x.created
		}
		b.deals = append(b.deals, sd)
	}
	for _, a := range d.CRM.Activities {
		if !a.Done && a.DealID != "" {
			b.planned[a.DealID] = true
		}
	}
	if len(db.unknown) > 0 {
		cs := make([]string, 0, len(db.unknown))
		for c := range db.unknown {
			cs = append(cs, c)
		}
		sort.Strings(cs)
		b.notes = append(b.notes, "Deals in "+strings.Join(cs, ", ")+" have no exchange rate in the settings, so their amounts count as zero.")
	}
}

// checkRules notes the plan's CRM references the workspace does not have.
func (b *stratBuilder) checkRules() {
	lists := b.in.Data.CRM.Config.Lists
	var types, sources []string
	var walk func(r StrategyDealRule)
	walk = func(r StrategyDealRule) {
		for _, t := range r.DealTypes {
			if !contains(lists.DealTypes, t) && !contains(types, t) {
				types = append(types, t)
			}
		}
		for _, s := range r.Sources {
			if !contains(lists.Sources, s) && !contains(sources, s) {
				sources = append(sources, s)
			}
		}
		for _, x := range r.Any {
			walk(x)
		}
	}
	for _, r := range b.p.CRMRules.Rules {
		walk(r)
	}
	if len(types) > 0 && len(lists.DealTypes) > 0 {
		b.notes = append(b.notes, "The CRM's list of deal types has no "+strings.Join(types, ", ")+"; the rules that name them count no deal of that type.")
	}
	if len(sources) > 0 && len(lists.Sources) > 0 {
		b.notes = append(b.notes, "The CRM's list of sources has no "+strings.Join(sources, ", ")+"; the rules that name them count no deal from there.")
	}
	if len(b.p.CRMRules.ProposalStages) > 0 {
		known := map[string]bool{}
		for _, p := range b.in.Data.CRM.Config.Pipelines {
			for _, s := range p.Stages {
				known[s.ID] = true
			}
		}
		var missing []string
		for _, s := range b.p.CRMRules.ProposalStages {
			if !known[s] {
				missing = append(missing, s)
			}
		}
		if len(missing) == len(b.p.CRMRules.ProposalStages) {
			b.notes = append(b.notes, "No pipeline has a stage "+strings.Join(missing, ", ")+": set crm_rules.proposal_stages to the stage ids of the pipelines, or no deal counts as a proposal.")
		} else if len(missing) > 0 {
			b.notes = append(b.notes, "No pipeline has the proposal stage "+strings.Join(missing, ", ")+".")
		}
	}
}

// match tells whether a deal falls under a rule; missing names what it
// lacks ("type" or "source") when that alone decides.
func match(r StrategyDealRule, d Deal) (bool, string) {
	if len(r.Any) > 0 {
		missing := ""
		for _, x := range r.Any {
			ok, m := match(x, d)
			if ok {
				return true, ""
			}
			if missing == "" {
				missing = m
			}
		}
		return false, missing
	}
	if len(r.DealTypes) > 0 {
		if d.DealType == "" {
			return false, "type"
		}
		if !contains(r.DealTypes, d.DealType) {
			return false, ""
		}
	}
	if len(r.Sources) > 0 {
		if d.Source == "" {
			return false, "source"
		}
		if !contains(r.Sources, d.Source) {
			return false, ""
		}
	}
	return true, ""
}

// selects reads a query's rules: a deal matches any of them; without rules
// every sales deal does.
func (b *stratBuilder) selects(ids []string, d Deal) (bool, string) {
	if len(ids) == 0 {
		return true, ""
	}
	missing := ""
	for _, id := range ids {
		r, ok := b.p.CRMRules.Rule(id)
		if !ok {
			continue
		}
		m, why := match(r, d)
		if m {
			return true, ""
		}
		if missing == "" {
			missing = why
		}
	}
	return false, missing
}

// window is the span a count reads at the end of a moment: the year so
// far, or the month so far for a metric per month.
func (b *stratBuilder) window(perMonth bool, end time.Time) (time.Time, time.Time) {
	from := b.starts
	if perMonth {
		from = monthOf(end)
		if from.Before(b.starts) {
			from = b.starts
		}
	}
	return from, end
}

// inSpan reports a moment within [from, to].
func inSpan(t time.Time, ok bool, from, to time.Time) bool {
	return ok && !t.Before(from) && !t.After(to)
}

// openAt reports a deal open at the moment: as it is now for today, else
// by its creation and close days.
func (b *stratBuilder) openAt(x stratDeal, t time.Time) bool {
	if x.d.Status == DealLead {
		return false
	}
	if b.current && !t.Before(b.at) {
		return x.d.Status == DealOpen
	}
	if !x.createdOK || x.created.After(t) {
		return false
	}
	switch x.d.Status {
	case DealWon:
		return x.wonOK && x.won.After(t)
	case DealLost:
		return x.lostOK && x.lost.After(t)
	}
	return true
}

// crmCount is a CRM metric's value at a moment, with its deals and what
// was left out.
type crmCount struct {
	value     float64
	ids       []string
	companies []string
	skipped   StrategySkipped
}

// count is a CRM metric's value as of t.
func (b *stratBuilder) count(m StrategyMetric, t time.Time) crmCount {
	q := *m.CRM
	from, to := b.window(m.Per == "month", t)
	if q.Count == CountOutreachTouched {
		return b.touched(from, to)
	}
	return b.countDeals(m, from, to)
}

// touched counts the companies the outreach touched in the window.
func (b *stratBuilder) touched(from, to time.Time) crmCount {
	var out crmCount
	seen := map[string]bool{}
	for _, x := range b.in.Data.Touches {
		at, ok := Day(x.At)
		if !ok {
			continue
		}
		at = time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, b.loc)
		if at.Before(from) || at.After(to) {
			continue
		}
		c := x.CompanyID
		if c == "" {
			c = b.companyOf[x.PersonID]
		}
		if c != "" && !seen[c] {
			seen[c] = true
			out.companies = append(out.companies, c)
		}
	}
	sort.Strings(out.companies)
	out.value = float64(len(out.companies))
	return out
}

// inScope reports a deal the query counts in the window, before its rules.
func (b *stratBuilder) inScope(q StrategyCRMQuery, x stratDeal, from, to time.Time) bool {
	switch {
	case q.Stage == StageProposal:
		return x.proposal && inSpan(x.proposalAt, true, from, to)
	case q.Count == CountCreated:
		return inSpan(x.created, x.createdOK, from, to)
	case q.Count == CountWon:
		return x.d.Status == DealWon && inSpan(x.won, x.wonOK, from, to)
	case q.Count == CountOpen, q.Count == CountDistinctPartnerOpen:
		return b.openAt(x, to)
	case q.Count == CountOpenWithoutNext:
		return x.d.Status == DealOpen && x.d.NextStep == "" && !b.planned[x.d.ID]
	}
	return false
}

// countDeals counts the deals a metric selects in the window.
func (b *stratBuilder) countDeals(m StrategyMetric, from, to time.Time) crmCount {
	q := *m.CRM
	var out crmCount
	partners := map[string]bool{}
	skip := func(x stratDeal, why string) {
		switch why {
		case "type":
			out.skipped.Type++
		case "source":
			out.skipped.Source++
		case "amount":
			out.skipped.Amount++
		case "partner":
			out.skipped.Partner++
		default:
			return
		}
		out.skipped.DealIDs = append(out.skipped.DealIDs, x.d.ID)
	}
	for _, x := range b.deals {
		if !b.inScope(q, x, from, to) {
			continue
		}
		ok, why := b.selects(q.RuleIDs(), x.d)
		if !ok {
			skip(x, why)
			continue
		}
		if q.MinAmount != nil {
			if !x.hasAmount {
				skip(x, "amount")
				continue
			}
			if x.amount < *q.MinAmount {
				continue
			}
		}
		if q.Count == CountDistinctPartnerOpen {
			key := x.d.PartnerCompanyID
			if key == "" && x.d.DealType == "partner" {
				key = x.d.CompanyID
			}
			if key == "" {
				skip(x, "partner")
				continue
			}
			if !partners[key] {
				partners[key] = true
				out.companies = append(out.companies, key)
			}
			out.ids = append(out.ids, x.d.ID)
			continue
		}
		if m.Unit == UnitUSD {
			if !x.hasAmount {
				skip(x, "amount")
				continue
			}
			out.value += x.amount
		} else {
			out.value++
		}
		out.ids = append(out.ids, x.d.ID)
	}
	if q.Count == CountDistinctPartnerOpen {
		sort.Strings(out.companies)
		out.value = float64(len(out.companies))
	}
	return out
}

// manualFact is a manual metric's latest value up to the day's month.
func (b *stratBuilder) manualFact(id string) (StrategyMetricFact, string, bool) {
	for i := len(b.facts) - 1; i >= 0; i-- {
		if v, ok := b.facts[i].Metrics[id]; ok {
			return v, b.facts[i].Month, true
		}
	}
	return StrategyMetricFact{}, "", false
}

// monthEnd is the last moment of a month, YYYY-MM, in the workspace's zone.
func (b *stratBuilder) monthEnd(m string) time.Time {
	t, err := time.ParseInLocation("2006-01", m, b.loc)
	if err != nil {
		return time.Time{}
	}
	return t.AddDate(0, 1, 0).Add(-time.Nanosecond)
}

// startValue is where the year starts a metric from.
func (b *stratBuilder) startValue(m StrategyMetric) float64 {
	if m.Baseline == nil {
		if m.Per == "month" {
			if q := b.p.QuarterOrder(); len(q) > 0 {
				if v, ok := m.Plan[q[0]]; ok {
					return v
				}
			}
		}
		return 0
	}
	base := *m.Baseline
	if m.Limit == LimitAtMost {
		return base
	}
	for _, q := range b.p.QuarterOrder() {
		if v, ok := m.Plan[q]; ok {
			if base > v {
				return 0
			}
			break
		}
	}
	if len(m.Plan) == 0 && m.Target != nil && base > *m.Target {
		return 0
	}
	return base
}

// planAt is the plan for a moment; nil when the metric has none.
func (b *stratBuilder) planAt(m StrategyMetric, t time.Time) *float64 {
	if len(m.Plan) == 0 {
		if m.Target == nil {
			return nil
		}
		if m.Limit != "" {
			v := *m.Target
			return &v
		}
	}
	type pt struct {
		t time.Time
		v float64
	}
	pts := []pt{{b.starts, b.startValue(m)}}
	if len(m.Plan) == 0 {
		pts = append(pts, pt{b.ends, *m.Target})
	}
	for _, q := range b.p.QuarterOrder() {
		if v, ok := m.Plan[q]; ok {
			if e, ok := b.dueDay(b.p.Quarters[q]); ok {
				pts = append(pts, pt{e.AddDate(0, 0, 1).Add(-time.Nanosecond), v})
			}
		}
	}
	if !t.After(pts[0].t) {
		v := pts[0].v
		return &v
	}
	for i := 1; i < len(pts); i++ {
		if !t.After(pts[i].t) {
			a, z := pts[i-1], pts[i]
			span := z.t.Sub(a.t).Hours()
			v := z.v
			if span > 0 {
				v = a.v + (z.v-a.v)*t.Sub(a.t).Hours()/span
			}
			if m.Unit == UnitCount && m.Per != "month" {
				v = math.Round(v*10) / 10
			}
			return &v
		}
	}
	v := pts[len(pts)-1].v
	return &v
}

func (b *stratBuilder) metric(m StrategyMetric) StrategyMetricView {
	v := StrategyMetricView{StrategyMetric: m, Series: []StrategyPoint{}}
	if v.Source == "" {
		v.Source = SourceManual
	}
	if v.Unit == "" {
		v.Unit = UnitCount
	}
	v.PlanToday = b.planAt(m, b.at)
	switch {
	case m.Manual():
		if f, month, ok := b.manualFact(m.ID); ok {
			val := f.Value
			v.Fact, v.FactMonth, v.FactNote, v.FactBy = &val, month, f.Note, f.By
			end := b.monthEnd(month)
			if b.day.After(end) {
				v.AgeDays = calendarDays(dayOf(end), b.day)
			} else {
				end = b.at
			}
			v.PlanAtFact = b.planAt(m, end)
		}
	case m.Source == SourceMatrix:
		if n, ok := b.matrixCount(m.Matrix, b.month); ok {
			v.Fact = &n
		}
	case m.CRM != nil:
		c := b.count(m, b.at)
		val := c.value
		v.Fact, v.DealIDs, v.CompanyIDs = &val, c.ids, c.companies
		if v.DealIDs == nil {
			v.DealIDs = []string{}
		}
		if c.skipped.total() > 0 {
			s := c.skipped
			v.Skipped = &s
		}
	}
	v.Series = b.series(m)
	v.Status = b.status(m, v)
	if m.Target != nil && v.PlanToday != nil && m.Limit == "" && m.Per != "month" {
		if d := *m.Target - b.startValue(m); d != 0 {
			pp := (*v.PlanToday - b.startValue(m)) / d
			v.PlanProgress = &pp
		}
	}
	if m.Target != nil && v.Fact != nil {
		start := b.startValue(m)
		if m.Per == "month" {
			start = 0
		}
		if d := *m.Target - start; d != 0 {
			p := (*v.Fact - start) / d
			if m.Limit == LimitAtMost {
				p = 1
				if *v.Fact > *m.Target {
					p = 0
				}
			}
			v.Progress = &p
		}
	}
	return v
}

// series is the metric by month from the start to the day's month.
func (b *stratBuilder) series(m StrategyMetric) []StrategyPoint {
	out := []StrategyPoint{}
	byMonth := map[string]float64{}
	for _, f := range b.facts {
		if x, ok := f.Metrics[m.ID]; ok {
			byMonth[f.Month] = x.Value
		}
	}
	for _, month := range b.p.Months() {
		if month > b.month {
			break
		}
		end := b.monthEnd(month)
		if end.After(b.at) {
			end = b.at
		}
		pt := StrategyPoint{Month: month, Plan: b.planAt(m, end)}
		switch {
		case m.Manual():
			if v, ok := byMonth[month]; ok {
				pt.Value = &v
			}
		case m.Source == SourceMatrix:
			if v, ok := b.matrixCount(m.Matrix, month); ok {
				pt.Value = &v
			}
		case m.CRM == nil:
		case m.CRM.Count == CountOpenWithoutNext:
			// The next steps have no history: only the day's count.
			if month == b.month {
				v := b.count(m, end).value
				pt.Value = &v
			}
		default:
			v := b.count(m, end).value
			pt.Value = &v
		}
		out = append(out, pt)
	}
	return out
}

func (b *stratBuilder) status(m StrategyMetric, v StrategyMetricView) string {
	switch {
	case b.day.Before(b.starts):
		return StatusNotStarted
	case v.Fact == nil:
		return StatusNoFact
	case v.PlanToday == nil:
		return StatusNoPlan
	}
	fact, plan := *v.Fact, *v.PlanToday
	if v.PlanAtFact != nil {
		plan = *v.PlanAtFact
	}
	if m.Per == "month" && m.Limit == "" {
		// Month to date against the month's plan times the share gone.
		start := monthOf(b.day)
		end := start.AddDate(0, 1, 0)
		plan *= float64(calendarDays(start, b.day)+1) / float64(calendarDays(start, end))
	}
	const eps = 1e-9
	if m.Unit == UnitCount && m.Per != "month" && m.Limit == "" {
		// A count is due whole: half a deal by today asks for none yet.
		plan = math.Floor(plan + eps)
	}
	switch m.Limit {
	case LimitAtMost:
		if fact > plan+eps {
			return StatusBehind
		}
		return StatusOnPlan
	case LimitAtLeast:
		if fact < plan-eps {
			return StatusBehind
		}
		return StatusOnPlan
	}
	switch {
	case fact < plan-eps:
		return StatusBehind
	case plan > 0 && fact >= plan*aheadBy:
		return StatusAhead
	}
	return StatusOnPlan
}

// milestone is a milestone's latest state up to the day's month.
func (b *stratBuilder) milestone(m StrategyMilestone) StrategyMilestoneView {
	return b.milestoneAt(m, b.month)
}

// milestoneAt is a milestone's latest state up to a month; overdue is
// read against the dashboard's day.
func (b *stratBuilder) milestoneAt(m StrategyMilestone, month string) StrategyMilestoneView {
	v := StrategyMilestoneView{StrategyMilestone: m, State: MilestoneOpen}
	for i := len(b.facts) - 1; i >= 0; i-- {
		if b.facts[i].Month > month {
			continue
		}
		if f, ok := b.facts[i].Milestones[m.ID]; ok {
			v.Fact, v.Month = &f, b.facts[i].Month
			break
		}
	}
	if v.Fact != nil && v.Fact.Done {
		v.State = MilestoneDone
	} else if by, ok := b.dueDay(m.By); ok && by.Before(b.day) {
		v.State = MilestoneOverdue
	}
	return v
}

// funnel counts the directions' deals by step, and by size.
func (b *stratBuilder) funnel() StrategyFunnel {
	f := StrategyFunnel{Steps: []string{StepEntered, StepOpen, StepProposal, StepWon}, Rows: []StrategyFunnelRow{}, Sizes: []StrategyFunnelRow{},
		Skipped: StrategySkipped{DealIDs: []string{}}}
	newRow := func(id string) StrategyFunnelRow {
		r := StrategyFunnelRow{ID: id, Cells: map[string]StrategyFunnelCell{}}
		for _, s := range f.Steps {
			r.Cells[s] = StrategyFunnelCell{DealIDs: []string{}}
		}
		return r
	}
	rows := map[string]int{}
	for _, r := range b.p.CRMRules.Rules {
		rows[r.ID] = len(f.Rows)
		f.Rows = append(f.Rows, newRow(r.ID))
	}
	rows[""] = len(f.Rows)
	f.Rows = append(f.Rows, newRow("other"))
	buckets := append([]StrategySizeBucket(nil), b.p.CRMRules.SizeBuckets...)
	sort.SliceStable(buckets, func(i, j int) bool { return buckets[i].Min > buckets[j].Min })
	sizes := map[string]int{}
	for _, s := range buckets {
		sizes[s.ID] = len(f.Sizes)
		r := newRow(s.ID)
		r.Min = &s.Min
		f.Sizes = append(f.Sizes, r)
	}
	if len(buckets) > 0 {
		sizes[""] = len(f.Sizes)
		f.Sizes = append(f.Sizes, newRow("no_amount"))
	}
	put := func(r *StrategyFunnelRow, step string, x stratDeal) {
		c := r.Cells[step]
		c.Count++
		c.DealIDs = append(c.DealIDs, x.d.ID)
		if x.hasAmount {
			c.Amount += x.amount
		} else {
			c.NoAmount++
		}
		r.Cells[step] = c
	}
	skipped := map[string]bool{}
	for _, x := range b.deals {
		steps := b.funnelSteps(x)
		if len(steps) == 0 {
			continue
		}
		row, missing := b.funnelRule(x.d)
		if row == "" && missing != "" && !skipped[x.d.ID] {
			skipped[x.d.ID] = true
			if missing == "type" {
				f.Skipped.Type++
			} else {
				f.Skipped.Source++
			}
			f.Skipped.DealIDs = append(f.Skipped.DealIDs, x.d.ID)
		}
		size := ""
		if x.hasAmount {
			for _, s := range buckets {
				if x.amount >= s.Min {
					size = s.ID
					break
				}
			}
		} else if len(buckets) > 0 {
			f.Skipped.Amount++
		}
		for _, s := range steps {
			put(&f.Rows[rows[row]], s, x)
			if len(buckets) > 0 {
				put(&f.Sizes[sizes[size]], s, x)
			}
		}
	}
	funnelConversions(f.Rows)
	funnelConversions(f.Sizes)
	for _, d := range b.p.Directions {
		if i, ok := rows[d.ID]; ok {
			f.Rows[i].Title = d.Title
		}
	}
	return f
}

// funnelSteps are the steps of the funnel a deal reached in the year.
func (b *stratBuilder) funnelSteps(x stratDeal) []string {
	steps := []string{}
	if inSpan(x.created, x.createdOK, b.starts, b.at) {
		steps = append(steps, StepEntered)
	}
	if b.openAt(x, b.at) {
		steps = append(steps, StepOpen)
	}
	if x.proposal && inSpan(x.proposalAt, true, b.starts, b.at) {
		steps = append(steps, StepProposal)
	}
	if x.d.Status == DealWon && inSpan(x.won, x.wonOK, b.starts, b.at) {
		steps = append(steps, StepWon)
	}
	return steps
}

// funnelRule is the first rule a deal matches, or what the first rule it
// misses found missing.
func (b *stratBuilder) funnelRule(d Deal) (row, missing string) {
	for _, r := range b.p.CRMRules.Rules {
		ok, why := match(r, d)
		if ok {
			return r.ID, ""
		}
		if missing == "" {
			missing = why
		}
	}
	return "", missing
}

// funnelConversions sets the share of the deals that came in for the
// proposal and the won steps.
func funnelConversions(rs []StrategyFunnelRow) {
	for i := range rs {
		n := rs[i].Cells[StepEntered].Count
		for _, s := range []string{StepProposal, StepWon} {
			c := rs[i].Cells[s]
			if n > 0 {
				r := float64(c.Count) / float64(n)
				c.Conversion = &r
			}
			rs[i].Cells[s] = c
		}
	}
}

// StrategyMissing is what a month's facts still lack before its retro: the
// manual metrics without a value for the month and the milestones due by
// the month's end that are not marked done.
type StrategyMissing struct {
	Metrics    []string `json:"metrics"`
	Milestones []string `json:"milestones"`
}

// MissingFacts lists what the month still lacks. facts are all months'.
func (p StrategyPlan) MissingFacts(month string, facts []StrategyFacts) StrategyMissing {
	out := StrategyMissing{Metrics: []string{}, Milestones: []string{}}
	var this StrategyFacts
	done := map[string]bool{}
	sorted := append([]StrategyFacts(nil), facts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Month < sorted[j].Month })
	for _, f := range sorted {
		if f.Month > month {
			break
		}
		if f.Month == month {
			this = f
		}
		for id, m := range f.Milestones {
			done[id] = m.Done
		}
	}
	for _, id := range sortedKeys(p.ManualMetrics()) {
		if _, ok := this.Metrics[id]; !ok {
			out.Metrics = append(out.Metrics, id)
		}
	}
	end := month + "-31"
	all := p.AllMilestones()
	for _, id := range sortedKeys(all) {
		m := all[id]
		if m.Milestone.By != MilestoneOngoing && m.Milestone.By <= end && !done[id] {
			out.Milestones = append(out.Milestones, id)
		}
	}
	return out
}
