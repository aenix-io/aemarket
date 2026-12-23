package sales

import (
	"math"
	"sort"
	"time"
)

// The CRM's derived view: what a deal's numbers come to in the report
// currency, how likely and how stale it is, and the counts of what hangs on
// each record. Pure: the service and the actions read it. Design:
// docs/design/crm.md, "Deal".

// DealView is a deal with what is derived from it on read, never stored.
type DealView struct {
	Deal
	PipelineName string    `json:"pipeline_name,omitempty"`
	StageName    string    `json:"stage_name,omitempty"`
	StageKind    StageKind `json:"stage_kind,omitempty"`
	// Proposal is a talk proposal, on a pipeline of kind PipelineCFP: the
	// sales screens leave it out.
	Proposal bool `json:"proposal,omitempty"`
	// AmountReport is the amount in ReportCurrency, by the fx table of
	// sales.yaml; a currency without a rate counts at par and sets
	// FXMissing, so the numbers skew visibly instead of hiding the deal.
	AmountReport   float64 `json:"amount_report"`
	ReportCurrency string  `json:"report_currency"`
	FXMissing      bool    `json:"fx_missing,omitempty"`
	// FX is the rate the amount converted at and where it comes from.
	FX FXUse `json:"fx"`
	// EffectiveProbability is the owner's own, else the stage's; a lead
	// has none.
	EffectiveProbability int `json:"effective_probability"`
	// Weighted is the report amount times the probability for an open
	// deal, the whole amount for a won one, nothing for a lost one or a
	// lead.
	Weighted float64 `json:"weighted"`
	// EffectiveForecast is the owner's category, else the probability's;
	// empty when the deal is not open.
	EffectiveForecast Forecast `json:"effective_forecast,omitempty"`
	// MRR and ARR are the recurring revenue in the report currency.
	MRR float64 `json:"mrr"`
	ARR float64 `json:"arr"`
	// DaysInStage counts from entering the current stage (else the
	// deal's creation); nil when neither is known.
	DaysInStage *int `json:"days_in_stage,omitempty"`
	// Rotting is an open deal left in its stage longer than the stage's
	// rotting days.
	Rotting bool `json:"rotting,omitempty"`
	AgeDays *int `json:"age_days,omitempty"`
	// NextStepOverdue is an open deal whose next step's day has passed;
	// NextStepDue one whose next step is today or past.
	NextStepOverdue bool `json:"next_step_overdue,omitempty"`
	NextStepDue     bool `json:"next_step_due,omitempty"`
	// PastExpectedClose is an open deal past the day expected to close.
	PastExpectedClose bool `json:"past_expected_close,omitempty"`
}

// RecordCounts are how many notes, activities, mail threads and files hang
// on one record.
type RecordCounts struct {
	Notes      int `json:"notes,omitempty"`
	Activities int `json:"activities,omitempty"`
	OpenTasks  int `json:"open_activities,omitempty"`
	Mail       int `json:"mail,omitempty"`
	Files      int `json:"files,omitempty"`
}

// CRMView is the CRM a client draws: the configuration with the resolved
// card layouts, the deals with their derived numbers, the activities and
// the counts per record (company, person or deal id).
type CRMView struct {
	Config         CRMConfig               `json:"config"`
	Layouts        map[FieldEntity]Layout  `json:"layouts"`
	ReportCurrency string                  `json:"report_currency"`
	Deals          []DealView              `json:"deals"`
	Activities     []Activity              `json:"activities"`
	Counts         map[string]RecordCounts `json:"counts"`
	Targets        map[string]CRMTarget    `json:"targets"`
}

// ToReport converts an amount to the report currency by the fx table; ok
// is false when the currency has no positive rate (the amount is then at
// par).
func ToReport(amount float64, currency string, st Settings) (float64, bool) {
	if currency == "" || currency == st.Currency {
		return amount, true
	}
	if rate, _, ok := st.Rate(currency); ok {
		return amount * rate, true
	}
	return amount, false
}

// FXUse says how a deal's money went into the report currency: at the
// rate fixed when the deal closed (Fixed, SetOn the close day) or at the fx
// table's rate (SetOn the day the rate was set). Missing is a currency
// without a positive rate, counted at par.
type FXUse struct {
	Currency string  `json:"currency"`
	Report   string  `json:"report"`
	Rate     float64 `json:"rate,omitempty"`
	SetOn    string  `json:"set_on,omitempty"`
	Fixed    bool    `json:"fixed,omitempty"`
	Missing  bool    `json:"missing,omitempty"`
}

// DealFX is the rate a deal's money converts at: a won or lost deal's own
// rate fixed at the close when it was fixed in today's report currency,
// else the fx table's. It is the one conversion of the deal views, the
// lists and the dashboards. Pure.
func DealFX(d Deal, st Settings) FXUse {
	u := FXUse{Currency: d.Currency, Report: st.Currency}
	if u.Currency == "" {
		u.Currency = st.Currency
	}
	closed := d.Status == DealWon || d.Status == DealLost
	if fx := d.ClosedFX; closed && fx != nil && fx.Report == st.Currency && fx.Rate > 0 {
		u.Rate, u.Fixed = fx.Rate, true
		at := d.WonAt
		if d.Status == DealLost {
			at = d.LostAt
		}
		u.SetOn = dayKey(at)
		return u
	}
	if u.Currency == st.Currency {
		u.Rate = 1
		return u
	}
	if rate, on, ok := st.Rate(u.Currency); ok {
		u.Rate, u.SetOn = rate, on
		return u
	}
	u.Rate, u.Missing = 1, true
	return u
}

// Convert puts an amount of the deal's currency into the report currency.
func (u FXUse) Convert(amount float64) float64 { return amount * u.Rate }

// round2 rounds money to cents.
func round2(x float64) float64 { return math.Round(x*100) / 100 }

// recurring is the monthly value of an amount paid by a billing; ok is
// false for a one-time payment.
func monthly(amount float64, b Billing) (float64, bool) {
	switch b {
	case BillingMonthly:
		return amount, true
	case BillingAnnual:
		return amount / 12, true
	}
	return 0, false
}

// DeriveDeal derives one deal's view on a day. Pure.
func DeriveDeal(d Deal, cfg CRMConfig, st Settings, now time.Time) DealView {
	st = st.Normalized()
	today := now.Format("2006-01-02")
	v := DealView{Deal: d, ReportCurrency: st.Currency}
	p, hasPipeline := cfg.Pipeline(d.PipelineID)
	var stage Stage
	hasStage := false
	if hasPipeline {
		v.PipelineName, v.Proposal = p.Name, p.Kind == PipelineCFP
		if s, _, ok := p.Stage(d.StageID); ok {
			stage, hasStage = s, true
			v.StageName = s.Name
			v.StageKind = s.Kind
			if v.StageKind == "" {
				v.StageKind = StageOpen
			}
		}
	}
	v.FX = DealFX(d, st)
	v.AmountReport, v.FXMissing = round2(v.FX.Convert(d.Amount)), v.FX.Missing
	switch {
	case d.Probability != nil:
		v.EffectiveProbability = *d.Probability
	case d.Status == DealWon:
		v.EffectiveProbability = 100
	case d.Status == DealLost:
		v.EffectiveProbability = 0
	case hasStage && d.Status == DealOpen:
		v.EffectiveProbability = stage.Probability
	}
	switch d.Status {
	case DealOpen:
		v.Weighted = round2(v.AmountReport * float64(v.EffectiveProbability) / 100)
		v.EffectiveForecast = d.Forecast
		if v.EffectiveForecast == "" {
			v.EffectiveForecast = ForecastFor(v.EffectiveProbability)
		}
	case DealWon:
		v.Weighted = v.AmountReport
	}
	// Recurring revenue: the items' own billing, else the deal's.
	mrr := 0.0
	if len(d.Items) > 0 {
		for _, li := range d.Items {
			b := li.Billing
			if b == "" {
				b = d.Billing
			}
			if m, ok := monthly(li.Total(), b); ok {
				mrr += m
			}
		}
	} else if m, ok := monthly(d.Amount, d.Billing); ok {
		mrr = m
	}
	if mrr != 0 {
		mrrReport := v.FX.Convert(mrr)
		v.MRR, v.ARR = round2(mrrReport), round2(mrrReport*12)
	}
	// Days in the stage: from the latest entry into it, else the creation.
	entered := ""
	for i := len(d.StageHistory) - 1; i >= 0; i-- {
		if h := d.StageHistory[i]; h.StageID == d.StageID && (h.PipelineID == "" || h.PipelineID == d.PipelineID) {
			entered = h.At
			break
		}
	}
	if entered == "" {
		entered = d.CreatedAt
	}
	if t, ok := Day(entered); ok && d.StageID != "" {
		n := daysBetween(t, now)
		v.DaysInStage = &n
	}
	if t, ok := Day(d.CreatedAt); ok {
		n := daysBetween(t, now)
		v.AgeDays = &n
	}
	if d.Status == DealOpen {
		v.Rotting = hasStage && stage.RottingDays > 0 && v.DaysInStage != nil && *v.DaysInStage > stage.RottingDays
		if k := dayKey(d.NextStepAt); k != "" {
			v.NextStepOverdue = k < today
			v.NextStepDue = k <= today
		}
		if k := dayKey(d.ExpectedClose); k != "" {
			v.PastExpectedClose = k < today
		}
	}
	return v
}

// ActivityAt is the moment an activity sorts by on a timeline: when it was
// done, else its day, else its creation.
func ActivityAt(a Activity) string {
	switch {
	case a.Done && a.DoneAt != "":
		return a.DoneAt
	case a.Due != "":
		if a.DueTime != "" {
			return a.Due + "T" + a.DueTime
		}
		return a.Due
	}
	return a.CreatedAt
}

// ActivityOverdueDays is how many days an open activity is past its day:
// 0 on the day, negative before it; ok is false for a done one or one
// without a day.
func ActivityOverdueDays(a Activity, now time.Time) (int, bool) {
	if a.Done {
		return 0, false
	}
	t, ok := Day(a.Due)
	if !ok {
		return 0, false
	}
	return daysBetween(t, now), true
}

// DeriveCRM builds the CRM view of a dataset on a day. Pure.
func DeriveCRM(d Dataset, st Settings, now time.Time) CRMView {
	st = st.Normalized()
	cfg := d.CRM.Config
	cfg.Pipelines = orEmpty(cfg.Pipelines)
	cfg.Fields = orEmpty(cfg.Fields)
	cfg.Layouts = orEmpty(cfg.Layouts)
	cfg.Lists.LostReasons = orEmpty(cfg.Lists.LostReasons)
	cfg.Lists.DealTypes = orEmpty(cfg.Lists.DealTypes)
	cfg.Lists.Sources = orEmpty(cfg.Lists.Sources)
	cfg.Lists.Products = orEmpty(cfg.Lists.Products)
	v := CRMView{Config: cfg, Layouts: map[FieldEntity]Layout{}, ReportCurrency: st.Currency, Counts: map[string]RecordCounts{},
		Targets: map[string]CRMTarget{}}
	for _, e := range FieldEntities {
		var stored *Layout
		for i := range cfg.Layouts {
			if cfg.Layouts[i].Entity == e {
				stored = &cfg.Layouts[i]
			}
		}
		v.Layouts[e] = ResolveLayout(e, stored, cfg.Fields)
	}
	for k, t := range st.CRMTargets {
		v.Targets[k] = t
	}
	v.Deals = make([]DealView, 0, len(d.CRM.Deals))
	for _, x := range d.CRM.Deals {
		v.Deals = append(v.Deals, DeriveDeal(x, cfg, st, now))
	}
	sort.SliceStable(v.Deals, func(i, j int) bool {
		if v.Deals[i].CreatedAt != v.Deals[j].CreatedAt {
			return v.Deals[i].CreatedAt > v.Deals[j].CreatedAt
		}
		return v.Deals[i].ID < v.Deals[j].ID
	})
	v.Activities = orEmpty(append([]Activity(nil), d.CRM.Activities...))
	sort.SliceStable(v.Activities, func(i, j int) bool {
		a, b := ActivityAt(v.Activities[i]), ActivityAt(v.Activities[j])
		if a != b {
			return a < b
		}
		return v.Activities[i].ID < v.Activities[j].ID
	})
	count := func(f func(*RecordCounts), ids ...string) {
		seen := map[string]bool{}
		for _, id := range ids {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			c := v.Counts[id]
			f(&c)
			v.Counts[id] = c
		}
	}
	for _, a := range d.CRM.Activities {
		open := !a.Done
		count(func(c *RecordCounts) {
			c.Activities++
			if open {
				c.OpenTasks++
			}
		}, append([]string{a.DealID, a.CompanyID}, a.PersonIDs...)...)
	}
	for _, n := range d.CRM.Notes {
		count(func(c *RecordCounts) { c.Notes++ }, append([]string{n.DealID, n.CompanyID}, n.PersonIDs...)...)
	}
	for _, m := range d.CRM.Mail {
		count(func(c *RecordCounts) { c.Mail++ }, append([]string{m.DealID, m.CompanyID}, m.PersonIDs...)...)
	}
	for _, f := range d.CRM.Files {
		if f.Inline {
			continue
		}
		count(func(c *RecordCounts) { c.Files++ }, append([]string{f.DealID, f.CompanyID}, f.PersonIDs...)...)
	}
	return v
}
