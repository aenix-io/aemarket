package pdimport

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

func loadFixture(t *testing.T) Dump {
	t.Helper()
	d, err := Load("testdata/dump")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// existing is what the repository holds before the import: companies and
// people of the outreach, edited by hand, and a form's seeded field.
func existing() sales.Dataset {
	return sales.Dataset{
		Companies: []sales.Company{
			{ID: "C-ACME", Name: "Acme", Domain: "acme.io", Segment: sales.SegmentDream100, Notes: "hand note", Industry: "Cloud"},
			{ID: "C-GLOBEX", Name: "Globex", Segment: sales.SegmentIntegrator},
		},
		People: []sales.Person{
			{ID: "P-ALICE", Name: "ALICE Knówn", Email: "alice@acme.io", Title: "Chief Technology Officer", CompanyID: "C-ACME"},
			{ID: "P-BOB", Name: "Bob", LinkedIn: "https://www.linkedin.com/in/bob/", CompanyID: "C-GLOBEX"},
			{ID: "P-CAROL", Name: "Carol Named", CompanyID: "C-GLOBEX"},
		},
		CRM: sales.CRMData{Config: sales.CRMConfig{Fields: []sales.FieldDef{
			{Key: "gdpr_consent", Entity: sales.EntityDeal, Label: "GDPR consent", Type: sales.FieldSelect,
				Options: []sales.Option{{Value: "I agree", Label: "I agree"}}},
		}}},
	}
}

func opts() Options {
	return Options{UserMap: map[int]string{1: "tym83", 2: "anna"}, Actor: "tym83", Now: "2026-12-17T00:00:00Z",
		FormFields: []string{"Form only question"}}
}

func TestLoad(t *testing.T) {
	d := loadFixture(t)
	if len(d.Deals) != 10 {
		t.Fatalf("deals merged by id: %d, want 10", len(d.Deals))
	}
	for _, x := range d.Deals {
		if x.ID == 5 && x.Status != "lost" {
			t.Errorf("deal 5: the lost list should win over the stale open copy, got %q", x.Status)
		}
	}
	if _, ok := d.Mail[101]; !ok {
		t.Error("thread 101's messages are not loaded")
	}
	if _, ok := d.Mail[102]; ok {
		t.Error("thread 102 has no file and should have no messages")
	}
	if !reflect.DeepEqual(d.Unreadable, []string{"mail/103.json"}) {
		t.Errorf("unreadable mail: %v", d.Unreadable)
	}
	if len(d.Blobs) != 4 || d.Blobs[3].Size != int64(len("%PDF-1.4 proposal")) || len(d.Blobs[3].SHA256) != 64 {
		t.Errorf("blobs: %+v", d.Blobs)
	}
	if got := d.Leads[0].CustomFields; len(got) != 3 {
		t.Errorf("lead custom fields: %v", got)
	}
	if _, err := Load(t.TempDir()); !errors.Is(err, ErrNotADump) {
		t.Errorf("an empty directory: %v, want ErrNotADump", err)
	}
}

func plan(t *testing.T) Result {
	t.Helper()
	r, err := Plan(loadFixture(t), existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func dealBy(t *testing.T, r Result, pd int) sales.Deal {
	t.Helper()
	for _, d := range r.Deals {
		if d.PipedriveID == pd {
			return d
		}
	}
	t.Fatalf("deal %d not planned", pd)
	return sales.Deal{}
}

func fieldKey(r Result, e sales.FieldEntity, label string) string {
	for _, f := range r.Report.Fields {
		if f.Entity == e && f.Label == label {
			return f.Key
		}
	}
	return ""
}

func TestPlanPipelines(t *testing.T) {
	r := plan(t)
	if len(r.Pipelines) != 7 {
		t.Fatalf("pipelines: %d", len(r.Pipelines))
	}
	var names []string
	for _, p := range r.Pipelines {
		names = append(names, p.Name)
	}
	want := []string{"Worldwide", "Dream 100", "Inbound — Discovery", "Partner Program", "Course Enrollment", "Cozystack Tour 2026", "Интеграторы"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("order: %v", names)
	}
	d100 := r.Pipelines[1]
	if d100.ID != "pd-2" || d100.PipedriveID != 2 || len(d100.Stages) != 3 {
		t.Fatalf("Dream 100: %+v", d100)
	}
	if s := d100.Stages[0]; s.ID != "pd-20" || s.Name != "Контакт" || s.Probability != 10 || s.RottingDays != 14 || s.PipedriveID != 20 {
		t.Errorf("first stage by order: %+v", s)
	}
	if d100.Stages[2].Probability != 60 {
		t.Errorf("probabilities kept where set: %+v", d100.Stages)
	}
	inbound := r.Pipelines[2]
	if len(inbound.Stages) != 2 || inbound.Stages[0].Probability != 10 || inbound.Stages[1].Probability != 90 {
		t.Errorf("Inbound: the inactive unused stage is dropped, the default 100 becomes the 10–90 ladder: %+v", inbound.Stages)
	}
	if !r.Pipelines[0].Archived || r.Pipelines[0].Stages[1].Kind != sales.StageLost || r.Pipelines[0].Stages[0].Kind != sales.StageOpen {
		t.Errorf("Worldwide: %+v", r.Pipelines[0])
	}
	if r.Pipelines[3].Stages[1].Kind != sales.StageLost {
		t.Errorf("Declined is a lost stage: %+v", r.Pipelines[3].Stages)
	}
}

func TestPlanFields(t *testing.T) {
	r := plan(t)
	defs := map[string]sales.FieldDef{}
	for _, f := range r.Fields {
		defs[string(f.Entity)+"/"+f.Key] = f
	}
	want := map[string]sales.FieldType{
		"deal/company_size": sales.FieldSelect, "deal/topic_area": sales.FieldMultiselect, "deal/talk_abstract": sales.FieldTextarea,
		"deal/workshop_day": sales.FieldDate, "deal/seats": sales.FieldNumber, "deal/budget": sales.FieldMoney,
		"deal/contact_phone": sales.FieldPhone, "deal/reseller": sales.FieldCompany, "deal/referrer": sales.FieldPerson,
		"deal/account_manager": sales.FieldText, "deal/strana_workshop_online": sales.FieldText,
		"deal/dolzhnost_workshop_online": sales.FieldText, "deal/workshop_city": sales.FieldText, "deal/workshop_city_2": sales.FieldText,
		"deal/form_only_question": sales.FieldText, "deal/q_a_topic": sales.FieldText, "deal/gdpr_consent": sales.FieldSelect,
		"deal/strange":        sales.FieldText,
		"deal/empty_question": sales.FieldText,
		"person/summaries":    sales.FieldTextarea, "person/github_x": sales.FieldText,
		"company/map_link": sales.FieldText, "company/chat_link_telegram_slack": sales.FieldText,
		"company/client_status": sales.FieldSelect, "company/summaries": sales.FieldTextarea, "company/meetings_summary": sales.FieldTextarea,
	}
	for k, ft := range want {
		f, ok := defs[k]
		if !ok {
			t.Errorf("field %s not planned", k)
			continue
		}
		if f.Type != ft || f.PipedriveKey == "" {
			t.Errorf("field %s: %+v", k, f)
		}
	}
	if len(defs) != len(want) {
		t.Errorf("planned %d fields, want %d: %v", len(defs), len(want), defs)
	}
	if o := defs["deal/company_size"].Options; len(o) != 2 || o[1].Value != "51–500" || o[1].Label != "51–500" {
		t.Errorf("options keep labels as values, entities decoded: %+v", o)
	}
	if f := defs["deal/gdpr_consent"]; f.Label != "GDPR consent" || f.PipedriveKey != fmt.Sprintf("%040x", 121) {
		t.Errorf("the form's seed is adopted: %+v", f)
	}
	if f := defs["deal/workshop_city"]; f.Label != "Workshop city" {
		t.Errorf("the lower Pipedrive id keeps the plain key: %+v", f)
	}
	skipped := map[string]string{}
	for _, s := range r.Report.SkippedFields {
		skipped[s.Label] = s.Reason
	}
	if skipped["Tour region (unused select — safe to delete)"] != "unused leftover without a value" || len(skipped) != 1 {
		t.Errorf("skipped: %v", skipped)
	}
	if r.Report.UnknownTypes["weird_type"] != 1 {
		t.Errorf("unknown types: %v", r.Report.UnknownTypes)
	}
	if fieldKey(r, sales.EntityDeal, "UTM Source") != "utm.source" || fieldKey(r, sales.EntityPerson, "Job title") != "title" {
		t.Errorf("built-in targets: %+v", r.Report.Fields)
	}
}

func TestPlanCompaniesAndPeople(t *testing.T) {
	r := plan(t)
	cos := map[int]sales.Company{}
	for _, c := range r.Companies {
		cos[c.PipedriveID] = c
	}
	acme := cos[1]
	if acme.ID != "C-ACME" || acme.Name != "Acme" || acme.Notes != "hand note" || acme.Industry != "Cloud" || acme.Employees != 250 ||
		acme.Country != "Germany" || acme.Segment != sales.SegmentDream100 {
		t.Errorf("Acme matched by domain, only blanks filled: %+v", acme)
	}
	if acme.Fields["map_link"] != "https://map.example/acme" || acme.Fields["client_status"] != "1. Client" || acme.Fields["summaries"] != "Long summary" {
		t.Errorf("Acme custom fields: %v", acme.Fields)
	}
	if cos[2].ID == "C-GLOBEX" || cos[2].ID == "" || cos[2].Fields["chat_link_telegram_slack"] != "https://t.me/globex" {
		t.Errorf("Globex GmbH, the same name without a domain, is kept apart: %+v", cos[2])
	}
	ini := cos[3]
	if ini.ID == "" || ini.Segment != sales.SegmentOther || ini.Source != "pipedrive" || ini.Domain != "initech.example" ||
		ini.LinkedIn != "https://www.linkedin.com/company/initech" || ini.CreatedAt != "2026-03-04T10:00:00Z" || ini.CreatedBy != "tym83" {
		t.Errorf("Initech created: %+v", ini)
	}
	if cos[5].Domain != "" {
		t.Errorf("a LinkedIn website is not a domain: %+v", cos[5])
	}
	if _, ok := cos[4]; ok {
		t.Error("a deleted organization is imported")
	}
	if r.Report.CompaniesMatched["domain"] != 1 || r.Report.CompaniesMatched["kept apart"] != 1 || r.Report.CompaniesMatched["name"] != 0 {
		t.Errorf("company matches: %v", r.Report.CompaniesMatched)
	}
	if c := r.Counts[KindCompanies]; c.Created != 3 || c.Updated != 1 || c.Skipped != 1 {
		t.Errorf("company counts: %+v", c)
	}

	ps := map[int]sales.Person{}
	for _, p := range r.People {
		ps[p.PipedriveID] = p
	}
	alice := ps[1]
	if alice.ID != "P-ALICE" || alice.Title != "Chief Technology Officer" || alice.LinkedIn != "https://www.linkedin.com/in/alice/" ||
		alice.Fields["summaries"] != "Alice summary" {
		t.Errorf("Alice matched by email, title kept: %+v", alice)
	}
	if alice.Name != "ALICE Knówn" || len(alice.Emails) != 0 {
		t.Errorf("Alice, the same name but for case and accents, keeps hers: %+v", alice)
	}
	if ps[2].ID == "P-BOB" || ps[2].ID == "" {
		t.Errorf("Bob, the same LinkedIn under another name, is kept apart: %+v", ps[2])
	}
	if ps[3].ID == "P-CAROL" || ps[3].Email != "carol@globex.example" || ps[3].CompanyID != cos[2].ID {
		t.Errorf("Carol of Globex GmbH is a person of her own: %+v", ps[3])
	}
	dan := ps[4]
	if dan.Email != "dan@initech.example" || !reflect.DeepEqual(dan.Emails, []string{"dan@home.example"}) || dan.Title != "Engineer" ||
		dan.Location != "Germany" || dan.CompanyID != ini.ID || dan.Fields["github_x"] != "github.com/dan" || dan.Phone != "+49 30 1234" ||
		dan.Fields["phone"] != nil || dan.Segment != "" || dan.Source != "pipedrive" {
		t.Errorf("Dan created: %+v", dan)
	}
	eve := ps[5]
	if eve.Name != "Eve Solo" || eve.CompanyID != "" || eve.Segment != sales.SegmentOther {
		t.Errorf("Eve, without a company: %+v", eve)
	}
	if m := r.Report.PeopleMatched; m["email"] != 1 || m["kept apart"] != 1 || m["linkedin"] != 0 || m["name"] != 0 {
		t.Errorf("people matches: %v", m)
	}
	dups := map[string]sales.Duplicate{}
	for _, d := range r.Report.Duplicates {
		dups[d.Kind+"/"+d.OfID] = d
	}
	if d := dups["company/C-GLOBEX"]; d.ID != cos[2].ID || d.Reason != "name" || d.PipedriveID != 2 || d.Source != "pipedrive" {
		t.Errorf("Globex duplicate: %+v", d)
	}
	if d := dups["person/P-BOB"]; d.ID != ps[2].ID || d.Reason != "linkedin" || d.Name != "Bob Linked" || d.OfName != "Bob" {
		t.Errorf("Bob duplicate: %+v", d)
	}
	if len(dups) != 2 || r.Duplicates == nil || len(*r.Duplicates) != 2 {
		t.Errorf("duplicates: %+v", r.Report.Duplicates)
	}
	if !strings.Contains(r.Text(), "Possible duplicates") || !strings.Contains(r.Text(), `"Bob Linked"`) {
		t.Error(r.Text())
	}
}

func TestPlanDeals(t *testing.T) {
	r := plan(t)
	ps := map[int]string{}
	for _, p := range r.People {
		ps[p.PipedriveID] = p.ID
	}
	cos := map[int]string{}
	for _, c := range r.Companies {
		cos[c.PipedriveID] = c.ID
	}
	d1 := dealBy(t, r, 1)
	if d1.Status != sales.DealOpen || d1.PipelineID != "pd-2" || d1.StageID != "pd-22" || d1.CompanyID != "C-ACME" ||
		d1.PrimaryPersonID != "P-ALICE" || d1.Amount != 50000 || d1.Currency != "EUR" || d1.Owner != "tym83" ||
		d1.ExpectedClose != "2026-12-31" || d1.Probability == nil || *d1.Probability != 70 || d1.Source != "dream100" ||
		!reflect.DeepEqual(d1.Labels, []string{"Hot"}) || d1.CreatedAt != "2026-04-01T10:00:00Z" || d1.UpdatedAt != "2026-04-10T10:00:00Z" {
		t.Errorf("deal 1: %+v", d1)
	}
	wantHist := []sales.StageEntry{{PipelineID: "pd-2", StageID: "pd-20", At: "2026-04-01T10:00:00Z", By: "tym83"},
		{PipelineID: "pd-2", StageID: "pd-22", At: "2026-05-01T09:00:00Z", By: "tym83"}}
	if !reflect.DeepEqual(d1.StageHistory, wantHist) {
		t.Errorf("history: %+v", d1.StageHistory)
	}
	wantFields := map[string]any{
		"company_size": "51–500", "topic_area": []string{"Storage", "GPU"}, "talk_abstract": "Abstract text",
		"workshop_day": "2026-06-15", "seats": 3.0, "budget": 1200.5, "contact_phone": "+1 555", "reseller": cos[3],
		"referrer": ps[4], "account_manager": "anna", "strana_workshop_online": "Germany", "workshop_city": "Berlin",
		"workshop_city_2": "Paris", "q_a_topic": "k8s",
	}
	if !reflect.DeepEqual(d1.Fields, wantFields) {
		t.Errorf("deal 1 fields:\n got %#v\nwant %#v", d1.Fields, wantFields)
	}
	d2 := dealBy(t, r, 2)
	if d2.Source != "inbound" || d2.SourceDetail != "Aenix — Discovery Call" || d2.UTM != (sales.UTM{Source: "google", Medium: "cpc", Campaign: "spring"}) ||
		d2.Fields["gdpr_consent"] != "I agree" || d2.Fields["dolzhnost_workshop_online"] != "CTO" || d2.Fields["strange"] != "x" ||
		len(d2.StageHistory) != 1 || d2.StageHistory[0].StageID != "pd-10" {
		t.Errorf("deal 2: %+v", d2)
	}
	if d3 := dealBy(t, r, 3); d3.Source != "integrator" || d3.Owner != "anna" || d3.CompanyID != cos[2] {
		t.Errorf("deal 3: %+v", d3)
	}
	if d4 := dealBy(t, r, 4); d4.Status != sales.DealWon || d4.WonAt != "2026-04-20T12:00:00Z" || d4.Source != "training" ||
		d4.DealType != "training" || d4.CompanyID != "" || d4.PrimaryPersonID != ps[5] {
		t.Errorf("deal 4: %+v", d4)
	}
	lost := map[int][3]string{
		5:  {"Partner declined", "Declined", "2026-05-02T10:00:00Z"},
		6:  {"No response", "не выходят на связь", "2026-05-03T10:00:00Z"},
		7:  {"Duplicate", "Дубль", "2026-05-04T10:00:00Z"},
		8:  {"Chose a competitor", "Остановились на другом решении", "2026-05-05T10:00:00Z"},
		10: {"Not a fit", "Declined", "2026-05-06T10:00:00Z"},
	}
	for id, w := range lost {
		d := dealBy(t, r, id)
		if d.Status != sales.DealLost || d.LostReason != w[0] || d.LostNote != w[1] || d.LostAt != w[2] {
			t.Errorf("deal %d: %q %q %q", id, d.LostReason, d.LostNote, d.LostAt)
		}
	}
	if d5 := dealBy(t, r, 5); d5.Source != "partner" || d5.DealType != "partner" {
		t.Errorf("deal 5: %+v", d5)
	}
	if d8 := dealBy(t, r, 8); d8.Source != "event" {
		t.Errorf("deal 8: %+v", d8)
	}
	if d6 := dealBy(t, r, 6); d6.Source != "other" {
		t.Errorf("deal 6: %+v", d6)
	}
	if len(r.Report.UnmappedLostReasons) != 0 {
		t.Errorf("unmapped: %v", r.Report.UnmappedLostReasons)
	}
	if c := r.Counts[KindDeals]; c.Created != 9 || c.Skipped != 1 {
		t.Errorf("deal counts: %+v", c)
	}
	if !r.OK() {
		t.Errorf("checks: %+v", r.Checks)
	}
	if r.Checks[1].Want != "EUR 50900.00, USD 10300.00" {
		t.Errorf("amount check: %+v", r.Checks[1])
	}
}

func TestPlanLeads(t *testing.T) {
	r := plan(t)
	var a, b *sales.Deal
	for i := range r.Deals {
		switch r.Deals[i].PipedriveLeadID {
		case "lead-a":
			a = &r.Deals[i]
		case "lead-b":
			b = &r.Deals[i]
		case "lead-c":
			t.Error("a converted lead is imported beside its deal")
		}
	}
	if a == nil || b == nil {
		t.Fatal("leads not planned")
	}
	if a.Status != sales.DealLead || a.PipelineID != "" || a.Amount != 500 || a.Currency != "EUR" || a.ExpectedClose != "2026-09-01" ||
		a.Source != "inbound" || a.SourceDetail != "Cozystack Tour 2026 — Europe — Berlin" || a.UTM.Source != "linkedin" ||
		!reflect.DeepEqual(a.Labels, []string{"Hot"}) || a.Fields["strana_workshop_online"] != "France" ||
		!reflect.DeepEqual(a.Fields["topic_area"], []string{"Networking"}) || a.CreatedAt != "2026-04-25T13:34:31Z" {
		t.Errorf("lead a: %+v", a)
	}
	if b.Status != sales.DealLost || b.LostAt != "2026-05-01T00:00:00Z" || b.LostReason != "Other" || b.Source != "other" || b.SourceDetail != "API" {
		t.Errorf("archived lead b: %+v", b)
	}
	if c := r.Counts[KindLeads]; c.Created != 2 || c.Skipped != 1 {
		t.Errorf("lead counts: %+v", c)
	}
}

func TestPlanActivitiesAndNotes(t *testing.T) {
	r := plan(t)
	d1 := dealBy(t, r, 1)
	var lead string
	for _, d := range r.Deals {
		if d.PipedriveLeadID == "lead-a" {
			lead = d.ID
		}
	}
	acts := map[int]sales.Activity{}
	for _, a := range r.Activities {
		acts[a.PipedriveID] = a
	}
	if len(acts) != 3 {
		t.Fatalf("activities: %d", len(acts))
	}
	a1 := acts[1]
	var carol string
	for _, p := range r.People {
		if p.PipedriveID == 3 {
			carol = p.ID
		}
	}
	if a1.Kind != sales.ActivityCall || !a1.Done || a1.DoneAt != "2026-05-10T09:30:00Z" || a1.DurationMin != 30 || a1.DealID != d1.ID ||
		a1.CompanyID != "C-ACME" || !reflect.DeepEqual(a1.PersonIDs, []string{"P-ALICE", carol}) || a1.Note != "Talked about **GPU**" ||
		a1.Owner != "tym83" || a1.Due != "2026-05-10" {
		t.Errorf("activity 1: %+v", a1)
	}
	if a2 := acts[2]; a2.Kind != sales.ActivityTask || a2.Done || a2.DueTime != "08:00" || a2.DealID != lead || a2.Location != "Berlin, Venue 1" {
		t.Errorf("activity 2: %+v", a2)
	}
	if a3 := acts[3]; a3.Kind != sales.ActivityTask || a3.DurationMin != 75 || r.Report.CustomActivityTypes["workshop"] != 1 {
		t.Errorf("activity 3 of a custom type: %+v", a3)
	}
	notes := map[int]sales.Note{}
	for _, n := range r.Notes {
		notes[n.PipedriveID] = n
	}
	if len(notes) != 2 {
		t.Fatalf("notes: %+v", notes)
	}
	n1 := notes[1]
	if n1.Body != "First line\nsecond & third\n\n- one\n- two" || !n1.Pinned || n1.DealID != d1.ID || n1.CompanyID != "C-ACME" ||
		!reflect.DeepEqual(n1.PersonIDs, []string{"P-ALICE"}) || n1.At != "2026-04-05T18:24:58Z" || n1.By != "tym83" {
		t.Errorf("note 1: %+v", n1)
	}
	if notes[4].DealID != lead {
		t.Errorf("note on a lead: %+v", notes[4])
	}
	if c := r.Counts[KindNotes]; c.Skipped != 2 {
		t.Errorf("note counts: %+v", c)
	}
}

func TestPlanMailAndFiles(t *testing.T) {
	r := plan(t)
	d1 := dealBy(t, r, 1)
	files := map[int]sales.File{}
	for _, f := range r.Files {
		files[f.PipedriveID] = f
	}
	if len(files) != 3 {
		t.Fatalf("files: %+v", files)
	}
	threads := map[int]sales.MailThread{}
	for _, m := range r.Mail {
		threads[m.PipedriveID] = m
	}
	th := threads[101]
	f1, f2, f3 := files[1], files[2], files[3]
	if !f1.Inline || !f2.Inline || f3.Inline || f1.ThreadID != th.ID || f3.ThreadID != th.ID || f1.Type != "image/png" ||
		f3.Type != "application/pdf" || f3.Name != "proposal.pdf" || f3.DealID != d1.ID || f3.Size != 17 || len(f3.SHA256) != 64 {
		t.Errorf("files: %+v", files)
	}
	if len(r.Blobs) != 3 || r.Blobs[2].FileID != f3.ID || r.Blobs[2].SHA256 != f3.SHA256 || !strings.HasSuffix(r.Blobs[2].Path, "blobs/3") {
		t.Errorf("blobs: %+v", r.Blobs)
	}
	if r.Report.FilesNoBytes != 1 || r.Counts[KindFiles].Skipped != 2 {
		t.Errorf("files without bytes: %d, counts %+v", r.Report.FilesNoBytes, r.Counts[KindFiles])
	}
	if th.Subject != "Platform question" || th.DealID != d1.ID || th.CompanyID != "C-ACME" || len(th.Messages) != 2 ||
		th.At != "2026-05-02T08:00:00Z" {
		t.Fatalf("thread 101: %+v", th)
	}
	if !reflect.DeepEqual(th.Participants, []string{"alice@acme.io", "owner@example.com", "carol@globex.example"}) {
		t.Errorf("participants: %v", th.Participants)
	}
	if len(th.PersonIDs) != 2 || th.PersonIDs[0] != "P-ALICE" {
		t.Errorf("people: %v", th.PersonIDs)
	}
	m1, m2 := th.Messages[0], th.Messages[1]
	if m1.From != "Alice <alice@acme.io>" || !reflect.DeepEqual(m1.To, []string{"Owner <owner@example.com>"}) ||
		!reflect.DeepEqual(m1.Cc, []string{"carol@globex.example"}) || m1.Sent || m1.At != "2026-05-01T08:00:00Z" {
		t.Errorf("message 1 headers: %+v", m1)
	}
	for _, bad := range []string{"<script", "onload", "<style", "cid:", "pipemailer"} {
		if strings.Contains(m1.BodyHTML, bad) {
			t.Errorf("message 1 body still has %q: %s", bad, m1.BodyHTML)
		}
	}
	if !strings.Contains(m1.BodyHTML, `src="`+FileURL(f1.ID)+`"`) || !strings.Contains(m1.BodyHTML, `src="`+FileURL(f2.ID)+`"`) ||
		r.Report.InlineImages != 2 {
		t.Errorf("inline images: %s", m1.BodyHTML)
	}
	if m1.BodyText != "Hi team," || !reflect.DeepEqual(m1.FileIDs, []string{f1.ID, f2.ID}) {
		t.Errorf("message 1: %q %v", m1.BodyText, m1.FileIDs)
	}
	if !m2.Sent || m2.BodyHTML != "" || m2.BodyText != "Sure, see attached" || !reflect.DeepEqual(m2.FileIDs, []string{f3.ID}) {
		t.Errorf("message 2: %+v", m2)
	}
	t2 := threads[102]
	if len(t2.Messages) != 0 || t2.Messages == nil || len(t2.PersonIDs) != 1 || t2.CompanyID == "" {
		t.Errorf("thread 102, not downloaded: %+v", t2)
	}
	if _, ok := threads[104]; ok {
		t.Error("a deleted thread is imported")
	}
	if r.Report.ThreadsNoMessages != 2 || len(r.Report.UnreadableMail) != 1 {
		t.Errorf("mail report: %+v", r.Report)
	}
}

// The plan is idempotent: written and planned again, nothing is written;
// a change in Pipedrive plans only that change; the records aemarket
// added to keep their additions.
func TestPlanIdempotent(t *testing.T) {
	d := loadFixture(t)
	first, err := Plan(d, existing(), opts())
	if err != nil {
		t.Fatal(err)
	}
	ds := apply(existing(), first)
	again, err := Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	if n := again.Writes(); n != 0 {
		t.Fatalf("the second plan writes %d records: %+v", n, again)
	}
	if len(again.Blobs) != 0 {
		t.Errorf("blobs copied again: %+v", again.Blobs)
	}
	if again.Counts[KindDeals].Unchanged != 9 || again.Counts[KindCompanies].Unchanged != 4 || again.Counts[KindPeople].Unchanged != 5 {
		t.Errorf("counts: %+v", again.Counts)
	}
	if !again.OK() {
		t.Errorf("checks: %+v", again.Checks)
	}
	// The same plan from the same input is the same: ids are derived.
	if other, _ := Plan(d, existing(), opts()); !reflect.DeepEqual(other.Deals, first.Deals) || !reflect.DeepEqual(other.Mail, first.Mail) {
		t.Error("two plans of the same dump differ")
	}

	// aemarket edits a deal; Pipedrive renames another and adds one.
	for i := range ds.CRM.Deals {
		if ds.CRM.Deals[i].PipedriveID == 1 {
			ds.CRM.Deals[i].NextStep = "send the proposal"
			ds.CRM.Deals[i].StageHistory = append(ds.CRM.Deals[i].StageHistory,
				sales.StageEntry{PipelineID: "pd-2", StageID: "pd-21", At: "2026-12-01T00:00:00Z", By: "anna"})
		}
	}
	d.Deals[1].Title = "Web form lead, renamed"
	extra := d.Deals[2]
	extra.ID, extra.Title = 99, "Brand new"
	d.Deals = append(d.Deals, extra)
	third, err := Plan(d, ds, opts())
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Deals) != 2 || third.Counts[KindDeals].Created != 1 || third.Counts[KindDeals].Updated != 1 || third.Writes() != 2 {
		t.Fatalf("third plan: %+v", third.Counts)
	}
	for _, x := range ds.CRM.Deals {
		if x.PipedriveID == 1 && (x.NextStep == "" || len(x.StageHistory) != 3) {
			t.Error("the edit is lost")
		}
	}
	fourth, _ := Plan(d, ds, opts())
	for _, x := range fourth.Deals {
		if x.PipedriveID == 1 {
			t.Errorf("deal 1 rewritten although Pipedrive did not change it: %+v", x)
		}
	}
}

func TestPlanKeepsAemarketAdditions(t *testing.T) {
	d := loadFixture(t)
	first, _ := Plan(d, existing(), opts())
	ds := apply(existing(), first)
	for i := range ds.CRM.Config.Pipelines {
		if ds.CRM.Config.Pipelines[i].PipedriveID == 2 {
			ds.CRM.Config.Pipelines[i].Stages = append(ds.CRM.Config.Pipelines[i].Stages, sales.Stage{ID: "won-here", Name: "Won", Kind: sales.StageWon})
		}
	}
	for i := range ds.CRM.Config.Fields {
		if ds.CRM.Config.Fields[i].Key == "company_size" {
			ds.CRM.Config.Fields[i].Options = append(ds.CRM.Config.Fields[i].Options, sales.Option{Value: "500+", Label: "500+"})
			ds.CRM.Config.Fields[i].Options[0].Color = "green"
		}
	}
	again, _ := Plan(d, ds, opts())
	if again.Writes() != 0 {
		t.Errorf("additions are rewritten: %+v", again.Counts)
	}
}

func TestPlanUnknownOwnerIsDefault(t *testing.T) {
	r, err := Plan(loadFixture(t), sales.Dataset{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range r.Deals {
		if d.Owner != DefaultOwner {
			t.Errorf("deal %d owner %q", d.PipedriveID, d.Owner)
		}
	}
	if !strings.Contains(r.Text(), "Checks against the dump") || !strings.Contains(r.Text(), "deals by status") {
		t.Error(r.Text())
	}
}

// The import fills the categories' deal targets the settings lack: by
// default Dream 100 at stage 99 of pipeline 17 and integrators at stage 62
// of pipeline 11; a target already set stays, and a missing stage is
// reported, not guessed.
func TestPlanTargets(t *testing.T) {
	d := Dump{
		Pipelines: []PDPipeline{{ID: 17, Name: "Dream 100", Active: true}, {ID: 11, Name: "Integrators", Active: true}},
		Stages: []PDStage{
			{ID: 98, Name: "Contact", PipelineID: 17, ActiveFlag: true}, {ID: 99, Name: "Meeting scheduled", PipelineID: 17, OrderNr: 1, ActiveFlag: true},
			{ID: 61, Name: "Lead", PipelineID: 11, ActiveFlag: true}, {ID: 62, Name: "Demo scheduled", PipelineID: 11, OrderNr: 1, ActiveFlag: true},
		},
	}
	r, err := Plan(d, sales.Dataset{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]sales.CRMTarget{
		"dream100":   {PipelineID: "pd-17", StageID: "pd-99"},
		"integrator": {PipelineID: "pd-11", StageID: "pd-62"},
	}
	if !reflect.DeepEqual(r.Targets, want) {
		t.Fatalf("targets %+v", r.Targets)
	}
	if r.Writes() < len(want) {
		t.Fatalf("the targets are writes: %d", r.Writes())
	}

	set := sales.Dataset{Settings: sales.Settings{CRMTargets: map[string]sales.CRMTarget{"dream100": {PipelineID: "own"}}}}
	r, err = Plan(d, set, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 1 || r.Targets["integrator"].StageID != "pd-62" {
		t.Fatalf("a set target stays: %+v", r.Targets)
	}

	// The fixture's own ids, and the defaults it lacks.
	r, err = Plan(loadFixture(t), sales.Dataset{}, Options{Targets: map[string]PDTarget{"dream100": {Pipeline: 2, Stage: 21}, "integrator": {Pipeline: 6, Stage: 99}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Targets) != 1 || r.Targets["dream100"] != (sales.CRMTarget{PipelineID: "pd-2", StageID: "pd-21"}) {
		t.Fatalf("fixture targets %+v", r.Targets)
	}
	if !slices.ContainsFunc(r.Report.Notes, func(n string) bool { return strings.Contains(n, "no target for integrator deals") }) {
		t.Fatalf("notes %v", r.Report.Notes)
	}
	if r, _ = Plan(loadFixture(t), sales.Dataset{}, Options{}); len(r.Targets) != 0 {
		t.Fatalf("the defaults' pipelines are not in the fixture: %+v", r.Targets)
	}
}
