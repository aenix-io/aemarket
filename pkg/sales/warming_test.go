package sales

import (
	"fmt"
	"reflect"
	"testing"
)

// warmFixture is many Dream 100 and integrator companies with eight cold
// people each, and a research batch of two so its rotation would starve the
// old list.
func warmFixture(companies, perCompany, perDay int) Dataset {
	st := DefaultSettings()
	st.BatchSize = 2
	st.WarmPerDay = perDay
	d := Dataset{Settings: st}
	roles := []Role{RoleDecisionMaker, RoleChampion, RoleTechnical, RoleInfluencer, RoleUser}
	for i := 0; i < companies; i++ {
		c := Company{ID: fmt.Sprintf("c%03d", i), Name: fmt.Sprintf("Company %03d", i), Segment: SegmentDream100, Tier: 1 + i%3}
		if i%2 == 1 {
			c.Segment = SegmentIntegrator
		}
		d.Companies = append(d.Companies, c)
		for j := 0; j < perCompany; j++ {
			d.People = append(d.People, Person{ID: fmt.Sprintf("%s-p%d", c.ID, j), Name: fmt.Sprintf("%s person %d", c.Name, j), CompanyID: c.ID, Role: roles[j%len(roles)]})
		}
	}
	return d
}

func startIDs(t *testing.T, v View) []string { t.Helper(); return itemIDs(group(t, v, ActionStart)) }

// keep is what the service does once a day: the day's new people are
// written down as queued.
func keep(d *Dataset, v View) {
	fresh := map[string]bool{}
	for _, id := range v.Today.StartNew {
		fresh[id] = true
	}
	for i := range d.People {
		if fresh[d.People[i].ID] {
			d.People[i].StartQueued = v.Today.Date
		}
	}
}

func personIndex(d Dataset, id string) int {
	for i, p := range d.People {
		if p.ID == id {
			return i
		}
	}
	return -1
}

// TestStartWarmingAccumulates simulates thirty days: every day the list
// shown is yesterday's list, plus the day's new people, minus the people
// worked yesterday (touched, snoozed or excluded). Some people are never
// worked and are still listed on day thirty; a person with a post stays
// until the comment is logged; the research batch's rotation takes no one
// out.
func TestStartWarmingAccumulates(t *testing.T) {
	const perDay = 30
	d := warmFixture(120, 8, perDay) // 960 people: the pool lasts 32 days
	start, _ := Day(day)
	prev, workedYesterday := 0, 0
	neverWorked := map[string]bool{}
	var posted string
	for n := 0; n < 30; n++ {
		today := start.AddDate(0, 0, n).Format("2006-01-02")
		v := Derive(d, today)
		ids := startIDs(t, v)
		newToday := len(v.Today.StartNew)
		if newToday != perDay {
			t.Fatalf("day %d: %d new people, want the day's %d while the pool lasts", n, newToday, perDay)
		}
		if want := prev - workedYesterday + newToday; len(ids) != want {
			t.Fatalf("day %d: %d listed, want %d = %d yesterday - %d worked + %d new", n, len(ids), want, prev, workedYesterday, newToday)
		}
		listed := map[string]bool{}
		for _, id := range ids {
			listed[id] = true
		}
		for id := range neverWorked {
			if !listed[id] {
				t.Fatalf("day %d: %s, shown earlier and never worked, dropped out", n, id)
			}
		}
		if posted != "" && !listed[posted] {
			t.Fatalf("day %d: %s has a post and no comment yet, yet left the list", n, posted)
		}
		keep(&d, v)
		// The same day derived again, after the day's queue is written
		// down, lists the same people in the same order.
		if again := startIDs(t, Derive(d, today)); !reflect.DeepEqual(again, ids) {
			t.Fatalf("day %d: a re-derive changed the list", n)
		}
		// Work: of the people listed, every fifth gets a comment, every
		// eleventh is snoozed past the simulation, every thirteenth is
		// excluded; the first two of the day stay unworked for good.
		workedYesterday = 0
		at := today
		for i, id := range ids {
			k := personIndex(d, id)
			switch {
			case id == posted:
			case i < 2 && !neverWorked[id] && len(neverWorked) < 2*30:
				neverWorked[id] = true
			case neverWorked[id]:
			case i%5 == 0:
				d.Touches = append(d.Touches, touch(fmt.Sprintf("t%d-%d", n, i), id, d.People[k].CompanyID, "comment_post", at))
				workedYesterday++
			case i%11 == 0:
				d.People[k].Snoozed = &Snooze{Until: start.AddDate(0, 0, 90).Format("2006-01-02"), Reason: SnoozeOther}
				workedYesterday++
			case i%13 == 0:
				d.People[k].Excluded = &Exclusion{Reason: ExcludedOther}
				workedYesterday++
			}
		}
		// On day three a post is picked for one person; on day twenty the
		// comment is logged.
		switch n {
		case 3:
			for _, id := range ids {
				if !neverWorked[id] {
					posted = id
					break
				}
			}
			d.People[personIndex(d, posted)].Post = &PostPick{URL: "https://li/p/1", At: today + "T09:00:00Z"}
		case 20:
			k := personIndex(d, posted)
			d.People[k].Post = nil
			d.Touches = append(d.Touches, touch("t-post", posted, d.People[k].CompanyID, "comment_post", at))
			workedYesterday++
			posted = ""
		}
		prev = len(ids)
	}
	if prev <= perDay {
		t.Fatalf("on day thirty the list holds %d: the unworked people did not accumulate", prev)
	}
}

// TestStartQueueOrderAndQuota: the day's new people come by tier, at most
// three a company with the deciders first, from the Dream 100 and the
// integrators only; companies nobody warmed come first, then those with
// people already waiting last; the rotation changes by the day.
func TestStartQueueOrderAndQuota(t *testing.T) {
	d := warmFixture(9, 5, 12) // tiers 1, 2, 3 by i%3
	other := Company{ID: "o", Name: "Other", Segment: SegmentOther, Tier: 1}
	d.Companies = append(d.Companies, other)
	d.People = append(d.People, Person{ID: "o-p", Name: "o-p", CompanyID: "o", Role: RoleDecisionMaker})
	// c000 (tier 1) is warmed: one of its people has a touch.
	d.Touches = append(d.Touches, touch("t", "c000-p4", "c000", "comment_post", "2026-11-20"))
	v := Derive(d, day)
	fresh := v.Today.StartNew
	if len(fresh) != 12 {
		t.Fatalf("%d new, want 12: %v", len(fresh), fresh)
	}
	co := func(id string) string { return id[:4] }
	perCompany := map[string][]string{}
	order := []string{}
	for _, id := range fresh {
		if id == "o-p" {
			t.Fatal("a company of the other segment adds nobody new")
		}
		if len(perCompany[co(id)]) == 0 {
			order = append(order, co(id))
		}
		perCompany[co(id)] = append(perCompany[co(id)], id)
	}
	// Tier 1 is c000, c003, c006: four companies of three fill twelve, so
	// the tier-1 companies come first, c000 (warmed) last among them.
	if len(order) != 4 || order[2] != "c000" {
		t.Fatalf("companies %v: tier 1 first, the warmed c000 after the others", order)
	}
	for c, ids := range perCompany {
		if len(ids) > startPerCompany {
			t.Fatalf("%s: %d people, at most %d a company", c, len(ids), startPerCompany)
		}
		if ids[0] != c+"-p0" {
			t.Fatalf("%s: %v, the decision maker first", c, ids)
		}
	}
	if order[3] == "" || tierOf(d, order[3]) != 2 {
		t.Fatalf("the fourth company %s is of tier 2", order[3])
	}
	// The next day, with the twelve queued and not worked: the companies
	// with nobody waiting come first, and the twelve are still listed.
	keep(&d, v)
	next, _ := Day(day)
	v2 := Derive(d, next.AddDate(0, 0, 1).Format("2006-01-02"))
	if !reflect.DeepEqual(v2.Today.Start[:12], v.Today.Start) {
		t.Fatalf("yesterday's people first, in yesterday's order: %v", v2.Today.Start[:12])
	}
	for _, id := range v2.Today.StartNew {
		if c := co(id); len(perCompany[c]) > 0 && tierOf(d, c) == 1 && hasFreeTier1(d, perCompany) {
			t.Fatalf("%s waits in the queue yet got new people before a free company", c)
		}
	}
}

func tierOf(d Dataset, id string) int {
	for _, c := range d.Companies {
		if c.ID == id {
			return c.Tier
		}
	}
	return 0
}

func hasFreeTier1(d Dataset, used map[string][]string) bool {
	for _, c := range d.Companies {
		if c.Tier == 1 && c.Segment != SegmentOther && len(used[c.ID]) == 0 {
			return true
		}
	}
	return false
}

// TestStartQueueLeaves: a queued person leaves on a touch, a snooze, an
// exclusion or a parked company, comes back when the snooze ends, and a
// person with a post stays until the comment.
func TestStartQueueLeaves(t *testing.T) {
	d := warmFixture(3, 3, 100)
	v := Derive(d, day)
	keep(&d, v)
	all := startIDs(t, v)
	if len(all) != 9 {
		t.Fatalf("%d listed, want all nine", len(all))
	}
	d.Touches = append(d.Touches, touch("t", "c000-p0", "c000", "comment_post", day))
	d.People[personIndex(d, "c000-p1")].Snoozed = &Snooze{Until: "2026-12-03", Reason: SnoozeOther}
	d.People[personIndex(d, "c000-p2")].Excluded = &Exclusion{Reason: ExcludedOther}
	d.Companies[1].Parked = true
	d.People[personIndex(d, "c002-p0")].Post = &PostPick{URL: "https://li/p/1", At: day + "T09:00:00Z"}
	next := "2026-12-02"
	got := startIDs(t, Derive(d, next))
	if want := []string{"c002-p0", "c002-p1", "c002-p2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("next day %v, want %v", got, want)
	}
	if got := startIDs(t, Derive(d, "2026-12-04")); len(got) != 4 || got[0] != "c002-p0" {
		t.Fatalf("after the snooze %v: c000-p1 is back, the post first", got)
	}
}

// TestStartQueueNote: when fewer cold people are left than a day's new
// ones, Start warming says how many and across how many companies.
func TestStartQueueNote(t *testing.T) {
	d := warmFixture(4, 4, 10)
	v := Derive(d, day)
	if v.Today.StartLeft != 6 || v.Today.StartLeftCompanies != 4 {
		t.Fatalf("left %d across %d, want 6 across 4", v.Today.StartLeft, v.Today.StartLeftCompanies)
	}
	var note string
	for _, g := range v.Actions {
		if g.Kind == ActionStart {
			note = g.Note
		}
	}
	if note != "6 people left to start warming across 4 companies" {
		t.Fatalf("note %q", note)
	}
	d = warmFixture(40, 4, 10)
	for _, g := range Derive(d, day).Actions {
		if g.Kind == ActionStart && g.Note != "" {
			t.Fatalf("a full pool has no note: %q", g.Note)
		}
	}
}
