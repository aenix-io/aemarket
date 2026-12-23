package pdimport

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func dealIndex(ds sales.Dataset, pd int) int {
	for i, d := range ds.CRM.Deals {
		if d.PipedriveID == pd {
			return i
		}
	}
	return -1
}

// A re-run never overwrites a change made in aemarket: a record still as
// the import wrote it is brought up to date, one changed in aemarket stays
// as it is, and when Pipedrive changed it as well it is reported.
func TestReRunKeepsAemarketChanges(t *testing.T) {
	d := loadFixture(t)
	first, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	ds := apply(existing(), first)

	// In aemarket: deal 1 renamed and repriced, activity 2 done, note 1
	// rewritten.
	i := dealIndex(ds, 1)
	ds.CRM.Deals[i].Title, ds.CRM.Deals[i].Amount, ds.CRM.Deals[i].UpdatedAt = "Acme (edited)", 15000, "2026-12-17T10:00:00Z"
	for i := range ds.CRM.Activities {
		if ds.CRM.Activities[i].PipedriveID == 2 {
			ds.CRM.Activities[i].Done, ds.CRM.Activities[i].DoneAt = true, "2026-12-17T10:00:00Z"
		}
	}
	for i := range ds.CRM.Notes {
		if ds.CRM.Notes[i].PipedriveID == 1 {
			ds.CRM.Notes[i].Body = "edited in aemarket"
		}
	}
	// In Pipedrive: deal 1 and deal 2 renamed.
	for i := range d.Deals {
		switch d.Deals[i].ID {
		case 1:
			d.Deals[i].Title, d.Deals[i].UpdateTime = "Acme platform v2", "2026-12-01T00:00:00Z"
		case 2:
			d.Deals[i].Title = "Web form lead, renamed"
		}
	}
	again, err := Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Deals) != 1 || again.Deals[0].PipedriveID != 2 || again.Deals[0].Title != "Web form lead, renamed" {
		t.Fatalf("only deal 2 is written: %+v", again.Deals)
	}
	if len(again.Activities) != 0 || len(again.Notes) != 0 {
		t.Fatalf("activities %+v notes %+v", again.Activities, again.Notes)
	}
	if again.Counts[KindDeals].Kept != 1 || again.Counts[KindActivities].Kept != 1 || again.Counts[KindNotes].Kept != 1 {
		t.Errorf("kept: %+v", again.Counts)
	}
	if len(again.Report.Conflicts) != 1 || again.Report.Conflicts[0].PipedriveID != "1" || again.Report.Conflicts[0].Name != "Acme (edited)" {
		t.Errorf("conflicts: %+v", again.Report.Conflicts)
	}
	if !strings.Contains(again.Text(), "Changed in both aemarket and Pipedrive, kept aemarket's") {
		t.Error(again.Text())
	}
	if !again.OK() {
		t.Errorf("the checks compare Pipedrive's totals, not the kept edits: %+v", again.Checks)
	}

	// A record written before records carried a hash: the history tells
	// what the import wrote.
	legacy := apply(existing(), first)
	j := dealIndex(legacy, 1)
	written := dealHash(legacy.CRM.Deals[j])
	legacy.CRM.Deals[j].PipedriveSync = nil
	legacy.CRM.Deals[j].NextStep = "call them"
	o := opts()
	o.LastWritten = map[string]string{"deals/" + legacy.CRM.Deals[j].ID: written}
	r, _ := Plan(d, legacy, o)
	for _, x := range r.Deals {
		if x.PipedriveID == 1 {
			t.Errorf("a legacy record changed in aemarket is rewritten: %+v", x)
		}
	}
	if len(r.Report.Conflicts) != 1 {
		t.Errorf("a legacy record whose side cannot be told is reported: %+v", r.Report.Conflicts)
	}
	// Without history it is the import's own and brought up to date.
	r, _ = Plan(d, legacy, opts())
	if x := dealBy(t, r, 1); x.Title != "Acme platform v2" || x.PipedriveSync == nil {
		t.Errorf("legacy record: %+v", x)
	}
}

// The hash read from the history is the hash the plan compares with.
func TestRecordHash(t *testing.T) {
	r := plan(t)
	x := dealBy(t, r, 1)
	raw, err := yaml.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	h, err := RecordHash("deals/"+x.ID+".yaml", raw)
	if err != nil || h != x.PipedriveSync.Written {
		t.Fatalf("hash %q %v, written %q", h, err, x.PipedriveSync.Written)
	}
	if k, ok := HistoryKey("activities/2026/05/ABC.yaml"); !ok || k != "activities/ABC" {
		t.Errorf("key %q", k)
	}
	if _, ok := HistoryKey("people/ABC.yaml"); ok {
		t.Error("people are not synced records")
	}
	if _, err := RecordHash("crm/fields.yaml", raw); err == nil {
		t.Error("not a record")
	}
}

// Our own addresses and test companies never decide what a thread is
// about: the deal's company comes first, then the other side's
// organisation, then a person or domain on record under any of their
// addresses.
func TestMailLinksIgnoreOwnSideAndTestRecords(t *testing.T) {
	d := loadFixture(t)
	d.Orgs = append(d.Orgs, PDOrg{ID: 6, Name: "TEST - delete me", AddTime: "2026-03-01 10:00:00"})
	d.Persons = append(d.Persons, PDPerson{ID: 7, Name: "TEST Claude - delete me", OrgID: 6, AddTime: "2026-03-01 10:00:00",
		Emails: []PDEmail{{Value: "owner@example.com", Primary: true}}})
	testParty := PDParty{EmailAddress: "owner@example.com", Name: "Owner", LinkedPersonID: 7, LinkedOrganizationID: 6}
	for i := range d.MailThreads {
		if d.MailThreads[i].ID == 101 {
			d.MailThreads[i].Parties.From = []PDParty{testParty}
		}
	}
	msgs := d.Mail[101]
	for i := range msgs {
		msgs[i].From = append([]PDParty{testParty}, msgs[i].From...)
	}
	msgs[0].Bcc = []PDParty{{EmailAddress: "hidden@initech.example", Name: "Hidden"}}
	// A thread without a deal from the owner to Dan's other address, which
	// Pipedrive did not link.
	d.MailThreads = append(d.MailThreads, PDMailThread{ID: 105, Subject: "Hello Dan", AddTime: "2026-05-05T08:00:00Z",
		Parties: PDParties{From: []PDParty{testParty}, To: []PDParty{{EmailAddress: "dan@home.example"}}}})
	d.Mail[105] = []PDMailMessage{{ID: 1051, From: []PDParty{testParty}, To: []PDParty{{EmailAddress: "dan@home.example"}},
		MessageTime: "2026-05-05T08:00:00Z", SentFlag: 1, Snippet: "hi"}}
	// A thread holding only an unsent draft.
	d.MailThreads = append(d.MailThreads, PDMailThread{ID: 106, Subject: "Draft", AddTime: "2026-05-06T08:00:00Z"})
	d.Mail[106] = []PDMailMessage{{ID: 1061, DraftFlag: 1, MessageTime: "2026-05-06T08:00:00Z"}}

	o := opts()
	o.OwnDomains = []string{"aenix.io"}
	r, err := Plan(d, existing(), o)
	if err != nil {
		t.Fatal(err)
	}
	threads := map[int]sales.MailThread{}
	for _, m := range r.Mail {
		threads[m.PipedriveID] = m
	}
	ps := map[int]string{}
	for _, p := range r.People {
		ps[p.PipedriveID] = p.ID
	}
	th := threads[101]
	if th.CompanyID != "C-ACME" || slices.Contains(th.PersonIDs, ps[7]) || !slices.Contains(th.PersonIDs, "P-ALICE") {
		t.Errorf("thread 101: company %s people %v", th.CompanyID, th.PersonIDs)
	}
	if !reflect.DeepEqual(th.Messages[0].Bcc, []string{"Hidden <hidden@initech.example>"}) {
		t.Errorf("bcc: %+v", th.Messages[0])
	}
	t5 := threads[105]
	var initech string
	for _, c := range r.Companies {
		if c.PipedriveID == 3 {
			initech = c.ID
		}
	}
	if !reflect.DeepEqual(t5.PersonIDs, []string{ps[4]}) || t5.CompanyID != initech {
		t.Errorf("thread 105 is Dan's by his other address: %+v", t5)
	}
	if _, ok := threads[106]; ok || r.Report.DraftOnlyThreads != 1 {
		t.Errorf("a draft-only thread: %d", r.Report.DraftOnlyThreads)
	}
	// The test person is not merged into the owner's colleague record.
	if ps[7] == "" {
		t.Error("the test person has no record of its own")
	}
}

// People merge only by an address with the same name; organisations only
// by the domain with the same name; everything else is kept apart and
// listed. A test person is never merged into a real one.
func TestMergeRules(t *testing.T) {
	d := loadFixture(t)
	d.Persons = append(d.Persons,
		PDPerson{ID: 8, Name: "Rex", AddTime: "2026-03-01 10:00:00", Emails: []PDEmail{{Value: "alice@acme.io", Primary: true}}},
		PDPerson{ID: 9, Name: "TEST Alice Knówn", AddTime: "2026-03-01 10:00:00", Emails: []PDEmail{{Value: "alice@acme.io", Primary: true}}},
		PDPerson{ID: 10, Name: "alice known", AddTime: "2026-03-01 10:00:00",
			Emails: []PDEmail{{Value: "alice@acme.io", Primary: true}, {Value: "alice@home.example"}},
			Phones: []PDEmail{{Value: "+1 555 0100", Primary: true}, {Value: "+1 (555) 0100"}, {Value: "+1 555 0199"}}})
	d.Orgs = append(d.Orgs, PDOrg{ID: 7, Name: "Acme Cloud Services", Website: "acme.io", AddTime: "2026-03-01 10:00:00"})
	r, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	ps := map[int]sales.Person{}
	for _, p := range r.People {
		ps[p.PipedriveID] = p
	}
	if ps[8].ID == "P-ALICE" || ps[9].ID == "P-ALICE" {
		t.Errorf("Rex and the test record are merged into Alice: %+v %+v", ps[8], ps[9])
	}
	alice := ps[1]
	for _, p := range r.People {
		if p.ID == "P-ALICE" {
			alice = p
		}
	}
	if !reflect.DeepEqual(alice.Emails, []string{"alice@home.example"}) || alice.Phone != "+1 555 0100" ||
		!reflect.DeepEqual(alice.Phones, []string{"+1 555 0199"}) {
		t.Errorf("Alice gets the other address and numbers of her second Pipedrive record: %+v", alice)
	}
	reasons := map[int]string{}
	for _, x := range r.Report.Duplicates {
		reasons[x.PipedriveID] = x.Kind + "/" + x.Reason + "/" + x.OfID
	}
	if reasons[8] != "person/email/P-ALICE" || !strings.HasPrefix(reasons[9], "person/email/") || reasons[7] != "company/domain/C-ACME" {
		t.Errorf("duplicates: %v", reasons)
	}
	// Listed once: a second run adds nothing.
	again, _ := Plan(d, apply(existing(), r), opts())
	if again.Duplicates != nil || len(again.Report.Duplicates) != 0 || again.Writes() != 0 {
		t.Errorf("second run: %+v %d", again.Report.Duplicates, again.Writes())
	}
}

// Due times are UTC in Pipedrive and wall-clock times of the workspace's
// zone in aemarket; outcome and priority are kept by their labels; an
// edited note keeps its edit time; closed deals fix their exchange rate.
func TestActivityTimesOutcomeNotesAndClosedFX(t *testing.T) {
	d := loadFixture(t)
	d.ActivityFields = []PDField{
		{Key: "outcome", Options: []PDOption{{ID: "179", Label: "Connected"}}},
		{Key: "priority", Options: []PDOption{{ID: "25", Label: "High"}}},
	}
	for i := range d.Activities {
		switch d.Activities[i].ID {
		case 1:
			d.Activities[i].DueTime, d.Activities[i].Outcome = "23:00", "179"
		case 2:
			d.Activities[i].Priority = "25"
		case 3:
			d.Activities[i].Outcome = "180"
		}
	}
	for i := range d.Notes {
		if d.Notes[i].ID == 1 {
			d.Notes[i].UpdateTime = "2026-04-06 09:00:00"
		}
	}
	madrid, err := time.LoadLocation("Europe/Madrid")
	if err != nil {
		t.Fatal(err)
	}
	o := opts()
	o.Location = madrid
	ex := existing()
	ex.Settings = sales.Settings{Currency: "USD", FX: map[string]float64{"EUR": 1.08}}
	r, err := Plan(d, ex, o)
	if err != nil {
		t.Fatal(err)
	}
	acts := map[int]sales.Activity{}
	for _, a := range r.Activities {
		acts[a.PipedriveID] = a
	}
	if a := acts[1]; a.Due != "2026-05-11" || a.DueTime != "01:00" || a.Outcome != "Connected" {
		t.Errorf("activity 1, 23:00 UTC in May is 01:00 the next day in Madrid: %+v", a)
	}
	if a := acts[2]; a.Due != "2026-05-10" || a.DueTime != "10:00" || a.Priority != "High" {
		t.Errorf("activity 2: %+v", a)
	}
	if a := acts[3]; a.Due != "2026-05-10" || a.DueTime != "" || a.Outcome != "180" {
		t.Errorf("activity 3, a day without a time stays; an unknown option keeps its id: %+v", a)
	}
	for _, n := range r.Notes {
		if n.PipedriveID == 1 && n.UpdatedAt != "2026-04-06T09:00:00Z" {
			t.Errorf("note 1 edit time: %+v", n)
		}
		if n.PipedriveID == 4 && n.UpdatedAt != "" {
			t.Errorf("an unedited note has no edit time: %+v", n)
		}
	}
	if x := dealBy(t, r, 4); x.ClosedFX == nil || x.ClosedFX.Report != "USD" || x.ClosedFX.Rate != 1.08 {
		t.Errorf("won EUR deal: %+v", x.ClosedFX)
	}
	if x := dealBy(t, r, 6); x.ClosedFX == nil || x.ClosedFX.Rate != 1 {
		t.Errorf("lost USD deal: %+v", x.ClosedFX)
	}
	if x := dealBy(t, r, 1); x.ClosedFX != nil {
		t.Errorf("an open deal has no fixed rate: %+v", x.ClosedFX)
	}
	// The rate stays when the table changes later.
	ds := apply(ex, r)
	ds.Settings.FX["EUR"] = 1.25
	again, _ := Plan(d, ds, o)
	if again.Writes() != 0 {
		t.Errorf("a rate change rewrites: %+v", again.Counts)
	}
}

// The address match looks at every person with the address, not the first
// one indexed, so the result does not depend on the order of the records;
// a messenger handle in place of a number is not added again on a re-run.
func TestEmailMatchIsOrderFreeAndHandlesStay(t *testing.T) {
	d := Dump{Persons: []PDPerson{{ID: 1, Name: "Leonella Sadykova", AddTime: "2026-03-01 10:00:00",
		Emails: []PDEmail{{Value: "leonella@aenix.example", Primary: true}}, Phones: []PDEmail{{Value: "@leonella", Primary: true}}}}}
	ex := sales.Dataset{People: []sales.Person{
		{ID: "P-SHORT", Name: "Leonella", Email: "leonella@aenix.example"},
		{ID: "P-FULL", Name: "Leonella Sadykova", Emails: []string{"leonella@aenix.example"}},
	}}
	r, err := Plan(d, ex, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.People) != 1 || r.People[0].ID != "P-FULL" || r.People[0].Phone != "@leonella" || len(r.Report.Duplicates) != 0 {
		t.Fatalf("people %+v duplicates %+v", r.People, r.Report.Duplicates)
	}
	again, _ := Plan(d, apply(ex, r), opts())
	if again.Writes() != 0 {
		t.Fatalf("a re-run writes: %+v", again.People)
	}
}

// A pipeline marked as a call for papers in aemarket keeps the mark over a
// re-run and still gets what changed in Pipedrive.
func TestReRunKeepsThePipelineKind(t *testing.T) {
	d := loadFixture(t)
	first, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	ds := apply(existing(), first)
	id := d.Pipelines[0].ID
	at := slices.IndexFunc(ds.CRM.Config.Pipelines, func(p sales.Pipeline) bool { return p.PipedriveID == int(id) })
	ds.CRM.Config.Pipelines[at].Kind = sales.PipelineCFP
	d.Pipelines[0].Name = "Conference 2027"
	again, err := Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Pipelines) != 1 || again.Pipelines[0].Kind != sales.PipelineCFP || again.Pipelines[0].Name != "Conference 2027" {
		t.Fatalf("renamed and still a call for papers: %+v", again.Pipelines)
	}
}
