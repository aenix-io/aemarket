package sales

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestScreenVerdict(t *testing.T) {
	cases := []struct {
		signals []string
		want    SubmissionStatus
	}{
		{nil, ""},
		{[]string{SignalTooFast}, SubmissionHeld},
		{[]string{SignalDisposable}, SubmissionHeld},
		{[]string{SignalTooFast, SignalDisposable}, SubmissionHeld},
		{[]string{SignalHoneypot}, SubmissionSpam},
		{[]string{SignalTooFast, SignalHoneypot}, SubmissionSpam},
		{[]string{SignalTooFast, SignalTooFast, SignalTooFast}, SubmissionHeld}, // a signal counts once
		{[]string{"odd", "odder", "oddest"}, SubmissionSpam},
	}
	for _, c := range cases {
		if got := ScreenVerdict(c.signals); got != c.want {
			t.Errorf("%v: %q, want %q", c.signals, got, c.want)
		}
	}
}

func TestDisposableAndPlaceholders(t *testing.T) {
	for d, want := range map[string]bool{"yopmail.com": true, "Mailinator.com.": true, "guerrillamail.com": true, "acme.com": false, "gmail.com": false} {
		if IsDisposableDomain(d) != want {
			t.Errorf("disposable %q: want %v", d, want)
		}
	}
	if !IsFreeMailDomain("yopmail.com") || !IsFreeMailDomain("gmail.com") {
		t.Error("a disposable domain never stands for a company either")
	}
	f := Form{Fields: []FormField{{Key: "e", Type: FieldEmail}}}
	if s := AnswerSignals(f, map[string]any{"e": "x@yopmail.com"}); !reflect.DeepEqual(s, []string{SignalDisposable}) {
		t.Errorf("signals %v", s)
	}
	if s := AnswerSignals(f, map[string]any{"e": "x@acme.com"}); s != nil {
		t.Errorf("signals %v", s)
	}
	for name, want := range map[string]bool{"-": true, "": true, " N/A ": true, "n.a.": true, "Freelance": true, "self-employed": true,
		"Self Employed": true, "none": true, "Private": true, "...": true, "Нет": true, "Acme": false, "Freelance Labs GmbH": false, "2cloud": false} {
		if IsPlaceholderCompany(name) != want {
			t.Errorf("placeholder %q: want %v", name, want)
		}
	}
}

func TestParseFormNumber(t *testing.T) {
	cases := []struct {
		in, lang string
		want     float64
		ok       bool
	}{
		{"50,000", "en", 50000, true},
		{"1,000", "", 1000, true},
		{"1,234,567.5", "en", 1234567.5, true},
		{"3.5", "en", 3.5, true},
		{"3,5", "en", 3.5, true}, // two digits after a comma: a decimal anyway
		{"1.000", "en", 1, true},
		{"50.000", "de", 50000, true},
		{"1.234.567,5", "de", 1234567.5, true},
		{"3,5", "de", 3.5, true},
		{"50,000", "de", 50, true},
		{"1 000 000", "ru", 1000000, true},
		{"12\u00a0500,75", "ru", 12500.75, true},
		{"1'000", "en", 1000, true},
		{"-2.5", "en", -2.5, true},
		{"1,00,000", "en", 0, false}, // groups of three only
		{"abc", "en", 0, false},
		{"", "en", 0, false},
		{"NaN", "en", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseFormNumber(c.in, c.lang)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("%q (%s): %v %v, want %v %v", c.in, c.lang, got, ok, c.want, c.ok)
		}
	}
	f := Form{Language: "de", Fields: []FormField{{Key: "n", Label: "N", Type: FieldMoney}}}
	if a, errs := NormalizeSubmission(f, map[string]any{"n": "50.000"}); errs != nil || a["n"] != 50000.0 {
		t.Fatalf("a German form: %v %v", a, errs)
	}
	f.Language = "en"
	if a, errs := NormalizeSubmission(f, map[string]any{"n": "50,000"}); errs != nil || a["n"] != 50000.0 {
		t.Fatalf("an English form: %v %v", a, errs)
	}
}

func TestFormWarningsAndTicks(t *testing.T) {
	cfg := formsConfig()
	cfg.Fields = append(cfg.Fields,
		FieldDef{Key: "seats", Entity: EntityDeal, Label: "Seats", Type: FieldSelect, Options: []Option{{Value: "1", Label: "1"}}},
		FieldDef{Key: "coc", Entity: EntityDeal, Label: "CoC", Type: FieldSelect, Options: []Option{{Value: "Yes", Label: "Yes"}}},
		FieldDef{Key: "colleague", Entity: EntityDeal, Label: "Colleague", Type: FieldMultiselect, Options: []Option{{Value: "Coming", Label: "Coming"}}},
	)
	f := goodForm()
	f.Fields = append(f.Fields,
		FormField{Key: "seats", Label: "Seats", Type: FieldSelect, MapsTo: "deal.seats", Options: []Option{{Value: "1"}, {Value: "2-5"}, {Value: "6-10"}}},
		FormField{Key: "coc", Label: "I accept the CoC", Type: FieldConsent, Required: true, MapsTo: "deal.coc"},
		FormField{Key: "colleague", Label: "With a colleague", Type: FieldCheckbox, MapsTo: "deal.colleague"},
	)
	if err := ValidateForm(f, cfg); err != nil {
		t.Fatalf("missing options do not stop a form, a tick fills a single-option select: %v", err)
	}
	w := FormWarnings(f, cfg)
	if len(w) != 1 || !strings.Contains(w[0], `"2-5", "6-10" are not among the options of the CRM field "Seats"`) {
		t.Fatalf("warnings %v", w)
	}
	// A tick cannot fill a select with several options.
	cfg.Fields[len(cfg.Fields)-2].Options = append(cfg.Fields[len(cfg.Fields)-2].Options, Option{Value: "No"})
	if err := ValidateForm(f, cfg); err == nil || !strings.Contains(err.Error(), "single option") {
		t.Fatalf("%v", err)
	}

	coc := FieldDef{Type: FieldSelect, Options: []Option{{Value: "Yes"}}}
	if v, ok := TickValue(coc, true); !ok || v != "Yes" {
		t.Fatal(v)
	}
	if _, ok := TickValue(coc, false); ok {
		t.Fatal("unticked")
	}
	ms := FieldDef{Type: FieldMultiselect, Options: []Option{{Value: "Coming"}}}
	if v, ok := TickValue(ms, true); !ok || !reflect.DeepEqual(v, []string{"Coming"}) {
		t.Fatal(v)
	}
	if m := MissingOptions(FieldDef{Type: FieldMultiselect, Options: []Option{{Value: "a"}}}, []any{"a", "b", "b", " c "}); !reflect.DeepEqual(m, []string{"b", "c"}) {
		t.Fatal(m)
	}
	if m := MissingOptions(FieldDef{Type: FieldText}, "x"); m != nil {
		t.Fatal(m)
	}
}

func TestValidateFormSpeakersAndDeadline(t *testing.T) {
	f := goodForm()
	f.Fields = append(f.Fields, FormField{Key: "co", Label: "Co-speakers", Type: FieldSpeakers})
	f.Deadline = "2027-03-01T23:59:00-12:00"
	if err := ValidateForm(f, formsConfig()); err != nil {
		t.Fatal(err)
	}
	f.Fields = append(f.Fields, FormField{Key: "co2", Label: "More", Type: FieldSpeakers, MapsTo: "deal.budget"})
	f.Deadline = "next March"
	err := ValidateForm(f, formsConfig())
	for _, want := range []string{"one list of co-speakers", "map to nothing", `deadline "next March"`} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q in %v", want, err)
		}
	}
}

func TestDeadline(t *testing.T) {
	f := Form{Deadline: "2027-03-01T23:59:00-12:00", Language: "en"}
	end := time.Date(2027, 3, 2, 11, 59, 0, 0, time.UTC)
	if FormClosed(f, end.Add(-time.Second)) || !FormClosed(f, end) || !FormEditable(f, end.Add(-time.Hour)) || FormEditable(f, end) {
		t.Fatal("closes at the deadline")
	}
	if FormClosed(Form{}, end) || FormEditable(Form{}, end) {
		t.Fatal("no deadline: open, no edits")
	}
	if m := ClosedMessage(f); m != "This form closed on 1 March 2027, 23:59 AoE and takes no more submissions." {
		t.Fatal(m)
	}
	f.ClosedMessage = "Over."
	if ClosedMessage(f) != "Over." {
		t.Fatal("own message")
	}
	if EditKey("a") == EditKey("b") || len(EditKey("a")) != 64 {
		t.Fatal("edit key")
	}
}

func TestDeadlineTextInEveryLanguage(t *testing.T) {
	at := time.Date(2027, 3, 2, 11, 59, 0, 0, time.UTC) // 1 March, 23:59 AoE
	for _, c := range []struct{ lang, want, closed string }{
		{"en", "1 March 2027, 23:59 AoE", "This form closed on 1 March 2027, 23:59 AoE and takes no more submissions."},
		{"", "1 March 2027, 23:59 AoE", "This form closed on 1 March 2027, 23:59 AoE and takes no more submissions."},
		{"ru", "1 марта 2027, 23:59 AoE", "Приём заявок закрыт 1 марта 2027, 23:59 AoE."},
		{"de", "1. März 2027, 23:59 AoE", "Dieses Formular wurde am 1. März 2027, 23:59 AoE geschlossen und nimmt keine Einsendungen mehr an."},
		{"FR", "1 mars 2027 à 23:59 AoE", "Ce formulaire a été clos le 1 mars 2027 à 23:59 AoE et n'accepte plus de réponses."},
		{"xx", "1 March 2027, 23:59 AoE", "This form closed on 1 March 2027, 23:59 AoE and takes no more submissions."},
	} {
		if got := DeadlineText(at, c.lang); got != c.want {
			t.Errorf("%q: %q", c.lang, got)
		}
		if got := ClosedMessage(Form{Deadline: at.Format(time.RFC3339), Language: c.lang}); got != c.closed {
			t.Errorf("%q closed: %q", c.lang, got)
		}
	}
}

func TestCoSpeakersOf(t *testing.T) {
	stored := []any{map[string]any{"name": "Bo", "email": "bo@x.org"}, map[string]any{"name": " "}, map[any]any{"name": "Cy", "bio": "SRE"}}
	if got := CoSpeakersOf(stored); !reflect.DeepEqual(got, []CoSpeaker{{Name: "Bo", Email: "bo@x.org"}, {Name: "Cy", Bio: "SRE"}}) {
		t.Fatal(got)
	}
	f := Form{Fields: []FormField{{Key: "co", Label: "Co", Type: FieldSpeakers}}}
	a, errs := NormalizeSubmission(f, map[string]any{"co.0.name": []string{"Bo"}, "co.0.email": []string{"BO@X.org"}, "co.2.name": []string{"Cy"}})
	if errs != nil || !reflect.DeepEqual(CoSpeakersOf(a["co"]), []CoSpeaker{{Name: "Bo", Email: "bo@x.org"}, {Name: "Cy"}}) {
		t.Fatalf("%v %v", a, errs)
	}
	many := []any{}
	for i := 0; i < MaxCoSpeakers+1; i++ {
		many = append(many, map[string]any{"name": "N"})
	}
	if _, errs := NormalizeSubmission(f, map[string]any{"co": many}); errs == nil || errs["co"] == "" {
		t.Fatal("too many")
	}
	if _, errs := NormalizeSubmission(f, map[string]any{"co": []any{map[string]any{"name": "N", "email": "nope"}}}); errs == nil {
		t.Fatal("a bad address")
	}
}

func TestIdentityAndConflicts(t *testing.T) {
	for _, c := range []struct {
		ff   FormField
		want bool
	}{
		{FormField{Key: "talk_title", MapsTo: "deal.title"}, false},
		{FormField{Key: "abstract", MapsTo: "deal.talk_abstract"}, false},
		{FormField{Key: "first_name", MapsTo: "person.first_name"}, true},
		{FormField{Key: "company", MapsTo: "company.name"}, true},
		{FormField{Key: "bio", MapsTo: "deal.speaker_bio"}, true},
		{FormField{Key: "previous", MapsTo: "deal.previous_talks_links"}, true},
		{FormField{Key: "co", Type: FieldSpeakers}, true},
		{FormField{Key: "contact", Type: FieldEmail}, true},
	} {
		if IdentityField(c.ff) != c.want {
			t.Errorf("%+v: want %v", c.ff, c.want)
		}
	}
	f := Form{Fields: []FormField{{Key: "email", Type: FieldEmail}, {Key: "co", Type: FieldSpeakers}}}
	x := Submission{Answers: map[string]any{"email": "ann@acme.com", "co": []map[string]any{{"name": "Bo", "email": "bo@beta.io"}}}}
	emails := SpeakerEmails(f, x)
	if !reflect.DeepEqual(emails, []string{"ann@acme.com", "bo@beta.io"}) {
		t.Fatal(emails)
	}
	if c, ok := ReviewerConflict(x, "petr", "petr@beta.io", emails); !ok || !c.Auto || !strings.Contains(c.Reason, "beta.io") {
		t.Fatalf("same domain as a co-speaker: %+v %v", c, ok)
	}
	if _, ok := ReviewerConflict(x, "anna", "anna@gmail.com", []string{"x@gmail.com"}); ok {
		t.Fatal("a free mail domain is no employer")
	}
	if _, ok := ReviewerConflict(x, "tim", "tim@aenix.io", emails); ok {
		t.Fatal("no conflict")
	}
	x.Conflicts = []Conflict{{By: "Tim", Reason: "my friend"}}
	if c, ok := ReviewerConflict(x, "tim", "tim@aenix.io", emails); !ok || c.Auto || c.Reason != "my friend" {
		t.Fatalf("declared: %+v", c)
	}
}

func TestReviewStatsAbstain(t *testing.T) {
	rs := []Review{{By: "a", Score: 5}, {By: "b", Abstain: true}, {By: "c", Score: 3}}
	st := ReviewStatsOf(rs)
	if st.Count != 2 || st.Abstained != 1 || *st.Average != 4 {
		t.Fatalf("%+v", st)
	}
	mine, _, _, blind := BlindReviews(rs, "b")
	if mine == nil || !mine.Abstain || blind {
		t.Fatal("an abstention counts as having reviewed")
	}
	if _, _, st, blind := BlindReviews(rs, "z"); !blind || st.Count != 2 || st.Abstained != 1 || st.Average != nil {
		t.Fatalf("blind: %+v", st)
	}
	if avg, ok := (Submission{Reviews: rs}).AverageScore(); !ok || avg != 4 {
		t.Fatal(avg)
	}
	if _, ok := (Submission{Reviews: []Review{{Abstain: true}}}).AverageScore(); ok {
		t.Fatal("abstentions only: no average")
	}
}

func TestDecisionMailText(t *testing.T) {
	f := Form{Title: "AenixCon 2027"}
	s, b := DecisionMailText(f, DecisionAccept, "Anna", "Etcd at scale")
	if s != "AenixCon 2027: your talk is accepted" || !strings.Contains(b, "Dear Anna,") || !strings.Contains(b, `"Etcd at scale"`) {
		t.Fatalf("%s\n%s", s, b)
	}
	f.DecisionMail = &DecisionMail{Reject: MailText{Body: "Hi {name}, not this time: {talk}."}}
	s, b = DecisionMailText(f, DecisionReject, "", "K")
	if s != "AenixCon 2027: our decision on your talk" || b != "Hi speaker, not this time: K." {
		t.Fatalf("own body, default subject: %s / %s", s, b)
	}
	if !DecisionWaitlist.Valid() || Decision("maybe").Valid() {
		t.Fatal("valid")
	}
}

func TestRepeatWindow(t *testing.T) {
	if (CRMSettings{}).RepeatWindow() != 24*time.Hour || (CRMSettings{FormRepeatHours: 2}).RepeatWindow() != 2*time.Hour || (CRMSettings{FormRepeatHours: -1}).RepeatWindow() != 0 {
		t.Fatal("window")
	}
}

func TestPlanSubmissionScreening(t *testing.T) {
	f := goodForm()
	d := formsDataset()
	plan := func(raw map[string]any, d Dataset) SubmissionPlan {
		t.Helper()
		a, errs := NormalizeSubmission(f, raw)
		if errs != nil {
			t.Fatal(errs)
		}
		return PlanSubmission(f, a, UTM{}, d, formsNow)
	}
	base := func(email, company string) map[string]any {
		return map[string]any{"name": "Zoe Quinn", "email": email, "company": company, "consent": true}
	}
	// A placeholder company with free mail: no company at all.
	for _, c := range []string{"-", "Freelance", "N/A", "self-employed"} {
		p := plan(base("zoe@gmail.com", c), d)
		if p.Company != nil || p.Person == nil || p.Person.Employer != "" {
			t.Errorf("%q: %+v", c, p.Company)
		}
	}
	// A placeholder company with a work address: the domain's company.
	if p := plan(base("zoe@acme.com", "n/a"), d); p.Company == nil || p.Company.ID != "c-acme" {
		t.Fatalf("by domain: %+v", p.Company)
	}
	// A real name with free mail: that company, matched by name only.
	if p := plan(base("zoe@gmail.com", "Beta Inc"), d); p.Company == nil || p.Company.ID != "c-beta" || p.CompanyMatch != "name" {
		t.Fatalf("by name: %+v", p.Company)
	}
	// A disposable address never makes a company of its domain.
	if p := plan(base("zoe@yopmail.com", ""), d); p.Company != nil {
		t.Fatalf("disposable: %+v", p.Company)
	}
	// A free mail website is no company either.
	raw := base("zoe@gmail.com", "")
	raw["website"] = "gmail.com"
	if p := plan(raw, d); p.Company != nil {
		t.Fatalf("website: %+v", p.Company)
	}
}

func TestPlanSubmissionRepeat(t *testing.T) {
	f := goodForm()
	d := formsDataset()
	d.CRM.Deals = []Deal{{ID: "d1", Title: "Acme — Demo request", Status: DealOpen, PipelineID: "sales", StageID: "new"},
		{ID: "d2", Title: "Old", Status: DealWon}}
	at := func(h int) string { return formsNow.Add(time.Duration(-h) * time.Hour).Format(time.RFC3339) }
	d.CRM.Submissions = []Submission{
		{ID: "s1", FormID: "f1", PersonID: "p-anna", DealID: "d1", At: at(3), Status: SubmissionProcessed},
		{ID: "s0", FormID: "f1", PersonID: "p-anna", DealID: "d2", At: at(2), Status: SubmissionNew},
	}
	raw := map[string]any{"name": "Anna Berg", "email": "anna@acme.com", "consent": true}
	a, _ := NormalizeSubmission(f, raw)
	p := PlanSubmission(f, a, UTM{}, d, formsNow)
	if p.Deal != nil || p.Repeat == nil || p.Repeat.ID != "d1" || p.RepeatOf != "s1" || p.Touch == nil {
		t.Fatalf("joins the open deal: %+v %+v", p.Deal, p.Repeat)
	}
	// Outside the window, or with the window off: a new deal.
	d.CRM.Submissions[0].At = at(30)
	if p := PlanSubmission(f, a, UTM{}, d, formsNow); p.Repeat != nil || p.Deal == nil {
		t.Fatal("outside the window")
	}
	d.CRM.Submissions[0].At = at(3)
	d.Settings.CRM.FormRepeatHours = -1
	if p := PlanSubmission(f, a, UTM{}, d, formsNow); p.Repeat != nil {
		t.Fatal("off")
	}
	d.Settings.CRM.FormRepeatHours = 0
	// Another form, or a closed deal: a new one.
	d.CRM.Deals[0].Status = DealLost
	if p := PlanSubmission(f, a, UTM{}, d, formsNow); p.Repeat != nil {
		t.Fatal("a closed deal is not joined")
	}
}

func TestPlanSubmissionCoSpeakers(t *testing.T) {
	f := goodForm()
	f.Fields = append(f.Fields, FormField{Key: "co", Label: "Co", Type: FieldSpeakers})
	raw := map[string]any{"name": "Zoe Quinn", "email": "zoe@acme.com", "consent": true,
		"co": []any{map[string]any{"name": "Anna", "email": "anna@acme.com"}, map[string]any{"name": "New One", "email": "new@x.org"}, map[string]any{"name": "Zoe", "email": "zoe@acme.com"}}}
	a, errs := NormalizeSubmission(f, raw)
	if errs != nil {
		t.Fatal(errs)
	}
	p := PlanSubmission(f, a, UTM{}, formsDataset(), formsNow)
	if len(p.CoSpeakers) != 2 || p.CoSpeakers[0].New || p.CoSpeakers[0].Person.ID != "p-anna" || !p.CoSpeakers[1].New || p.CoSpeakers[1].Person.Name != "New One" {
		t.Fatalf("found by email or new; the sender is not their own co-speaker: %+v", p.CoSpeakers)
	}
}

func TestPlanSubmissionRepeatNotForACFP(t *testing.T) {
	f := goodForm()
	f.Review = true
	d := formsDataset()
	d.CRM.Deals = []Deal{{ID: "d1", Status: DealOpen}}
	d.CRM.Submissions = []Submission{{ID: "s1", FormID: "f1", PersonID: "p-anna", DealID: "d1", At: formsNow.Add(-time.Hour).Format(time.RFC3339)}}
	a, _ := NormalizeSubmission(f, map[string]any{"name": "Anna Berg", "email": "anna@acme.com", "consent": true})
	if p := PlanSubmission(f, a, UTM{}, d, formsNow); p.Repeat != nil || p.Deal == nil {
		t.Fatal("a second talk is a deal of its own")
	}
}

func TestFormMessagesInEveryLanguage(t *testing.T) {
	for lang, m := range formMessages {
		for k := range formMessages["en"] {
			if m[k] == "" {
				t.Errorf("%s lacks %s", lang, k)
			}
		}
		if _, ok := closedWords[lang]; !ok {
			t.Errorf("%s lacks the closed message", lang)
		}
	}
	if FormMessage("fr", MsgRequired) != "Veuillez remplir ce champ." || FormMessage("xx", MsgRequired) != "Please fill in this field." {
		t.Fatal("fr, or English for an unknown language")
	}
}
