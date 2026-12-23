package sales

import (
	"fmt"
	"sort"
)

// The CRM's two groups of Actions: what is due on the deals today (the
// activities due or overdue and the open deals' next steps) and the deals
// going stale (rotting in a stage or past the expected close). Design:
// docs/design/crm.md, "aemarket integration".

// dueLine says when something was due, in words.
func dueLine(overdue int) string {
	switch {
	case overdue <= 0:
		return "Due today"
	case overdue == 1:
		return "Overdue by 1 day"
	}
	return fmt.Sprintf("Overdue by %d days", overdue)
}

// crmItem is a row about a company and/or a person of the CRM.
func (b *actionBuilder) crmItem(companyID string, personIDs []string, owner string, reasons ...string) ActionItem {
	it := ActionItem{CompanyID: companyID, Owner: owner, Reasons: orEmpty(reasons), Category: SegmentOther}
	if c, ok := b.companies[companyID]; ok {
		it.Category, it.Warmth, it.Interest = c.Segment, c.Warmth, c.Interest
		if it.Owner == "" {
			it.Owner = c.Owner
		}
	}
	if len(personIDs) > 0 {
		it.PersonID = personIDs[0]
		for _, p := range b.v.People {
			if p.ID == it.PersonID {
				if companyID == "" {
					it.Category, it.CompanyID = p.Category, p.CompanyID
				}
				if it.Owner == "" {
					it.Owner = p.Owner
				}
			}
		}
	}
	return it
}

// dealsDue: the open activities due today or before, and the open deals
// whose next step is due, the oldest first.
func (b *actionBuilder) dealsDue() {
	deals := map[string]DealView{}
	for _, d := range b.v.CRM.Deals {
		deals[d.ID] = d
	}
	type row struct {
		day string
		key string
		it  ActionItem
	}
	var rows []row
	for _, a := range b.v.CRM.Activities {
		over, ok := ActivityOverdueDays(a, b.now)
		if !ok || over < 0 {
			continue
		}
		company := a.CompanyID
		reasons := []string{string(a.Kind) + ": " + a.Subject, dueLine(over)}
		if d, ok := deals[a.DealID]; ok {
			reasons = append(reasons, "Deal: "+d.Title)
			if company == "" {
				company = d.CompanyID
			}
		}
		it := b.crmItem(company, a.PersonIDs, a.Owner, reasons...)
		it.ActivityID, it.DealID = a.ID, a.DealID
		rows = append(rows, row{day: a.Due, key: "a:" + a.ID, it: it})
	}
	for _, d := range b.v.CRM.Deals {
		if !d.NextStepDue || d.Proposal {
			continue
		}
		step := d.NextStep
		if step == "" {
			step = "a next step"
		}
		t, _ := Day(d.NextStepAt)
		it := b.crmItem(d.CompanyID, d.PersonIDs, d.Owner, "Next step: "+step, dueLine(daysBetween(t, b.now)), "Deal: "+d.Title)
		it.DealID = d.ID
		rows = append(rows, row{day: dayKey(d.NextStepAt), key: "d:" + d.ID, it: it})
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].day != rows[j].day {
			return rows[i].day < rows[j].day
		}
		return rows[i].key < rows[j].key
	})
	for _, r := range rows {
		b.add(ActionDealDue, r.key, r.it)
	}
}

// dealsStale: the open deals rotting in their stage or past the day they
// were expected to close, the longest in their stage first. A deal already
// listed for its next step is not listed again.
func (b *actionBuilder) dealsStale() {
	var stale []DealView
	for _, d := range b.v.CRM.Deals {
		if d.Status == DealOpen && !d.Proposal && (d.Rotting || d.PastExpectedClose) {
			stale = append(stale, d)
		}
	}
	sort.SliceStable(stale, func(i, j int) bool {
		a, c := derefInt(stale[i].DaysInStage), derefInt(stale[j].DaysInStage)
		if a != c {
			return a > c
		}
		return lessName(stale[i].Title, stale[j].Title)
	})
	for _, d := range stale {
		reasons := []string{"Deal: " + d.Title}
		if d.Rotting {
			reasons = append(reasons, fmt.Sprintf("In %s for %d days", d.StageName, derefInt(d.DaysInStage)))
		}
		if d.PastExpectedClose {
			reasons = append(reasons, "Expected to close on "+dayKey(d.ExpectedClose))
		}
		if d.NextStep == "" {
			reasons = append(reasons, "No next step")
		}
		it := b.crmItem(d.CompanyID, d.PersonIDs, d.Owner, reasons...)
		it.DealID = d.ID
		b.add(ActionStale, "d:"+d.ID, it)
	}
}
