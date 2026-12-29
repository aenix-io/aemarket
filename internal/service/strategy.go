package service

import (
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Strategy section: a year's plan, its text and its monthly facts in
// the data repository, and the dashboard derived from them and the CRM
// (pkg/sales/strategy*.go). Only visitors with the strategy rights reach
// it: the strategy holds the company's revenue figures, so neither the
// refusals nor the commit messages name a figure.

// MaxStrategyText is the longest strategy text, in bytes.
const MaxStrategyText = 1 << 20

// MaxStrategyPlan is the largest plan file, in bytes.
const MaxStrategyPlan = 1 << 20

var errNoStrategy = &Error{Status: http.StatusForbidden, Code: "noStrategyAccess",
	Detail: "The strategy is open only to the people an administrator gave the right to read it."}

var errStrategyReadOnly = &Error{Status: http.StatusForbidden, Code: "strategyReadOnly",
	Detail: "Entering the strategy's facts and changing its plan need the right to write the strategy. Ask an administrator for it."}

func strategyReader(v Visitor) error {
	if !v.CanStrategyRead && !v.CanAdmin {
		return errNoStrategy
	}
	return nil
}

func strategyWriter(v Visitor) error {
	if err := strategyReader(v); err != nil {
		return err
	}
	if !v.CanStrategyWrite && !v.CanAdmin {
		return errStrategyReadOnly
	}
	return nil
}

// StrategyYearInfo is a year that has strategy files.
type StrategyYearInfo struct {
	Year   int    `json:"year"`
	Starts string `json:"starts,omitempty"`
	Ends   string `json:"ends,omitempty"`
	// Plan and Text say whether the year has them; PlanError that its plan
	// does not read.
	Plan       bool     `json:"plan"`
	PlanError  string   `json:"plan_error,omitempty"`
	Text       bool     `json:"text"`
	FactMonths []string `json:"fact_months"`
}

// StrategyList is the years with a strategy, and the one to open.
type StrategyList struct {
	Years []StrategyYearInfo `json:"years"`
	// Current is the year whose plan holds today, else the latest one.
	Current int `json:"current,omitempty"`
}

// StrategyYears lists the years that have a strategy.
func (s *Service) StrategyYears(v Visitor) (StrategyList, error) {
	if err := strategyReader(v); err != nil {
		return StrategyList{}, err
	}
	years, err := s.store.StrategyYears()
	if err != nil {
		return StrategyList{}, failed(http.StatusInternalServerError, "strategyUnreadable", "The strategy could not be read. Try again.", err)
	}
	out := StrategyList{Years: []StrategyYearInfo{}}
	today := s.Today()
	for _, y := range years {
		f, _, err := s.store.Strategy(y)
		if err != nil {
			return out, failed(http.StatusInternalServerError, "strategyUnreadable", "The strategy could not be read. Try again.", err)
		}
		info := StrategyYearInfo{Year: y, Plan: f.Plan != nil, Text: f.Text != nil, FactMonths: sortedMonths(f.Facts)}
		if f.Plan != nil {
			p, err := model.ParseStrategyPlan(f.Plan)
			if err != nil {
				info.PlanError = err.Error()
			} else {
				info.Starts, info.Ends = p.Starts, p.Ends
				if p.Starts <= today && today <= p.Ends {
					out.Current = y
				}
			}
		}
		out.Years = append(out.Years, info)
	}
	if out.Current == 0 && len(out.Years) > 0 {
		out.Current = out.Years[len(out.Years)-1].Year
	}
	return out, nil
}

func sortedMonths(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// strategyYear reads a year's files and its plan.
func (s *Service) strategyYear(year int) (store.StrategyYear, model.StrategyPlan, error) {
	f, ok, err := s.store.Strategy(year)
	if err != nil {
		return f, model.StrategyPlan{}, failed(http.StatusInternalServerError, "strategyUnreadable", "The strategy could not be read. Try again.", err)
	}
	if !ok || f.Plan == nil {
		return f, model.StrategyPlan{}, &Error{Status: http.StatusNotFound, Code: "strategyNotFound",
			Detail: "There is no plan for " + strconv.Itoa(year) + " yet. Someone with the right to write the strategy imports it on the Plan tab."}
	}
	p, err := model.ParseStrategyPlan(f.Plan)
	if err != nil {
		return f, p, &Error{Status: http.StatusConflict, Code: "strategyPlanBroken",
			Detail: "The stored plan for " + strconv.Itoa(year) + " does not read; fix it on the Plan tab. " + err.Error()}
	}
	return f, p, nil
}

// strategyFacts reads every month's facts of a year; a file that does not
// read is refused with its month.
func strategyFacts(f store.StrategyYear) ([]model.StrategyFacts, error) {
	out := make([]model.StrategyFacts, 0, len(f.Facts))
	for _, month := range sortedMonths(f.Facts) {
		x, err := model.ParseStrategyFacts(f.Facts[month])
		if err != nil {
			return nil, &Error{Status: http.StatusConflict, Code: "strategyFactsBroken",
				Detail: "The facts for " + month + " do not read; an administrator fixes the file strategy/" + strconv.Itoa(f.Year) + "/facts/" + month + ".yaml in the data repository."}
		}
		x.Month = month
		out = append(out, x)
	}
	return out, nil
}

// StrategyDashboard is a year's dashboard as of a day (YYYY-MM-DD, empty
// for today).
func (s *Service) StrategyDashboard(v Visitor, year int, at string) (model.StrategyDashboard, error) {
	if err := strategyReader(v); err != nil {
		return model.StrategyDashboard{}, err
	}
	f, p, err := s.strategyYear(year)
	if err != nil {
		return model.StrategyDashboard{}, err
	}
	facts, err := strategyFacts(f)
	if err != nil {
		return model.StrategyDashboard{}, err
	}
	in := model.StrategyInput{Plan: p, Facts: facts, Data: s.store.Data(), Now: s.Now(), Location: s.Location}
	if at != "" {
		t, err := time.ParseInLocation(time.DateOnly, at, s.loc())
		if err != nil {
			return model.StrategyDashboard{}, invalid("Write the day the dashboard is as of as YYYY-MM-DD.")
		}
		in.At = t
	}
	return model.BuildStrategyDashboard(in), nil
}

// StrategyLeadMap is a year's lead map with the filters asked for. A
// reader of the strategy who may not read the CRM gets the counts without
// a deal's or a company's title or id.
func (s *Service) StrategyLeadMap(v Visitor, year int, q model.LeadMapQuery) (model.StrategyLeadMapView, error) {
	if err := strategyReader(v); err != nil {
		return model.StrategyLeadMapView{}, err
	}
	_, p, err := s.strategyYear(year)
	if err != nil {
		return model.StrategyLeadMapView{}, err
	}
	if p.LeadMap == nil {
		return model.StrategyLeadMapView{}, &Error{Status: http.StatusNotFound, Code: "noLeadMap",
			Detail: "The plan for " + strconv.Itoa(year) + " has no lead_map section, so there is no lead map to draw."}
	}
	for _, d := range []string{q.From, q.To} {
		if d != "" {
			if _, err := time.Parse(time.DateOnly, d); err != nil {
				return model.StrategyLeadMapView{}, invalid("Write the days of the period as YYYY-MM-DD.")
			}
		}
	}
	switch q.Unit {
	case "", model.LeadUnitDeals, model.LeadUnitCompanies:
	default:
		return model.StrategyLeadMapView{}, invalid("The unit is deals or companies.")
	}
	out := model.BuildStrategyLeadMap(model.LeadMapInput{Map: *p.LeadMap, Data: s.store.Data(), Query: q, Now: s.Now(), Location: s.Location})
	if !v.CanRead && !v.CanAdmin {
		out.Redact()
	}
	return out, nil
}

func (s *Service) loc() *time.Location {
	if s.Location == nil {
		return time.Local
	}
	return s.Location
}

// StrategyPlanView is a year's plan as stored and as read.
type StrategyPlanView struct {
	Year int `json:"year"`
	// YAML is the file as stored; Plan what it reads as, nil when it does
	// not read, and Problems why not.
	YAML     string                  `json:"yaml"`
	Plan     *model.StrategyPlan     `json:"plan,omitempty"`
	Problems []model.StrategyProblem `json:"problems"`
	// Version is the file's blob hash: send it back with a replacement so
	// that a plan someone else changed meanwhile is not overwritten.
	Version string `json:"version,omitempty"`
}

// StrategyPlan is a year's plan file.
func (s *Service) StrategyPlan(v Visitor, year int) (StrategyPlanView, error) {
	if err := strategyReader(v); err != nil {
		return StrategyPlanView{}, err
	}
	f, ok, err := s.store.Strategy(year)
	if err != nil {
		return StrategyPlanView{}, failed(http.StatusInternalServerError, "strategyUnreadable", "The strategy could not be read. Try again.", err)
	}
	out := StrategyPlanView{Year: year, Problems: []model.StrategyProblem{}}
	if !ok || f.Plan == nil {
		return out, nil
	}
	out.YAML, out.Version = string(f.Plan), f.PlanVersion
	p, err := model.ParseStrategyPlan(f.Plan)
	if e, bad := model.AsStrategyInvalid(err); bad {
		out.Problems = e.Problems
	} else {
		out.Plan = &p
	}
	return out, nil
}

// StrategyPlanInput replaces a year's plan.
type StrategyPlanInput struct {
	YAML string `json:"yaml" jsonschema:"the whole plan file, YAML"`
	// Version is the version read; empty replaces whatever is stored.
	Version string `json:"version,omitempty" jsonschema:"the version strategy_plan gave, so that a plan changed meanwhile is not overwritten"`
}

// checkPlan reads a plan for a year and refuses one that does not validate.
func checkPlan(year int, raw string) (model.StrategyPlan, error) {
	if len(raw) > MaxStrategyPlan {
		return model.StrategyPlan{}, &Error{Status: http.StatusRequestEntityTooLarge, Code: "planTooLarge", Detail: "The plan is larger than 1 MB."}
	}
	p, err := model.ParseStrategyPlan([]byte(raw))
	if err != nil {
		return p, err
	}
	if p.Year != year {
		return p, &model.StrategyInvalid{What: "the plan", Problems: []model.StrategyProblem{{Path: "year",
			Detail: "The plan is for " + strconv.Itoa(p.Year) + ", but it is being saved as the plan for " + strconv.Itoa(year) + "."}}}
	}
	return p, nil
}

// CheckStrategyPlan validates a plan without saving it.
func (s *Service) CheckStrategyPlan(v Visitor, year int, in StrategyPlanInput) ([]model.StrategyProblem, error) {
	if err := strategyWriter(v); err != nil {
		return nil, err
	}
	_, err := checkPlan(year, in.YAML)
	if e, ok := model.AsStrategyInvalid(err); ok {
		return e.Problems, nil
	}
	if err != nil {
		return nil, err
	}
	return []model.StrategyProblem{}, nil
}

// SetStrategyPlan replaces a year's plan, after validating it.
func (s *Service) SetStrategyPlan(v Visitor, year int, in StrategyPlanInput) (StrategyPlanView, error) {
	if err := strategyWriter(v); err != nil {
		return StrategyPlanView{}, err
	}
	if _, err := checkPlan(year, in.YAML); err != nil {
		return StrategyPlanView{}, err
	}
	if in.Version != "" {
		f, _, err := s.store.Strategy(year)
		if err == nil && f.PlanVersion != "" && f.PlanVersion != in.Version {
			return StrategyPlanView{}, &Error{Status: http.StatusConflict, Code: "planChanged",
				Detail: "Someone changed the plan since you opened it. Reload it, then make your change again."}
		}
	}
	if err := s.store.WriteStrategy(v.Login, "strategy "+strconv.Itoa(year)+": replace the plan", year,
		map[string][]byte{store.StrategyPlanFile: []byte(in.YAML)}); err != nil {
		return StrategyPlanView{}, failed(http.StatusInternalServerError, "strategyNotSaved", "The plan was not saved. Try again.", err)
	}
	return s.StrategyPlan(v, year)
}

// StrategyText is a year's strategy text.
type StrategyText struct {
	Year int    `json:"year"`
	Text string `json:"text" jsonschema:"the strategy's text, Markdown"`
}

// StrategyDocument reads a year's text; empty when it has none.
func (s *Service) StrategyDocument(v Visitor, year int) (StrategyText, error) {
	if err := strategyReader(v); err != nil {
		return StrategyText{}, err
	}
	f, _, err := s.store.Strategy(year)
	if err != nil {
		return StrategyText{}, failed(http.StatusInternalServerError, "strategyUnreadable", "The strategy could not be read. Try again.", err)
	}
	return StrategyText{Year: year, Text: string(f.Text)}, nil
}

func checkText(text string) error {
	if len(text) > MaxStrategyText {
		return &Error{Status: http.StatusRequestEntityTooLarge, Code: "textTooLarge", Detail: "The strategy text is larger than 1 MB."}
	}
	if !utf8.ValidString(text) {
		return invalid("The strategy text is not UTF-8 text.")
	}
	return nil
}

// SetStrategyDocument replaces a year's text.
func (s *Service) SetStrategyDocument(v Visitor, year int, text string) (StrategyText, error) {
	if err := strategyWriter(v); err != nil {
		return StrategyText{}, err
	}
	if err := checkText(text); err != nil {
		return StrategyText{}, err
	}
	if err := s.store.WriteStrategy(v.Login, "strategy "+strconv.Itoa(year)+": replace the text", year,
		map[string][]byte{store.StrategyTextFile: []byte(text)}); err != nil {
		return StrategyText{}, failed(http.StatusInternalServerError, "strategyNotSaved", "The text was not saved. Try again.", err)
	}
	return s.StrategyDocument(v, year)
}

// StrategyImportInput is a year's plan and text together: the seed of a
// new installation's strategy.
type StrategyImportInput struct {
	Plan string `json:"plan" jsonschema:"the whole plan file, YAML"`
	Text string `json:"text,omitempty" jsonschema:"the strategy's text, Markdown; empty keeps the stored one"`
}

// ImportStrategy writes a year's plan and text in one commit, after
// validating the plan.
func (s *Service) ImportStrategy(v Visitor, year int, in StrategyImportInput) (StrategyYearInfo, error) {
	if err := strategyWriter(v); err != nil {
		return StrategyYearInfo{}, err
	}
	p, err := checkPlan(year, in.Plan)
	if err != nil {
		return StrategyYearInfo{}, err
	}
	files := map[string][]byte{store.StrategyPlanFile: []byte(in.Plan)}
	if in.Text != "" {
		if err := checkText(in.Text); err != nil {
			return StrategyYearInfo{}, err
		}
		files[store.StrategyTextFile] = []byte(in.Text)
	}
	if err := s.store.WriteStrategy(v.Login, "strategy "+strconv.Itoa(year)+": import the plan and the text", year, files); err != nil {
		return StrategyYearInfo{}, failed(http.StatusInternalServerError, "strategyNotSaved", "The strategy was not saved. Try again.", err)
	}
	f, _, _ := s.store.Strategy(year)
	return StrategyYearInfo{Year: year, Starts: p.Starts, Ends: p.Ends, Plan: true, Text: f.Text != nil, FactMonths: sortedMonths(f.Facts)}, nil
}

// StrategyFactsView is a month's facts with what the form needs: the
// metrics and milestones it may hold, and what is still missing.
type StrategyFactsView struct {
	Year  int                 `json:"year"`
	Month string              `json:"month"`
	Facts model.StrategyFacts `json:"facts"`
	// Metrics and Milestones are what the month's facts may hold.
	Metrics    []StrategyFactMetric    `json:"metrics"`
	Milestones []StrategyFactMilestone `json:"milestones"`
	Missing    model.StrategyMissing   `json:"missing"`
	// Months are the plan's months, with those that have facts.
	Months     []string `json:"months"`
	FactMonths []string `json:"fact_months"`
}

// StrategyFactMetric is a manual metric for the form.
type StrategyFactMetric struct {
	model.StrategyMetric
	Section string `json:"section"`
	Of      string `json:"of,omitempty"`
	// Where is the title of the goal or direction, or the group.
	Where string `json:"where,omitempty"`
	// Previous is the latest value of an earlier month, and its month.
	Previous      *float64 `json:"previous,omitempty"`
	PreviousMonth string   `json:"previous_month,omitempty"`
}

// StrategyFactMilestone is a milestone for the form, with its state as the
// earlier months left it.
type StrategyFactMilestone struct {
	model.StrategyMilestone
	Section string                       `json:"section"`
	Of      string                       `json:"of,omitempty"`
	Where   string                       `json:"where,omitempty"`
	Before  *model.StrategyMilestoneFact `json:"before,omitempty"`
}

// StrategyFacts is a month's facts, YYYY-MM.
func (s *Service) StrategyFacts(v Visitor, year int, month string) (StrategyFactsView, error) {
	if err := strategyReader(v); err != nil {
		return StrategyFactsView{}, err
	}
	f, p, err := s.strategyYear(year)
	if err != nil {
		return StrategyFactsView{}, err
	}
	if month == "" {
		month = s.Now().In(s.loc()).Format("2006-01")
		if ms := p.Months(); len(ms) > 0 && (month < ms[0] || month > ms[len(ms)-1]) {
			month = ms[0]
		}
	}
	if !model.ValidMonth(month) {
		return StrategyFactsView{}, invalid("Write the month as YYYY-MM.")
	}
	all, err := strategyFacts(f)
	if err != nil {
		return StrategyFactsView{}, err
	}
	out := StrategyFactsView{Year: year, Month: month, Facts: model.StrategyFacts{Month: month}, Metrics: []StrategyFactMetric{},
		Milestones: []StrategyFactMilestone{}, Months: p.Months(), FactMonths: sortedMonths(f.Facts), Missing: p.MissingFacts(month, all)}
	for _, x := range all {
		if x.Month == month {
			out.Facts = x
		}
	}
	where := planTitles(p)
	manual := p.ManualMetrics()
	for _, id := range planMetricOrder(p) {
		ref, ok := manual[id]
		if !ok {
			continue
		}
		m := StrategyFactMetric{StrategyMetric: ref.Metric, Section: ref.Section, Of: ref.Of, Where: where[ref.Of]}
		if ref.Section == "marketing" {
			m.Where = ref.Metric.Group
		}
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].Month >= month {
				continue
			}
			if x, ok := all[i].Metrics[id]; ok {
				val := x.Value
				m.Previous, m.PreviousMonth = &val, all[i].Month
				break
			}
		}
		out.Metrics = append(out.Metrics, m)
	}
	ms := p.AllMilestones()
	for _, id := range planMilestoneOrder(p) {
		ref := ms[id]
		m := StrategyFactMilestone{StrategyMilestone: ref.Milestone, Section: ref.Section, Of: ref.Of, Where: where[ref.Of]}
		for i := len(all) - 1; i >= 0; i-- {
			if all[i].Month >= month {
				continue
			}
			if x, ok := all[i].Milestones[id]; ok {
				m.Before = &x
				break
			}
		}
		out.Milestones = append(out.Milestones, m)
	}
	return out, nil
}

// planTitles maps the ids of goals, directions and products to their titles.
func planTitles(p model.StrategyPlan) map[string]string {
	out := map[string]string{}
	for _, g := range p.Goals {
		out[g.ID] = g.Title
		for _, x := range g.Products {
			out[x.ID] = p.MatrixTitle(x)
		}
	}
	for _, d := range p.Directions {
		out[d.ID] = d.Title
		for _, x := range d.Products {
			out[x.ID] = x.Title
		}
	}
	return out
}

// planMetricOrder lists the manual metrics in the plan's order.
func planMetricOrder(p model.StrategyPlan) []string {
	var out []string
	for _, g := range p.Goals {
		out = append(out, g.Metric.ID)
		for _, b := range g.Bridge {
			out = append(out, model.BridgeMetricID(g.ID, b.ID))
		}
		for _, m := range g.Metrics {
			out = append(out, m.ID)
		}
	}
	for _, d := range p.Directions {
		for _, m := range d.Metrics {
			out = append(out, m.ID)
		}
	}
	if p.Marketing != nil {
		for _, m := range p.Marketing.Metrics {
			out = append(out, m.ID)
		}
	}
	if p.Resources != nil {
		for _, h := range p.Resources.Hiring {
			out = append(out, h.ID)
		}
	}
	return out
}

// planMilestoneOrder lists the milestones in the plan's order.
func planMilestoneOrder(p model.StrategyPlan) []string {
	var out []string
	for _, g := range p.Goals {
		for _, x := range g.Products {
			for _, k := range g.Criteria {
				if !slices.Contains(x.Optional, k.ID) {
					out = append(out, model.MatrixCellID(g.ID, x.ID, k.ID))
				}
			}
		}
	}
	for _, d := range p.Directions {
		for _, m := range d.Milestones {
			out = append(out, m.ID)
		}
		for _, x := range d.Products {
			for n := range d.ReadinessCriteria[x.Kind] {
				out = append(out, model.ReadinessMilestoneID(x.ID, n+1))
			}
		}
	}
	if p.Marketing != nil {
		for _, m := range p.Marketing.Milestones {
			out = append(out, m.ID)
		}
	}
	if p.Resources != nil {
		for _, h := range p.Resources.Hiring {
			if h.By != "" {
				out = append(out, h.ID)
			}
		}
		for _, m := range p.Resources.Milestones {
			out = append(out, m.ID)
		}
	}
	return out
}

// StrategyFactsInput changes a month's facts: each metric given gets its
// value (null removes it), each milestone given its state. Replace drops
// everything the input does not name.
type StrategyFactsInput struct {
	Metrics    map[string]*StrategyMetricInput    `json:"metrics,omitempty" jsonschema:"by metric id: {value, note}; null removes the month's value"`
	Milestones map[string]*StrategyMilestoneInput `json:"milestones,omitempty" jsonschema:"by milestone id: {done, date, evidence, note}; null removes the month's state"`
	Replace    bool                               `json:"replace,omitempty" jsonschema:"true drops the month's values and states the input does not name"`
}

// StrategyMetricInput is a metric's value for the month.
type StrategyMetricInput struct {
	Value *float64 `json:"value" jsonschema:"the value; a percentage as a fraction, 0.9 for 90%"`
	Note  string   `json:"note,omitempty"`
}

// StrategyMilestoneInput is a milestone's state.
type StrategyMilestoneInput struct {
	Done     bool   `json:"done"`
	Date     string `json:"date,omitempty" jsonschema:"the day it was met, YYYY-MM-DD"`
	Evidence string `json:"evidence,omitempty" jsonschema:"a link that proves it, https://"`
	Note     string `json:"note,omitempty"`
}

// SetStrategyFacts changes a month's facts, stamped with who and when.
func (s *Service) SetStrategyFacts(v Visitor, year int, month string, in StrategyFactsInput) (StrategyFactsView, error) {
	if err := strategyWriter(v); err != nil {
		return StrategyFactsView{}, err
	}
	if !model.ValidMonth(month) {
		return StrategyFactsView{}, invalid("Write the month as YYYY-MM.")
	}
	f, p, err := s.strategyYear(year)
	if err != nil {
		return StrategyFactsView{}, err
	}
	cur := model.StrategyFacts{Month: month}
	if raw, ok := f.Facts[month]; ok && !in.Replace {
		if cur, err = model.ParseStrategyFacts(raw); err != nil {
			return StrategyFactsView{}, &Error{Status: http.StatusConflict, Code: "strategyFactsBroken",
				Detail: "The facts for " + month + " do not read; an administrator fixes the file in the data repository."}
		}
		cur.Month = month
	}
	if cur.Metrics == nil {
		cur.Metrics = map[string]model.StrategyMetricFact{}
	}
	if cur.Milestones == nil {
		cur.Milestones = map[string]model.StrategyMilestoneFact{}
	}
	now := s.Now().UTC().Format(time.RFC3339)
	var probs []model.StrategyProblem
	for id, x := range in.Metrics {
		if x == nil || x.Value == nil {
			if x != nil && x.Value == nil && strings.TrimSpace(x.Note) != "" {
				probs = append(probs, model.StrategyProblem{Path: "metrics." + id, Detail: "Give " + id + " a value, or leave its note out."})
			}
			delete(cur.Metrics, id)
			continue
		}
		old, had := cur.Metrics[id]
		next := model.StrategyMetricFact{Value: *x.Value, Note: strings.TrimSpace(x.Note), By: v.Login, At: now}
		if had && old.Value == next.Value && old.Note == next.Note {
			next = old // unchanged: keep who entered it
		}
		cur.Metrics[id] = next
	}
	for id, x := range in.Milestones {
		if x == nil {
			delete(cur.Milestones, id)
			continue
		}
		next := model.StrategyMilestoneFact{Done: x.Done, Date: strings.TrimSpace(x.Date), Evidence: strings.TrimSpace(x.Evidence),
			Note: strings.TrimSpace(x.Note), By: v.Login, At: now}
		if old, had := cur.Milestones[id]; had && old.Done == next.Done && old.Date == next.Date && old.Evidence == next.Evidence && old.Note == next.Note {
			next = old
		}
		cur.Milestones[id] = next
	}
	probs = append(probs, p.ValidateFacts(cur)...)
	if len(probs) > 0 {
		return StrategyFactsView{}, &model.StrategyInvalid{What: "the facts for " + month, Problems: probs}
	}
	cur.UpdatedAt, cur.UpdatedBy = now, v.Login
	raw, err := yamlsafe.Marshal(cur)
	if err != nil {
		return StrategyFactsView{}, err
	}
	if err := s.store.WriteStrategy(v.Login, "strategy "+strconv.Itoa(year)+": facts for "+month, year,
		map[string][]byte{store.StrategyFactsFile(month): raw}); err != nil {
		return StrategyFactsView{}, failed(http.StatusInternalServerError, "strategyNotSaved", "The facts were not saved. Try again.", err)
	}
	return s.StrategyFacts(v, year, month)
}

// StrategyMarkInput marks one milestone in a month's facts.
type StrategyMarkInput struct {
	StrategyMilestoneInput
	// Month is the month whose facts hold the state; empty is the current
	// month, or the plan's last one after the year.
	Month string `json:"month,omitempty" jsonschema:"the month whose facts hold the state, YYYY-MM; empty for the current month"`
}

// MarkStrategyMilestone sets one milestone's state.
func (s *Service) MarkStrategyMilestone(v Visitor, year int, id string, in StrategyMarkInput) (StrategyFactsView, error) {
	if err := strategyWriter(v); err != nil {
		return StrategyFactsView{}, err
	}
	month := in.Month
	if month == "" {
		_, p, err := s.strategyYear(year)
		if err != nil {
			return StrategyFactsView{}, err
		}
		month = s.Now().In(s.loc()).Format("2006-01")
		if ms := p.Months(); len(ms) > 0 {
			if month < ms[0] {
				month = ms[0]
			} else if month > ms[len(ms)-1] {
				month = ms[len(ms)-1]
			}
		}
	}
	if in.Evidence != "" {
		if u, err := url.Parse(in.Evidence); err != nil || u.Host == "" {
			return StrategyFactsView{}, invalid("The evidence is a link starting with https://.")
		}
	}
	m := in.StrategyMilestoneInput
	return s.SetStrategyFacts(v, year, month, StrategyFactsInput{Milestones: map[string]*StrategyMilestoneInput{id: &m}})
}
