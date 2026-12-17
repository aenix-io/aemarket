package sales

import (
	"reflect"
	"testing"
)

func accountsData() Dataset {
	return Dataset{
		Settings: DefaultSettings(), // USD; EUR 1.08
		Companies: []Company{
			{ID: "c1", Name: "Acme", Domain: "acme.example", Segment: SegmentDream100, Tier: 1, Owner: "tim", Country: "Germany", Industry: "Cloud", Tags: []string{"gpu"},
				Fields: map[string]any{"client_status": "client"}},
			{ID: "c2", Name: "beta", Segment: SegmentIntegrator, Owner: "kvaps", Country: "Czechia"},
			{ID: "c3", Name: "Gamma", Segment: SegmentDream100, Tier: 2},
		},
		People: []Person{
			{ID: "p1", Name: "Anna", CompanyID: "c1", Role: RoleDecisionMaker, Email: "anna@acme.example", Consent: &Consent{Source: "form", At: "2026-11-01", Marketing: true}},
			{ID: "p2", Name: "Bob", CompanyID: "c1", Alumni: true, Email: "bob@acme.example"},
			{ID: "p3", Name: "Cleo", Employer: "Freelance", Location: "Berlin, Germany", Segment: SegmentCommunity, History: []Employment{{CompanyID: "c2", CompanyName: "beta"}}},
			{ID: "p4", Name: "Dan", CompanyID: "c2", Email: "dan@beta.example"},
		},
		Touches: []Touch{
			{ID: "t1", Kind: TouchCommentPost, PersonID: "p1", CompanyID: "c1", At: "2026-11-20"},
			{ID: "t2", Kind: TouchConnectAccepted, PersonID: "p1", CompanyID: "c1", At: "2026-11-25"},
		},
		CRM: CRMData{
			Deals: []Deal{
				{ID: "d1", Title: "Acme PoC", CompanyID: "c1", PersonIDs: []string{"p1"}, Status: DealOpen, Amount: 1000, Currency: "EUR"},
				{ID: "d2", Title: "Acme support", CompanyID: "c1", Status: DealWon, Amount: 500},
				{ID: "d3", Title: "Beta lead", CompanyID: "c2", Status: DealLead},
			},
			Activities: []Activity{
				{ID: "a1", Kind: ActivityCall, Subject: "Call Anna", Done: true, DoneAt: "2026-11-28T10:00:00Z", DealID: "d1"},
				{ID: "a2", Kind: ActivityTask, Subject: "Send offer", Due: "2026-12-05", DealID: "d1"},
				{ID: "a3", Kind: ActivityTask, Subject: "Earlier", Due: "2026-12-03", CompanyID: "c1"},
			},
			Notes:        []Note{{ID: "n1", Body: "hi", At: "2026-10-01", CompanyID: "c2"}},
			Suppressions: []Suppression{{Email: "DAN@beta.example", Reason: SuppressUnsubscribed, At: "2026-11-02"}},
		},
	}
}

func TestAccountRows(t *testing.T) {
	rows := AccountRows(accountsData())
	if names := []string{rows[0].Name, rows[1].Name, rows[2].Name}; !reflect.DeepEqual(names, []string{"Acme", "beta", "Gamma"}) {
		t.Fatalf("sorted by name ignoring case: %v", names)
	}
	a := rows[0]
	if a.People != 1 || a.Alumni != 1 || a.OpenDeals != 1 || a.OpenAmount != 1080 || a.WonDeals != 1 || a.WonAmount != 500 || a.Leads != 0 {
		t.Fatalf("acme counts: %+v", a)
	}
	if a.LastActivity != "2026-11-28T10:00:00Z" || a.NextTask != "2026-12-03" || a.NextTaskSubject != "Earlier" {
		t.Fatalf("acme activity: %+v", a)
	}
	b := rows[1]
	if b.People != 1 || b.Alumni != 1 || b.Leads != 1 || b.OpenDeals != 0 || b.LastActivity != "2026-10-01" {
		t.Fatalf("beta: %+v", b)
	}
	if rows[2].LastActivity != "" || rows[2].Tags == nil {
		t.Fatalf("gamma: %+v", rows[2])
	}
}

func TestContactRows(t *testing.T) {
	rows := ContactRows(accountsData(), crmNow)
	by := map[string]ContactRow{}
	for _, r := range rows {
		by[r.ID] = r
	}
	anna := by["p1"]
	if anna.CompanyName != "Acme" || anna.Segment != SegmentDream100 || anna.Stage != StageConnected || anna.OpenDeals != 1 || anna.Consent != ConsentMarketing {
		t.Fatalf("anna: %+v", anna)
	}
	if anna.LastActivity != "2026-11-25" {
		t.Fatalf("anna's last activity is her latest touch, not the call on her deal that names nobody: %q", anna.LastActivity)
	}
	if by["p3"].Segment != SegmentCommunity || by["p3"].Stage != StageCold || by["p3"].Consent != ConsentNone {
		t.Fatalf("cleo: %+v", by["p3"])
	}
	if by["p4"].Consent != ConsentUnsubscribed || by["p4"].Segment != SegmentIntegrator {
		t.Fatalf("dan: %+v", by["p4"])
	}
	if by["p2"].Consent != ConsentNone || !by["p2"].Alumni {
		t.Fatalf("bob: %+v", by["p2"])
	}
}

func TestConsentOf(t *testing.T) {
	supp := SuppressionIndex([]Suppression{
		{Email: "a@x.example", Reason: SuppressHardBounce}, {Email: "b@x.example", Reason: SuppressComplaint}, {Email: "c@x.example", Reason: SuppressManual},
	})
	cases := []struct {
		p    Person
		want ConsentState
	}{
		{Person{Email: "A@x.example"}, ConsentBounced},
		{Person{Email: "b@x.example", Consent: &Consent{Marketing: true}}, ConsentComplained},
		{Person{Email: "c@x.example"}, ConsentSuppressed},
		{Person{Email: "d@x.example", Consent: &Consent{}}, ConsentGiven},
		{Person{Consent: &Consent{Marketing: true}}, ConsentMarketing},
		{Person{}, ConsentNone},
	}
	for _, c := range cases {
		if got := ConsentOf(c.p, supp); got != c.want {
			t.Errorf("%+v: %s, want %s", c.p, got, c.want)
		}
	}
}

func bp(b bool) *bool { return &b }

func TestListFilterAccounts(t *testing.T) {
	rows := AccountRows(accountsData())
	ids := func(f ListFilter) []string {
		out := []string{}
		for _, r := range rows {
			if f.MatchAccount(r) {
				out = append(out, r.ID)
			}
		}
		return out
	}
	cases := []struct {
		name string
		f    ListFilter
		want []string
	}{
		{"everything", ListFilter{}, []string{"c1", "c2", "c3"}},
		{"query on the domain", ListFilter{Query: "ACME.ex"}, []string{"c1"}},
		{"segment", ListFilter{Segments: []string{"dream100"}}, []string{"c1", "c3"}},
		{"tier none", ListFilter{Tiers: []int{0}}, []string{"c2"}},
		{"owner", ListFilter{Owners: []string{"KVAPS"}}, []string{"c2"}},
		{"country and industry", ListFilter{Countries: []string{"germany"}, Industries: []string{"cloud"}}, []string{"c1"}},
		{"tag", ListFilter{Tags: []string{"GPU"}}, []string{"c1"}},
		{"with an open deal", ListFilter{OpenDeal: bp(true)}, []string{"c1"}},
		{"without an open deal", ListFilter{OpenDeal: bp(false)}, []string{"c2", "c3"}},
		{"custom field", ListFilter{Fields: map[string][]string{"client_status": {"client"}}}, []string{"c1"}},
		{"custom field empty", ListFilter{Fields: map[string][]string{"client_status": {""}}}, []string{"c2", "c3"}},
		{"active since", ListFilter{ActiveSince: "2026-11-01"}, []string{"c1"}},
		{"inactive since", ListFilter{InactiveSince: "2026-11-01"}, []string{"c2", "c3"}},
	}
	for _, c := range cases {
		if got := ids(c.f); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestListFilterContacts(t *testing.T) {
	rows := ContactRows(accountsData(), crmNow)
	ids := func(f ListFilter) []string {
		out := []string{}
		for _, r := range rows {
			if f.MatchContact(r) {
				out = append(out, r.ID)
			}
		}
		return out
	}
	cases := []struct {
		name string
		f    ListFilter
		want []string
	}{
		{"query on the company name", ListFilter{Query: "acme"}, []string{"p1", "p2"}},
		{"company", ListFilter{CompanyID: "c2"}, []string{"p4"}},
		{"no company", ListFilter{NoCompany: true}, []string{"p3"}},
		{"role", ListFilter{Roles: []string{"decision_maker"}}, []string{"p1"}},
		{"stage", ListFilter{Stages: []string{"connected"}}, []string{"p1"}},
		{"consent", ListFilter{Consents: []string{"unsubscribed", "marketing"}}, []string{"p1", "p4"}},
		{"alumni", ListFilter{Alumni: bp(true)}, []string{"p2"}},
		{"country from the location", ListFilter{Countries: []string{"germany"}}, []string{"p3"}},
		{"segment is effective", ListFilter{Segments: []string{"integrator"}}, []string{"p4"}},
	}
	for _, c := range cases {
		if got := ids(c.f); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSortAndPage(t *testing.T) {
	rows := AccountRows(accountsData())
	SortAccounts(rows, ParseSort("-open_amount"))
	if rows[0].ID != "c1" {
		t.Fatalf("by open amount, descending: %v", rows[0].ID)
	}
	SortAccounts(rows, ParseSort("tier"))
	if got := []string{rows[0].ID, rows[1].ID, rows[2].ID}; !reflect.DeepEqual(got, []string{"c1", "c3", "c2"}) {
		t.Fatalf("by tier, empties last: %v", got)
	}
	SortAccounts(rows, ParseSort("-tier"))
	if got := []string{rows[0].ID, rows[1].ID, rows[2].ID}; !reflect.DeepEqual(got, []string{"c3", "c1", "c2"}) {
		t.Fatalf("by tier descending, empties still last: %v", got)
	}
	SortAccounts(rows, ParseSort("client_status"))
	if rows[0].ID != "c1" {
		t.Fatalf("by a custom field: %v", rows[0].ID)
	}
	people := ContactRows(accountsData(), crmNow)
	SortContacts(people, ParseSort("-stage"))
	if people[0].ID != "p1" {
		t.Fatalf("by stage: %v", people[0].ID)
	}
	p := Paginate(rows, 1, 1)
	if p.Total != 3 || len(p.Items) != 1 || p.Offset != 1 || p.Limit != 1 {
		t.Fatalf("page: %+v", p)
	}
	if p := Paginate(rows, 10, 0); p.Limit != MaxPage || len(p.Items) != 0 || p.Items == nil {
		t.Fatalf("past the end: %+v", p)
	}
	if p := Paginate(rows, -1, 2); p.Offset != 0 || len(p.Items) != 2 {
		t.Fatalf("negative offset: %+v", p)
	}
}

func TestApplyTags(t *testing.T) {
	cases := []struct {
		tags, add, remove, want []string
	}{
		{nil, nil, nil, []string{}},
		{[]string{"a", "B"}, []string{"b", " c "}, nil, []string{"a", "B", "c"}},
		{[]string{"a", "b"}, nil, []string{"A"}, []string{"b"}},
		{[]string{"a"}, []string{"x"}, []string{"x"}, []string{"a"}},
	}
	for _, c := range cases {
		if got := ApplyTags(c.tags, c.add, c.remove); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%v +%v -%v: %v, want %v", c.tags, c.add, c.remove, got, c.want)
		}
	}
}

func TestListFilterQueryIgnoresAccents(t *testing.T) {
	d := Dataset{Companies: []Company{{ID: "c1", Name: "Forschungszentrum Jülich"}, {ID: "c2", Name: "TU München"}, {ID: "c3", Name: "АльфаБанк"}},
		People: []Person{{ID: "p1", Name: "Dieter Kranzlmüller"}, {ID: "p2", Name: "İnan Yazılı"}}}
	accounts := AccountRows(d)
	contacts := ContactRows(d, crmNow)
	for _, c := range []struct{ q, want string }{{"Julich", "c1"}, {"munchen", "c2"}, {"альфа", "c3"}, {"Kranzlmuller", "p1"}, {"yazili", "p2"}, {"Yazılı", "p2"}} {
		var got []string
		for _, r := range accounts {
			if (ListFilter{Query: c.q}).MatchAccount(r) {
				got = append(got, r.ID)
			}
		}
		for _, r := range contacts {
			if (ListFilter{Query: c.q}).MatchContact(r) {
				got = append(got, r.ID)
			}
		}
		if !reflect.DeepEqual(got, []string{c.want}) {
			t.Errorf("%q finds %v, want %s", c.q, got, c.want)
		}
	}
}
