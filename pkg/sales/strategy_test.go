package sales

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func fixturePlan(t *testing.T) StrategyPlan {
	t.Helper()
	raw, err := os.ReadFile("testdata/strategy/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := ParseStrategyPlan(raw)
	if err != nil {
		e, _ := AsStrategyInvalid(err)
		t.Fatalf("the fixture plan does not read: %v %v", err, e.Problems)
	}
	return p
}

func onDay(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func problemsOf(t *testing.T, raw string) []StrategyProblem {
	t.Helper()
	_, err := ParseStrategyPlan([]byte(raw))
	if err == nil {
		return nil
	}
	e, ok := AsStrategyInvalid(err)
	if !ok {
		t.Fatalf("not a validation error: %v", err)
	}
	return e.Problems
}

func hasProblem(ps []StrategyProblem, path, part string) bool {
	for _, p := range ps {
		if strings.HasPrefix(p.Path, path) && strings.Contains(p.Detail, part) {
			return true
		}
	}
	return false
}

func TestStrategyPlanReads(t *testing.T) {
	p := fixturePlan(t)
	if p.Year != 2027 || len(p.Goals) != 3 || len(p.Directions) != 3 {
		t.Fatalf("plan = %d, %d goals, %d directions", p.Year, len(p.Goals), len(p.Directions))
	}
	if got := p.Months(); len(got) != 12 || got[0] != "2027-02" || got[11] != "2028-01" {
		t.Fatalf("months = %v", got)
	}
	manual := p.ManualMetrics()
	for _, id := range []string{"arr", "services_cash", "install_days", "grr", "site-users", "arr.churn", "arr.new", "support"} {
		if _, ok := manual[id]; !ok {
			t.Errorf("manual metrics lack %q", id)
		}
	}
	for _, id := range []string{"products_ready", "inbound_created"} {
		if _, ok := manual[id]; ok {
			t.Errorf("%q is counted, not entered", id)
		}
	}
	ms := p.AllMilestones()
	for _, id := range []string{"engineering.alpha.install", "engineering.alpha.brand", "engineering.beta.install", "renewal-one", "newsletter", "sales-2"} {
		if _, ok := ms[id]; !ok {
			t.Errorf("milestones lack %q", id)
		}
	}
	if _, ok := ms["engineering.beta.brand"]; ok {
		t.Error("an optional cell is a milestone")
	}
}

func TestStrategyPlanProblems(t *testing.T) {
	base, err := os.ReadFile("testdata/strategy/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plan := string(base)
	cases := []struct {
		name, from, to, path, part string
	}{
		{"unknown key", "year: 2027", "year: 2027\ncolour: blue", "", "colour"},
		{"bad id", "{id: grr,", "{id: Grr Bad,", "directions[1].metrics[0].id", "id"},
		{"duplicate id", "{id: site-users,", "{id: grr,", "marketing.metrics[0].id", "used already"},
		{"unknown rule", "crm: {rule: inbound, count: created}", "crm: {rule: nowhere, count: created}", "directions[0].metrics[0]", "nowhere"},
		{"unknown matrix product", "{id: beta, by: 2027-12-31", "{id: gamma, by: 2027-12-31", "goals[2].products[1]", "gamma"},
		{"unknown optional criterion", "optional: [brand]", "optional: [colour]", "goals[2].products[1].optional", "colour"},
		{"bad day", "by: 2027-03-31}", "by: 31.03.2027}", "directions[1].milestones[0].by", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(plan, c.from) {
				t.Fatalf("the fixture has no %q", c.from)
			}
			ps := problemsOf(t, strings.Replace(plan, c.from, c.to, 1))
			if !hasProblem(ps, c.path, c.part) {
				t.Fatalf("no problem at %q with %q in %v", c.path, c.part, ps)
			}
		})
	}
	t.Run("a YAML error carries its line", func(t *testing.T) {
		ps := problemsOf(t, "year: 2027\ngoals: [\n")
		if len(ps) == 0 || ps[0].Line == 0 {
			t.Fatalf("problems = %v", ps)
		}
	})
}

func TestStrategyFactsValidation(t *testing.T) {
	p := fixturePlan(t)
	ok := StrategyFacts{Month: "2027-03",
		Metrics:    map[string]StrategyMetricFact{"arr": {Value: 1100000}, "grr": {Value: 0.95}, "arr.churn": {Value: -20000}},
		Milestones: map[string]StrategyMilestoneFact{"engineering.alpha.install": {Done: true, Date: "2027-03-10", Evidence: "https://example.com/proof"}},
	}
	if ps := p.ValidateFacts(ok); len(ps) != 0 {
		t.Fatalf("valid facts refused: %v", ps)
	}
	bad := StrategyFacts{Month: "2026-12",
		Metrics:    map[string]StrategyMetricFact{"inbound_created": {Value: 3}, "products_ready": {Value: 1}, "nope": {Value: 1}, "grr": {Value: 95}},
		Milestones: map[string]StrategyMilestoneFact{"engineering.beta.brand": {Done: true}, "newsletter": {Done: true, Date: "tomorrow", Evidence: "ftp://x"}},
	}
	ps := p.ValidateFacts(bad)
	for _, want := range [][2]string{
		{"month", "outside"},
		{"metrics.inbound_created", "counted"},
		{"metrics.products_ready", "counted"},
		{"metrics.nope", "no metric"},
		{"metrics.grr", "fraction"},
		{"milestones.engineering.beta.brand", "no milestone"},
		{"milestones.newsletter.date", "YYYY-MM-DD"},
		{"milestones.newsletter.evidence", "https"},
	} {
		if !hasProblem(ps, want[0], want[1]) {
			t.Errorf("no problem at %s with %q in %v", want[0], want[1], ps)
		}
	}
}

func fixtureData() Dataset {
	d := Dataset{Settings: DefaultSettings()}
	d.CRM.Config.Lists = DefaultLists()
	d.CRM.Deals = []Deal{
		{ID: "d1", Status: DealOpen, DealType: "new_business", Source: "inbound", Amount: 150000, Currency: "USD", CreatedAt: "2027-02-10"},
		{ID: "d2", Status: DealWon, DealType: "new_business", Source: "inbound", Amount: 30000, Currency: "USD", CreatedAt: "2027-02-20", WonAt: "2027-03-05"},
		{ID: "d3", Status: DealOpen, DealType: "new_business", Source: "inbound", CreatedAt: "2027-03-01"},
		{ID: "d4", Status: DealOpen, Source: "inbound", Amount: 5000, Currency: "USD", CreatedAt: "2027-03-02"},
		{ID: "d5", Status: DealOpen, DealType: "new_business", Source: "outbound", Amount: 1000, Currency: "USD", CreatedAt: "2026-11-02"},
	}
	return d
}

func TestStrategyDashboardCounts(t *testing.T) {
	p := fixturePlan(t)
	at := onDay(t, "2027-03-15")
	facts := []StrategyFacts{
		{Month: "2027-02", Metrics: map[string]StrategyMetricFact{"arr": {Value: 1050000}}},
		{Month: "2027-03", Milestones: map[string]StrategyMilestoneFact{"engineering.alpha.install": {Done: true, Date: "2027-03-10"}, "engineering.alpha.brand": {Done: true}}},
	}
	out := BuildStrategyDashboard(StrategyInput{Plan: p, Facts: facts, Data: fixtureData(), At: at, Now: at})

	if out.Quarter != "Q1" {
		t.Errorf("quarter = %q", out.Quarter)
	}
	var created, won *StrategyMetricView
	for i := range out.Directions[0].Metrics {
		m := &out.Directions[0].Metrics[i]
		switch m.ID {
		case "inbound_created":
			created = m
		case "inbound_won_usd":
			won = m
		}
	}
	if created == nil || created.Fact == nil || *created.Fact != 3 {
		t.Fatalf("inbound_created = %+v", created)
	}
	if !slices.Equal(created.DealIDs, []string{"d1", "d2", "d3"}) {
		t.Errorf("deal ids = %v", created.DealIDs)
	}
	if created.Skipped == nil || created.Skipped.Type != 1 || !slices.Contains(created.Skipped.DealIDs, "d4") {
		t.Errorf("skipped = %+v", created.Skipped)
	}
	if won == nil || won.Fact == nil || *won.Fact != 30000 {
		t.Errorf("inbound_won_usd = %+v", won)
	}
	// Q1 ends 2027-04-30 at 3; on 15 March, 42 of its 88 days, the plan is 1.43.
	if created.PlanToday == nil || *created.PlanToday < 1.3 || *created.PlanToday > 1.6 {
		t.Errorf("plan today = %v", ptrOf(created.PlanToday))
	}
	if created.Status != StatusAhead && created.Status != StatusOnPlan {
		t.Errorf("status = %s", created.Status)
	}

	arr := out.Goals[0].Metric
	if arr.Fact == nil || *arr.Fact != 1050000 || arr.FactMonth != "2027-02" || arr.AgeDays == 0 {
		t.Errorf("arr = %v %s %d", ptrOf(arr.Fact), arr.FactMonth, arr.AgeDays)
	}

	eng := out.Goals[2]
	if eng.Matrix == nil || len(eng.Matrix.Products) != 2 {
		t.Fatalf("matrix = %+v", eng.Matrix)
	}
	alpha, beta := eng.Matrix.Products[0], eng.Matrix.Products[1]
	if !alpha.Ready || alpha.Done != 2 || alpha.Needed != 2 {
		t.Errorf("alpha = %+v", alpha)
	}
	if beta.Ready || beta.Needed != 1 || !beta.Cells[1].Optional || beta.Cells[1].Milestone != nil {
		t.Errorf("beta = %+v", beta)
	}
	if eng.Metric.Fact == nil || *eng.Metric.Fact != 1 {
		t.Errorf("products_ready = %v", ptrOf(eng.Metric.Fact))
	}
	if len(eng.Metrics) != 1 || eng.Metrics[0].ID != "install_days" {
		t.Errorf("goal metrics = %+v", eng.Metrics)
	}

	if len(out.Funnel.Rows) == 0 || out.Funnel.Rows[len(out.Funnel.Rows)-1].ID != "other" {
		t.Errorf("funnel rows = %+v", out.Funnel.Rows)
	}
	if out.Funnel.Sizes[0].Min == nil || *out.Funnel.Sizes[0].Min != 100000 {
		t.Errorf("sizes = %+v", out.Funnel.Sizes)
	}
}

func TestStrategyDashboardBehind(t *testing.T) {
	p := fixturePlan(t)
	at := onDay(t, "2027-06-15")
	facts := []StrategyFacts{{Month: "2027-06", Metrics: map[string]StrategyMetricFact{"arr": {Value: 1100000}}}}
	out := BuildStrategyDashboard(StrategyInput{Plan: p, Facts: facts, Data: fixtureData(), At: at, Now: at})
	ids := func(xs []StrategyBehindItem) []string {
		var out []string
		for _, x := range xs {
			out = append(out, x.ID)
		}
		return out
	}
	if got := ids(out.Behind.Metrics); !slices.Contains(got, "arr") {
		t.Errorf("behind metrics = %v", got)
	}
	got := ids(out.Behind.Milestones)
	for _, want := range []string{"renewal-one", "newsletter", "alpha"} {
		if !slices.Contains(got, want) {
			t.Errorf("behind milestones %v lack %q", got, want)
		}
	}
	for _, x := range out.Behind.Milestones {
		if x.Section == "matrix" && x.ID == "beta" {
			t.Error("beta's matrix row is not due before December")
		}
	}
}

func TestStrategyDashboardBeforeTheYear(t *testing.T) {
	p := fixturePlan(t)
	at := onDay(t, "2026-12-29")
	out := BuildStrategyDashboard(StrategyInput{Plan: p, Data: fixtureData(), At: at, Now: at})
	if len(out.Behind.Metrics)+len(out.Behind.Milestones) != 0 {
		t.Errorf("behind before the year: %+v", out.Behind)
	}
	if out.Goals[0].Metric.Status != StatusNotStarted {
		t.Errorf("status = %s", out.Goals[0].Metric.Status)
	}
}

func TestStrategyMissingFacts(t *testing.T) {
	p := fixturePlan(t)
	facts := []StrategyFacts{{Month: "2027-02", Metrics: map[string]StrategyMetricFact{"arr": {Value: 1}}, Milestones: map[string]StrategyMilestoneFact{"newsletter": {Done: true}}}}
	m := p.MissingFacts("2027-03", facts)
	if !slices.Contains(m.Metrics, "arr") || !slices.Contains(m.Metrics, "grr") {
		t.Errorf("missing metrics = %v", m.Metrics)
	}
	if slices.Contains(m.Milestones, "newsletter") {
		t.Error("a milestone done earlier is not missing")
	}
	if slices.Contains(m.Metrics, "inbound_created") || slices.Contains(m.Metrics, "products_ready") {
		t.Error("counted metrics are never missing")
	}
}

func ptrOf(f *float64) any {
	if f == nil {
		return nil
	}
	return *f
}
