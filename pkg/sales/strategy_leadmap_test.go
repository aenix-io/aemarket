package sales

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// leadData is a CRM for the lead map: two pipelines whose stages the
// fixture's ladder places, people with tags, notes, and companies.
func leadData() Dataset {
	d := Dataset{Settings: DefaultSettings()}
	d.CRM.Config.Lists = DefaultLists()
	stages := func(ids ...string) []Stage {
		var out []Stage
		for _, id := range ids {
			out = append(out, Stage{ID: id, Name: strings.ToUpper(id[:1]) + id[1:]})
		}
		return out
	}
	d.CRM.Config.Pipelines = []Pipeline{
		{ID: "main", Name: "Main", Stages: stages("new", "contact", "discovery", "proposal", "contract")},
		{ID: "cold", Name: "Cold", Stages: stages("contact", "discovery")},
		{ID: "talks", Name: "Talks", Kind: PipelineCFP, Stages: stages("submitted")},
	}
	d.Companies = []Company{{ID: "acme", Name: "Acme"}, {ID: "beta", Name: "Beta"}, {ID: "gamma", Name: "Gamma"}, {ID: "delta", Name: "Delta"}}
	d.People = []Person{
		{ID: "ann", Name: "Ann", CompanyID: "acme", Tags: []string{"expo eu"}},
		{ID: "bob", Name: "Bob", CompanyID: "beta", Tags: []string{"outbound"}},
		{ID: "cid", Name: "Cid", CompanyID: "gamma"},
	}
	h := func(stage, at string) StageEntry { return StageEntry{StageID: stage, At: at} }
	d.CRM.Deals = []Deal{
		// Acme: met at the European expo (a person's tag), got to contact;
		// later signed through a partner.
		{ID: "a1", Title: "Acme platform", PersonIDs: []string{"ann"}, PipelineID: "main", StageID: "contact", Status: DealLost, LostReason: "budget",
			CreatedAt: "2026-03-30", StageHistory: []StageEntry{h("new", "2026-03-30"), h("contact", "2026-04-02")}},
		{ID: "a2", Title: "Acme expansion", CompanyID: "acme", Source: "partner", PipelineID: "main", StageID: "proposal", Status: DealWon,
			Amount: 50000, Currency: "USD", CreatedAt: "2026-09-01", WonAt: "2026-10-01",
			StageHistory: []StageEntry{h("contact", "2026-09-01"), h("discovery", "2026-09-11"), h("proposal", "2026-09-21")}},
		// Beta: outbound by a person's tag; a note mentions the American
		// expo only, which the European cohort's exclusion leaves out.
		{ID: "b1", Title: "Beta", PersonIDs: []string{"bob"}, PipelineID: "cold", StageID: "discovery", Status: DealOpen, Amount: 20000, Currency: "USD",
			CreatedAt: "2026-11-20", StageHistory: []StageEntry{h("contact", "2026-11-20"), h("discovery", "2026-11-25")}},
		// Gamma: a workshop form, and a note naming both expos.
		{ID: "g1", Title: "Gamma pilot", CompanyID: "gamma", Source: "inbound", SourceDetail: "Workshop registration — migration", PipelineID: "main",
			StageID: "discovery", Status: DealOpen, CreatedAt: "2026-08-20", UTM: UTM{Campaign: "ws-aug"}},
		// A lead with no pipeline and nothing marked.
		{ID: "l1", Title: "Someone wrote", CompanyID: "delta", Status: DealLead, CreatedAt: "2026-12-01"},
		// A talk proposal: no sales deal, left out.
		{ID: "t1", Title: "A talk", PipelineID: "talks", StageID: "submitted", Status: DealOpen, CreatedAt: "2026-12-01"},
	}
	d.CRM.Notes = []Note{
		{ID: "n1", DealID: "b1", Body: "Met them at Expo USA in November."},
		{ID: "n2", DealID: "g1", Body: "They came to Expo  USA and before that to the expo in Europe."},
	}
	d.Touches = []Touch{
		{ID: "x1", At: "2026-11-01", Kind: "comment_post", PersonID: "bob"},
		{ID: "x2", At: "2026-11-02", Kind: "comment_post", CompanyID: "zeta"},
		{ID: "x3", At: "2025-01-01", Kind: "comment_post", CompanyID: "acme"},
	}
	return d
}

func leadMap(t *testing.T, q LeadMapQuery) StrategyLeadMapView {
	t.Helper()
	p := fixturePlan(t)
	if p.LeadMap == nil {
		t.Fatal("the fixture has no lead map")
	}
	return BuildStrategyLeadMap(LeadMapInput{Map: *p.LeadMap, Data: leadData(), Query: q, Now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)})
}

func rowOf(t *testing.T, v StrategyLeadMapView, id string) LeadDealRow {
	t.Helper()
	for _, r := range v.Rows {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no row %s", id)
	return LeadDealRow{}
}

func groupOf(t *testing.T, gs []LeadGroup, id string) LeadGroup {
	t.Helper()
	for _, g := range gs {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no group %s", id)
	return LeadGroup{}
}

func cohortIDs(r LeadDealRow) []string {
	var out []string
	for _, h := range r.Cohorts {
		out = append(out, h.Cohort)
	}
	return out
}

func TestLeadMapMatching(t *testing.T) {
	v := leadMap(t, LeadMapQuery{})
	if v.AllDeals != 5 || v.Deals != 5 {
		t.Fatalf("deals = %d of %d; the talk proposal stays out", v.Deals, v.AllDeals)
	}
	cases := []struct {
		id, channel string
		cohorts     []string
		reason      string
	}{
		{"a1", "events", []string{"expo-eu"}, ReasonPersonTag},
		{"a2", "partners", nil, ""},
		// "Expo USA" alone: the European pattern matches there and its
		// exclusion takes it back.
		{"b1", "events", []string{"expo-us"}, ReasonNote},
		// "Expo USA" and "the expo in Europe": the second occurrence is not
		// excluded, so both cohorts take it, and the form and UTM the
		// workshop.
		{"g1", "events", []string{"expo-eu", "expo-us", "ws"}, ReasonForm},
		{"l1", "unknown", nil, ""},
	}
	for _, c := range cases {
		r := rowOf(t, v, c.id)
		if r.Channel != c.channel || !slices.Equal(cohortIDs(r), c.cohorts) {
			t.Errorf("%s: channel %s cohorts %v, want %s %v", c.id, r.Channel, cohortIDs(r), c.channel, c.cohorts)
		}
		if c.reason != "" && !slices.ContainsFunc(r.Cohorts[0].Reasons, func(x LeadReason) bool { return x.Kind == c.reason }) && c.id != "g1" {
			t.Errorf("%s: reasons %v, want %s", c.id, r.Cohorts[0].Reasons, c.reason)
		}
	}
	g := rowOf(t, v, "g1")
	ws := g.Cohorts[2].Reasons
	if len(ws) != 2 || ws[0].Kind != ReasonForm || ws[1].Kind != ReasonUTM {
		t.Errorf("the workshop's reasons = %v", ws)
	}
	if eu := g.Cohorts[0].Reasons; len(eu) != 1 || eu[0].Kind != ReasonNote || !strings.EqualFold(eu[0].Value, "expo") {
		t.Errorf("the European expo's reasons = %v", eu)
	}
	if v.Unattributed.Channel != "unknown" || v.Unattributed.Count != 1 || v.Unattributed.Share == nil || *v.Unattributed.Share != 0.2 {
		t.Errorf("unattributed = %+v", v.Unattributed)
	}
}

func TestLeadMapLadder(t *testing.T) {
	v := leadMap(t, LeadMapQuery{})
	for id, want := range map[string]int{"a1": 1, "a2": 4, "b1": 2, "g1": 2, "l1": 0} {
		if got := rowOf(t, v, id).Level; got != want {
			t.Errorf("%s reached level %d, want %d (a won deal reaches the top)", id, got, want)
		}
	}
	ev := groupOf(t, v.ByChannel, "events")
	counts := []int{}
	for _, c := range ev.Reach {
		counts = append(counts, c.Count)
	}
	if !slices.Equal(counts, []int{3, 3, 2, 0, 0}) {
		t.Errorf("events reach = %v", counts)
	}
	if ev.Step[2] == nil || *ev.Step[2] < 0.66 || *ev.Step[2] > 0.67 || ev.Entry[1] == nil || *ev.Entry[1] != 1 || ev.Step[3] == nil || *ev.Step[3] != 0 || ev.Step[0] != nil {
		t.Errorf("conversions: entry %v step %v", ev.Entry, ev.Step)
	}
	if ev.Lost.Count != 1 || ev.Open.Count != 2 || ev.OpenAmount != 20000 {
		t.Errorf("states: lost %d open %d amount %v", ev.Lost.Count, ev.Open.Count, ev.OpenAmount)
	}
	if !slices.Equal(groupOf(t, v.ByChannel, "events").Reach[2].DealIDs, []string{"b1", "g1"}) {
		t.Errorf("the ids of a cell = %v", ev.Reach[2].DealIDs)
	}
	// Discovery is dated only for b1 (5 days after its creation); from the
	// end of the American expo (the midnight after 12 November) that is 12 days.
	if tt := ev.TimeTo; len(tt) != 1 || tt[0].Level != 2 || tt[0].Deals != 1 || *tt[0].MedianDays != 5 {
		t.Errorf("time to discovery = %+v", tt)
	}
	us := groupOf(t, v.ByCohort, "expo-us")
	if tt := us.TimeTo[0]; tt.From != "event_end" || tt.MedianDays == nil || *tt.MedianDays != 12 {
		t.Errorf("time to discovery after the expo = %+v %v", tt, ptrOf(tt.MedianDays))
	}
	if us.Reasons[ReasonNote] != 2 {
		t.Errorf("reasons of the American expo = %v", us.Reasons)
	}
	if m := groupOf(t, v.ByMonth, "2026-11"); m.Reach[0].Count != 1 {
		t.Errorf("November = %+v", m.Reach[0])
	}
	if k := groupOf(t, v.ByKind, "workshop"); k.Reach[0].Count != 1 {
		t.Errorf("workshops = %+v", k.Reach[0])
	}
	if r := groupOf(t, v.ByRegion, "Europe"); r.Reach[0].Count != 2 {
		t.Errorf("Europe = %+v", r.Reach[0])
	}
	if len(v.Weeks) != 5 || v.Weeks[0].Week != "2026-03-30" {
		t.Errorf("weeks = %+v", v.Weeks)
	}
}

func TestLeadMapCompanies(t *testing.T) {
	v := leadMap(t, LeadMapQuery{Unit: LeadUnitCompanies})
	eu := groupOf(t, v.ByCohort, "expo-eu")
	// Acme was met at the expo with a1 (contact) and won a2 through a
	// partner: as a company it reached the top, from outside the cohort.
	if !slices.Equal(eu.Reach[4].CompanyIDs, []string{"acme"}) || eu.Reach[0].Count != 2 {
		t.Errorf("the expo's companies by level = %+v", eu.Reach)
	}
	if eu.Elsewhere == nil || !slices.Equal(eu.Elsewhere.CompanyIDs, []string{"acme"}) {
		t.Errorf("elsewhere = %+v", eu.Elsewhere)
	}
	if eu.Deals != 3 || eu.Won.Count != 1 {
		t.Errorf("deals %d won %d", eu.Deals, eu.Won.Count)
	}
	if v.Companies != 4 || v.NoCompany != 0 {
		t.Errorf("companies %d without %d", v.Companies, v.NoCompany)
	}
	// The cohort filter keeps a1 only, yet Acme still stands at the top.
	f := leadMap(t, LeadMapQuery{Unit: LeadUnitCompanies, Cohorts: []string{"expo-eu"}, Channels: []string{"events"}, To: "2026-06-30"})
	if c := groupOf(t, f.ByChannel, "events"); c.Reach[0].Count != 1 || c.Reach[4].Count != 1 {
		t.Errorf("filtered = %+v", c.Reach)
	}
	if f.Deals != 1 {
		t.Errorf("the filters keep %d deals", f.Deals)
	}
}

func TestLeadMapOverlapsAndTouches(t *testing.T) {
	v := leadMap(t, LeadMapQuery{})
	ix := func(id string) int { return slices.Index(v.Overlaps.Cohorts, id) }
	eu, us, ws := ix("expo-eu"), ix("expo-us"), ix("ws")
	if c := v.Overlaps.Cells[eu][us]; !slices.Equal(c.CompanyIDs, []string{"gamma"}) {
		t.Errorf("expo-eu × expo-us = %+v", c)
	}
	if c := v.Overlaps.Cells[us][ws]; c.Count != 1 || v.Overlaps.Cells[eu][eu].Count != 2 || v.Overlaps.Cells[us][us].Count != 2 {
		t.Errorf("overlaps = %+v", v.Overlaps.Cells)
	}
	// Two companies touched in the year asked (Beta through its person),
	// one of them with a deal at discovery.
	tq := leadMap(t, LeadMapQuery{From: "2026-01-01"})
	if tq.Touches.Companies.Count != 2 || tq.Touches.WithDeal.Count != 1 || tq.Touches.Reach[2].Count != 1 || tq.Touches.Reach[3].Count != 0 {
		t.Errorf("touches = %+v", tq.Touches)
	}
	if v.Touches.Companies.Count != 3 {
		t.Errorf("without a period every touch counts: %+v", v.Touches.Companies)
	}
	var band *LeadLink
	for i := range v.Flow {
		if f := v.Flow[i]; f.FromKind == "channel" && f.From == "events" && f.To == "expo-us" {
			band = &v.Flow[i]
		}
	}
	if band == nil || band.Count != 2 {
		t.Errorf("the band events → expo-us = %+v", band)
	}
	if at := v.AtLevel; at[0].Count != 1 || at[1].Count != 1 || at[2].Count != 2 || at[4].Count != 1 {
		t.Errorf("at level = %+v", at)
	}
}

func TestLeadMapRedact(t *testing.T) {
	v := leadMap(t, LeadMapQuery{})
	v.Redact()
	if v.Rows != nil || !v.Redacted {
		t.Fatal("the rows stay")
	}
	raw := strings.Join([]string{strings.Join(v.ByChannel[0].Reach[0].DealIDs, ""), strings.Join(v.Overlaps.Cells[0][0].CompanyIDs, ""),
		strings.Join(v.Unattributed.DealIDs, ""), strings.Join(v.Flow[0].DealIDs, "")}, "")
	if raw != "" || v.ByChannel[0].Reach[0].Count == 0 {
		t.Errorf("ids stay or counts go: %q", raw)
	}
}

func TestLeadMapPlanProblems(t *testing.T) {
	base, err := os.ReadFile("testdata/strategy/plan.yaml")
	if err != nil {
		t.Fatal(err)
	}
	plan := string(base)
	cases := []struct {
		name, from, to, path, part string
	}{
		{"lookahead", "note_patterns: ['expo'], note_exclude_patterns: ['expo\\s*usa']", "note_patterns: ['expo(?!\\s*usa)']", "lead_map.cohorts[0].match.note_patterns[0]", "note_exclude_patterns"},
		{"bad pattern", "['^ws-']", "['ws-(']", "lead_map.cohorts[2].match.utm_campaign_patterns[0]", "not a regular expression"},
		{"stage twice", "stages: [contact]}", "stages: [contact, new]}", "lead_map.levels[1].stages[1]", "already"},
		{"level out of order", "{level: 2, title: Discovery", "{level: 7, title: Discovery", "lead_map.levels[2].level", "by one"},
		{"fallback not last", "{id: events, title: Events, match: {any_cohort: true}}", "{id: events, title: Events, match: {fallback: true}}", "lead_map.channels[0].match", "last"},
		{"bad kind", "kind: workshop", "kind: meetup", "lead_map.cohorts[2].kind", "meetup"},
		{"ends before", "ends: 2026-11-12", "ends: 2026-11-01", "lead_map.cohorts[1].ends", "after"},
		{"time to", "time_to: [2]", "time_to: [9]", "lead_map.time_to[0]", "no level 9"},
		{"empty match", "match: {note_patterns: ['expo\\s*usa']}", "match: {}", "lead_map.cohorts[1].match", "Say how"},
		{"unknown group", "group: engineering\n", "group: science\n", "goals[2].group", "science"},
		{"unknown marketing goal", "  goal: arr\n  metrics:", "  goal: sales\n  metrics:", "marketing.goal", "sales"},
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
			for _, p := range ps {
				if strings.HasPrefix(p.Path, c.path) && p.Line == 0 {
					t.Errorf("the problem at %s has no line", p.Path)
				}
			}
		})
	}
	t.Run("the line is the one the path names", func(t *testing.T) {
		ps := problemsOf(t, strings.Replace(plan, "kind: workshop", "kind: meetup", 1))
		lines := strings.Split(plan, "\n")
		for _, p := range ps {
			if p.Path == "lead_map.cohorts[2].kind" && !strings.Contains(lines[p.Line-1], "id: ws,") {
				t.Errorf("line %d is %q", p.Line, lines[p.Line-1])
			}
		}
	})
}

func TestStrategyDashboardHierarchy(t *testing.T) {
	p := fixturePlan(t)
	at := onDay(t, "2027-03-15")
	out := BuildStrategyDashboard(StrategyInput{Plan: p, Data: fixtureData(), At: at, Now: at})
	if len(out.GoalGroups) != 2 || out.GoalGroups[0].ID != "money" || out.Goals[0].Group != "money" || out.Goals[2].Group != "engineering" {
		t.Errorf("groups = %+v, goals' groups %s %s", out.GoalGroups, out.Goals[0].Group, out.Goals[2].Group)
	}
	if out.FunnelGoal != "arr" || out.Marketing.Goal != "arr" || out.Resources.Group != "money" || !out.LeadMap {
		t.Errorf("funnel %q marketing %q resources %q lead map %v", out.FunnelGoal, out.Marketing.Goal, out.Resources.Group, out.LeadMap)
	}
	for _, d := range out.Directions {
		if d.ID == "product" && (d.Goal != "engineering" || d.Note == "") {
			t.Errorf("product = %+v", d)
		}
	}
}
