package sales

import (
	"testing"
	"time"
)

func intp(n int) *int { return &n }

func crmConfig() CRMConfig {
	return CRMConfig{Pipelines: []Pipeline{{ID: "p", Name: "Sales", Stages: []Stage{
		{ID: "s1", Name: "Qualified", Probability: 20, RottingDays: 10},
		{ID: "s2", Name: "Proposal", Probability: 60},
		{ID: "won", Name: "Client", Probability: 100, Kind: StageWon},
	}}}, Lists: DefaultLists()}
}

var crmNow = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

func TestDeriveDeal(t *testing.T) {
	st := DefaultSettings() // USD; EUR 1.08
	cases := []struct {
		name  string
		deal  Deal
		check func(t *testing.T, v DealView)
	}{
		{"stage probability, report currency, weighted and forecast",
			Deal{Status: DealOpen, PipelineID: "p", StageID: "s2", Amount: 1000, Currency: "EUR", CreatedAt: "2026-11-01"},
			func(t *testing.T, v DealView) {
				if v.AmountReport != 1080 || v.EffectiveProbability != 60 || v.Weighted != 648 || v.EffectiveForecast != ForecastBestCase {
					t.Fatalf("%+v", v)
				}
				if v.StageName != "Proposal" || v.PipelineName != "Sales" || v.StageKind != StageOpen || *v.AgeDays != 30 {
					t.Fatalf("%+v", v)
				}
			}},
		{"own probability and forecast win over the stage's",
			Deal{Status: DealOpen, PipelineID: "p", StageID: "s1", Amount: 100, Probability: intp(80), Forecast: ForecastOmitted},
			func(t *testing.T, v DealView) {
				if v.EffectiveProbability != 80 || v.Weighted != 80 || v.EffectiveForecast != ForecastOmitted {
					t.Fatalf("%+v", v)
				}
			}},
		{"a currency without a rate counts at par and is flagged",
			Deal{Status: DealOpen, Amount: 500, Currency: "JPY"},
			func(t *testing.T, v DealView) {
				if v.AmountReport != 500 || !v.FXMissing {
					t.Fatalf("%+v", v)
				}
			}},
		{"monthly billing: mrr and arr",
			Deal{Status: DealWon, Amount: 1000, Billing: BillingMonthly},
			func(t *testing.T, v DealView) {
				if v.MRR != 1000 || v.ARR != 12000 || v.Weighted != 1000 || v.EffectiveProbability != 100 || v.EffectiveForecast != "" {
					t.Fatalf("%+v", v)
				}
			}},
		{"line items carry their own billing",
			Deal{Status: DealOpen, Billing: BillingOneTime, Currency: "EUR", Items: []LineItem{
				{Product: "Support", Quantity: 1, UnitPrice: 12000, Billing: BillingAnnual},
				{Product: "Training", Quantity: 2, UnitPrice: 500}}},
			func(t *testing.T, v DealView) {
				if v.MRR != 1080 || v.ARR != 12960 {
					t.Fatalf("%+v", v)
				}
			}},
		{"rotting after the stage's days, counted from entering the stage",
			Deal{Status: DealOpen, PipelineID: "p", StageID: "s1", CreatedAt: "2026-10-01",
				StageHistory: []StageEntry{{StageID: "s2", At: "2026-10-01"}, {StageID: "s1", At: "2026-11-20"}}},
			func(t *testing.T, v DealView) {
				if *v.DaysInStage != 11 || !v.Rotting {
					t.Fatalf("%+v", v)
				}
			}},
		{"not rotting on the last day",
			Deal{Status: DealOpen, PipelineID: "p", StageID: "s1", CreatedAt: "2026-11-21"},
			func(t *testing.T, v DealView) {
				if *v.DaysInStage != 10 || v.Rotting {
					t.Fatalf("%+v", v)
				}
			}},
		{"a lost deal is never rotting, overdue or weighted",
			Deal{Status: DealLost, PipelineID: "p", StageID: "s1", CreatedAt: "2026-01-01", Amount: 10, NextStepAt: "2026-11-01", ExpectedClose: "2026-11-01"},
			func(t *testing.T, v DealView) {
				if v.Rotting || v.NextStepOverdue || v.PastExpectedClose || v.Weighted != 0 {
					t.Fatalf("%+v", v)
				}
			}},
		{"next step today is due, not overdue; past expected close",
			Deal{Status: DealOpen, NextStepAt: "2026-12-01", ExpectedClose: "2026-11-30"},
			func(t *testing.T, v DealView) {
				if !v.NextStepDue || v.NextStepOverdue || !v.PastExpectedClose {
					t.Fatalf("%+v", v)
				}
			}},
		{"a lead has no probability",
			Deal{Status: DealLead, Amount: 100},
			func(t *testing.T, v DealView) {
				if v.EffectiveProbability != 0 || v.Weighted != 0 || v.DaysInStage != nil {
					t.Fatalf("%+v", v)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { tc.check(t, DeriveDeal(tc.deal, crmConfig(), st, crmNow)) })
	}
}

func TestDeriveCRMCountsAndLayouts(t *testing.T) {
	d := Dataset{Settings: DefaultSettings()}
	d.CRM.Config = crmConfig()
	d.CRM.Config.Fields = []FieldDef{{Key: "budget", Entity: EntityDeal, Label: "Budget", Type: FieldMoney}}
	d.CRM.Deals = []Deal{{ID: "d", Status: DealOpen, CompanyID: "c"}}
	d.CRM.Activities = []Activity{{ID: "a1", DealID: "d", CompanyID: "c", PersonIDs: []string{"p"}}, {ID: "a2", CompanyID: "c", Done: true}}
	d.CRM.Notes = []Note{{ID: "n", DealID: "d", CompanyID: "c"}}
	d.CRM.Files = []File{{ID: "f", CompanyID: "c"}, {ID: "inline", CompanyID: "c", Inline: true}}
	v := DeriveCRM(d, d.Settings, crmNow)
	if c := v.Counts["c"]; c.Activities != 2 || c.OpenTasks != 1 || c.Notes != 1 || c.Files != 1 {
		t.Fatalf("company counts %+v", c)
	}
	if c := v.Counts["p"]; c.Activities != 1 {
		t.Fatalf("person counts %+v", c)
	}
	if c := v.Counts["d"]; c.Activities != 1 || c.Notes != 1 {
		t.Fatalf("deal counts %+v", c)
	}
	l := v.Layouts[EntityDeal]
	if len(l.Sections) != 2 || l.Sections[1].Fields[0] != "budget" {
		t.Fatalf("deal layout %+v", l)
	}
	if v.ReportCurrency != "USD" || len(v.Deals) != 1 {
		t.Fatalf("%+v", v)
	}
}

func TestDealActions(t *testing.T) {
	d := Dataset{Settings: DefaultSettings(), Companies: []Company{company("c")}, People: []Person{person("p", "c")}}
	d.CRM.Config = crmConfig()
	d.CRM.Deals = []Deal{
		{ID: "next", Title: "Next", Status: DealOpen, CompanyID: "c", PipelineID: "p", StageID: "s2", NextStep: "Send the proposal", NextStepAt: "2026-11-29", CreatedAt: "2026-11-28"},
		{ID: "rot", Title: "Rot", Status: DealOpen, CompanyID: "c", PipelineID: "p", StageID: "s1", NextStep: "x", NextStepAt: "2026-12-20", CreatedAt: "2026-11-01"},
		{ID: "late", Title: "Late", Status: DealOpen, PipelineID: "p", StageID: "s2", NextStepAt: "2026-12-20", ExpectedClose: "2026-11-15", CreatedAt: "2026-11-28"},
		// Rotting and its next step due: listed once, for the next step.
		{ID: "both", Title: "Both", Status: DealOpen, PipelineID: "p", StageID: "s1", NextStepAt: "2026-12-01", CreatedAt: "2026-10-01"},
		{ID: "won", Title: "Won", Status: DealWon, PipelineID: "p", StageID: "s1", NextStepAt: "2026-11-01", CreatedAt: "2026-01-01"},
	}
	d.CRM.Activities = []Activity{
		{ID: "today", Kind: ActivityCall, Subject: "Call Anna", Due: "2026-12-01", PersonIDs: []string{"p"}, DealID: "next", Owner: "tim"},
		{ID: "old", Kind: ActivityTask, Subject: "Write", Due: "2026-11-20", CompanyID: "c"},
		{ID: "later", Kind: ActivityTask, Subject: "Later", Due: "2026-12-02"},
		{ID: "done", Kind: ActivityTask, Subject: "Done", Due: "2026-11-20", Done: true},
	}
	v := Derive(d, day)
	due := group(t, v, ActionDealDue)
	var keys []string
	for _, it := range due {
		keys = append(keys, it.ActivityID+"/"+it.DealID)
	}
	want := []string{"old/", "/next", "today/next", "/both"}
	if len(keys) != len(want) {
		t.Fatalf("due rows %v", keys)
	}
	for i := range want {
		if keys[i] != want[i] {
			t.Fatalf("due rows %v, want %v", keys, want)
		}
	}
	call := due[2]
	if call.PersonID != "p" || call.CompanyID != "c" || call.Owner != "tim" || call.Category != SegmentDream100 || call.Reasons[1] != "Due today" {
		t.Fatalf("call row %+v", call)
	}
	if due[0].Reasons[1] != "Overdue by 11 days" {
		t.Fatalf("old row %+v", due[0])
	}
	stale := group(t, v, ActionStale)
	if len(stale) != 2 || stale[0].DealID != "rot" || stale[1].DealID != "late" {
		t.Fatalf("stale rows %+v", stale)
	}
	if stale[1].Reasons[1] != "Expected to close on 2026-11-15" || stale[1].Reasons[2] != "No next step" {
		t.Fatalf("late row %+v", stale[1])
	}
}
