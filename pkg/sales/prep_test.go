package sales

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestOldYAMLLoadsUnchangedAndNewFieldsRoundTrip(t *testing.T) {
	old := "name: Anna\ncompany_id: c\nlinkedin: linkedin.com/in/anna\n"
	var p Person
	if err := yaml.Unmarshal([]byte(old), &p); err != nil || p.Excluded != nil || p.Post != nil || p.Prepared != nil || len(p.Extra) != 0 {
		t.Fatalf("old person: %+v %v", p, err)
	}
	out, _ := yaml.Marshal(p)
	if strings.Contains(string(out), "excluded") || strings.Contains(string(out), "post") || strings.Contains(string(out), "prepared") {
		t.Fatalf("nothing new is written for an old person:\n%s", out)
	}
	p.Excluded = &Exclusion{Reason: ExcludedBrokenAccount, Note: "profile gone", By: "leo", At: "2026-12-01T09:00:00Z"}
	p.Post = &PostPick{URL: "https://www.linkedin.com/posts/anna-1", About: "On VMware exits", By: "leo"}
	p.Prepared = &Prep{For: "tym83", Date: day, By: "leo"}
	out, _ = yaml.Marshal(p)
	var back Person
	if err := yaml.Unmarshal(out, &back); err != nil || back.Excluded.Reason != ExcludedBrokenAccount || back.Post.About != "On VMware exits" ||
		back.Prepared.For != "tym83" || len(back.Extra) != 0 {
		t.Fatalf("round trip: %+v %v\n%s", back, err, out)
	}
	var c Company
	if err := yaml.Unmarshal([]byte("name: Acme\nsegment: dream100\nprepared: {for: tym83, date: \"2026-12-01\"}\n"), &c); err != nil || c.Prepared.On(day) == nil || len(c.Extra) != 0 {
		t.Fatalf("company: %+v %v", c, err)
	}
}

func TestPrepHelpers(t *testing.T) {
	if (&Prep{Date: "2026-11-30"}).On(day) != nil || (*Prep)(nil).On(day) != nil || (&Prep{Date: day}).On(day) == nil {
		t.Fatal("a mark counts only on its day")
	}
	if PrepFor("", "") != DefaultPrepFor || PrepFor("ann", "bob") != "ann" || PrepFor(" ", "bob") != "bob" {
		t.Fatal("prepared for: the person's owner, the company's, the default")
	}
	for s, want := range map[string]bool{"https://x.io/p/1": true, "http://x.io": true, "x.io/p": false, "ftp://x.io": false, "": false} {
		if ValidPostURL(s) != want {
			t.Fatalf("ValidPostURL(%q) != %v", s, want)
		}
	}
	if !ValidPostAbout(strings.Repeat("é", PostAboutMax)) || ValidPostAbout(strings.Repeat("a", PostAboutMax+1)) || ValidPostAbout("two\nlines") {
		t.Fatal("about is one line of at most 200 characters")
	}
	if !CommentTouch(TouchCommentPost) || !CommentTouch(TouchSameThread) || CommentTouch(TouchLike) || CommentTouch(TouchCommentCompanyPost) {
		t.Fatal("comment touches")
	}
	if !ExcludedDuplicate.Valid() || ExclusionReason("gone").Valid() {
		t.Fatal("reasons")
	}
}

func TestExcludedPersonLeavesEveryList(t *testing.T) {
	c := company("c")
	c.ResearchedAt, c.PeopleCheckedAt = "2026-11-01", "2026-11-01"
	gone := person("gone", "c")
	gone.Excluded = &Exclusion{Reason: ExcludedBrokenAccount, By: "leo"}
	cold := person("cold", "c")
	d := Dataset{Settings: DefaultSettings(), Companies: []Company{c}, People: []Person{gone, cold},
		Touches: []Touch{touch("1", "gone", "c", "comment_post", "2026-11-28"), touch("2", "gone", "c", "reacted", "2026-11-29")}}
	v := Derive(d, day)
	if len(v.People) != 1 || v.People[0].ID != "cold" {
		t.Fatalf("only the active person is listed: %+v", v.People)
	}
	if len(v.Excluded) != 1 || v.Excluded[0].ID != "gone" || v.Excluded[0].Stage != StageWarming || len(v.Excluded[0].Attention) != 0 || v.Excluded[0].NextStep != "Excluded" {
		t.Fatalf("the excluded person keeps their stage and nothing to do: %+v", v.Excluded)
	}
	if len(v.Touches) != 2 {
		t.Fatalf("their touches stay: %d", len(v.Touches))
	}
	cv := v.Companies[0]
	if cv.PeopleCount != 1 || cv.EngagedCount != 0 || cv.Warmth != 0 {
		t.Fatalf("company reach and warmth leave them out: %+v", cv)
	}
	for _, g := range v.Actions {
		for _, it := range g.Items {
			if it.PersonID == "gone" {
				t.Fatalf("an excluded person is in %s", g.Kind)
			}
		}
	}
	if ids := itemIDs(group(t, v, ActionStart)); len(ids) != 1 || ids[0] != "cold" {
		t.Fatalf("start warming: %v", ids)
	}
}

func TestRowsCarryPostAndTodaysMark(t *testing.T) {
	c := company("c")
	c.Owner = "tym83"
	c.Prepared = &Prep{For: "tym83", Date: day, By: "leo"}
	c.ResearchedAt, c.PeopleCheckedAt = "2026-11-01", "2026-11-01"
	a := person("a", "c")
	a.Post = &PostPick{URL: "https://li/p/1", About: "On sovereign cloud"}
	a.Prepared = &Prep{For: "tym83", Date: day}
	b := person("b", "c")
	b.Prepared = &Prep{For: "tym83", Date: "2026-11-30"}
	v := Derive(Dataset{Settings: DefaultSettings(), Companies: []Company{c}, People: []Person{a, b}}, day)
	start := group(t, v, ActionStart)
	if len(start) != 2 {
		t.Fatalf("start: %+v", start)
	}
	for _, it := range start {
		switch it.PersonID {
		case "a":
			if it.Post == nil || it.Post.URL != "https://li/p/1" || it.Prepared == nil || it.URL != ActivityURL("") {
				t.Fatalf("a: %+v", it)
			}
		case "b":
			if it.Prepared != nil {
				t.Fatalf("yesterday's mark does not apply: %+v", it.Prepared)
			}
		}
	}
	update := group(t, v, ActionUpdate)
	if len(update) != 1 || update[0].Prepared == nil || update[0].Prepared.For != "tym83" {
		t.Fatalf("the company's row carries the company's mark: %+v", update)
	}
	only := PreparedFor(v.Actions, "tym83")
	if len(only) != len(v.Actions) {
		t.Fatal("the prepared view keeps every group")
	}
	if ids := itemIDs(group(t, View{Actions: only}, ActionStart)); len(ids) != 1 || ids[0] != "a" {
		t.Fatalf("prepared start rows: %v", ids)
	}
	if n := len(group(t, View{Actions: PreparedFor(v.Actions, "leo")}, ActionUpdate)); n != 0 {
		t.Fatalf("nothing is prepared for leo: %d", n)
	}
}

func TestImportNeverBringsAnExcludedPersonBack(t *testing.T) {
	c := Company{ID: "c", Name: "Acme GmbH", Domain: "acme.com", Segment: SegmentDream100}
	byApollo := Person{ID: "p1", Name: "Anna Berg", CompanyID: "c", ApolloID: "c1", Excluded: &Exclusion{Reason: ExcludedWrongPerson}}
	byName := Person{ID: "p2", Name: "Bo Chen", CompanyID: "c", Excluded: &Exclusion{Reason: ExcludedDuplicate}}
	d := Dataset{Companies: []Company{c}, People: []Person{byApollo, byName}}
	rec := func(name, apollo string) PersonRecord {
		return PersonRecord{Name: name, ApolloID: apollo, Title: "CTO", Email: strings.ToLower(strings.Fields(name)[0]) + "@acme.com", Company: CompanyRecord{Name: "Acme GmbH", Domain: "acme.com"}}
	}
	plan := PlanImport(d, "people", nil, []PersonRecord{rec("Anna Berg", "c1"), rec("Bo Chen", ""), rec("Cy Dee", "c3")},
		ImportOptions{Segment: SegmentDream100, NewID: ids()})
	if plan.Created.People != 1 || plan.Updated.People != 0 || len(plan.People) != 1 || plan.People[0].Name != "Cy Dee" {
		t.Fatalf("only the new person is written: %+v", plan)
	}
	skipped := 0
	for _, r := range plan.Rows {
		if r.Kind == "person" && r.Reason == ReasonExcludedEarlier {
			skipped++
		}
	}
	if skipped != 2 {
		t.Fatalf("both excluded people are reported as excluded earlier: %+v", plan.Rows)
	}
}

func TestPersonWithAPostStaysUntilTheComment(t *testing.T) {
	st := DefaultSettings()
	st.BatchSize = 1
	// The batch is "a" (never researched); "b" left it, yet its people with
	// a post keep their rows and yesterday's mark.
	a, b := company("a"), company("b")
	b.ResearchedAt, b.PeopleCheckedAt = "2026-11-30", "2026-11-30"
	cold := person("b-cold", "b")
	cold.Post = &PostPick{URL: "https://li/p/1", At: "2026-11-30T09:00:00Z"}
	cold.Prepared = &Prep{For: "tym83", Date: "2026-11-30"}
	warm := person("b-warm", "b")
	warm.Post = &PostPick{URL: "https://li/p/2", At: "2026-11-29T09:00:00Z"}
	nopost := person("b-nopost", "b")
	nopost.Prepared = &Prep{For: "tym83", Date: "2026-11-30"}
	d := Dataset{Settings: st, Companies: []Company{a, b}, People: []Person{cold, warm, nopost},
		Touches: []Touch{touch("1", "b-warm", "b", "comment_post", "2026-11-30")}}
	v := Derive(d, day)
	// b-cold, with a post, comes first; b-nopost is a new person of the
	// day's queue.
	if got := itemIDs(group(t, v, ActionStart)); !reflect.DeepEqual(got, []string{"b-cold", "b-nopost"}) {
		t.Fatalf("start %v", got)
	}
	if got := itemIDs(group(t, v, ActionEngage)); !reflect.DeepEqual(got, []string{"b-warm"}) {
		t.Fatalf("engage %v (warming, touched yesterday, but a post is picked)", got)
	}
	if got := itemIDs(group(t, View{Actions: PreparedFor(v.Actions, "tym83")}, ActionStart)); !reflect.DeepEqual(got, []string{"b-cold"}) {
		t.Fatalf("prepared start %v: the mark holds while the post stands", got)
	}
	// Logging the comment clears the post: the row and the old mark go.
	cold.Post = nil
	d.People[0] = cold
	d.Touches = append(d.Touches, touch("2", "b-cold", "b", "comment_post", day))
	v = Derive(d, day)
	for _, g := range v.Actions {
		for _, it := range g.Items {
			if it.PersonID == "b-cold" {
				t.Fatalf("b-cold is still in %s", g.Kind)
			}
		}
	}
}
