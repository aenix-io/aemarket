package sales

import (
	"testing"
	"time"
)

// fxDataset is one closed EUR deal with the rate fixed at its close, an
// open EUR deal on the table's rate and an open GBP deal whose rate is 0.
func fxDataset(eur float64) Dataset {
	return Dataset{
		Settings: Settings{Currency: "USD", FX: map[string]float64{"EUR": eur, "GBP": 0},
			FXDates: map[string]string{"EUR": "2026-04-09"}},
		CRM: CRMData{
			Config: CRMConfig{Pipelines: []Pipeline{{ID: "p", Name: "P", Stages: []Stage{
				{ID: "s1", Name: "Open", Probability: 50},
				{ID: "won", Name: "Won", Kind: StageWon},
			}}}},
			Deals: []Deal{
				{ID: "won", PipelineID: "p", StageID: "won", Status: DealWon, Amount: 1000, Currency: "EUR",
					ClosedFX: &ClosedFX{Report: "USD", Rate: 1.08}, CreatedAt: "2026-11-01T00:00:00Z", WonAt: "2026-12-02T10:00:00Z"},
				{ID: "open", PipelineID: "p", StageID: "s1", Status: DealOpen, Amount: 100, Currency: "EUR", CreatedAt: "2026-12-01T00:00:00Z"},
				{ID: "gbp", PipelineID: "p", StageID: "s1", Status: DealOpen, Amount: 1000, Currency: "GBP", CreatedAt: "2026-12-01T00:00:00Z"},
			},
		},
	}
}

func TestCRMDashboardClosedDealsKeepTheirFixedRate(t *testing.T) {
	q := DashboardQuery{From: "2026-12-01", To: "2026-12-17"}
	for _, eur := range []float64{1.08, 1.25} {
		ds := fxDataset(eur)
		d := BuildCRMDashboard(ds, q, dashNow)
		// The won deal books 1080 whatever today's EUR rate is, the same
		// number its card shows.
		eq(t, "won", d.Bookings.Total.Won, 1080.0)
		view := DeriveDeal(ds.CRM.Deals[0], ds.CRM.Config, ds.Settings, dashNow)
		eq(t, "card", view.AmountReport, 1080.0)
		eq(t, "card fx", view.FX, FXUse{Currency: "EUR", Report: "USD", Rate: 1.08, SetOn: "2026-12-02", Fixed: true})
		eq(t, "win group", d.WinRate.Period.WonAmount, 1080.0)
		// The open EUR deal follows the table; the GBP one, whose rate is
		// 0, counts at par and is flagged instead of counting as nothing.
		eq(t, "open", d.Pipelines[0].Amount, 100*eur+1000)
	}
	d := BuildCRMDashboard(fxDataset(1.25), q, dashNow)
	eq(t, "unconverted", d.UnconvertedCurrencies, []string{"GBP"})
	eq(t, "missing", d.FXMissing, []DashFXMissing{{Currency: "GBP", Deals: 1, DealIDs: []string{"gbp"}}})
	eq(t, "rates", d.Rates, []DashRate{
		{Currency: "EUR", Rate: 1.25, SetOn: "2026-04-09", TableDeals: 1, FixedDeals: 1},
		{Currency: "GBP", TableDeals: 0},
	})
}

func TestDealFX(t *testing.T) {
	st := Settings{Currency: "USD", FX: map[string]float64{"EUR": 1.25, "CHF": -1}, FXDates: map[string]string{"EUR": "2026-04-09"}}
	cases := []struct {
		name string
		d    Deal
		want FXUse
	}{
		{"report currency", Deal{Status: DealOpen, Currency: "USD"}, FXUse{Currency: "USD", Report: "USD", Rate: 1}},
		{"no currency", Deal{Status: DealOpen}, FXUse{Currency: "USD", Report: "USD", Rate: 1}},
		{"table", Deal{Status: DealOpen, Currency: "EUR"}, FXUse{Currency: "EUR", Report: "USD", Rate: 1.25, SetOn: "2026-04-09"}},
		{"negative rate", Deal{Status: DealOpen, Currency: "CHF"}, FXUse{Currency: "CHF", Report: "USD", Rate: 1, Missing: true}},
		{"unknown", Deal{Status: DealOpen, Currency: "JPY"}, FXUse{Currency: "JPY", Report: "USD", Rate: 1, Missing: true}},
		{"lost, fixed", Deal{Status: DealLost, Currency: "EUR", LostAt: "2026-05-01 10:00:00", ClosedFX: &ClosedFX{Report: "USD", Rate: 1.1}},
			FXUse{Currency: "EUR", Report: "USD", Rate: 1.1, SetOn: "2026-05-01", Fixed: true}},
		// Fixed in another report currency: today's table applies.
		{"fixed elsewhere", Deal{Status: DealWon, Currency: "EUR", ClosedFX: &ClosedFX{Report: "CHF", Rate: 0.9}},
			FXUse{Currency: "EUR", Report: "USD", Rate: 1.25, SetOn: "2026-04-09"}},
		// Opened again: the stale fixed rate no longer counts.
		{"reopened", Deal{Status: DealOpen, Currency: "EUR", ClosedFX: &ClosedFX{Report: "USD", Rate: 1.1}},
			FXUse{Currency: "EUR", Report: "USD", Rate: 1.25, SetOn: "2026-04-09"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { eq(t, c.name, DealFX(c.d, st), c.want) })
	}
	if _, ok := ToReport(10, "GBP", Settings{Currency: "USD", FX: map[string]float64{"GBP": 0}}); ok {
		t.Fatal("a zero rate converts")
	}
}

func TestCRMDashboardTimeZoneAndWeekStart(t *testing.T) {
	prague, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Skip("no zone database:", err)
	}
	ds := Dataset{Settings: Settings{Currency: "USD"}}
	ds.CRM.Deals = []Deal{
		// 00:30 on 1 January in Prague is still 31 December in UTC.
		{ID: "ny", Status: DealWon, Amount: 10, CreatedAt: "2026-12-01T00:00:00Z", WonAt: "2026-12-31T23:30:00Z"},
	}
	ds.CRM.Activities = []Activity{
		// Monday 14 December, 00:30 in Prague; Sunday 23:30 in UTC.
		{ID: "a", Kind: ActivityCall, Done: true, DoneAt: "2026-12-13T23:30:00Z", Owner: "tym83"},
	}
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	q := DashboardQuery{From: "2026-12-01", To: "2027-01-02"}

	utc := BuildCRMDashboard(ds, q, now)
	eq(t, "utc week", []string{utc.Activity.Weeks[0].Week, utc.Activity.Weeks[0].WeekStart}, []string{"2026-W50", "2026-12-07"})
	eq(t, "utc booking month", utc.Bookings.Total.DealIDs, []string{"ny"})
	eq(t, "utc december", utc.Bookings.Months[0].Count, 1)

	q.Location = prague
	d := BuildCRMDashboard(ds, q, now)
	eq(t, "zone", d.TimeZone, "Europe/Prague")
	eq(t, "prague week", []string{d.Activity.Weeks[0].Week, d.Activity.Weeks[0].WeekStart}, []string{"2026-W51", "2026-12-14"})
	eq(t, "prague months", []int{d.Bookings.Months[0].Count, d.Bookings.Months[1].Count}, []int{0, 1})
	eq(t, "prague january", d.Bookings.Months[1].Month, "2027-01")
	// The period's first day begins at midnight in Prague, so the win at
	// 00:30 on 1 January falls in a period starting that day.
	q.From = "2027-01-01"
	eq(t, "from", BuildCRMDashboard(ds, q, now).Bookings.Total.Count, 1)

	// Weeks starting on Sunday: the call on Monday 00:30 belongs to the
	// week from Sunday 13 December, named after the Monday in it.
	ds.Settings.WeekStart = WeekSunday
	q.From = "2026-12-01"
	d = BuildCRMDashboard(ds, q, now)
	eq(t, "sunday week", []string{d.Activity.Weeks[0].Week, d.Activity.Weeks[0].WeekStart, d.WeekStart},
		[]string{"2026-W51", "2026-12-13", "sunday"})
}

func TestCRMDashboardTodayFollowsTheZone(t *testing.T) {
	prague, err := time.LoadLocation("Europe/Prague")
	if err != nil {
		t.Skip("no zone database:", err)
	}
	ds := Dataset{Settings: Settings{Currency: "USD"}}
	ds.CRM.Config.Pipelines = []Pipeline{{ID: "p", Stages: []Stage{{ID: "s", Probability: 10}}}}
	ds.CRM.Deals = []Deal{{ID: "x", PipelineID: "p", StageID: "s", Status: DealOpen, Amount: 1, ExpectedClose: "2026-12-31",
		CreatedAt: "2026-12-01T00:00:00Z"}}
	// 00:30 on 1 January in Prague: the deal expected on 31 December is
	// overdue there, while in UTC it is still the day.
	now := time.Date(2026, 12, 31, 23, 30, 0, 0, time.UTC)
	eq(t, "utc", BuildCRMDashboard(ds, DashboardQuery{}, now).Hygiene.PastExpectedClose.Count, 0)
	d := BuildCRMDashboard(ds, DashboardQuery{Location: prague}, now)
	eq(t, "prague", []int{d.Hygiene.PastExpectedClose.Count, d.Hygiene.PastExpectedClose.Deals[0].Days}, []int{1, 1})
	eq(t, "prague forecast", d.Forecast[0].DealIDs, []string{"x"})
	eq(t, "prague period", []string{d.From, d.To}, []string{"2026-08-01", "2027-01-01"})
}

func TestCRMDashboardSourceNone(t *testing.T) {
	d := dashBuild(DashboardQuery{From: "2026-10-01", To: "2026-12-17", Sources: []string{"none"}})
	var ids []string
	for _, p := range d.Pipelines {
		ids = append(ids, p.DealIDs...)
	}
	// The open deals without a source, the way the none row counts them.
	eq(t, "open", ids, []string{"d08", "d10", "d11"})
	eq(t, "by source", len(d.Sources.BySource), 1)
	eq(t, "key", d.Sources.BySource[0].Key, "none")
	eq(t, "win rate", d.WinRate.BySource[0].Key, "none")
	// Several values combine as for the other filters.
	d = dashBuild(DashboardQuery{From: "2026-10-01", To: "2026-12-17", Sources: []string{"none", "inbound"}})
	keys := []string{}
	for _, r := range d.Sources.BySource {
		keys = append(keys, r.Key)
	}
	eq(t, "keys", len(keys), 2)
}

func TestCRMDashboardConversionLeavesOutReconstructedHistory(t *testing.T) {
	ds := dashFixture()
	// d02 and d05 came from Pipedrive: their histories are rebuilt.
	for i := range ds.CRM.Deals {
		if id := ds.CRM.Deals[i].ID; id == "d02" || id == "d05" {
			ds.CRM.Deals[i].PipedriveID = 100 + i
		}
	}
	d := BuildCRMDashboard(ds, dashPeriod, dashNow)
	sales := d.Conversion[1]
	eq(t, "excluded", []any{sales.Excluded, sales.ExcludedIDs}, []any{2, []string{"d02", "d05"}})
	s1 := sales.Stages[0]
	// Without them: d03 moved on, d01 and d11 stay; the time is d03's ten
	// days.
	eq(t, "s1", []any{s1.Entered, s1.Advanced, s1.DealIDs, *s1.MedianDays}, []any{3, 1, []string{"d01", "d03", "d11"}, 10.0})
	eq(t, "s3", sales.Stages[2].Entered, 0)
	eq(t, "partners", d.Conversion[0].Excluded, 0)
	// The other blocks still count the imported deals.
	eq(t, "lost", d.LostReasons[0].DealIDs, []string{"d05"})
}

func TestSettingsRateAndWeekStart(t *testing.T) {
	st := Settings{FX: map[string]float64{"EUR": 1.1, "GBP": 0}, FXDates: map[string]string{"EUR": "2026-01-02"}}
	if r, on, ok := st.Rate("EUR"); !ok || r != 1.1 || on != "2026-01-02" {
		t.Fatalf("EUR: %v %v %v", r, on, ok)
	}
	if _, _, ok := st.Rate("GBP"); ok {
		t.Fatal("a zero rate is a rate")
	}
	eq(t, "default", Settings{}.Normalized().WeekStart, WeekMonday)
	eq(t, "unknown", Settings{WeekStart: "friday"}.Normalized().WeekStart, WeekMonday)
	eq(t, "sunday", Settings{WeekStart: WeekSunday}.Normalized().WeekStart, WeekSunday)
}
