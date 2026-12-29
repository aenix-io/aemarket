package sales

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// The Strategy section: a company's plan for a year (its goals, the
// directions under them with their metrics, milestones and readiness
// conditions, marketing and resources), the text of the strategy, and the
// facts entered once a month. The plan is a YAML file the people who wrote
// the strategy keep; this file is its schema and its validation. Nothing
// here is specific to one company or one year.
//
// Layout in the data repository (internal/store/strategy.go):
//
//	strategy/<year>/plan.yaml         the plan (StrategyPlan)
//	strategy/<year>/strategy.md       the text, Markdown
//	strategy/<year>/facts/<YYYY-MM>.yaml  a month's facts (StrategyFacts)

// The metric units.
const (
	UnitUSD     = "usd"
	UnitPercent = "percent"
	UnitCount   = "count"
	UnitDays    = "days"
)

// The sources of a metric's value.
const (
	SourceCRM    = "crm"
	SourceManual = "manual"
	// SourceMatrix counts the products of a goal's matrix that meet every
	// criterion that applies to them.
	SourceMatrix = "matrix"
)

// The limits: a metric that must stay at or above its target, or at or below.
const (
	LimitAtLeast = "at_least"
	LimitAtMost  = "at_most"
)

// The counts of a CRM metric (StrategyCRMQuery.Count).
const (
	CountCreated             = "created"
	CountOpen                = "open"
	CountWon                 = "won"
	CountOpenWithoutNext     = "open_without_next_step"
	CountOutreachTouched     = "outreach_companies_touched"
	CountDistinctPartnerOpen = "distinct_partner_with_open"
)

var strategyCounts = []string{CountCreated, CountOpen, CountWon, CountOpenWithoutNext, CountOutreachTouched, CountDistinctPartnerOpen}

// StageProposal is the stage of StrategyCRMQuery.Stage: the deals that
// reached one of the plan's proposal stages.
const StageProposal = "proposal"

// The kinds of a product's readiness.
const (
	ReadinessSale = "sale"
	ReadinessMVP  = "mvp"
)

// MilestoneOngoing is the due date of a milestone that holds all year.
const MilestoneOngoing = "ongoing"

// StrategyPlan is a year's plan.
type StrategyPlan struct {
	Year   int    `yaml:"year" json:"year"`
	Starts string `yaml:"starts" json:"starts"`
	Ends   string `yaml:"ends" json:"ends"`
	// Quarters are the plan's quarters by name with their last days.
	Quarters map[string]string `yaml:"quarters" json:"quarters"`
	CRMRules StrategyCRMRules  `yaml:"crm_rules,omitempty" json:"crm_rules"`
	// GoalGroups are the blocks the goals stand in, in the order the
	// dashboard shows them (money first, say, engineering after); a goal
	// names its block by Group.
	GoalGroups []StrategyGoalGroup `yaml:"goal_groups,omitempty" json:"goal_groups,omitempty"`
	Goals      []StrategyGoal      `yaml:"goals" json:"goals"`
	Directions []StrategyDirection `yaml:"directions,omitempty" json:"directions"`
	Marketing  *StrategyMarketing  `yaml:"marketing,omitempty" json:"marketing,omitempty"`
	Resources  *StrategyResources  `yaml:"resources,omitempty" json:"resources,omitempty"`
	LeadMap    *StrategyLeadMap    `yaml:"lead_map,omitempty" json:"lead_map,omitempty"`
}

// StrategyGoalGroup is a block of goals.
type StrategyGoalGroup struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title" json:"title"`
	Note  string `yaml:"note,omitempty" json:"note,omitempty"`
}

// StrategyCRMRules map deals to directions, and say which stages are a
// proposal and how deals are bucketed by size.
type StrategyCRMRules struct {
	// Rules are the directions' rules by id, in the file's order.
	Rules          []StrategyDealRule   `json:"rules"`
	ProposalStages []string             `json:"proposal_stages"`
	SizeBuckets    []StrategySizeBucket `json:"size_buckets"`
}

// StrategyDealRule selects deals by type and source: a deal matches when its
// type is among DealTypes (any when empty) and its source among Sources (any
// when empty), or when it matches any rule of Any.
type StrategyDealRule struct {
	ID        string             `yaml:"-" json:"id,omitempty"`
	DealTypes []string           `yaml:"deal_types,omitempty" json:"deal_types,omitempty"`
	Sources   []string           `yaml:"sources,omitempty" json:"sources,omitempty"`
	Any       []StrategyDealRule `yaml:"any,omitempty" json:"any,omitempty"`
}

// StrategySizeBucket is a size of deal: from Min (report currency) up to the
// next larger bucket.
type StrategySizeBucket struct {
	ID  string  `yaml:"id" json:"id"`
	Min float64 `yaml:"min" json:"min"`
}

// UnmarshalYAML reads the rules: every key is a direction's rule except
// proposal_stages and size_buckets.
func (r *StrategyCRMRules) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: crm_rules is a mapping of rules", n.Line)
	}
	*r = StrategyCRMRules{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i].Value, n.Content[i+1]
		switch k {
		case "proposal_stages":
			if err := strictNode(v, &r.ProposalStages); err != nil {
				return err
			}
		case "size_buckets":
			if err := strictNode(v, &r.SizeBuckets); err != nil {
				return err
			}
		default:
			var rule StrategyDealRule
			if err := strictNode(v, &rule); err != nil {
				return err
			}
			rule.ID = k
			r.Rules = append(r.Rules, rule)
		}
	}
	return nil
}

// MarshalYAML writes the rules back as the file has them.
func (r StrategyCRMRules) MarshalYAML() (any, error) {
	n := &yaml.Node{Kind: yaml.MappingNode}
	add := func(k string, v any) error {
		var val yaml.Node
		if err := val.Encode(v); err != nil {
			return err
		}
		n.Content = append(n.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: k}, &val)
		return nil
	}
	for _, x := range r.Rules {
		if err := add(x.ID, x); err != nil {
			return nil, err
		}
	}
	if len(r.ProposalStages) > 0 {
		if err := add("proposal_stages", r.ProposalStages); err != nil {
			return nil, err
		}
	}
	if len(r.SizeBuckets) > 0 {
		if err := add("size_buckets", r.SizeBuckets); err != nil {
			return nil, err
		}
	}
	return n, nil
}

// Rule finds a direction's rule.
func (r StrategyCRMRules) Rule(id string) (StrategyDealRule, bool) {
	for _, x := range r.Rules {
		if x.ID == id {
			return x, true
		}
	}
	return StrategyDealRule{}, false
}

// strictNode decodes a node refusing keys the target does not have.
func strictNode(n *yaml.Node, v any) error {
	raw, err := yaml.Marshal(n)
	if err != nil {
		return err
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("line %d: %s", n.Line, strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return nil
}

// StrategyGoal is one of the year's goals, measured by its metric. A goal
// may instead be a matrix: criteria that each of its products meets or not
// (each cell a milestone, <goal>.<product>.<criterion>), its metric then
// counting the products that meet all criteria applying to them.
type StrategyGoal struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title" json:"title"`
	Owner string `yaml:"owner,omitempty" json:"owner,omitempty"`
	Why   string `yaml:"why,omitempty" json:"why,omitempty"`
	// Group is the id of the block of goal_groups the goal stands in.
	Group  string           `yaml:"group,omitempty" json:"group,omitempty"`
	Metric StrategyMetric   `yaml:"metric" json:"metric"`
	Bridge []StrategyBridge `yaml:"bridge,omitempty" json:"bridge,omitempty"`
	// Criteria and Products make the goal's matrix.
	Criteria []StrategyCriterion   `yaml:"criteria,omitempty" json:"criteria,omitempty"`
	Products []StrategyGoalProduct `yaml:"products,omitempty" json:"products,omitempty"`
	// Metrics are the goal's own metrics besides its main one.
	Metrics []StrategyMetric `yaml:"metrics,omitempty" json:"metrics,omitempty"`
}

// StrategyCriterion is a column of a goal's matrix.
type StrategyCriterion struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title" json:"title"`
}

// StrategyGoalProduct is a row of a goal's matrix: a product by its id
// (a direction's product, whose title it takes, or one titled here), the
// day it is due, and the criteria that do not apply to it.
type StrategyGoalProduct struct {
	ID       string   `yaml:"id" json:"id"`
	Title    string   `yaml:"title,omitempty" json:"title,omitempty"`
	By       string   `yaml:"by" json:"by"`
	Optional []string `yaml:"optional,omitempty" json:"optional,omitempty"`
}

// MatrixCellID is the milestone id of a cell of a goal's matrix.
func MatrixCellID(goal, product, criterion string) string {
	return goal + "." + product + "." + criterion
}

// ProductTitles maps the ids of the directions' products to their titles.
func (p StrategyPlan) ProductTitles() map[string]string {
	out := map[string]string{}
	for _, d := range p.Directions {
		for _, x := range d.Products {
			out[x.ID] = x.Title
		}
	}
	return out
}

// MatrixTitle is a matrix product's title: its own, else the direction's
// product's, else its id.
func (p StrategyPlan) MatrixTitle(x StrategyGoalProduct) string {
	if x.Title != "" {
		return x.Title
	}
	if t := p.ProductTitles()[x.ID]; t != "" {
		return t
	}
	return x.ID
}

// StrategyBridge is a step of a goal's bridge from where the year starts to
// its target: the start has a Value, a loss a Limit (negative, the most it
// may lose), a gain a Target. Its fact is the manual metric <goal>.<id>.
type StrategyBridge struct {
	ID     string   `yaml:"id" json:"id"`
	Title  string   `yaml:"title" json:"title"`
	Value  *float64 `yaml:"value,omitempty" json:"value,omitempty"`
	Limit  *float64 `yaml:"limit,omitempty" json:"limit,omitempty"`
	Target *float64 `yaml:"target,omitempty" json:"target,omitempty"`
}

// Planned is the step's planned amount: its value, limit or target.
func (b StrategyBridge) Planned() float64 {
	switch {
	case b.Value != nil:
		return *b.Value
	case b.Limit != nil:
		return *b.Limit
	case b.Target != nil:
		return *b.Target
	}
	return 0
}

// BridgeMetricID is the id of a bridge step's manual metric.
func BridgeMetricID(goal, step string) string { return goal + "." + step }

// StrategyMetric is a number the plan tracks.
type StrategyMetric struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	Group string `yaml:"group,omitempty" json:"group,omitempty"`
	// Unit is usd, percent (a fraction: 0.9 is 90%) or count; empty is count.
	Unit string `yaml:"unit,omitempty" json:"unit,omitempty"`
	// Per is "month" for a metric counted anew each month; empty counts
	// from the start of the year (or is a state, for manual metrics).
	Per string `yaml:"per,omitempty" json:"per,omitempty"`
	// Source is crm (counted from the deals by CRM) or manual (entered in
	// the month's facts); empty is manual.
	Source string            `yaml:"source,omitempty" json:"source,omitempty"`
	CRM    *StrategyCRMQuery `yaml:"crm,omitempty" json:"crm,omitempty"`
	// Matrix is the goal whose matrix a metric with source: matrix counts.
	Matrix       string   `yaml:"matrix,omitempty" json:"matrix,omitempty"`
	Limit        string   `yaml:"limit,omitempty" json:"limit,omitempty"`
	Baseline     *float64 `yaml:"baseline,omitempty" json:"baseline,omitempty"`
	BaselineNote string   `yaml:"baseline_note,omitempty" json:"baseline_note,omitempty"`
	Target       *float64 `yaml:"target,omitempty" json:"target,omitempty"`
	// Plan is the value due at the end of each quarter, by quarter name.
	Plan     map[string]float64 `yaml:"plan,omitempty" json:"plan,omitempty"`
	PlanNote string             `yaml:"plan_note,omitempty" json:"plan_note,omitempty"`
}

// Manual reports a metric entered by hand.
func (m StrategyMetric) Manual() bool { return m.Source != SourceCRM && m.Source != SourceMatrix }

// StrategyCRMQuery is how a CRM metric is counted: the deals of a rule (or
// of several, or every sales deal without one), the count, a stage and a
// smallest amount.
type StrategyCRMQuery struct {
	Rule      string   `yaml:"rule,omitempty" json:"rule,omitempty"`
	Rules     []string `yaml:"rules,omitempty" json:"rules,omitempty"`
	Count     string   `yaml:"count,omitempty" json:"count,omitempty"`
	Stage     string   `yaml:"stage,omitempty" json:"stage,omitempty"`
	MinAmount *float64 `yaml:"min_amount,omitempty" json:"min_amount,omitempty"`
}

// RuleIDs are the rules the query reads.
func (q StrategyCRMQuery) RuleIDs() []string {
	if q.Rule != "" {
		return append([]string{q.Rule}, q.Rules...)
	}
	return q.Rules
}

// StrategyMilestone is a condition that is met or not, by a day.
type StrategyMilestone struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title" json:"title"`
	// By is the due day, YYYY-MM-DD, or "ongoing".
	By string `yaml:"by" json:"by"`
}

// StrategyProduct is a product whose readiness the plan tracks.
type StrategyProduct struct {
	ID    string `yaml:"id" json:"id"`
	Title string `yaml:"title" json:"title"`
	// Kind is the readiness asked of it: sale or mvp (the keys of the
	// direction's readiness_criteria).
	Kind string `yaml:"kind" json:"kind"`
	By   string `yaml:"by" json:"by"`
}

// ReadinessMilestoneID is the milestone id of a product's criterion, n from 1.
func ReadinessMilestoneID(product string, n int) string { return fmt.Sprintf("%s.%d", product, n) }

// StrategyDirection is a direction of work under a goal.
type StrategyDirection struct {
	ID    string `yaml:"id" json:"id"`
	Goal  string `yaml:"goal" json:"goal"`
	Title string `yaml:"title" json:"title"`
	Owner string `yaml:"owner,omitempty" json:"owner,omitempty"`
	// Note is a plain note shown under the direction's title.
	Note string `yaml:"note,omitempty" json:"note,omitempty"`
	// Candidates are the accounts the direction works with, as words.
	Candidates []string            `yaml:"candidates,omitempty" json:"candidates,omitempty"`
	Metrics    []StrategyMetric    `yaml:"metrics,omitempty" json:"metrics,omitempty"`
	Milestones []StrategyMilestone `yaml:"milestones,omitempty" json:"milestones,omitempty"`
	// ReadinessCriteria are the conditions of each kind of readiness.
	ReadinessCriteria map[string][]string `yaml:"readiness_criteria,omitempty" json:"readiness_criteria,omitempty"`
	Products          []StrategyProduct   `yaml:"products,omitempty" json:"products,omitempty"`
}

// StrategyMarketing are the marketing metrics, entered once a month.
type StrategyMarketing struct {
	Owner string `yaml:"owner,omitempty" json:"owner,omitempty"`
	// Goal is the goal marketing feeds, which the dashboard shows it under.
	Goal       string              `yaml:"goal,omitempty" json:"goal,omitempty"`
	SourceDoc  string              `yaml:"source_doc,omitempty" json:"source_doc,omitempty"`
	Metrics    []StrategyMetric    `yaml:"metrics,omitempty" json:"metrics"`
	Milestones []StrategyMilestone `yaml:"milestones,omitempty" json:"milestones"`
}

// StrategyResources are the hiring plan and the milestones of the company's
// own running (finance, duty).
type StrategyResources struct {
	Owner string `yaml:"owner,omitempty" json:"owner,omitempty"`
	// Group is the block of goals the resources are the means for.
	Group      string              `yaml:"group,omitempty" json:"group,omitempty"`
	Hiring     []StrategyHire      `yaml:"hiring,omitempty" json:"hiring"`
	Milestones []StrategyMilestone `yaml:"milestones,omitempty" json:"milestones"`
}

// StrategyHire is a role to hire: one person by a day (By, a milestone), or
// a number of people as the company grows (Target, a manual count). Trigger
// says when, in words; ARRStep, NewARRStep and ARRAt say it in numbers
// against the first goal's metric, when the plan gives them.
type StrategyHire struct {
	ID      string   `yaml:"id" json:"id"`
	Title   string   `yaml:"title" json:"title"`
	By      string   `yaml:"by,omitempty" json:"by,omitempty"`
	Target  *float64 `yaml:"target,omitempty" json:"target,omitempty"`
	Trigger string   `yaml:"trigger,omitempty" json:"trigger,omitempty"`
	// ARRStep: one person for every ARRStep of ARR.
	ARRStep float64 `yaml:"arr_step,omitempty" json:"arr_step,omitempty"`
	// NewARRStep: one person for every NewARRStep of ARR gained this year.
	NewARRStep float64 `yaml:"new_arr_step,omitempty" json:"new_arr_step,omitempty"`
	// ARRAt: the n-th person once ARR reaches ARRAt[n-1].
	ARRAt []float64 `yaml:"arr_at,omitempty" json:"arr_at,omitempty"`
}

// StrategyProblem is one thing wrong with a plan or a month's facts: where
// (a path such as "directions[2].metrics[0].crm.rule", and the line when
// known) and what, in words.
type StrategyProblem struct {
	Path   string `json:"path"`
	Line   int    `json:"line,omitempty"`
	Detail string `json:"detail"`
}

// StrategyInvalid is a refused plan or facts file with every problem found.
type StrategyInvalid struct {
	What     string
	Problems []StrategyProblem
}

func (e *StrategyInvalid) Error() string {
	if len(e.Problems) == 1 {
		return e.What + ": " + e.Problems[0].Detail
	}
	return fmt.Sprintf("%s: %d problems, the first: %s", e.What, len(e.Problems), e.Problems[0].Detail)
}

// AsStrategyInvalid unwraps a refused plan or facts file.
func AsStrategyInvalid(err error) (*StrategyInvalid, bool) {
	var e *StrategyInvalid
	ok := errors.As(err, &e)
	return e, ok
}

var lineOf = regexp.MustCompile(`line (\d+)`)

// ParseStrategyPlan reads a plan and validates it.
func ParseStrategyPlan(raw []byte) (StrategyPlan, error) {
	var p StrategyPlan
	if len(bytes.TrimSpace(raw)) == 0 {
		return p, &StrategyInvalid{What: "the plan", Problems: []StrategyProblem{{Detail: "The plan is empty."}}}
	}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil {
		return p, &StrategyInvalid{What: "the plan", Problems: yamlProblems(err)}
	}
	if probs := p.Validate(); len(probs) > 0 {
		var root yaml.Node
		if yaml.Unmarshal(raw, &root) == nil {
			for i := range probs {
				if probs[i].Line == 0 {
					probs[i].Line = lineAt(&root, probs[i].Path)
				}
			}
		}
		return p, &StrategyInvalid{What: "the plan", Problems: probs}
	}
	return p, nil
}

var pathStep = regexp.MustCompile(`^([^\[\]]*)((?:\[\d+\])*)$`)
var pathIndex = regexp.MustCompile(`\[(\d+)\]`)

// lineAt is the line of the file a problem's path points at, such as
// "directions[2].metrics[0].crm.rule": the line of the deepest part of
// the path the file has; 0 when it has none.
func lineAt(root *yaml.Node, path string) int {
	n := root
	if n.Kind == yaml.DocumentNode && len(n.Content) > 0 {
		n = n.Content[0]
	}
	line := 0
	for _, step := range strings.Split(path, ".") {
		g := pathStep.FindStringSubmatch(step)
		if g == nil {
			return line
		}
		if g[1] != "" {
			key, val := mapEntry(n, g[1])
			if key == nil {
				return line
			}
			line, n = key.Line, val
		}
		for _, ix := range pathIndex.FindAllStringSubmatch(g[2], -1) {
			var i int
			_, _ = fmt.Sscanf(ix[1], "%d", &i)
			if n.Kind != yaml.SequenceNode || i >= len(n.Content) {
				return line
			}
			n = n.Content[i]
			line = n.Line
		}
	}
	return line
}

// mapEntry finds a key of a mapping node and its value.
func mapEntry(n *yaml.Node, key string) (*yaml.Node, *yaml.Node) {
	if n == nil || n.Kind != yaml.MappingNode {
		return nil, nil
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == key {
			return n.Content[i], n.Content[i+1]
		}
	}
	return nil, nil
}

// yamlProblems turns a decoding error into problems, one per line it names.
func yamlProblems(err error) []StrategyProblem {
	var te *yaml.TypeError
	msgs := []string{strings.TrimPrefix(err.Error(), "yaml: ")}
	if errors.As(err, &te) {
		msgs = te.Errors
	}
	out := make([]StrategyProblem, 0, len(msgs))
	for _, m := range msgs {
		p := StrategyProblem{Detail: "The YAML does not read: " + m + "."}
		if g := lineOf.FindStringSubmatch(m); g != nil {
			_, _ = fmt.Sscanf(g[1], "%d", &p.Line)
		}
		out = append(out, p)
	}
	return out
}

var strategyID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// planCheck collects a plan's problems.
type planCheck struct {
	probs []StrategyProblem
	ids   map[string]string // metric and milestone ids → where first seen
}

func (c *planCheck) add(path, format string, a ...any) {
	c.probs = append(c.probs, StrategyProblem{Path: path, Detail: fmt.Sprintf(format, a...)})
}

// id checks an id of a metric or a milestone: well formed and used once.
func (c *planCheck) id(path, id string) {
	switch {
	case id == "":
		c.add(path, "Give it an id.")
	case !strategyID.MatchString(id):
		c.add(path, "The id %q may hold only small Latin letters, digits, “-” and “_”.", id)
	case c.ids[id] != "":
		c.add(path, "The id %q is used already at %s.", id, c.ids[id])
	default:
		c.ids[id] = path
	}
}

// derived registers an id the plan makes of others (a bridge step's
// metric, a product's criterion), which holds a dot no own id may hold.
func (c *planCheck) derived(path, id string) {
	if c.ids[id] != "" {
		c.add(path, "The id %q is used already at %s.", id, c.ids[id])
		return
	}
	c.ids[id] = path
}

func (c *planCheck) day(path, s string, ongoing bool) (time.Time, bool) {
	if ongoing && s == MilestoneOngoing {
		return time.Time{}, true
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		if ongoing {
			c.add(path, "Write the day as YYYY-MM-DD, or “ongoing”.")
		} else {
			c.add(path, "Write the day as YYYY-MM-DD.")
		}
		return t, false
	}
	return t, true
}

// Validate lists what is wrong with the plan; nil when nothing is.
func (p StrategyPlan) Validate() []StrategyProblem {
	c := &planCheck{ids: map[string]string{}}
	if p.Year < 2000 || p.Year > 2200 {
		c.add("year", "Give the plan's year, such as 2027.")
	}
	starts, okS := c.day("starts", p.Starts, false)
	ends, okE := c.day("ends", p.Ends, false)
	if okS && okE && !ends.After(starts) {
		c.add("ends", "The year ends after it starts.")
	}
	if len(p.Quarters) == 0 {
		c.add("quarters", "Name the quarters with their last days, such as Q1: 2027-04-30.")
	}
	for _, q := range sortedKeys(p.Quarters) {
		t, ok := c.day("quarters."+q, p.Quarters[q], false)
		if ok && okS && okE && (t.Before(starts) || t.After(ends)) {
			c.add("quarters."+q, "The quarter ends inside the plan's year.")
		}
	}
	rules := c.crmRules(p)
	groups := c.goalGroups(p)
	goals := c.goals(p, rules)
	for i, g := range p.Goals {
		if g.Group != "" && !groups[g.Group] {
			c.add(fmt.Sprintf("goals[%d].group", i), "goal_groups has no block %q.", g.Group)
		}
	}
	c.directions(p, rules, goals)
	c.rest(p, rules)
	if m := p.Marketing; m != nil && m.Goal != "" && !goals[m.Goal] {
		c.add("marketing.goal", "Marketing feeds a goal of the plan; there is no goal %q.", m.Goal)
	}
	if r := p.Resources; r != nil && r.Group != "" && !groups[r.Group] {
		c.add("resources.group", "goal_groups has no block %q.", r.Group)
	}
	c.leadMap(p.LeadMap)
	return c.probs
}

// goalGroups checks the blocks of goals; the answer is their ids.
func (c *planCheck) goalGroups(p StrategyPlan) map[string]bool {
	out := map[string]bool{}
	for i, g := range p.GoalGroups {
		path := fmt.Sprintf("goal_groups[%d]", i)
		if !strategyID.MatchString(g.ID) {
			c.add(path+".id", "Give the block an id of small Latin letters, digits, “-” and “_”.")
		} else if out[g.ID] {
			c.add(path+".id", "The block %q is listed twice.", g.ID)
		}
		out[g.ID] = true
		if strings.TrimSpace(g.Title) == "" {
			c.add(path+".title", "Give the block a title.")
		}
	}
	return out
}

// crmRules checks the rules and the sizes; the answer is the rules' names.
func (c *planCheck) crmRules(p StrategyPlan) map[string]bool {
	rules := map[string]bool{}
	for i, r := range p.CRMRules.Rules {
		path := "crm_rules." + r.ID
		if !strategyID.MatchString(r.ID) {
			c.add(path, "The rule's name %q may hold only small Latin letters, digits, “-” and “_”.", r.ID)
		}
		if rules[r.ID] {
			c.add(path, "The rule %q is defined twice.", r.ID)
		}
		rules[r.ID] = true
		c.rule(path, p.CRMRules.Rules[i])
	}
	for i, b := range p.CRMRules.SizeBuckets {
		path := fmt.Sprintf("crm_rules.size_buckets[%d]", i)
		if b.ID == "" {
			c.add(path, "Give the size an id.")
		}
		if b.Min < 0 {
			c.add(path, "The smallest amount of a size cannot be negative.")
		}
	}
	return rules
}

// goals checks the goals; the answer is their ids.
func (c *planCheck) goals(p StrategyPlan, rules map[string]bool) map[string]bool {
	if len(p.Goals) == 0 {
		c.add("goals", "The plan needs at least one goal.")
	}
	goals := map[string]bool{}
	for i, g := range p.Goals {
		path := fmt.Sprintf("goals[%d]", i)
		if g.ID == "" || !strategyID.MatchString(g.ID) {
			c.add(path+".id", "Give the goal an id of small Latin letters, digits, “-” and “_”.")
		}
		if goals[g.ID] {
			c.add(path+".id", "The goal %q is defined twice.", g.ID)
		}
		goals[g.ID] = true
		if strings.TrimSpace(g.Title) == "" {
			c.add(path+".title", "Give the goal a title.")
		}
		c.metric(path+".metric", g.Metric, p, rules, true)
		for j, m := range g.Metrics {
			c.metric(fmt.Sprintf("%s.metrics[%d]", path, j), m, p, rules, false)
		}
		c.matrix(path, g, p)
		c.bridge(path, g)
	}
	return goals
}

// bridge checks a goal's bridge.
func (c *planCheck) bridge(path string, g StrategyGoal) {
	for j, b := range g.Bridge {
		bp := fmt.Sprintf("%s.bridge[%d]", path, j)
		n := 0
		for _, v := range []*float64{b.Value, b.Limit, b.Target} {
			if v != nil {
				n++
			}
		}
		if n != 1 {
			c.add(bp, "A step of the bridge has exactly one of value (the start), limit (a loss) and target (a gain).")
		}
		if b.ID == "" {
			c.add(bp+".id", "Give the step an id.")
		} else if b.Value == nil {
			c.derived(bp+".id", BridgeMetricID(g.ID, b.ID))
		}
	}
}

// directions checks the directions.
func (c *planCheck) directions(p StrategyPlan, rules, goals map[string]bool) {
	dirs := map[string]bool{}
	for i, d := range p.Directions {
		path := fmt.Sprintf("directions[%d]", i)
		if d.ID == "" || !strategyID.MatchString(d.ID) {
			c.add(path+".id", "Give the direction an id of small Latin letters, digits, “-” and “_”.")
		}
		if dirs[d.ID] {
			c.add(path+".id", "The direction %q is defined twice.", d.ID)
		}
		dirs[d.ID] = true
		if !goals[d.Goal] {
			c.add(path+".goal", "The direction belongs to a goal of the plan; there is no goal %q.", d.Goal)
		}
		if strings.TrimSpace(d.Title) == "" {
			c.add(path+".title", "Give the direction a title.")
		}
		for j, m := range d.Metrics {
			c.metric(fmt.Sprintf("%s.metrics[%d]", path, j), m, p, rules, false)
		}
		c.milestones(path+".milestones", d.Milestones)
		c.readiness(path, d)
	}
}

// readiness checks a direction's products and their kinds of readiness.
func (c *planCheck) readiness(path string, d StrategyDirection) {
	for kind := range d.ReadinessCriteria {
		if kind == "" {
			c.add(path+".readiness_criteria", "Name each kind of readiness.")
		}
	}
	for j, x := range d.Products {
		pp := fmt.Sprintf("%s.products[%d]", path, j)
		if strings.TrimSpace(x.Title) == "" {
			c.add(pp+".title", "Give the product a title.")
		}
		crit, ok := d.ReadinessCriteria[x.Kind]
		if !ok {
			c.add(pp+".kind", "The direction's readiness_criteria have no kind %q.", x.Kind)
		}
		c.day(pp+".by", x.By, true)
		if x.ID == "" {
			c.add(pp+".id", "Give the product an id.")
			continue
		}
		c.id(pp+".id", x.ID)
		for n := range crit {
			c.derived(pp+".id", ReadinessMilestoneID(x.ID, n+1))
		}
	}
}

// rest checks marketing and resources.
func (c *planCheck) rest(p StrategyPlan, rules map[string]bool) {
	if m := p.Marketing; m != nil {
		for i, x := range m.Metrics {
			c.metric(fmt.Sprintf("marketing.metrics[%d]", i), x, p, rules, false)
		}
		c.milestones("marketing.milestones", m.Milestones)
	}
	if r := p.Resources; r != nil {
		for i, h := range r.Hiring {
			path := fmt.Sprintf("resources.hiring[%d]", i)
			c.id(path+".id", h.ID)
			if strings.TrimSpace(h.Title) == "" {
				c.add(path+".title", "Give the role a title.")
			}
			if (h.By == "") == (h.Target == nil) {
				c.add(path, "A role has either by (one person by a day) or target (how many people).")
			}
			if h.By != "" {
				c.day(path+".by", h.By, true)
			}
			if h.ARRStep < 0 || h.NewARRStep < 0 {
				c.add(path, "A step of ARR cannot be negative.")
			}
		}
		c.milestones("resources.milestones", r.Milestones)
	}
}

// matrix checks a goal's criteria and products.
func (c *planCheck) matrix(path string, g StrategyGoal, p StrategyPlan) {
	if len(g.Criteria) == 0 && len(g.Products) == 0 {
		return
	}
	if len(g.Criteria) == 0 || len(g.Products) == 0 {
		c.add(path, "A goal's matrix needs both criteria and products.")
	}
	crit := map[string]bool{}
	for i, x := range g.Criteria {
		cp := fmt.Sprintf("%s.criteria[%d]", path, i)
		if !strategyID.MatchString(x.ID) {
			c.add(cp+".id", "Give the criterion an id of small Latin letters, digits, “-” and “_”.")
		}
		if crit[x.ID] {
			c.add(cp+".id", "The criterion %q is listed twice.", x.ID)
		}
		crit[x.ID] = true
		if strings.TrimSpace(x.Title) == "" {
			c.add(cp+".title", "Give the criterion a title.")
		}
	}
	titles := p.ProductTitles()
	seen := map[string]bool{}
	for i, x := range g.Products {
		pp := fmt.Sprintf("%s.products[%d]", path, i)
		if !strategyID.MatchString(x.ID) {
			c.add(pp+".id", "Give the product an id of small Latin letters, digits, “-” and “_”.")
			continue
		}
		if seen[x.ID] {
			c.add(pp+".id", "The product %q is listed twice.", x.ID)
		}
		seen[x.ID] = true
		if x.Title == "" && titles[x.ID] == "" {
			c.add(pp+".id", "No direction has a product %q; give it a title here or use a product's id.", x.ID)
		}
		c.day(pp+".by", x.By, true)
		for _, o := range x.Optional {
			if !crit[o] {
				c.add(pp+".optional", "The goal has no criterion %q.", o)
			}
		}
		for _, k := range g.Criteria {
			if !contains(x.Optional, k.ID) {
				c.derived(pp+".id", MatrixCellID(g.ID, x.ID, k.ID))
			}
		}
	}
}

func (c *planCheck) rule(path string, r StrategyDealRule) {
	if len(r.DealTypes) == 0 && len(r.Sources) == 0 && len(r.Any) == 0 {
		c.add(path, "A rule names deal_types, sources, or any: a list of such rules.")
	}
	if len(r.Any) > 0 && (len(r.DealTypes) > 0 || len(r.Sources) > 0) {
		c.add(path, "A rule with any holds only the list of rules.")
	}
	for i, x := range r.Any {
		c.rule(fmt.Sprintf("%s.any[%d]", path, i), x)
	}
}

func (c *planCheck) milestones(path string, ms []StrategyMilestone) {
	for i, m := range ms {
		mp := fmt.Sprintf("%s[%d]", path, i)
		c.id(mp+".id", m.ID)
		if strings.TrimSpace(m.Title) == "" {
			c.add(mp+".title", "Give the milestone a title.")
		}
		c.day(mp+".by", m.By, true)
	}
}

func (c *planCheck) metric(path string, m StrategyMetric, p StrategyPlan, rules map[string]bool, goal bool) {
	c.id(path+".id", m.ID)
	if !goal && strings.TrimSpace(m.Title) == "" {
		c.add(path+".title", "Give the metric a title.")
	}
	switch m.Unit {
	case "", UnitUSD, UnitPercent, UnitCount, UnitDays:
	default:
		c.add(path+".unit", "The unit is usd, percent, count or days, not %q.", m.Unit)
	}
	switch m.Per {
	case "", "month":
	default:
		c.add(path+".per", "per is “month” or left out, not %q.", m.Per)
	}
	switch m.Limit {
	case "", LimitAtLeast, LimitAtMost:
	default:
		c.add(path+".limit", "limit is at_least or at_most, not %q.", m.Limit)
	}
	for q, v := range m.Plan {
		if _, ok := p.Quarters[q]; !ok {
			c.add(path+".plan."+q, "The plan has no quarter %q.", q)
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			c.add(path+".plan."+q, "The planned value is not a number.")
		}
	}
	if m.Source != SourceMatrix && m.Matrix != "" {
		c.add(path+".matrix", "Only a metric with source: matrix names a matrix.")
	}
	switch m.Source {
	case SourceMatrix:
		ok := false
		for _, g := range p.Goals {
			ok = ok || g.ID == m.Matrix && len(g.Criteria) > 0
		}
		if !ok {
			c.add(path+".matrix", "A metric with source: matrix names a goal with criteria and products; there is none %q.", m.Matrix)
		}
	case "", SourceManual:
		if m.CRM != nil {
			c.add(path+".crm", "Only a metric with source: crm has a crm rule.")
		}
	case SourceCRM:
		if m.CRM == nil {
			c.add(path+".crm", "A metric with source: crm says how it is counted: crm: {rule, count or stage}.")
			return
		}
		q := *m.CRM
		for _, r := range q.RuleIDs() {
			if !rules[r] {
				c.add(path+".crm", "crm_rules has no rule %q.", r)
			}
		}
		if q.Count != "" && q.Stage != "" {
			c.add(path+".crm", "Count deals by count or by stage, not both.")
		}
		if q.Count == "" && q.Stage == "" {
			c.add(path+".crm", "Say what to count: count (%s) or stage: proposal.", strings.Join(strategyCounts, ", "))
		}
		if q.Count != "" && !contains(strategyCounts, q.Count) {
			c.add(path+".crm.count", "The count is one of %s, not %q.", strings.Join(strategyCounts, ", "), q.Count)
		}
		if q.Stage != "" && q.Stage != StageProposal {
			c.add(path+".crm.stage", "The stage is “proposal”, not %q.", q.Stage)
		}
		if q.Stage == StageProposal && len(p.CRMRules.ProposalStages) == 0 {
			c.add(path+".crm.stage", "List the stages that count as a proposal in crm_rules.proposal_stages.")
		}
		if (q.Count == CountOutreachTouched) && len(q.RuleIDs()) > 0 {
			c.add(path+".crm", "Outreach touches are counted by company, without a rule of deals.")
		}
	default:
		c.add(path+".source", "The source is crm, manual or matrix, not %q.", m.Source)
	}
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// QuarterOrder lists the quarters by their last day.
func (p StrategyPlan) QuarterOrder() []string {
	out := sortedKeys(p.Quarters)
	sort.SliceStable(out, func(i, j int) bool { return p.Quarters[out[i]] < p.Quarters[out[j]] })
	return out
}

// Months lists the months of the plan's year, YYYY-MM.
func (p StrategyPlan) Months() []string {
	s, ok1 := Day(p.Starts)
	e, ok2 := Day(p.Ends)
	if !ok1 || !ok2 {
		return nil
	}
	var out []string
	for t := time.Date(s.Year(), s.Month(), 1, 0, 0, 0, 0, time.UTC); !t.After(e); t = t.AddDate(0, 1, 0) {
		out = append(out, t.Format("2006-01"))
	}
	return out
}

// StrategyMetricRef is a metric of the plan with where it stands.
type StrategyMetricRef struct {
	Metric StrategyMetric
	// Section is goal, direction, bridge, marketing or hiring; Of the id of
	// the goal or direction.
	Section, Of string
}

// ManualMetrics are the metrics a month's facts may hold, by id: the manual
// metrics of the goals, the directions and marketing, a goal's bridge
// steps, and the hiring by count (how many are hired).
func (p StrategyPlan) ManualMetrics() map[string]StrategyMetricRef {
	out := map[string]StrategyMetricRef{}
	for _, g := range p.Goals {
		if g.Metric.Manual() {
			m := g.Metric
			if m.Title == "" {
				m.Title = g.Title
			}
			out[m.ID] = StrategyMetricRef{Metric: m, Section: "goal", Of: g.ID}
		}
		for _, m := range g.Metrics {
			if m.Manual() {
				out[m.ID] = StrategyMetricRef{Metric: m, Section: "goal", Of: g.ID}
			}
		}
		for _, b := range g.Bridge {
			if b.Value != nil {
				continue
			}
			m := StrategyMetric{ID: BridgeMetricID(g.ID, b.ID), Title: b.Title, Unit: g.Metric.Unit, Target: b.Target}
			if b.Limit != nil {
				// A loss is negative and may not go below its limit.
				m.Target, m.Limit = b.Limit, LimitAtLeast
			}
			out[m.ID] = StrategyMetricRef{Metric: m, Section: "bridge", Of: g.ID}
		}
	}
	for _, d := range p.Directions {
		for _, m := range d.Metrics {
			if m.Manual() {
				out[m.ID] = StrategyMetricRef{Metric: m, Section: "direction", Of: d.ID}
			}
		}
	}
	if p.Marketing != nil {
		for _, m := range p.Marketing.Metrics {
			if m.Manual() {
				out[m.ID] = StrategyMetricRef{Metric: m, Section: "marketing"}
			}
		}
	}
	if p.Resources != nil {
		for _, h := range p.Resources.Hiring {
			if h.Target != nil {
				out[h.ID] = StrategyMetricRef{Metric: StrategyMetric{ID: h.ID, Title: h.Title, Unit: UnitCount, Target: h.Target}, Section: "hiring"}
			}
		}
	}
	return out
}

// StrategyMilestoneRef is a milestone of the plan with where it stands.
type StrategyMilestoneRef struct {
	Milestone StrategyMilestone
	// Section is direction, product, marketing, hiring or resources; Of the
	// direction's id, or the product's for a readiness criterion.
	Section, Of string
}

// AllMilestones are the milestones a month's facts may mark, by id: the
// directions', each criterion of each product (<product>.<n>), marketing's,
// the hiring of one person by a day, and the resources'.
func (p StrategyPlan) AllMilestones() map[string]StrategyMilestoneRef {
	out := map[string]StrategyMilestoneRef{}
	for _, g := range p.Goals {
		for _, x := range g.Products {
			for _, k := range g.Criteria {
				if contains(x.Optional, k.ID) {
					continue
				}
				id := MatrixCellID(g.ID, x.ID, k.ID)
				out[id] = StrategyMilestoneRef{Milestone: StrategyMilestone{ID: id, Title: p.MatrixTitle(x) + ": " + k.Title, By: x.By}, Section: "matrix", Of: g.ID}
			}
		}
	}
	for _, d := range p.Directions {
		for _, m := range d.Milestones {
			out[m.ID] = StrategyMilestoneRef{Milestone: m, Section: "direction", Of: d.ID}
		}
		for _, x := range d.Products {
			for n, crit := range d.ReadinessCriteria[x.Kind] {
				id := ReadinessMilestoneID(x.ID, n+1)
				out[id] = StrategyMilestoneRef{Milestone: StrategyMilestone{ID: id, Title: x.Title + ": " + crit, By: x.By}, Section: "product", Of: x.ID}
			}
		}
	}
	if p.Marketing != nil {
		for _, m := range p.Marketing.Milestones {
			out[m.ID] = StrategyMilestoneRef{Milestone: m, Section: "marketing"}
		}
	}
	if p.Resources != nil {
		for _, h := range p.Resources.Hiring {
			if h.By != "" {
				out[h.ID] = StrategyMilestoneRef{Milestone: StrategyMilestone{ID: h.ID, Title: h.Title, By: h.By}, Section: "hiring"}
			}
		}
		for _, m := range p.Resources.Milestones {
			out[m.ID] = StrategyMilestoneRef{Milestone: m, Section: "resources"}
		}
	}
	return out
}

// StrategyFacts are one month's facts: the manual metrics' values and the
// milestones' states as they stood at the month's end.
type StrategyFacts struct {
	Month      string                           `yaml:"month" json:"month"`
	Metrics    map[string]StrategyMetricFact    `yaml:"metrics,omitempty" json:"metrics"`
	Milestones map[string]StrategyMilestoneFact `yaml:"milestones,omitempty" json:"milestones"`
	UpdatedAt  string                           `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	UpdatedBy  string                           `yaml:"updated_by,omitempty" json:"updated_by,omitempty"`
}

// StrategyMetricFact is a metric's value for the month.
type StrategyMetricFact struct {
	Value float64 `yaml:"value" json:"value"`
	Note  string  `yaml:"note,omitempty" json:"note,omitempty"`
	By    string  `yaml:"by,omitempty" json:"by,omitempty"`
	At    string  `yaml:"at,omitempty" json:"at,omitempty"`
}

// StrategyMilestoneFact is a milestone's state: done or not, the day it was
// met, the link that proves it and a note.
type StrategyMilestoneFact struct {
	Done     bool   `yaml:"done" json:"done"`
	Date     string `yaml:"date,omitempty" json:"date,omitempty"`
	Evidence string `yaml:"evidence,omitempty" json:"evidence,omitempty"`
	Note     string `yaml:"note,omitempty" json:"note,omitempty"`
	By       string `yaml:"by,omitempty" json:"by,omitempty"`
	At       string `yaml:"at,omitempty" json:"at,omitempty"`
}

var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// ValidMonth reports a month written YYYY-MM.
func ValidMonth(s string) bool { return monthRe.MatchString(s) }

// ValidateFacts lists what is wrong with a month's facts against the plan:
// a month outside the year, an id the plan does not have or that is
// counted from the CRM, a value that is not a number, a day or a link that
// does not read.
func (p StrategyPlan) ValidateFacts(f StrategyFacts) []StrategyProblem {
	c := &planCheck{}
	if !ValidMonth(f.Month) {
		c.add("month", "Write the month as YYYY-MM.")
	} else if !contains(p.Months(), f.Month) {
		c.add("month", "The month %s is outside the plan's year (%s to %s).", f.Month, p.Starts, p.Ends)
	}
	manual := p.ManualMetrics()
	crm := map[string]bool{}
	p.eachMetric(func(_ string, m StrategyMetric) {
		if !m.Manual() {
			crm[m.ID] = true
		}
	})
	for _, id := range sortedKeys(f.Metrics) {
		v := f.Metrics[id]
		path := "metrics." + id
		ref, ok := manual[id]
		switch {
		case crm[id]:
			c.add(path, "The metric %q is counted from the CRM or a matrix; it takes no value by hand.", id)
			continue
		case !ok:
			c.add(path, "The plan has no metric %q.", id)
			continue
		}
		if math.IsNaN(v.Value) || math.IsInf(v.Value, 0) {
			c.add(path, "The value of %q is not a number.", id)
		}
		if ref.Metric.Unit == UnitPercent && (v.Value < -10 || v.Value > 10) {
			c.add(path, "The value of %q is a percentage written as a fraction: 0.9 is 90%%.", id)
		}
	}
	ms := p.AllMilestones()
	for _, id := range sortedKeys(f.Milestones) {
		m := f.Milestones[id]
		path := "milestones." + id
		if _, ok := ms[id]; !ok {
			c.add(path, "The plan has no milestone %q.", id)
			continue
		}
		if m.Date != "" {
			if _, err := time.Parse(time.DateOnly, m.Date); err != nil {
				c.add(path+".date", "Write the day %q was met as YYYY-MM-DD.", id)
			}
		}
		if m.Evidence != "" {
			u, err := url.Parse(m.Evidence)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
				c.add(path+".evidence", "The evidence of %q is a link starting with https://.", id)
			}
		}
		if len(m.Note) > 2000 {
			c.add(path+".note", "The note of %q is longer than 2000 characters.", id)
		}
	}
	for id, v := range f.Metrics {
		if len(v.Note) > 2000 {
			c.add("metrics."+id+".note", "The note of %q is longer than 2000 characters.", id)
		}
	}
	return c.probs
}

// eachMetric calls fn with every metric of the plan and the section it is in.
func (p StrategyPlan) eachMetric(fn func(section string, m StrategyMetric)) {
	for _, g := range p.Goals {
		fn("goal", g.Metric)
		for _, m := range g.Metrics {
			fn("goal", m)
		}
	}
	for _, d := range p.Directions {
		for _, m := range d.Metrics {
			fn("direction", m)
		}
	}
	if p.Marketing != nil {
		for _, m := range p.Marketing.Metrics {
			fn("marketing", m)
		}
	}
}

// ParseStrategyFacts reads a month's facts as stored.
func ParseStrategyFacts(raw []byte) (StrategyFacts, error) {
	var f StrategyFacts
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return f, err
	}
	return f, nil
}

// MarshalJSON keeps the facts' maps usable by clients.
func (f StrategyFacts) MarshalJSON() ([]byte, error) {
	type plain StrategyFacts
	if f.Metrics == nil {
		f.Metrics = map[string]StrategyMetricFact{}
	}
	if f.Milestones == nil {
		f.Milestones = map[string]StrategyMilestoneFact{}
	}
	return json.Marshal(plain(f))
}
