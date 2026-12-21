package sales

import (
	"testing"
)

func TestCRMDashboardMovement(t *testing.T) {
	m := dashBuild(dashPeriod).Movement
	eq(t, "created", m.Created.DealIDs, []string{"d01", "d02", "d03", "d05", "d06", "d07", "d08", "d10"})
	eq(t, "won", m.Won.DealIDs, []string{"d03", "d04"})
	eq(t, "lost", m.Lost.DealIDs, []string{"d05", "d06"})
	// d02 went s1 → s2 → s3; d03 and d04 ended on a won stage, which counts
	// as won and not as a step.
	eq(t, "advanced", m.Advanced.DealIDs, []string{"d02"})
	eq(t, "slipped", m.Slipped.DealIDs, []string{})
	eq(t, "weeks", len(m.Weeks), dashTrendWeeks)
	eq(t, "first week", m.Weeks[0].WeekStart, "2026-09-21")
	eq(t, "last week", m.Weeks[12].WeekStart, "2026-12-14")
	eq(t, "week of d10", []any{m.Weeks[11].Created, m.Weeks[11].DealIDs}, []any{1, []string{"d10"}})
}

func TestCRMDashboardMovementSlipped(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Deals = append(ds.CRM.Deals, Deal{ID: "d12", Title: "Back", PipelineID: "sales", StageID: "s1", Status: DealOpen,
		CreatedAt: "2026-11-01T00:00:00Z", StageHistory: []StageEntry{
			{StageID: "s2", At: "2026-11-01T00:00:00Z"}, {StageID: "s3", At: "2026-11-20T00:00:00Z"}, {StageID: "s1", At: "2026-12-15T00:00:00Z"},
		}})
	m := BuildCRMDashboard(ds, DashboardQuery{From: "2026-12-14", To: "2026-12-17"}, dashNow).Movement
	eq(t, "slipped this week", m.Slipped.DealIDs, []string{"d12"})
	eq(t, "advanced this week", m.Advanced.DealIDs, []string{})
	// Over the whole period it began on s2 (its first entry) and ended on s1.
	m = BuildCRMDashboard(ds, dashPeriod, dashNow).Movement
	eq(t, "slipped in the period", m.Slipped.DealIDs, []string{"d12"})
	eq(t, "the week it advanced", m.Weeks[8].Advanced, 1)
}

func TestCRMDashboardContact(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Notes = []Note{{ID: "n1", Body: "x", At: "2026-10-01T09:00:00Z", CompanyID: "c3"}}
	c := BuildCRMDashboard(ds, dashPeriod, dashNow).Contact
	got := map[string][]string{}
	for _, b := range c.Buckets {
		got[b.Key] = b.DealIDs
	}
	eq(t, "buckets", got, map[string][]string{
		ContactWeek: {"d01", "d02"}, ContactMonth: {}, ContactQuarter: {"d10"}, ContactOlder: {}, ContactNever: {"d08", "d11"},
	})
	ids := func(xs []DashContactDeal) []string {
		out := []string{}
		for _, x := range xs {
			out = append(out, x.ID)
		}
		return out
	}
	// The furthest stage first, then the value.
	eq(t, "cold", ids(c.Cold), []string{"d10", "d08", "d11"})
	if c.Cold[0].Days == nil || *c.Cold[0].Days != 77 || c.Cold[0].LastKind != "note" || c.Cold[0].Stage != "Proposal" {
		t.Errorf("the last activity of d10: %+v", c.Cold[0])
	}
	if c.Cold[1].Days != nil {
		t.Errorf("d08 has no activity: %+v", c.Cold[1])
	}
	// d01 has an open task, the others name a next step.
	eq(t, "plan", ids(c.Plan), []string{})
	ds.CRM.Activities = ds.CRM.Activities[:6]
	eq(t, "plan without the open task", ids(BuildCRMDashboard(ds, dashPeriod, dashNow).Contact.Plan), []string{"d01"})
}

func TestCRMDashboardAging(t *testing.T) {
	a := dashBuild(dashPeriod).Aging
	eq(t, "pipelines", []string{a[0].PipelineID, a[1].PipelineID}, []string{"sales", "part"})
	eq(t, "count and stuck", []int{a[0].Count, a[0].Stuck, a[1].Count, a[1].Stuck}, []int{4, 2, 1, 0})
	s1 := a[0].Stages[0]
	eq(t, "s1", []any{s1.Count, *s1.MedianDays, s1.StuckIDs, s1.Limit, s1.Buckets[0].DealIDs, s1.Buckets[2].DealIDs},
		[]any{2, 23.5, []string{"d01"}, 10, []string{"d11"}, []string{"d01"}})
	eq(t, "s2 falls back to the default limit", a[0].Stages[1].Limit, stuckDays)
	eq(t, "s3 stuck", a[0].Stages[2].StuckIDs, []string{"d02"})
	eq(t, "part", a[1].Stages[0].Buckets[1].DealIDs, []string{"d08"})
}

func TestCRMDashboardWork(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Mail = []MailThread{{ID: "m1", Subject: "Hi", DealID: "d01", Owner: "tym83", At: "2026-12-16T10:00:00Z", Messages: []MailMessage{
		{From: "us", At: "2026-12-15T10:00:00Z", Sent: true},
		{From: "them", At: "2026-12-16T10:00:00Z"},
		{From: "them", At: "2026-12-01T10:00:00Z"},
	}}}
	ds.CRM.Notes = []Note{{ID: "n1", Body: "x", By: "tym83", At: "2026-12-14T09:00:00Z", DealID: "d10"}}
	ds.Touches = []Touch{
		{ID: "t1", At: "2026-12-15", Kind: TouchCommentPost, PersonID: "p2", By: "tym83"},
		{ID: "t2", At: "2026-12-16", Kind: TouchReplied, PersonID: "p2", By: "tym83"},
	}
	w := BuildCRMDashboard(ds, dashPeriod, dashNow).Work
	last := w[len(w)-1]
	eq(t, "this week", []int{last.Calls, last.Meetings, last.Tasks, last.EmailsSent, last.EmailsIn, last.Notes, last.Touches, last.Replies, last.ActivityCount},
		[]int{1, 1, 1, 2, 1, 1, 1, 1, 4})
	eq(t, "deals worked on", last.DealIDs, []string{"d01", "d02", "d10"})
	eq(t, "the lunch of the week before", w[len(w)-2].Meetings, 1)
	eq(t, "a message two weeks back", w[len(w)-3].EmailsIn, 1)
	// The owner filter keeps alice's meeting only.
	w = BuildCRMDashboard(ds, DashboardQuery{From: dashPeriod.From, To: dashPeriod.To, Owners: []string{"alice"}}, dashNow).Work
	last = w[len(w)-1]
	eq(t, "alice", []int{last.Meetings, last.Calls, last.EmailsSent, last.Touches}, []int{1, 0, 0, 0})
}

func TestCRMDashboardFunnel(t *testing.T) {
	f := dashBuild(dashPeriod).Funnel
	eq(t, "segments", []Segment{f[0].Segment, f[1].Segment}, []Segment{SegmentDream100, SegmentIntegrator})
	step := func(fn DashFunnel, k string) DashFunnelStep {
		for _, s := range fn.Steps {
			if s.Key == k {
				return s
			}
		}
		t.Fatalf("no step %s", k)
		return DashFunnelStep{}
	}
	eq(t, "dream100 listed", step(f[0], "listed").CompanyIDs, []string{"c1", "c3"})
	eq(t, "dream100 with a deal", []any{step(f[0], "deal").CompanyIDs, step(f[0], "deal").DealIDs}, []any{[]string{"c1", "c3"}, []string{"d01", "d10"}})
	eq(t, "dream100 won", []any{step(f[0], "won").CompanyIDs, step(f[0], "won").DealIDs}, []any{[]string{"c1"}, []string{"d03", "d09"}})
	eq(t, "integrator with a deal", step(f[1], "deal").DealIDs, []string{"d02"})

	ds := dashFixture()
	ds.Companies[2].Parked = true
	ds.Companies[0].ResearchedAt = "2026-12-01"
	ds.People = append(ds.People, Person{ID: "p3", Name: "Q", CompanyID: "c1", StartQueued: "2026-12-16"})
	f = BuildCRMDashboard(ds, dashPeriod, dashNow).Funnel
	eq(t, "parked left out", step(f[0], "listed").CompanyIDs, []string{"c1"})
	eq(t, "researched", step(f[0], "researched").CompanyIDs, []string{"c1"})
	eq(t, "queued", f[0].Queued, 1)
}

func TestCRMDashboardGaps(t *testing.T) {
	got := map[string][]string{}
	for _, g := range dashBuild(dashPeriod).Gaps {
		got[g.Key] = g.DealIDs
		if g.Total != 5 {
			t.Errorf("%s: total %d", g.Key, g.Total)
		}
	}
	eq(t, "gaps", got, map[string][]string{
		GapAmount:      {"d10"},
		GapClose:       {"d08"},
		GapProbability: {},
		GapCompany:     {"d08"},
		GapRegion:      {"d01", "d02", "d08", "d10", "d11"},
		GapSource:      {"d08", "d10", "d11"},
	})
}

func TestCRMDashboardAccounts(t *testing.T) {
	var got []string
	for _, a := range dashBuild(dashPeriod).Accounts {
		got = append(got, a.CompanyID)
	}
	// c1 and c2 both stand at 1000 (c2's EUR 500 at 2); c1 saw more lately.
	eq(t, "accounts", got, []string{"c1", "c2", "c4", "c3"})
	a := dashBuild(dashPeriod).Accounts[0]
	if a.Recent != 2 || a.Stage != "Qualified" || a.Days == nil || *a.Days != 2 {
		t.Errorf("c1: %+v", a)
	}
}

func TestCRMDashboardBreakdown(t *testing.T) {
	ds := dashFixture()
	ds.Companies[0].Country = "DE"
	ds.People[1].Location = "Almaty, Kazakhstan"
	br := BuildCRMDashboard(ds, dashPeriod, dashNow).Breakdown
	keys := func(rs []DashBreakRow) []string {
		out := []string{}
		for _, r := range rs {
			out = append(out, r.Key)
		}
		return out
	}
	eq(t, "by source, unknown last", keys(br.BySource), []string{"dream100", "inbound", "none"})
	eq(t, "by region", keys(br.ByRegion), []string{RegionEurope, RegionCIS, RegionUnknown})
	eq(t, "the person's location", br.ByRegion[1].DealIDs, []string{"d08"})
	eq(t, "by segment", keys(br.BySegment), []string{"integrator", "dream100", "none"})
}

func TestRegionOfCountry(t *testing.T) {
	for in, want := range map[string]string{
		"DE": RegionEurope, "United States": RegionNorthAmerica, " uk ": RegionEurope, "Kazakhstan": RegionCIS,
		"UAE": RegionMiddleEast, "Sri Lanka": RegionAsiaPacific, "Brasil": RegionLatinAmerica, "Atlantis": RegionUnknown, "": RegionUnknown,
	} {
		if got := RegionOfCountry(in); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

func TestCRMDashboardInbound(t *testing.T) {
	in := dashBuild(dashPeriod).Inbound
	eq(t, "weeks", len(in), dashTrendWeeks)
	eq(t, "week of d10", []any{in[11].Total, in[11].BySource, in[11].DealIDs}, []any{1, map[string]int{"none": 1}, []string{"d10"}})
	eq(t, "week of d08", in[10].DealIDs, []string{"d08"})
	d := dashBuild(dashPeriod).Sources.ByDetail
	if len(d) != 1 || d[0].Key != "none" {
		t.Errorf("by detail: %+v", d)
	}
}
