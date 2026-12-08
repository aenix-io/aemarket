package sales

import (
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestSnoozeRoundTripsAndHolds(t *testing.T) {
	var p Person
	if err := yaml.Unmarshal([]byte("name: Anna\n"), &p); err != nil || p.Snoozed != nil {
		t.Fatalf("old person: %+v %v", p, err)
	}
	p.Snoozed = &Snooze{Until: "2026-12-15", Reason: SnoozeQuietLinkedIn, Note: "posts nothing", By: "leo", At: "2026-12-01T09:00:00Z"}
	out, _ := yaml.Marshal(p)
	var back Person
	if err := yaml.Unmarshal(out, &back); err != nil || back.Snoozed.Until != "2026-12-15" || back.Snoozed.Reason != SnoozeQuietLinkedIn || len(back.Extra) != 0 {
		t.Fatalf("round trip: %+v %v\n%s", back, err, out)
	}
	if !p.Snoozed.Active(day) || p.Snoozed.Active("2026-12-15") || (*Snooze)(nil).Active(day) {
		t.Fatal("a snooze holds until its date, and from the date the person is back")
	}
	if !SnoozeQuietLinkedIn.Valid() || SnoozeReason("bored").Valid() || !ValidSnoozeDays(14) || ValidSnoozeDays(7) {
		t.Fatal("reasons and lengths")
	}
	var st Settings
	if err := yaml.Unmarshal([]byte("stale_days: 10\n"), &st); err != nil || DefaultSettings().SnoozeReturnsPerDay != 3 {
		t.Fatal("three people come back a day by default")
	}
	if (Settings{SnoozeReturnsPerDay: -1}).Normalized().SnoozeReturnsPerDay != 3 || (Settings{}).Normalized().SnoozeReturnsPerDay != 0 {
		t.Fatal("a negative limit falls back to the default; 0 is no limit")
	}
}

func TestSnoozedPeopleComeBackAFewADay(t *testing.T) {
	var people []Person
	for i := 0; i < 20; i++ {
		p := person(string(rune('a'+i)), "c")
		p.Snoozed = &Snooze{Until: SnoozeUntil(people, p.ID, "2026-12-15", 3)}
		people = append(people, p)
	}
	per := map[string]int{}
	for _, p := range people {
		per[p.Snoozed.Until]++
	}
	if len(per) != 7 || per["2026-12-15"] != 3 || per["2026-12-20"] != 3 || per["2026-12-21"] != 2 {
		t.Fatalf("twenty people come back three a day over seven days: %v", per)
	}
	// An excluded person's date is free again; the person being snoozed
	// again does not count against themselves; no limit returns the base.
	people[0].Excluded = &Exclusion{Reason: ExcludedOther}
	if got := SnoozeUntil(people, "", "2026-12-15", 3); got != "2026-12-15" {
		t.Fatalf("the excluded do not hold a place: %s", got)
	}
	if got := SnoozeUntil(people, people[1].ID, "2026-12-15", 3); got != "2026-12-15" {
		t.Fatalf("a person does not count against themselves: %s", got)
	}
	if got := SnoozeUntil(people, "", "2026-12-16", 0); got != "2026-12-16" {
		t.Fatalf("0 is no limit: %s", got)
	}
}

func TestASnoozedPersonLeavesTheWorkButCountsForTheCompany(t *testing.T) {
	c := company("c")
	c.ResearchedAt, c.PeopleCheckedAt = "2026-11-01", "2026-11-01"
	var people []Person
	for _, id := range []string{"a", "b", "c", "d"} {
		people = append(people, person(id, "c"))
	}
	people[0].Snoozed = &Snooze{Until: "2026-12-15", Reason: SnoozeQuietLinkedIn, By: "leo"}
	warm := person("w", "c")
	warm.Snoozed = &Snooze{Until: "2026-12-15", Reason: SnoozeOther}
	people = append(people, warm)
	d := Dataset{Settings: DefaultSettings(), Companies: []Company{c}, People: people,
		Touches: []Touch{touch("1", "w", "c", "comment_post", "2026-11-01"), touch("2", "w", "c", "reacted", "2026-11-02")}}
	v := Derive(d, day)
	if len(v.People) != 5 || len(v.Excluded) != 0 {
		t.Fatalf("snoozed people stay among the people: %d", len(v.People))
	}
	byID := map[string]PersonView{}
	for _, p := range v.People {
		byID[p.ID] = p
	}
	if a := byID["a"]; !a.SnoozedNow || a.NextStep != "Snoozed until 2026-12-15" || len(a.Attention) != 0 {
		t.Fatalf("a: %+v", a)
	}
	if w := byID["w"]; w.Quiet || w.Stage != StageWarming {
		t.Fatalf("a quiet warming person who is snoozed is not quiet: %+v", w)
	}
	if cv := v.Companies[0]; cv.PeopleCount != 5 || cv.EngagedCount != 1 || cv.Warmth == 0 {
		t.Fatalf("the company counts them: %+v", cv)
	}
	for _, g := range v.Actions {
		for _, it := range g.Items {
			if it.PersonID == "a" || it.PersonID == "w" {
				t.Fatalf("a snoozed person is in %s", g.Kind)
			}
		}
	}
	if ids := itemIDs(group(t, v, ActionStart)); strings.Join(ids, ",") != "b,c,d" {
		t.Fatalf("the snoozed person's place in start warming goes to the next: %v", ids)
	}
	for _, id := range v.Today.Quiet {
		if id == "w" {
			t.Fatal("a snoozed person is not in today's quiet list")
		}
	}
	if order := SwitchOrder(nil, v.People, "c"); len(order) != 3 {
		t.Fatalf("a sequence does not switch to a snoozed person: %d", len(order))
	}
	// On the date they are back with nothing done.
	back := Derive(d, "2026-12-15")
	for _, p := range back.People {
		if p.SnoozedNow {
			t.Fatalf("%s is back on the date", p.ID)
		}
	}
}

func TestImportLeavesASnoozeAlone(t *testing.T) {
	c := Company{ID: "c", Name: "Acme GmbH", Domain: "acme.com", Segment: SegmentDream100}
	anna := Person{ID: "p1", Name: "Anna Berg", CompanyID: "c", ApolloID: "c1", Snoozed: &Snooze{Until: "2026-12-15", Reason: SnoozeQuietLinkedIn}}
	plan := PlanImport(Dataset{Companies: []Company{c}, People: []Person{anna}}, "people", nil,
		[]PersonRecord{{Name: "Anna Berg", ApolloID: "c1", Title: "CTO", Email: "anna@acme.com", Company: CompanyRecord{Name: "Acme GmbH", Domain: "acme.com"}}},
		ImportOptions{Segment: SegmentDream100, NewID: ids()})
	if plan.Updated.People != 1 || len(plan.People) != 1 || plan.People[0].Snoozed == nil || plan.People[0].Title != "CTO" {
		t.Fatalf("the import fills the blanks and keeps the snooze: %+v", plan)
	}
}
