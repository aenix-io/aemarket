package sales

import (
	"reflect"
	"testing"
)

// The fields both records fill differently are offered with a default:
// the survivor's, but Dream 100, the closer tier and the newer consent
// win, and notes are joined. A field only one fills is not offered.
func TestMergeConflictsDefaults(t *testing.T) {
	keep := Person{ID: "a", Name: "Ann Lee", Segment: SegmentOther, Tier: 3, Notes: "met at KubeCon", Title: "CTO",
		Consent: &Consent{Source: "form", At: "2026-01-01T00:00:00Z", Marketing: true}, Fields: map[string]any{"github": "ann"}}
	other := Person{ID: "b", Name: "Ann Lee", Segment: SegmentDream100, Tier: 1, Notes: "prefers mail", Alumni: true, Location: "Berlin",
		Consent: &Consent{Source: "form", At: "2026-06-01T00:00:00Z"}, Fields: map[string]any{"github": "annlee"}}
	got := map[string]MergeField{}
	for _, f := range MergeConflicts(keep, other) {
		got[f.Key] = f
	}
	want := map[string]string{"segment": MergeOther, "tier": MergeOther, "notes": MergeBoth, "consent": MergeOther, "alumni": MergeKeep, "fields.github": MergeKeep}
	if len(got) != len(want) {
		t.Fatalf("fields %v", got)
	}
	for k, d := range want {
		if got[k].Default != d {
			t.Errorf("%s: default %q, want %q", k, got[k].Default, d)
		}
	}
	if !got["notes"].Both || got["segment"].Both {
		t.Fatal("only texts may be joined")
	}
	p, err := MergePerson(keep, other, nil)
	if err != nil {
		t.Fatal(err)
	}
	if p.Segment != SegmentDream100 || p.Tier != 1 || p.Notes != "met at KubeCon\n\nprefers mail" || p.Location != "Berlin" ||
		p.Alumni || p.Title != "CTO" || p.Consent.At != "2026-06-01T00:00:00Z" || p.Fields["github"] != "ann" {
		t.Fatalf("%+v", p)
	}
	p, err = MergePerson(keep, other, map[string]string{"notes": "keep", "fields.github": "other", "alumni": "other"})
	if err != nil || p.Notes != "met at KubeCon" || p.Fields["github"] != "annlee" || !p.Alumni {
		t.Fatalf("%+v %v", p, err)
	}
	for _, bad := range []map[string]string{{"segment": "both"}, {"title": "other"}, {"notes": "mine"}} {
		if _, err := MergePerson(keep, other, bad); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}

// A merged person keeps every address and number; the chosen ones are the
// main ones and none repeats.
func TestMergePersonAddresses(t *testing.T) {
	keep := Person{ID: "a", Name: "Ann", Email: "ann@acme.com", Emails: []string{"ann@old.com"}, Phone: "+49 30 1234", Tags: []string{"eu"}, PipedriveID: 5,
		CreatedAt: "2026-05-01T00:00:00Z", CreatedBy: "tim"}
	other := Person{ID: "b", Name: "Ann", Email: "Ann@Gmail.com", Emails: []string{"ANN@acme.com"}, Phone: "+49301234", Phones: []string{"+1 555"},
		Tags: []string{"EU", "speaker"}, PipedriveID: 6, PipedriveIDs: []int{7}, MergedIDs: []string{"c"}, CreatedAt: "2026-01-01T00:00:00Z", CreatedBy: "import"}
	p, err := MergePerson(keep, other, map[string]string{"email": "other"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Email != "Ann@Gmail.com" || !reflect.DeepEqual(p.Emails, []string{"ann@acme.com", "ann@old.com"}) ||
		p.Phone != "+49 30 1234" || !reflect.DeepEqual(p.Phones, []string{"+1 555"}) || !reflect.DeepEqual(p.Tags, []string{"eu", "speaker"}) ||
		p.PipedriveID != 5 || !reflect.DeepEqual(p.PipedriveIDs, []int{6, 7}) || !reflect.DeepEqual(p.MergedIDs, []string{"b", "c"}) ||
		p.CreatedAt != "2026-01-01T00:00:00Z" || p.CreatedBy != "import" {
		t.Fatalf("%+v", p)
	}
}

// A merged company takes the other's Pipedrive link when it has none, and
// an integrator link to either company is never kept on the survivor.
func TestMergeCompanyLinks(t *testing.T) {
	keep := Company{ID: "a", Name: "Acme", Integrators: []IntegratorLink{{CompanyID: "b", Name: "Acme EU"}, {Name: "Bechtle"}}}
	other := Company{ID: "b", Name: "Acme EU", PipedriveID: 9, Pipedrive: &PipedriveLink{OrgID: 9},
		Integrators: []IntegratorLink{{Name: "bechtle"}, {CompanyID: "x", Name: "X"}}}
	c, err := MergeCompany(keep, other, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Acme" || c.PipedriveID != 9 || c.Pipedrive.OrgID != 9 || len(c.PipedriveIDs) != 0 ||
		!reflect.DeepEqual(c.Integrators, []IntegratorLink{{Name: "Bechtle"}, {CompanyID: "x", Name: "X"}}) {
		t.Fatalf("%+v", c)
	}
}

// When both companies run a sequence, the live one stays under the
// survivor's id and takes in the other's history and people.
func TestRelinkCompanyFoldsSequences(t *testing.T) {
	d := Dataset{Sequences: []Sequence{
		{CompanyID: "a", Status: SeqDone, Tried: []string{"p1"}, History: []SeqEvent{{At: "2026-02-01", Kind: "done"}}},
		{CompanyID: "b", Status: SeqActive, PersonID: "p2", Tried: []string{"p2"}, History: []SeqEvent{{At: "2026-01-01", Kind: "started"}}},
	}}
	m := RelinkCompany(d, "b", "a")
	if !reflect.DeepEqual(m.DeleteSequences, []string{"b"}) || len(m.Sequences) != 1 {
		t.Fatalf("%+v", m)
	}
	s := m.Sequences[0]
	if s.CompanyID != "a" || s.Status != SeqActive || s.PersonID != "p2" || !reflect.DeepEqual(s.Tried, []string{"p2", "p1"}) ||
		len(s.History) != 2 || s.History[0].Kind != "started" {
		t.Fatalf("%+v", s)
	}
}

// The live check pairs companies by domain and by name without the legal
// form, people by address, LinkedIn profile and name at the same company;
// a pair on file is listed once, and pairs of deleted records are left out.
func TestFindDuplicates(t *testing.T) {
	d := Dataset{
		Companies: []Company{
			{ID: "c1", Name: "Carahsoft Technology Corp", Domain: "carahsoft.com"},
			{ID: "c2", Name: "Carahsoft", Domain: "https://www.carahsoft.com/"},
			{ID: "c3", Name: "Leaseweb B.V."},
			{ID: "c4", Name: "Leaseweb"},
			{ID: "c5", Name: "Other"},
		},
		People: []Person{
			{ID: "p1", Name: "Ann Lee", Email: "ann@acme.com", CompanyID: "c1"},
			{ID: "p2", Name: "A. Lee", Emails: []string{"ANN@acme.com"}},
			{ID: "p3", Name: "Bob Stone", LinkedIn: "https://www.linkedin.com/in/bob/", CompanyID: "c1"},
			{ID: "p4", Name: "Robert Stone", LinkedIn: "linkedin.com/in/bob"},
			{ID: "p5", Name: "Marko Mudrinić", CompanyID: "c3"},
			{ID: "p6", Name: "Marko Mudrinic", CompanyID: "c3"},
			{ID: "p7", Name: "Marko Mudrinic", CompanyID: "c5"},
		},
		CRM: CRMData{Duplicates: []Duplicate{
			{Kind: "company", ID: "c2", OfID: "c1", Reason: "name", Source: "pipedrive"},
			{Kind: "company", ID: "c5", OfID: "gone", Reason: "name", Source: "pipedrive"},
		}},
	}
	co := FindDuplicates(d, "company")
	if len(co) != 2 || co[0].Source != "pipedrive" || co[1].Reason != "name" || co[1].ID != "c4" || co[1].OfID != "c3" {
		t.Fatalf("companies %+v", co)
	}
	pe := FindDuplicates(d, "person")
	got := map[string]string{}
	for _, x := range pe {
		got[x.Reason] = PairKey("person", x.ID, x.OfID)
	}
	want := map[string]string{"email": PairKey("person", "p1", "p2"), "linkedin": PairKey("person", "p3", "p4"), "name": PairKey("person", "p5", "p6")}
	if !reflect.DeepEqual(got, want) || len(pe) != 3 {
		t.Fatalf("people %+v", pe)
	}
	list, n := DismissDuplicates(d.CRM.Duplicates, []DuplicateCandidate{co[0], co[1]}, "2026-12-18T00:00:00Z")
	if n != 2 || len(list) != 3 || !list[0].Dismissed || !list[2].Dismissed || list[2].Source != "live" {
		t.Fatalf("%+v", list)
	}
	d.CRM.Duplicates = list
	for _, x := range FindDuplicates(d, "company") {
		if !x.Dismissed {
			t.Fatalf("not dismissed: %+v", x)
		}
	}
}

// After a merge the pair of the two is settled and the merged record's
// other pairs become the survivor's, once.
func TestRelinkDuplicates(t *testing.T) {
	list := []Duplicate{
		{Kind: "company", ID: "b", OfID: "a"},
		{Kind: "company", ID: "b", OfID: "c"},
		{Kind: "company", ID: "d", OfID: "b"},
		{Kind: "company", ID: "a", OfID: "d"},
		{Kind: "person", ID: "b", OfID: "x"},
	}
	got := RelinkDuplicates(list, "company", "b", "a", "Acme")
	want := []Duplicate{
		{Kind: "company", ID: "a", OfID: "c", Name: "Acme"},
		{Kind: "company", ID: "d", OfID: "a", OfName: "Acme"},
		{Kind: "person", ID: "b", OfID: "x"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}
