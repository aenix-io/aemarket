package sales

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// dashNow is a Thursday in the middle of ISO week 2026-W51.
var dashNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func dashInt(v int) *int { return &v }

func dashF(v float64) *float64 { return &v }

func dashFixture() Dataset {
	pipelines := []Pipeline{
		{ID: "sales", Name: "Sales", Order: 1, Stages: []Stage{
			{ID: "s1", Name: "Qualified", Probability: 10, RottingDays: 10},
			{ID: "s2", Name: "Proposal", Probability: 50},
			{ID: "s3", Name: "Negotiation", Probability: 80, RottingDays: 5},
			{ID: "won", Name: "Client", Probability: 100, Kind: StageWon},
			{ID: "lost", Name: "Declined", Kind: StageLost},
		}},
		{ID: "part", Name: "Partners", Order: 0, Stages: []Stage{{ID: "p1", Name: "Intro", Probability: 20}}},
		{ID: "old", Name: "Old", Order: 2, Archived: true, Stages: []Stage{{ID: "o1", Name: "Old"}}},
	}
	hist := func(pairs ...string) []StageEntry {
		var out []StageEntry
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, StageEntry{StageID: pairs[i], At: pairs[i+1]})
		}
		return out
	}
	deals := []Deal{
		// Listed out of order: the dashboard sorts by id.
		{ID: "d11", Title: "Small", CompanyID: "c4", PipelineID: "sales", StageID: "s1", Status: DealOpen, Owner: "tym83",
			Amount: 100, Forecast: ForecastBestCase, ExpectedClose: "2026-12-31", NextStep: "mail",
			CreatedAt: "2026-08-01T00:00:00Z", StageHistory: hist("s1", "2026-12-16T00:00:00Z")},
		{ID: "d01", Title: "Acme", CompanyID: "c1", PipelineID: "sales", StageID: "s1", Status: DealOpen, Owner: "tym83",
			Amount: 1000, Currency: "USD", ExpectedClose: "2026-12-01", Source: "dream100",
			CreatedAt: "2026-11-01T00:00:00Z", StageHistory: hist("s1", "2026-11-01T00:00:00Z")},
		{ID: "d02", Title: "Beta", CompanyID: "c2", PipelineID: "sales", StageID: "s3", Status: DealOpen, Owner: "tym83",
			Amount: 500, Currency: "EUR", Probability: dashInt(75), ExpectedClose: "2027-01-15", NextStep: "call",
			Source: "inbound", UTM: UTM{Campaign: "kubecon"}, FormID: "f1", CreatedAt: "2026-10-05T00:00:00Z",
			StageHistory: hist("s1", "2026-10-05T00:00:00Z", "s2", "2026-10-10T00:00:00Z", "s3", "2026-10-20T00:00:00Z")},
		{ID: "d03", Title: "Acme support", CompanyID: "c1", PipelineID: "sales", StageID: "won", Status: DealWon, Owner: "tym83",
			Items:    []LineItem{{Product: "Support", Quantity: 2, UnitPrice: 1000}},
			Billing:  BillingMonthly,
			DealType: "new_business", Source: "dream100", CreatedAt: "2026-10-01T00:00:00Z", WonAt: "2026-11-11T00:00:00Z",
			StageHistory: hist("s1", "2026-10-01T00:00:00Z", "s2", "2026-10-11T00:00:00Z", "won", "2026-11-11T00:00:00Z")},
		{ID: "d04", Title: "Beta renewal", CompanyID: "c2", PipelineID: "sales", StageID: "won", Status: DealWon, Owner: "tym83",
			Amount: 3000, Currency: "GBP", Billing: BillingAnnual, DealType: "renewal",
			CreatedAt: "2026-09-01T00:00:00Z", WonAt: "2026-12-02 00:00:00",
			StageHistory: hist("s2", "2026-11-01T00:00:00Z", "won", "2026-12-02T00:00:00Z")},
		{ID: "d05", Title: "Gamma", CompanyID: "c3", PipelineID: "sales", StageID: "lost", Status: DealLost, Owner: "tym83",
			Amount: 400, Source: "dream100", LostReason: "No budget", CreatedAt: "2026-10-15T00:00:00Z",
			LostAt: "2026-11-20T00:00:00Z", StageHistory: hist("s1", "2026-10-15T00:00:00Z", "lost", "2026-11-20T00:00:00Z")},
		{ID: "d06", Title: "Professor", PersonIDs: []string{"p1"}, PipelineID: "sales", StageID: "lost", Status: DealLost,
			Owner: "tym83", Billing: BillingOneTime, Source: "event", CreatedAt: "2026-10-02T00:00:00Z", LostAt: "2026-10-03"},
		{ID: "d07", Title: "Form lead", CompanyID: "c4", Status: DealLead, Owner: "tym83", Amount: 100, Source: "inbound",
			UTM: UTM{Campaign: "kubecon"}, FormID: "f1", CreatedAt: "2026-11-05T00:00:00Z"},
		{ID: "d08", Title: "Via partner", PrimaryPersonID: "p2", PersonIDs: []string{"p2"}, PipelineID: "part", StageID: "p1",
			Status: DealOpen, Owner: "alice", Amount: 200, Forecast: ForecastOmitted, NextStep: "intro",
			CreatedAt: "2026-12-01T00:00:00Z"},
		{ID: "d09", Title: "Acme old", CompanyID: "c1", PipelineID: "sales", StageID: "won", Status: DealWon, Owner: "tym83",
			Amount: 999, CreatedAt: "2026-07-01T00:00:00Z", WonAt: "2026-08-01T00:00:00Z"},
		{ID: "d10", Title: "Gamma again", CompanyID: "c3", PipelineID: "sales", StageID: "s2", Status: DealOpen, Owner: "tym83",
			ExpectedClose: "2027-09-01", NextStep: "x", CreatedAt: "2026-12-10T00:00:00Z",
			StageHistory: hist("s2", "2026-12-10T00:00:00Z")},
	}
	return Dataset{
		Settings: Settings{Currency: "USD", FX: map[string]float64{"EUR": 2}},
		Companies: []Company{
			{ID: "c1", Name: "Acme", Segment: SegmentDream100},
			{ID: "c2", Name: "Beta", Segment: SegmentIntegrator},
			{ID: "c3", Name: "Gamma", Segment: SegmentDream100},
			{ID: "c4", Name: "Nobody"},
		},
		People: []Person{
			{ID: "p1", Name: "Prof", Segment: SegmentScience},
			{ID: "p2", Name: "Partner", CompanyID: "c2"},
		},
		CRM: CRMData{
			Config: CRMConfig{Pipelines: pipelines},
			Deals:  deals,
			Activities: []Activity{
				{ID: "a1", Kind: ActivityTask, Done: true, DoneAt: "2026-12-15T10:00:00Z", Owner: "tym83", DealID: "d01"},
				{ID: "a2", Kind: ActivityCall, Done: true, DoneAt: "2026-12-16T10:00:00Z", Owner: "tym83", DealID: "d02"},
				{ID: "a3", Kind: ActivityMeeting, Done: true, DoneAt: "2026-12-14T10:00:00Z", Owner: "alice"},
				{ID: "a4", Kind: ActivityLunch, Done: true, Due: "2026-12-08", Owner: "tym83"},
				{ID: "a5", Kind: ActivityEmail, Done: true, DoneAt: "2026-12-15T11:00:00Z", Owner: "tym83", DealID: "d01"},
				{ID: "a6", Kind: ActivityTask, Done: true, DoneAt: "2026-09-01T10:00:00Z", Owner: "tym83"},
				{ID: "a7", Kind: ActivityTask, Subject: "Send the offer", Due: "2026-12-10", Owner: "tym83", DealID: "d01"},
				{ID: "a8", Kind: ActivityCall, Due: "2026-12-20", Owner: "tym83"},
				{ID: "a9", Kind: ActivityTask, Subject: "Thank them", Due: "2026-12-01", Owner: "alice", DealID: "d09"},
			},
			Forms: []Form{{ID: "f1", Title: "Contact"}, {ID: "f2", Title: "CFP"}},
			Submissions: []Submission{
				{ID: "s1", FormID: "f1", At: "2026-12-15T09:00:00Z", Status: SubmissionProcessed, DealID: "d07"},
				{ID: "s2", FormID: "f1", At: "2026-12-16T09:00:00Z", Status: SubmissionNew},
				{ID: "s3", FormID: "f1", At: "2026-12-08T09:00:00Z", Status: SubmissionProcessed, DealID: "d02"},
				{ID: "s4", FormID: "f1", At: "2026-12-15T09:30:00Z", Status: SubmissionSpam},
				{ID: "s5", FormID: "f2", At: "2026-08-01T09:00:00Z", Status: SubmissionNew},
				{ID: "s6", FormID: "gone", At: "2026-11-02T09:00:00Z", Status: SubmissionNew},
			},
		},
	}
}

var dashPeriod = DashboardQuery{From: "2026-10-01", To: "2026-12-17"}

func dashBuild(q DashboardQuery) Dashboard { return BuildCRMDashboard(dashFixture(), q, dashNow) }

func eq(t *testing.T, name string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", " ")
		w, _ := json.MarshalIndent(want, "", " ")
		t.Errorf("%s:\n got %s\nwant %s", name, g, w)
	}
}

func TestCRMDashboardHeaderAndFX(t *testing.T) {
	d := dashBuild(dashPeriod)
	eq(t, "header", []string{d.GeneratedAt, d.Currency, d.From, d.To},
		[]string{"2026-12-17T12:00:00Z", "USD", "2026-10-01", "2026-12-17"})
	// EUR converts at 2; GBP has no rate, counts at par and is flagged.
	eq(t, "unconverted", d.UnconvertedCurrencies, []string{"GBP"})
}

func TestCRMDashboardPeriod(t *testing.T) {
	cases := []struct {
		name     string
		q        DashboardQuery
		from, to string
		months   int
	}{
		{"default: this month and five before", DashboardQuery{}, "2026-07-01", "2026-12-17", 6},
		{"given", dashPeriod, "2026-10-01", "2026-12-17", 3},
		{"reversed from falls back", DashboardQuery{From: "2027-01-01", To: "2026-12-17"}, "2026-07-01", "2026-12-17", 6},
		{"unreadable from falls back", DashboardQuery{From: "soon", To: "2026-11-30"}, "2026-06-01", "2026-11-30", 6},
		{"one day", DashboardQuery{From: "2026-12-02", To: "2026-12-02"}, "2026-12-02", "2026-12-02", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := dashBuild(c.q)
			if d.From != c.from || d.To != c.to || len(d.Bookings.Months) != c.months || len(d.WinRate.Months) != c.months {
				t.Fatalf("got %s..%s with %d/%d months", d.From, d.To, len(d.Bookings.Months), len(d.WinRate.Months))
			}
		})
	}
	// The one-day period holds the GBP win of that day (a Pipedrive moment).
	if d := dashBuild(DashboardQuery{From: "2026-12-02", To: "2026-12-02"}); d.Bookings.Total.Count != 1 {
		t.Fatalf("the To day is included: %+v", d.Bookings.Total)
	}
}

func TestCRMDashboardOpenPipeline(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := []DashPipeline{
		{ID: "part", Name: "Partners", Count: 1, Amount: 200, Weighted: 40, DealIDs: []string{"d08"},
			Stages: []DashStage{{ID: "p1", Name: "Intro", Probability: 20, Count: 1, Amount: 200, Weighted: 40, DealIDs: []string{"d08"}}}},
		{ID: "sales", Name: "Sales", Count: 4, Amount: 2100, Weighted: 860, DealIDs: []string{"d01", "d02", "d10", "d11"},
			Stages: []DashStage{
				{ID: "s1", Name: "Qualified", Probability: 10, Count: 2, Amount: 1100, Weighted: 110, DealIDs: []string{"d01", "d11"}},
				{ID: "s2", Name: "Proposal", Probability: 50, Count: 1, Amount: 0, Weighted: 0, DealIDs: []string{"d10"}},
				{ID: "s3", Name: "Negotiation", Probability: 80, Count: 1, Amount: 1000, Weighted: 750, DealIDs: []string{"d02"}},
			}},
	}
	// The archived pipeline without open deals is left out; the closing
	// stages are not part of the funnel.
	eq(t, "pipelines", d.Pipelines, want)
}

func TestCRMDashboardForecast(t *testing.T) {
	d := dashBuild(dashPeriod)
	e := []string{}
	want := []DashForecast{
		{Bucket: "overdue", Count: 1, Amount: 1000, Weighted: 100, Pipeline: 1000, DealIDs: []string{"d01"}, OmittedIDs: e},
		{Bucket: "2026-12", Count: 1, Amount: 100, Weighted: 10, BestCase: 100, DealIDs: []string{"d11"}, OmittedIDs: e},
		{Bucket: "2027-01", Count: 1, Amount: 1000, Weighted: 750, Commit: 1000, DealIDs: []string{"d02"}, OmittedIDs: e},
		{Bucket: "2027-02", DealIDs: e, OmittedIDs: e}, {Bucket: "2027-03", DealIDs: e, OmittedIDs: e},
		{Bucket: "2027-04", DealIDs: e, OmittedIDs: e}, {Bucket: "2027-05", DealIDs: e, OmittedIDs: e},
		{Bucket: "later", Count: 1, DealIDs: []string{"d10"}, OmittedIDs: e},
		// The deal its owner left out is listed apart: the ids match the
		// count.
		{Bucket: "undated", Omitted: 200, DealIDs: e, OmittedIDs: []string{"d08"}},
	}
	eq(t, "forecast", d.Forecast, want)
}

func TestCRMDashboardBookings(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := DashBookings{
		Months: []DashBooking{
			{Month: "2026-10", DealIDs: []string{}},
			// Two seats at 1000 a month: 2000 booked, 24000 of ARR.
			{Month: "2026-11", Count: 1, Won: 2000, NewBusiness: 2000, NewARR: 24000, DealIDs: []string{"d03"}},
			// 3000 GBP at par, annual: 3000 of ARR.
			{Month: "2026-12", Count: 1, Won: 3000, ExpansionRenewal: 3000, NewARR: 3000, DealIDs: []string{"d04"}},
		},
		Total: DashBooking{Month: "total", Count: 2, Won: 5000, NewBusiness: 2000, ExpansionRenewal: 3000, NewARR: 27000,
			DealIDs: []string{"d03", "d04"}},
	}
	eq(t, "bookings", d.Bookings, want)
}

func TestCRMDashboardBookingsARRAndDealTypes(t *testing.T) {
	ds := Dataset{Settings: Settings{Currency: "USD", FX: map[string]float64{"EUR": 2}}}
	won := func(id, typ string, amt float64, cur string, bl Billing, items ...LineItem) Deal {
		return Deal{ID: id, Status: DealWon, DealType: typ, Amount: amt, Currency: cur, Billing: bl, Items: items,
			WonAt: "2026-12-01T00:00:00Z"}
	}
	ds.CRM.Deals = []Deal{
		won("a", "expansion", 100, "EUR", BillingMonthly),
		won("b", "services", 50, "", BillingOneTime),
		won("c", "", 10, "", ""),
		// Items carry their own billing; an item without one takes the deal's.
		won("d", "new_business", 0, "", BillingAnnual,
			LineItem{Quantity: 1, UnitPrice: 100, Billing: BillingMonthly},
			LineItem{Quantity: 2, UnitPrice: 50, DiscountPct: 50},
			LineItem{Quantity: 1, UnitPrice: 30, Billing: BillingOneTime}),
	}
	d := BuildCRMDashboard(ds, DashboardQuery{From: "2026-12-01", To: "2026-12-31"}, dashNow)
	want := DashBooking{Month: "total", Count: 4, Won: 200 + 50 + 10 + 180, NewBusiness: 180, ExpansionRenewal: 200,
		Other: 60, NewARR: 200*12 + 100*12 + 50, DealIDs: []string{"a", "b", "c", "d"}}
	eq(t, "total", d.Bookings.Total, want)
}

func TestCRMDashboardWinRate(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := DashWinRate{
		// d03 took 41 days, d04 92: the median of two is their mean.
		Period: DashWinGroup{Key: "period", Won: 2, Lost: 2, Rate: dashF(0.5), WonAmount: 5000,
			MedianDaysToWin: dashF(66.5), DealIDs: []string{"d03", "d04", "d05", "d06"}},
		Months: []DashWinGroup{
			{Key: "2026-10", Lost: 1, Rate: dashF(0), DealIDs: []string{"d06"}},
			{Key: "2026-11", Won: 1, Lost: 1, Rate: dashF(0.5), WonAmount: 2000, MedianDaysToWin: dashF(41), DealIDs: []string{"d03", "d05"}},
			{Key: "2026-12", Won: 1, Rate: dashF(1), WonAmount: 3000, MedianDaysToWin: dashF(92), DealIDs: []string{"d04"}},
		},
		BySource: []DashWinGroup{
			{Key: "dream100", Won: 1, Lost: 1, Rate: dashF(0.5), WonAmount: 2000, MedianDaysToWin: dashF(41), DealIDs: []string{"d03", "d05"}},
			{Key: "event", Lost: 1, Rate: dashF(0), DealIDs: []string{"d06"}},
			{Key: "none", Won: 1, Rate: dashF(1), WonAmount: 3000, MedianDaysToWin: dashF(92), DealIDs: []string{"d04"}},
		},
		BySegment: []DashWinGroup{
			{Key: "dream100", Won: 1, Lost: 1, Rate: dashF(0.5), WonAmount: 2000, MedianDaysToWin: dashF(41), DealIDs: []string{"d03", "d05"}},
			{Key: "integrator", Won: 1, Rate: dashF(1), WonAmount: 3000, MedianDaysToWin: dashF(92), DealIDs: []string{"d04"}},
			// A deal on a person alone takes the person's segment.
			{Key: "science", Lost: 1, Rate: dashF(0), DealIDs: []string{"d06"}},
		},
	}
	eq(t, "win rate", d.WinRate, want)
}

func TestCRMDashboardConversion(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := []DashConversion{
		{PipelineID: "part", Name: "Partners", Stages: []DashStageConversion{{StageID: "p1", Name: "Intro", DealIDs: []string{}}},
			ExcludedIDs: []string{}},
		{PipelineID: "sales", Name: "Sales", Stages: []DashStageConversion{
			// d02 and d03 moved on; d05 went to the lost stage, which is no
			// step forward; d01 and d11 are still there and have no time yet.
			{StageID: "s1", Name: "Qualified", Entered: 5, Advanced: 2, Rate: dashF(0.4), MedianDays: dashF(10),
				DealIDs: []string{"d01", "d02", "d03", "d05", "d11"}},
			// d03 was won from it (31 days), d04 too (31), d02 moved on (10).
			{StageID: "s2", Name: "Proposal", Entered: 4, Advanced: 3, Rate: dashF(0.75), MedianDays: dashF(31),
				DealIDs: []string{"d02", "d03", "d04", "d10"}},
			{StageID: "s3", Name: "Negotiation", Entered: 1, Advanced: 0, Rate: dashF(0), DealIDs: []string{"d02"}},
		}, ExcludedIDs: []string{}},
	}
	eq(t, "conversion", d.Conversion, want)
}

func TestCRMDashboardConversionCountsOnlyEntriesInThePeriodAndOtherPipelines(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Deals = []Deal{{ID: "x", PipelineID: "sales", StageID: "s2", Status: DealOpen, StageHistory: []StageEntry{
		{StageID: "s1", At: "2026-09-01T00:00:00Z"}, // before the period
		{PipelineID: "part", StageID: "p1", At: "2026-11-01T00:00:00Z"},
		{StageID: "s2", At: "2026-11-03T00:00:00Z"},
	}}}
	d := BuildCRMDashboard(ds, dashPeriod, dashNow)
	p1 := d.Conversion[0].Stages[0]
	// The move to another pipeline is no step forward in the first; the
	// time in it runs to the next entry all the same.
	eq(t, "p1", []any{p1.Entered, p1.Advanced, *p1.MedianDays}, []any{1, 0, 2.0})
	s := d.Conversion[1].Stages
	eq(t, "sales", []int{s[0].Entered, s[1].Entered, s[1].Advanced}, []int{0, 1, 0})
}

func TestCRMDashboardLostReasons(t *testing.T) {
	d := dashBuild(dashPeriod)
	eq(t, "lost", d.LostReasons, []DashLostReason{
		{Reason: "No budget", Count: 1, Amount: 400, DealIDs: []string{"d05"}},
		{Reason: "none", Count: 1, Amount: 0, DealIDs: []string{"d06"}},
	})
}

func TestCRMDashboardSources(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := DashSources{
		BySource: []DashSourceRow{
			{Key: "dream100", Deals: 3, Pipeline: 1000, Won: 2000, DealIDs: []string{"d01", "d03", "d05"}},
			{Key: "inbound", Leads: 1, Deals: 1, Pipeline: 1000, DealIDs: []string{"d02", "d07"}},
			{Key: "none", Deals: 2, Pipeline: 200, DealIDs: []string{"d08", "d10"}},
			{Key: "event", Deals: 1, DealIDs: []string{"d06"}},
		},
		ByCampaign: []DashSourceRow{
			{Key: "none", Deals: 6, Pipeline: 1200, Won: 2000, DealIDs: []string{"d01", "d03", "d05", "d06", "d08", "d10"}},
			{Key: "kubecon", Leads: 1, Deals: 1, Pipeline: 1000, DealIDs: []string{"d02", "d07"}},
		},
		ByForm: []DashSourceRow{
			{Key: "none", Deals: 6, Pipeline: 1200, Won: 2000, DealIDs: []string{"d01", "d03", "d05", "d06", "d08", "d10"}},
			{Key: "f1", Name: "Contact", Leads: 1, Deals: 1, Pipeline: 1000, DealIDs: []string{"d02", "d07"}},
		},
		ByDetail: []DashSourceRow{
			{Key: "none", Leads: 1, Deals: 7, Pipeline: 2200, Won: 2000, DealIDs: []string{"d01", "d02", "d03", "d05", "d06", "d07", "d08", "d10"}},
		},
	}
	eq(t, "sources", d.Sources, want)
}

func TestCRMDashboardHygiene(t *testing.T) {
	d := dashBuild(dashPeriod)
	d01 := DashDealRef{ID: "d01", Title: "Acme", Owner: "tym83", PipelineID: "sales", StageID: "s1", Amount: 1000, ExpectedClose: "2026-12-01"}
	d02 := DashDealRef{ID: "d02", Title: "Beta", Owner: "tym83", PipelineID: "sales", StageID: "s3", Amount: 1000, ExpectedClose: "2027-01-15"}
	d10 := DashDealRef{ID: "d10", Title: "Gamma again", Owner: "tym83", PipelineID: "sales", StageID: "s2", ExpectedClose: "2027-09-01"}
	past, rot1, rot2 := d01, d01, d02
	past.Days, rot1.Days, rot2.Days = 16, 46, 58
	want := DashHygiene{
		// d01 names no next step but has the open task a7.
		NoNextStep:        newHygieneList(),
		PastExpectedClose: DashHygieneList{Count: 1, Amount: 1000, DealIDs: []string{"d01"}, Deals: []DashDealRef{past}},
		// The longest in its stage first; d11 entered its stage yesterday.
		Rotting:  DashHygieneList{Count: 2, Amount: 2000, DealIDs: []string{"d02", "d01"}, Deals: []DashDealRef{rot2, rot1}},
		NoAmount: DashHygieneList{Count: 1, DealIDs: []string{"d10"}, Deals: []DashDealRef{d10}},
	}
	eq(t, "hygiene", d.Hygiene, want)
}

func TestCRMDashboardNoNextStepCountsOpenActivities(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Deals = []Deal{
		{ID: "named", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1, NextStep: "Send the offer"},
		{ID: "task", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1},
		{ID: "done", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1},
		{ID: "bare", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1},
		{ID: "won", PipelineID: "sales", StageID: "won", Status: DealWon, Amount: 1},
	}
	ds.CRM.Activities = []Activity{
		{ID: "a1", Kind: ActivityCall, Due: "2026-12-20", DealID: "task"},
		{ID: "a2", Kind: ActivityTask, Done: true, Due: "2026-12-01", DealID: "done"},
	}
	d := BuildCRMDashboard(ds, dashPeriod, dashNow)
	// Only an open activity is a next step; a done one is history.
	eq(t, "no next step", d.Hygiene.NoNextStep.DealIDs, []string{"bare", "done"})
}

func TestCRMDashboardRottingFallsBackToCreation(t *testing.T) {
	ds := dashFixture()
	ds.CRM.Deals = []Deal{
		{ID: "old", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1, NextStep: "x", CreatedAt: "2026-12-01T00:00:00Z"},
		{ID: "edge", PipelineID: "sales", StageID: "s1", Status: DealOpen, Amount: 1, NextStep: "x", CreatedAt: "2026-12-07T00:00:00Z"},
		{ID: "never", PipelineID: "sales", StageID: "s2", Status: DealOpen, Amount: 1, NextStep: "x", CreatedAt: "2020-01-01T00:00:00Z"},
	}
	d := BuildCRMDashboard(ds, dashPeriod, dashNow)
	// 16 days is past 10; 10 days and a half is not past 10 whole days; a
	// stage without rotting days never rots.
	eq(t, "rotting", d.Hygiene.Rotting.DealIDs, []string{"old"})
}

func TestCRMDashboardActivity(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := DashActivity{
		Weeks: []DashActivityWeek{
			// A done activity without done_at counts on its day.
			{Week: "2026-W50", WeekStart: "2026-12-07", Owner: "tym83", Meetings: 1, ActivityIDs: []string{"a4"}, DealIDs: []string{}},
			{Week: "2026-W51", WeekStart: "2026-12-14", Owner: "alice", Meetings: 1, ActivityIDs: []string{"a3"}, DealIDs: []string{}},
			{Week: "2026-W51", WeekStart: "2026-12-14", Owner: "tym83", Tasks: 1, Calls: 1, Other: 1,
				ActivityIDs: []string{"a1", "a2", "a5"}, DealIDs: []string{"d01", "d02"}},
		},
		Overdue: []DashOverdue{
			{ActivityID: "a9", Kind: ActivityTask, Subject: "Thank them", Owner: "alice", Due: "2026-12-01", DaysOverdue: 16, DealIDs: []string{"d09"}},
			{ActivityID: "a7", Kind: ActivityTask, Subject: "Send the offer", Owner: "tym83", Due: "2026-12-10", DaysOverdue: 7, DealIDs: []string{"d01"}},
		},
	}
	eq(t, "activity", d.Activity, want)
}

func TestCRMDashboardForms(t *testing.T) {
	d := dashBuild(dashPeriod)
	want := []DashForm{
		{FormID: "f1", Title: "Contact", Submissions: 3, WithDeal: 2, Spam: 1, DealIDs: []string{"d07", "d02"}, Weeks: []DashFormWeek{
			{Week: "2026-W50", WeekStart: "2026-12-07", Submissions: 1, WithDeal: 1, DealIDs: []string{"d02"}},
			{Week: "2026-W51", WeekStart: "2026-12-14", Submissions: 2, WithDeal: 1, DealIDs: []string{"d07"}},
		}},
		{FormID: "f2", Title: "CFP", DealIDs: []string{}, Weeks: []DashFormWeek{}},
		{FormID: "gone", Title: "gone", Submissions: 1, DealIDs: []string{}, Weeks: []DashFormWeek{
			{Week: "2026-W45", WeekStart: "2026-11-02", Submissions: 1, DealIDs: []string{}},
		}},
	}
	eq(t, "forms", d.Forms, want)
}

func TestCRMDashboardOutreach(t *testing.T) {
	d := dashBuild(dashPeriod)
	e := []string{}
	want := []DashOutreachLine{
		// c3 has a lost deal and an open one without an amount; d09 was won
		// before the period.
		{Segment: SegmentDream100, Companies: 2, CompaniesWithDeal: 2, OpenDeals: 2, Pipeline: 1000, WonDeals: 1, Won: 2000,
			CompanyIDs: []string{"c1", "c3"}, DealIDs: []string{"d01", "d03", "d10"}},
		// d08 is on a person of c2 and counts for the segment, not the company.
		{Segment: SegmentIntegrator, Companies: 1, CompaniesWithDeal: 1, OpenDeals: 2, Pipeline: 1200, WonDeals: 1, Won: 3000,
			CompanyIDs: []string{"c2"}, DealIDs: []string{"d02", "d04", "d08"}},
		{Segment: SegmentIndustry, CompanyIDs: e, DealIDs: e},
		{Segment: SegmentScience, CompanyIDs: e, DealIDs: e},
		{Segment: SegmentFoundation, CompanyIDs: e, DealIDs: e},
		{Segment: SegmentCommunity, CompanyIDs: e, DealIDs: e},
		{Segment: SegmentOther, CompanyIDs: e, DealIDs: e},
	}
	eq(t, "outreach", d.Outreach, want)
}

func TestCRMDashboardFilters(t *testing.T) {
	cases := []struct {
		name      string
		q         DashboardQuery
		pipelines []string // the funnel's deal ids per pipeline
		sources   []string // the deal ids of the sources block
		activity  []string // the activity ids counted or overdue
		outreach  []Segment
	}{
		{"pipeline", DashboardQuery{PipelineIDs: []string{"part"}}, []string{"part:d08"}, []string{"d08"},
			[]string{"a3", "a4"}, Segments},
		{"owner", DashboardQuery{Owners: []string{"alice"}}, []string{"part:d08", "sales:"}, []string{"d08"},
			// a9 is alice's but on a deal the filter leaves out.
			[]string{"a3"}, Segments},
		{"segment", DashboardQuery{Segments: []Segment{SegmentDream100}}, []string{"part:", "sales:d01,d10"},
			[]string{"d01", "d03", "d05", "d10"}, []string{"a1", "a3", "a4", "a5", "a7", "a9"}, []Segment{SegmentDream100}},
		{"segment none", DashboardQuery{Segments: []Segment{SegmentNone}}, []string{"part:", "sales:d11"},
			[]string{"d07"}, []string{"a3", "a4"}, []Segment{SegmentNone}},
		{"source", DashboardQuery{Sources: []string{"inbound"}}, []string{"part:", "sales:d02"}, []string{"d02", "d07"},
			[]string{"a2", "a3", "a4"}, Segments},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			q := c.q
			q.From, q.To = dashPeriod.From, dashPeriod.To
			d := dashBuild(q)
			var pl []string
			for _, p := range d.Pipelines {
				pl = append(pl, p.ID+":"+strings.Join(p.DealIDs, ","))
			}
			eq(t, "pipelines", pl, c.pipelines)
			src := []string{}
			for _, r := range d.Sources.BySource {
				src = append(src, r.DealIDs...)
			}
			sortStrings(src)
			eq(t, "sources", src, c.sources)
			acts := []string{}
			for _, w := range d.Activity.Weeks {
				acts = append(acts, w.ActivityIDs...)
			}
			for _, o := range d.Activity.Overdue {
				acts = append(acts, o.ActivityID)
			}
			sortStrings(acts)
			eq(t, "activity", acts, c.activity)
			var segs []Segment
			for _, o := range d.Outreach {
				segs = append(segs, o.Segment)
			}
			eq(t, "outreach", segs, c.outreach)
		})
	}
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func TestCRMDashboardMedian(t *testing.T) {
	cases := []struct {
		in   []float64
		want *float64
	}{
		{nil, nil},
		{[]float64{7}, dashF(7)},
		{[]float64{3, 1, 2}, dashF(2)},
		{[]float64{4, 1, 3, 2}, dashF(2.5)},
		{[]float64{1.04, 1.06}, dashF(1.1)},
	}
	for _, c := range cases {
		eq(t, "median", median(c.in), c.want)
	}
}

func TestCRMDashboardEmpty(t *testing.T) {
	d := BuildCRMDashboard(Dataset{}, DashboardQuery{}, dashNow)
	if d.Currency != "USD" || len(d.Forecast) != 9 || len(d.Bookings.Months) != 6 {
		t.Fatalf("fixed axes even when empty: %+v", d)
	}
	if d.WinRate.Period.Rate != nil || d.WinRate.Period.MedianDaysToWin != nil {
		t.Fatalf("no rates without closed deals: %+v", d.WinRate.Period)
	}
	if len(d.Outreach) != len(Segments) {
		t.Fatalf("every segment shows: %d", len(d.Outreach))
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, k := range []string{"unconverted_currencies", "pipelines", "conversion", "lost_reasons", "by_source",
		"by_campaign", "by_form", "weeks", "overdue", "forms", "deals", "deal_ids", "by_segment"} {
		if !strings.Contains(s, `"`+k+`":[]`) {
			t.Errorf("%s must be an empty JSON array: %s", k, s)
		}
	}
	for _, k := range []string{`"deal_ids":null`, `"deals":null`, `"weeks":null`, `"stages":null`} {
		if strings.Contains(s, k) {
			t.Errorf("%s in %s", k, s)
		}
	}
}

func TestCRMDashboardOwners(t *testing.T) {
	d := dashBuild(dashPeriod)
	type line struct{ Open, Won, Lost, OpenTasks, Overdue, NoNext int }
	got := map[string]line{}
	rates := map[string]float64{}
	for _, o := range d.Owners {
		got[o.Owner] = line{o.Open, o.Won, o.Lost, o.OpenTasks, o.OverdueTasks, o.NoNextStep}
		rates[o.Owner] = o.WinRate
	}
	// tym83: four open deals, d03 and d04 won and d05 and d06 lost in the
	// period (d09 was won before it), the tasks a7 (overdue) and a8.
	eq(t, "owners", got, map[string]line{
		"tym83": {Open: 4, Won: 2, Lost: 2, OpenTasks: 2, Overdue: 1},
		"alice": {Open: 1, OpenTasks: 1, Overdue: 1},
	})
	eq(t, "win rate", rates["tym83"], 0.5)
	if d.Owners[0].Owner != "tym83" {
		t.Errorf("the largest open pipeline first, got %q", d.Owners[0].Owner)
	}
}
