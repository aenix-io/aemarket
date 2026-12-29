package mcptools

import "github.com/aenix-io/aemarket/internal/service"

// The Strategy section: a year's plan, its text and its monthly facts, and
// the dashboard derived from them and the CRM. Only users with the strategy
// rights reach these tools; the writes need the right to write the
// strategy. REST decides both, as it does for the UI.
var restStrategyTools = []restTool{
	{
		Name: "strategy_dashboard", Hints: reads,
		Doc: "The company's annual strategy and how it goes. dashboard is what the Strategy section shows: the goals with their fact, the plan for the day and the target, the ARR bridge, every direction's metrics with status (on_plan, behind, ahead, no_fact, no_plan, not_started) and the deal ids behind the CRM numbers (open them with crm_deals ids), the milestones (done, open, overdue), the products' readiness, a goal's matrix of products and criteria (a cell marked optional does not apply), the funnel by direction and by deal size, marketing, hiring and what is behind. Manual facts carry the month they were entered for and their age in days. Percentages are fractions: 0.9 is 90%. The lead_map action is the lead map shown at the bottom of the dashboard. Link the user to /strategy.",
		By:  "what",
		Args: struct {
			Year  int    `json:"year,omitempty" jsonschema:"the plan's year, such as 2027; list gives the years"`
			At    string `json:"at,omitempty" jsonschema:"dashboard: the day it is as of, YYYY-MM-DD; empty for today"`
			Month string `json:"month,omitempty" jsonschema:"facts: the month, YYYY-MM; empty for the current one"`
			From  string `json:"from,omitempty" jsonschema:"lead_map: the first day deals were created, YYYY-MM-DD"`
			To    string `json:"to,omitempty" jsonschema:"lead_map: the last day deals were created, YYYY-MM-DD"`
			Unit  string `json:"unit,omitempty" jsonschema:"lead_map: deals (the default) or companies"`
			// The filters of the lead map; none is the value of a deal in no cohort or without a pipeline.
			Channels  []string `json:"channels,omitempty" jsonschema:"lead_map: the channel ids to keep"`
			Cohorts   []string `json:"cohorts,omitempty" jsonschema:"lead_map: the cohort ids to keep; none for deals in no cohort"`
			Regions   []string `json:"regions,omitempty" jsonschema:"lead_map: the cohorts' regions to keep; none for deals in no cohort"`
			Kinds     []string `json:"kinds,omitempty" jsonschema:"lead_map: the kinds of event to keep (conference, workshop); none for deals in no cohort"`
			Pipelines []string `json:"pipelines,omitempty" jsonschema:"lead_map: the pipeline ids to keep; none for leads without a pipeline"`
			Statuses  []string `json:"statuses,omitempty" jsonschema:"lead_map: the deal statuses to keep: lead, open, won, lost"`
			Levels    []string `json:"levels,omitempty" jsonschema:"lead_map: the highest levels reached to keep, numbers from 0"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /strategy", Doc: "the years that have a strategy, and the current one"},
			{Name: "dashboard", Route: "GET /strategy/{year}/dashboard", Query: []string{"at"}, Doc: "the dashboard of a year"},
			{Name: "lead_map", Route: "GET /strategy/{year}/leadmap", Query: []string{"from", "to", "unit", "channels", "cohorts", "regions", "kinds", "pipelines", "statuses", "levels"}, Doc: "where the deals come from and how far they get: every deal's channel, the event cohorts it falls into with the reasons, and the highest level of the plan's ladder it reached; counted by channel, cohort, month, region and kind of event (reach per level, entry and step conversions, won, open, lost, the open amount, the median days to the plan's time_to levels), the flow channel → cohort → level, deals per week by channel, the companies two cohorts share, the deals with no marked source, and the companies the outreach touched with the level their deals reached. unit companies counts companies at the best level of any of their deals. The filters apply to everything"},
			{Name: "facts", Route: "GET /strategy/{year}/facts", Query: []string{"month"}, Doc: "a month's facts with every manual metric and milestone the month may hold, their earlier values, and what is still missing before the month's retro"},
			{Name: "plan", Route: "GET /strategy/{year}/plan", Doc: "the plan file as stored (YAML), what it reads as, and its version"},
			{Name: "document", Route: "GET /strategy/{year}/document", Doc: "the strategy's text, Markdown"},
		},
	},
	{
		Name: "strategy_facts_save", Hints: writes,
		Doc: "Enter a month's facts of the strategy: the values of the manual metrics (by metric id; a percentage as a fraction, 0.9 for 90%) and the states of milestones (done, the day met, an evidence link, a note). Read strategy_dashboard facts first for the ids and what is missing. Only the ids given change unless replace is true; null removes a value. A metric counted from the CRM takes no value, and an id the plan does not have is refused. Each entry is stamped with the caller and the time.",
		Args: struct {
			Year  int    `json:"year" jsonschema:"the plan's year"`
			Month string `json:"month" jsonschema:"the month, YYYY-MM"`
			service.StrategyFactsInput
		}{},
		Ops: []op{{Route: "PATCH /strategy/{year}/facts/{month}", Body: "*"}},
	},
	{
		Name: "strategy_milestone_mark", Hints: writes,
		Doc: "Mark one milestone of the strategy (or a product's readiness criterion, id <product>.<n>, or a cell of a goal's matrix, id <goal>.<product>.<criterion>) as done or not, with the day it was met, a link that proves it and a note, in the facts of a month (the current one when month is left out).",
		Args: struct {
			Year      int    `json:"year" jsonschema:"the plan's year"`
			Milestone string `json:"milestone" jsonschema:"the milestone's id"`
			service.StrategyMarkInput
		}{},
		Ops: []op{{Route: "POST /strategy/{year}/milestones/{milestone}", Body: "*"}},
	},
	{
		Name: "strategy_plan_save", Hints: writes,
		Doc: "Change a year's strategy: check or replace the plan file (YAML; check first, the problems say where), replace the text (Markdown), or import the plan and the text together. A plan is refused when it does not validate; send the version strategy_dashboard plan gave, so that a plan someone else changed meanwhile is not overwritten.",
		Args: struct {
			Year    int    `json:"year" jsonschema:"the plan's year"`
			YAML    string `json:"yaml,omitempty" jsonschema:"check_plan and set_plan: the whole plan file"`
			Version string `json:"version,omitempty" jsonschema:"set_plan: the version read"`
			Text    string `json:"text,omitempty" jsonschema:"set_document: the whole text"`
			Plan    string `json:"plan,omitempty" jsonschema:"import: the whole plan file"`
		}{},
		Ops: []op{
			{Name: "check_plan", Route: "POST /strategy/{year}/plan/check", Need: []string{"yaml"}, Body: "*", Check: only("yaml"), Doc: "validate a plan without saving it; the answer lists the problems, empty when there are none"},
			{Name: "set_plan", Route: "PUT /strategy/{year}/plan", Need: []string{"yaml"}, Body: "*", Check: only("yaml", "version"), Doc: "replace the plan"},
			{Name: "set_document", Route: "PUT /strategy/{year}/document", Need: []string{"text"}, Body: "*", Check: only("text"), Doc: "replace the text"},
			{Name: "import", Route: "POST /strategy/{year}/import", Need: []string{"plan"}, Body: "*", Check: only("plan", "text"), Doc: "write the plan and the text in one change"},
		},
	},
}

// only refuses the arguments of the tool that the operation does not take,
// besides the year and the selector.
func only(names ...string) func(args) error {
	return func(in args) error {
		for k := range in {
			if k == "year" || k == "action" {
				continue
			}
			ok := false
			for _, n := range names {
				ok = ok || n == k
			}
			if !ok {
				return &onlyErr{k}
			}
		}
		return nil
	}
}

type onlyErr struct{ name string }

func (e *onlyErr) Error() string { return "this action does not take " + e.name }
