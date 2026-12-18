package sales

import "testing"

func searchData() Dataset {
	return Dataset{
		Companies: []Company{{ID: "c1", Name: "Equinix", Domain: "equinix.com"}, {ID: "c2", Name: "Müller AG", Domain: "mueller.de"}},
		People: []Person{
			{ID: "p1", Name: "Anna Schmidt", Title: "CTO", CompanyID: "c1", Email: "anna@equinix.com"},
			{ID: "p2", Name: "Jörg Equi", Employer: "Freelance"},
		},
		CRM: CRMData{
			Deals:     []Deal{{ID: "d1", Title: "Equinix", CompanyID: "c1", Status: DealOpen}, {ID: "d2", Title: "CIG Petite Couronne", Status: DealOpen}},
			Forms:     []Form{{ID: "f1", Slug: "aenixcon-cfp", Title: "AenixCon CFP"}},
			Campaigns: []Campaign{{ID: "k1", Name: "December newsletter", Status: "draft"}},
		},
	}
}

func TestSearch(t *testing.T) {
	d := searchData()
	cases := []struct {
		q     string
		kinds []string
		want  []string // kind:id, in order
	}{
		{"equinix", nil, []string{"deal:d1", "company:c1", "person:p1"}},
		{"cig", []string{"deal"}, []string{"deal:d2"}},
		{"muller", nil, []string{"company:c2"}},
		{"jorg", nil, []string{"person:p2"}},
		{"anna@equinix", nil, []string{"person:p1"}},
		{"cfp", nil, []string{"form:f1"}},
		{"newsletter", nil, []string{"campaign:k1"}},
		{"petite couronne", nil, []string{"deal:d2"}},
		{"nothing here", nil, nil},
		{"  ", nil, nil},
	}
	for _, c := range cases {
		got := Search(d, c.q, c.kinds, 0)
		var ids []string
		for _, h := range got {
			ids = append(ids, h.Kind+":"+h.ID)
		}
		if len(ids) != len(c.want) {
			t.Errorf("Search(%q) = %v, want %v", c.q, ids, c.want)
			continue
		}
		for i := range ids {
			if ids[i] != c.want[i] {
				t.Errorf("Search(%q) = %v, want %v", c.q, ids, c.want)
				break
			}
		}
	}
	if got := Search(d, "e", nil, 2); len(got) != 2 {
		t.Errorf("limit: %d hits", len(got))
	}
	if got := Search(d, "Equinix", []string{"deal"}, 0); len(got) != 1 || got[0].Detail != "deal · open · Equinix" {
		t.Errorf("detail: %+v", got)
	}
}

func TestSearchFindsPlaybooksAndArticles(t *testing.T) {
	d := Dataset{Playbooks: []Playbook{{ID: "d100-multi", Name: "Dream 100 — multithread"}}, Companies: []Company{{ID: "c", Name: "Multitude"}}}
	hits := Search(d, "multi", nil, 10)
	if len(hits) != 2 || hits[0].Kind != "company" || hits[1].Kind != "playbook" || hits[1].ID != "d100-multi" {
		t.Fatalf("a playbook is found by its name: %+v", hits)
	}
	more := SearchMore(hits, "multi", []SearchItem{{Kind: "article", ID: "a1", Label: "Multi-tenancy in Cozystack", Keywords: []string{"multi-tenancy"}},
		{Kind: "article", ID: "a2", Label: "Unrelated"}}, 10)
	if len(more) != 3 || more[1].Kind != "article" || more[1].ID != "a1" {
		t.Fatalf("an article joins the ranking by the same score: %+v", more)
	}
	if got := SearchMore(hits, "multi", nil, 1); len(got) != 1 {
		t.Fatalf("the limit holds: %+v", got)
	}
}
