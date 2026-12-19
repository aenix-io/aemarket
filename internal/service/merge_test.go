package service_test

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// mergeSeed writes two companies (keep "co-a", other "co-b"), two people
// (keep "p-a", other "p-b") and one record of every kind that links to the
// ones merged away.
func mergeSeed(t *testing.T, f *salestest.Fixture) {
	t.Helper()
	at := "2026-11-01T10:00:00Z"
	ch := store.Change{
		Companies: []model.Company{
			{ID: "co-a", Name: "Carahsoft Technology Corp", Domain: "carahsoft.com", Segment: model.SegmentIntegrator, Tags: []string{"gov"}, PipedriveID: 10},
			{ID: "co-b", Name: "Carahsoft", Segment: model.SegmentDream100, Tier: 1, Tags: []string{"us", "GOV"}, Country: "US", PipedriveID: 11,
				Fields: map[string]any{"partner_of": "co-b"}},
			{ID: "co-c", Name: "Reseller", Segment: model.SegmentOther, Integrators: []model.IntegratorLink{{CompanyID: "co-b", Name: "Carahsoft"}},
				Fields: map[string]any{"partner_of": "co-b", "champion": "p-b"}},
		},
		People: []model.Person{
			{ID: "p-a", Name: "Ann Lee", CompanyID: "co-a", Email: "ann@carahsoft.com", PipedriveID: 20},
			{ID: "p-b", Name: "Ann Lee", CompanyID: "co-b", Email: "ann.lee@gmail.com", Emails: []string{"ann@carahsoft.com"}, Title: "CTO", PipedriveID: 21,
				History: []model.Employment{{CompanyID: "co-b", CompanyName: "Carahsoft", Until: "2025"}}},
		},
		Touches: []model.Touch{{ID: "t1", At: at, Kind: model.TouchEmail, PersonID: "p-b", CompanyID: "co-b"}},
		Signals: []model.Signal{{ID: "s1", At: at, CompanyID: "co-b", PersonID: "p-b", Category: model.SignalNews, Title: "News"}},
		Events:  []model.Event{{ID: "e1", Name: "KubeCon", CompanyIDs: []string{"co-b", "co-a"}, PersonIDs: []string{"p-b"}}},
		Content: []model.Content{{ID: "c1", Title: "Post", Kind: "post", CompanyIDs: []string{"co-b"}, PersonIDs: []string{"p-b"}}},
		Drafts:  []model.Draft{{ID: "dr1", CompanyID: "co-b", PersonID: "p-b", Playbook: "pb", Step: "s1", Template: "t", To: "x@y.z", Subject: "Hi", Status: model.DraftWaiting}},
		Sequences: []model.Sequence{{CompanyID: "co-b", Playbook: "pb", PersonID: "p-b", Status: model.SeqActive, Tried: []string{"p-b"},
			History: []model.SeqEvent{{At: at, Kind: "started", PersonID: "p-b"}}, People: []model.SeqPerson{{PersonID: "p-b", Status: model.PersonActive}}}},
		CRM: store.CRMChange{
			Fields: &[]model.FieldDef{
				{Key: "partner_of", Entity: model.EntityCompany, Label: "Partner of", Type: model.FieldCompany},
				{Key: "champion", Entity: model.EntityCompany, Label: "Champion", Type: model.FieldPerson},
				{Key: "referrer", Entity: model.EntityDeal, Label: "Referred by", Type: model.FieldPerson},
			},
			Deals: []model.Deal{
				{ID: "d1", Title: "Deal", Status: model.DealOpen, CompanyID: "co-b", PersonIDs: []string{"p-b", "p-a"}, PrimaryPersonID: "p-b",
					PersonRoles: map[string][]string{"p-b": {"champion"}, "p-a": {"technical"}}, Fields: map[string]any{"referrer": "p-b"}},
				{ID: "d2", Title: "Partner deal", Status: model.DealOpen, CompanyID: "co-c", PartnerCompanyID: "co-b"},
			},
			Activities:  []model.Activity{{ID: "a1", Kind: "call", Subject: "Call", CompanyID: "co-b", PersonIDs: []string{"p-b"}}},
			Notes:       []model.Note{{ID: "n1", Body: "Note", At: at, CompanyID: "co-b", PersonIDs: []string{"p-b"}}},
			Mail:        []model.MailThread{{ID: "m1", Subject: "Hello", At: at, CompanyID: "co-b", PersonIDs: []string{"p-b"}, Shared: true}},
			Files:       []model.File{{ID: "f1", Name: "deck.pdf", At: at, SHA256: "x", CompanyID: "co-b", PersonIDs: []string{"p-b"}}},
			Submissions: []model.Submission{{ID: "sub1", FormID: "form", At: at, Status: "new", PersonID: "p-b", CompanyID: "co-b"}},
			Duplicates: &[]model.Duplicate{
				{Kind: "company", ID: "co-b", OfID: "co-a", Name: "Carahsoft", OfName: "Carahsoft Technology Corp", Reason: "name", Source: "pipedrive", PipedriveID: 11},
				{Kind: "company", ID: "co-b", OfID: "co-c", Name: "Carahsoft", OfName: "Reseller", Reason: "domain", Source: "pipedrive"},
				{Kind: "person", ID: "p-b", OfID: "p-a", Name: "Ann Lee", OfName: "Ann Lee", Reason: "email", Source: "pipedrive"},
			},
		},
	}
	if err := f.Store.Apply("seed", "seed", ch); err != nil {
		t.Fatal(err)
	}
}

// reopen reads the data from another clone of the remote, as a restarted
// server would.
func reopen(t *testing.T, f *salestest.Fixture) model.Dataset {
	t.Helper()
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	return salestest.OpenAt(t, f.Remote).Data()
}

// snapshot is the data a merge and its revert touch, for comparing.
func snapshot(d model.Dataset) map[string]any {
	return map[string]any{
		"companies": d.Companies, "people": d.People, "touches": d.Touches, "signals": d.Signals, "events": d.Events,
		"content": d.Content, "drafts": d.Drafts, "sequences": d.Sequences, "deals": d.CRM.Deals, "activities": d.CRM.Activities,
		"notes": d.CRM.Notes, "mail": d.CRM.Mail, "files": d.CRM.Files, "submissions": d.CRM.Submissions, "duplicates": d.CRM.Duplicates,
	}
}

func companyOf(d model.Dataset, id string) (model.Company, bool) {
	for _, c := range d.Companies {
		if c.ID == id {
			return c, true
		}
	}
	return model.Company{}, false
}

func personOf(d model.Dataset, id string) (model.Person, bool) {
	for _, p := range d.People {
		if p.ID == id {
			return p, true
		}
	}
	return model.Person{}, false
}

// Merging Carahsoft into Carahsoft Technology Corp moves every link to the
// survivor, keeps the merged id and Pipedrive id as aliases, settles the
// pair and writes one entry, listed in the Trash and the activity log.
// Restoring it from the Trash puts every record back as it was.
func TestMergeCompanyMovesEveryLinkAndUndoes(t *testing.T) {
	f := salestest.New(t)
	mergeSeed(t, f)
	start := snapshot(f.Store.Data())

	pv := salestest.Must[service.MergePreview](t)(f.Svc.MergePreview(service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b"}))
	want := map[string]int{"companies": 1, "people": 1, "deals": 2, "activities": 1, "notes": 1, "mail": 1, "files": 1, "touches": 1,
		"signals": 1, "events": 1, "content": 1, "submissions": 1, "sequences": 1, "drafts": 1}
	if !reflect.DeepEqual(pv.Moves, want) || pv.Pairs != 1 {
		t.Fatalf("preview moves %v, pairs %d", pv.Moves, pv.Pairs)
	}
	var seg service.MergeFieldView
	for _, x := range pv.Fields {
		if x.Key == "segment" {
			seg = x
		}
	}
	if seg.Default != model.MergeOther || seg.Label != "Category" {
		t.Fatalf("Dream 100 is kept by default: %+v", seg)
	}
	if !strings.HasPrefix(pv.URL, "/crm/accounts/merge?keep=co-a&other=co-b") {
		t.Fatal(pv.URL)
	}
	kv, ov := pv.Keep.(model.Company).Version, pv.Other.(model.Company).Version
	res := salestest.Must[service.MergeResult](t)(f.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b",
		KeepVersion: kv, OtherVersion: ov, Choices: map[string]string{"name": "keep"}}))
	if res.ID != "co-a" || res.UndoID == "" || res.Moves["deals"] != 2 {
		t.Fatalf("%+v", res)
	}

	// Read the result back from the remote, as a restarted server would.
	d := reopen(t, f)
	if _, ok := companyOf(d, "co-b"); ok {
		t.Fatal("the merged company is gone")
	}
	a, _ := companyOf(d, "co-a")
	if a.Name != "Carahsoft Technology Corp" || a.Segment != model.SegmentDream100 || a.Tier != 1 || a.Country != "US" ||
		!reflect.DeepEqual(a.Tags, []string{"gov", "us"}) || !reflect.DeepEqual(a.MergedIDs, []string{"co-b"}) ||
		a.PipedriveID != 10 || !reflect.DeepEqual(a.PipedriveIDs, []int{11}) || a.Fields["partner_of"] != "co-a" {
		t.Fatalf("survivor: %+v", a)
	}
	c, _ := companyOf(d, "co-c")
	if c.Integrators[0].CompanyID != "co-a" || c.Fields["partner_of"] != "co-a" {
		t.Fatalf("company links: %+v", c)
	}
	pb, _ := personOf(d, "p-b")
	if pb.CompanyID != "co-a" || pb.History[0].CompanyID != "co-a" {
		t.Fatalf("people: %+v", pb)
	}
	for _, x := range d.CRM.Deals {
		if (x.ID == "d1" && x.CompanyID != "co-a") || (x.ID == "d2" && x.PartnerCompanyID != "co-a") {
			t.Fatalf("deal %+v", x)
		}
	}
	links := []string{d.CRM.Activities[0].CompanyID, d.CRM.Notes[0].CompanyID, d.CRM.Mail[0].CompanyID, d.CRM.Files[0].CompanyID,
		d.Touches[0].CompanyID, d.Signals[0].CompanyID, d.CRM.Submissions[0].CompanyID, d.Drafts[0].CompanyID}
	for i, l := range links {
		if l != "co-a" {
			t.Fatalf("link %d: %q", i, l)
		}
	}
	if !reflect.DeepEqual(d.Events[0].CompanyIDs, []string{"co-a"}) || !reflect.DeepEqual(d.Content[0].CompanyIDs, []string{"co-a"}) {
		t.Fatalf("events %v content %v", d.Events[0].CompanyIDs, d.Content[0].CompanyIDs)
	}
	if len(d.Sequences) != 1 || d.Sequences[0].CompanyID != "co-a" || d.Sequences[0].Status != model.SeqActive {
		t.Fatalf("sequences %+v", d.Sequences)
	}
	if len(d.CRM.Duplicates) != 2 || d.CRM.Duplicates[0].Kind != "company" || d.CRM.Duplicates[0].ID != "co-a" || d.CRM.Duplicates[0].OfID != "co-c" {
		t.Fatalf("pairs: %+v", d.CRM.Duplicates)
	}

	// The old address opens the survivor.
	acc := salestest.Must[service.AccountDetail](t)(f.Svc.Account("co-b"))
	if acc.Company.ID != "co-a" || len(acc.Deals) != 1 || len(acc.PartnerDeals) != 1 {
		t.Fatalf("alias: %+v", acc.Company)
	}
	if _, err := f.Svc.Timeline(admin, "co-b", "", ""); err != nil {
		t.Fatalf("timeline by the old id: %v", err)
	}

	trash := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoDelete))
	log := salestest.Must[[]service.UndoView](t)(f.Svc.UndoList(admin, model.UndoBulk))
	if len(trash) != 1 || len(log) != 1 || trash[0].ID != res.UndoID || trash[0].Kind != model.UndoMerge ||
		trash[0].Title != "Carahsoft into Carahsoft Technology Corp" {
		t.Fatalf("trash %+v log %+v", trash, log)
	}
	// Only its author or an admin undoes it.
	if _, err := f.Svc.RevertUndo(service.Visitor{Login: "kvaps", CanWrite: true}, res.UndoID); err == nil {
		t.Fatal("someone else undid the merge")
	}
	rv := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(service.Visitor{Login: "tim", CanWrite: true}, res.UndoID))
	if len(rv.Skipped) != 0 {
		t.Fatalf("revert skipped %v", rv.Skipped)
	}
	back := snapshot(reopen(t, f))
	for k, v := range start {
		if !sameSet(v, back[k]) {
			t.Fatalf("%s after the undo:\n%+v\nwas\n%+v", k, back[k], v)
		}
	}
}

// sameSet compares two lists of records whatever their order.
func sameSet(a, b any) bool {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	if va.Len() != vb.Len() {
		return false
	}
	used := make([]bool, vb.Len())
	for i := 0; i < va.Len(); i++ {
		found := false
		for j := 0; j < vb.Len(); j++ {
			if !used[j] && asYAML(va.Index(i).Interface()) == asYAML(vb.Index(j).Interface()) {
				used[j], found = true, true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// asYAML is a record as the store writes it, with its id.
func asYAML(x any) string {
	raw, _ := yaml.Marshal(x)
	v := reflect.ValueOf(x)
	return fmt.Sprintf("%v %v\n%s", v.FieldByName("ID"), v.FieldByName("CompanyID"), raw)
}

// Merging a person moves their deals (with the main contact and the
// roles), tasks, notes, mail, files, touches, signals, events, content,
// submissions, sequences, drafts and person fields; the survivor keeps
// every address. The undo puts it all back.
func TestMergePersonMovesEveryLinkAndUndoes(t *testing.T) {
	f := salestest.New(t)
	mergeSeed(t, f)
	start := snapshot(f.Store.Data())
	pv := salestest.Must[service.MergePreview](t)(f.Svc.MergePreview(service.MergeInput{Kind: "person", KeepID: "p-a", OtherID: "p-b"}))
	want := map[string]int{"companies": 1, "deals": 1, "activities": 1, "notes": 1, "mail": 1, "files": 1, "touches": 1, "signals": 1,
		"events": 1, "content": 1, "submissions": 1, "sequences": 1, "drafts": 1}
	if !reflect.DeepEqual(pv.Moves, want) {
		t.Fatalf("moves %v", pv.Moves)
	}
	res := salestest.Must[service.MergeResult](t)(f.Svc.Merge("tim", service.MergeInput{Kind: "person", KeepID: "p-a", OtherID: "p-b",
		KeepVersion: pv.Keep.(model.Person).Version, OtherVersion: pv.Other.(model.Person).Version,
		Choices: map[string]string{"company_id": "keep", "email": "other"}}))
	d := f.Store.Data()
	a, _ := personOf(d, "p-a")
	if _, ok := personOf(d, "p-b"); ok {
		t.Fatal("the merged person is gone")
	}
	if a.Email != "ann.lee@gmail.com" || !reflect.DeepEqual(a.Emails, []string{"ann@carahsoft.com"}) || a.Title != "CTO" ||
		a.CompanyID != "co-a" || len(a.History) != 1 || !reflect.DeepEqual(a.MergedIDs, []string{"p-b"}) || !reflect.DeepEqual(a.PipedriveIDs, []int{21}) {
		t.Fatalf("survivor %+v", a)
	}
	deal := d.CRM.Deals[slices.IndexFunc(d.CRM.Deals, func(x model.Deal) bool { return x.ID == "d1" })]
	if !reflect.DeepEqual(deal.PersonIDs, []string{"p-a"}) || deal.PrimaryPersonID != "p-a" || deal.Fields["referrer"] != "p-a" ||
		!reflect.DeepEqual(deal.PersonRoles, map[string][]string{"p-a": {"technical", "champion"}}) {
		t.Fatalf("deal %+v", deal)
	}
	co, _ := companyOf(d, "co-c")
	if co.Fields["champion"] != "p-a" {
		t.Fatalf("company field %+v", co.Fields)
	}
	links := []string{d.Touches[0].PersonID, d.Signals[0].PersonID, d.CRM.Submissions[0].PersonID, d.Drafts[0].PersonID,
		d.CRM.Activities[0].PersonIDs[0], d.CRM.Notes[0].PersonIDs[0], d.CRM.Mail[0].PersonIDs[0], d.CRM.Files[0].PersonIDs[0],
		d.Events[0].PersonIDs[0], d.Content[0].PersonIDs[0], d.Sequences[0].PersonID, d.Sequences[0].Tried[0], d.Sequences[0].History[0].PersonID,
		d.Sequences[0].People[0].PersonID}
	for i, l := range links {
		if l != "p-a" {
			t.Fatalf("link %d: %q", i, l)
		}
	}
	if slices.ContainsFunc(d.CRM.Duplicates, func(x model.Duplicate) bool { return x.Kind == "person" }) {
		t.Fatal("the person pair is settled")
	}
	ct := salestest.Must[service.ContactDetail](t)(f.Svc.Contact("p-b"))
	if ct.Person.ID != "p-a" {
		t.Fatal("the old address opens the survivor")
	}
	salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(admin, res.UndoID))
	back := snapshot(f.Store.Data())
	for k, v := range start {
		if !sameSet(v, back[k]) {
			t.Fatalf("%s after the undo:\n%+v\nwas\n%+v", k, back[k], v)
		}
	}
}

// A merge made on versions that changed since is refused with the record
// as it is now; nothing is written. A wrong choice and a merge of a record
// with itself are refused too.
func TestMergeConflicts(t *testing.T) {
	f := salestest.New(t)
	mergeSeed(t, f)
	pv := salestest.Must[service.MergePreview](t)(f.Svc.MergePreview(service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b"}))
	s := salestest.Str
	// Someone renames the merged company after the screen opened.
	salestest.Must[model.Company](t)(f.Svc.UpdateCompany("kvaps", "co-b", service.CompanyInput{Name: s("Carahsoft Inc")}))
	before := snapshot(f.Store.Data())
	_, err := f.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b",
		KeepVersion: pv.Keep.(model.Company).Version, OtherVersion: pv.Other.(model.Company).Version})
	ce, ok := service.AsConflict(err)
	if !ok || ce.ID != "co-b" || ce.By != "kvaps" || ce.Current.(model.Company).Name != "Carahsoft Inc" {
		t.Fatalf("conflict: %v %+v", err, ce)
	}
	if !reflect.DeepEqual(before, snapshot(f.Store.Data())) {
		t.Fatal("a refused merge wrote something")
	}
	for _, in := range []service.MergeInput{
		{Kind: "company", KeepID: "co-a", OtherID: "co-a"},
		{Kind: "company", KeepID: "co-a", OtherID: "co-b", Choices: map[string]string{"segment": "both"}},
		{Kind: "company", KeepID: "co-a", OtherID: "nope"},
		{Kind: "deal", KeepID: "d1", OtherID: "d2"},
	} {
		if _, err := f.Svc.Merge("tim", in); err == nil {
			t.Fatalf("accepted %+v", in)
		}
	}
	// On the current versions it goes through.
	pv = salestest.Must[service.MergePreview](t)(f.Svc.MergePreview(service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b"}))
	salestest.Must[service.MergeResult](t)(f.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b",
		KeepVersion: pv.Keep.(model.Company).Version, OtherVersion: pv.Other.(model.Company).Version}))
	// The merged record is gone: a second merge of it is a 404.
	if _, err := f.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b"}); err == nil ||
		!strings.Contains(err.Error(), "not on record") {
		t.Fatalf("merged twice: %v", err)
	}
}

// An undo skips a moved record edited since the merge and names it; the
// rest comes back.
func TestMergeUndoSkipsRecordsEditedSince(t *testing.T) {
	f := salestest.New(t)
	mergeSeed(t, f)
	res := salestest.Must[service.MergeResult](t)(f.Svc.Merge("tim", service.MergeInput{Kind: "company", KeepID: "co-a", OtherID: "co-b"}))
	s := salestest.Str
	salestest.Must[model.Note](t)(f.Svc.UpdateNote("kvaps", "n1", service.NoteInput{Body: s("Edited")}))
	rv := salestest.Must[service.RevertResult](t)(f.Svc.RevertUndo(admin, res.UndoID))
	if len(rv.Skipped) != 1 || !strings.Contains(rv.Skipped[0], "note n1 was edited since") {
		t.Fatalf("%+v", rv)
	}
	d := f.Store.Data()
	if _, ok := companyOf(d, "co-b"); !ok {
		t.Fatal("the company is back")
	}
	if d.CRM.Notes[0].CompanyID != "co-a" || d.CRM.Notes[0].Body != "Edited" {
		t.Fatal("the edited note keeps the edit")
	}
}

// The duplicates list joins the pairs on file with the live check; Not a
// duplicate marks pairs of both sources and they leave the list.
func TestDuplicatesListAndDismiss(t *testing.T) {
	f := salestest.New(t)
	mergeSeed(t, f)
	// A live pair: the same domain.
	if err := f.Store.Apply("seed", "seed", store.Change{Companies: []model.Company{{ID: "co-d", Name: "Carahsoft Gov", Domain: "https://www.carahsoft.com/", Segment: model.SegmentOther}}}); err != nil {
		t.Fatal(err)
	}
	all := salestest.Must[[]model.DuplicateCandidate](t)(f.Svc.Duplicates(service.DuplicatesQuery{}))
	var live *model.DuplicateCandidate
	for i, x := range all {
		if x.Source == "live" && x.Reason == "domain" {
			live = &all[i]
		}
	}
	if len(all) != 4 || live == nil || live.Value != "carahsoft.com" || all[len(all)-1].Kind != "person" {
		t.Fatalf("%+v", all)
	}
	one := salestest.Must[[]model.DuplicateCandidate](t)(f.Svc.Duplicates(service.DuplicatesQuery{Kind: "company", ID: "co-c"}))
	if len(one) != 1 || one[0].ID != "co-b" {
		t.Fatalf("%+v", one)
	}
	var in service.DismissInput
	in.Pairs = append(in.Pairs, struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		OfID string `json:"of_id"`
	}{"company", live.OfID, live.ID}, struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
		OfID string `json:"of_id"`
	}{"company", "co-b", "co-c"})
	if n := salestest.Must[int](t)(f.Svc.DismissDuplicates("tim", in)); n != 2 {
		t.Fatalf("dismissed %d", n)
	}
	left := salestest.Must[[]model.DuplicateCandidate](t)(f.Svc.Duplicates(service.DuplicatesQuery{}))
	if len(left) != 2 {
		t.Fatalf("%+v", left)
	}
	withDismissed := salestest.Must[[]model.DuplicateCandidate](t)(f.Svc.Duplicates(service.DuplicatesQuery{Dismissed: true}))
	if len(withDismissed) != 4 {
		t.Fatalf("%+v", withDismissed)
	}
	in.Pairs[0].ID = "gone"
	if _, err := f.Svc.DismissDuplicates("tim", in); err == nil {
		t.Fatal("dismissed a pair that is not listed")
	}
}
