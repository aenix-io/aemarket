package sales

import (
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func formsConfig() CRMConfig {
	return CRMConfig{
		Pipelines: []Pipeline{
			{ID: "sales", Name: "Sales", Stages: []Stage{
				{ID: "new", Name: "New"}, {ID: "won", Name: "Won", Kind: StageWon},
			}},
			{ID: "old", Name: "Old", Archived: true, Stages: []Stage{{ID: "a", Name: "A"}}},
		},
		Fields: []FieldDef{
			{Key: "budget", Entity: EntityDeal, Label: "Budget", Type: FieldMoney},
			{Key: "nodes", Entity: EntityDeal, Label: "Nodes", Type: FieldNumber},
			{Key: "gdpr", Entity: EntityDeal, Label: "GDPR", Type: FieldCheckbox},
			{Key: "github", Entity: EntityPerson, Label: "GitHub", Type: FieldURL},
			{Key: "stack", Entity: EntityCompany, Label: "Stack", Type: FieldMultiselect,
				Options: []Option{{Value: "k8s", Label: "Kubernetes"}}},
			{Key: "legacy", Entity: EntityDeal, Label: "Legacy", Type: FieldText, Archived: true},
			{Key: "owner_ref", Entity: EntityDeal, Label: "Owner ref", Type: FieldPerson},
		},
		Lists: DefaultLists(),
	}
}

func goodForm() Form {
	return Form{
		ID: "f1", Slug: "demo-request", Title: "Demo request", Language: "en", Active: true,
		Fields: []FormField{
			{Key: "name", Label: "Name", Type: FieldText, Required: true, MapsTo: "person.name"},
			{Key: "email", Label: "Email", Type: FieldEmail, Required: true, MapsTo: "person.email"},
			{Key: "company", Label: "Company", Type: FieldText, MapsTo: "company.name"},
			{Key: "website", Label: "Website", Type: FieldURL, MapsTo: "company.website"},
			{Key: "title", Label: "Job title", Type: FieldText, MapsTo: "person.title"},
			{Key: "phone", Label: "Phone", Type: FieldPhone, MapsTo: "person.phone"},
			{Key: "linkedin", Label: "LinkedIn", Type: FieldURL, MapsTo: "person.linkedin"},
			{Key: "country", Label: "Country", Type: FieldText, MapsTo: "company.country"},
			{Key: "budget", Label: "Budget", Type: FieldNumber, MapsTo: "deal.budget"},
			{Key: "github", Label: "GitHub", Type: FieldURL, MapsTo: "person.github"},
			{Key: "stack", Label: "Stack", Type: FieldSelect, MapsTo: "company.stack",
				Options: []Option{{Value: "k8s", Label: "Kubernetes"}}},
			{Key: "message", Label: "Message", Type: FieldTextarea},
			{Key: "consent", Label: "I agree", Type: FieldConsent, Required: true, MapsTo: "deal.gdpr"},
			{Key: "campaign", Type: FieldHidden, Default: "site"},
		},
		Target:         FormTarget{Kind: TargetDeal, PipelineID: "sales", StageID: "new", Source: "inbound", DealType: "new_business", Owner: "tym83", TitleTemplate: "{company} — {form}"},
		RedirectURL:    "https://aenix.io/thanks",
		AllowedOrigins: []string{"https://aenix.io", "http://localhost:1313"},
	}
}

func TestValidateForm(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Form)
		want   string // a substring of the error; empty: valid
	}{
		{"valid", func(*Form) {}, ""},
		{"bad slug", func(f *Form) { f.Slug = "Demo Request" }, "The address"},
		{"no title", func(f *Form) { f.Title = " " }, "needs a title"},
		{"no fields", func(f *Form) { f.Fields = nil; f.Target.Kind = TargetNone }, "at least one field"},
		{"bad key", func(f *Form) { f.Fields[0].Key = "_name" }, "short name must start"},
		{"duplicate key", func(f *Form) { f.Fields[1].Key = "name" }, "already used by another field"},
		{"record picker", func(f *Form) { f.Fields[11].Type = FieldPerson }, "cannot have a field of the type"},
		{"no label", func(f *Form) { f.Fields[0].Label = "" }, "needs a label"},
		{"hidden without label", func(f *Form) { f.Fields[13].Label = "" }, ""},
		{"select without options", func(f *Form) { f.Fields[10].Options = nil }, "needs options"},
		{"empty option", func(f *Form) { f.Fields[10].Options = append(f.Fields[10].Options, Option{Label: "x"}) }, "no value"},
		{"duplicate option", func(f *Form) { f.Fields[10].Options = append(f.Fields[10].Options, Option{Value: "k8s"}) }, "listed twice"},
		{"options on text", func(f *Form) { f.Fields[0].Options = []Option{{Value: "a"}} }, "only a list has options"},
		{"default on text", func(f *Form) { f.Fields[0].Default = "x" }, "only a hidden field"},
		{"mapped twice", func(f *Form) { f.Fields[4].MapsTo = "person.name" }, "already filled"},
		{"unknown entity", func(f *Form) { f.Fields[11].MapsTo = "event.x" }, "not a field of a person, a company or a deal"},
		{"unknown custom field", func(f *Form) { f.Fields[11].MapsTo = "deal.nope" }, "no deal field"},
		{"custom field of another entity", func(f *Form) { f.Fields[9].MapsTo = "company.github" }, "no company field"},
		{"archived field", func(f *Form) { f.Fields[11].MapsTo = "deal.legacy" }, "archived"},
		{"incompatible type", func(f *Form) { f.Fields[11].MapsTo = "deal.nodes" }, "cannot take a field of the type"},
		{"picker custom field", func(f *Form) { f.Fields[11].MapsTo = "deal.owner_ref" }, "cannot take"},
		{"email of wrong type", func(f *Form) { f.Fields[1].Type = FieldText }, "person.email cannot take"},
		{"consent into name", func(f *Form) { f.Fields[12].MapsTo = "company.country"; f.Fields[7].MapsTo = "" }, "cannot take a field of the type consent"},
		{"deal field without deal", func(f *Form) { f.Target = FormTarget{Kind: TargetNone} }, "creates no deal"},
		{"no pipeline", func(f *Form) { f.Target.PipelineID = "" }, "Choose the pipeline"},
		{"unknown pipeline", func(f *Form) { f.Target.PipelineID = "x" }, "does not exist"},
		{"archived pipeline", func(f *Form) { f.Target.PipelineID = "old" }, "archived"},
		{"no stage", func(f *Form) { f.Target.StageID = "" }, "Choose the stage"},
		{"unknown stage", func(f *Form) { f.Target.StageID = "x" }, "has no stage"},
		{"closing stage", func(f *Form) { f.Target.StageID = "won" }, "closes the deal"},
		{"lead with stage", func(f *Form) { f.Target.Kind = TargetLead }, "not on a pipeline"},
		{"lead", func(f *Form) { f.Target = FormTarget{Kind: TargetLead} }, ""},
		{"lead with unknown pipeline", func(f *Form) { f.Target = FormTarget{Kind: TargetLead, PipelineID: "x"} }, "does not exist"},
		{"unknown kind", func(f *Form) { f.Target.Kind = "task" }, "a lead, a deal or nothing"},
		{"nobody", func(f *Form) {
			for i := range f.Fields[:4] {
				f.Fields[i].MapsTo = ""
			}
		}, "needs someone"},
		{"unknown source", func(f *Form) { f.Target.Source = "tv" }, "list of sources"},
		{"unknown deal type", func(f *Form) { f.Target.DealType = "gift" }, "list of deal types"},
		{"bad placeholder", func(f *Form) { f.Target.TitleTemplate = "{name}" }, "uses {name}, which it cannot fill in"},
		{"bad segment", func(f *Form) { f.Target.Segment = "vip" }, "category \"vip\" does not exist"},
		{"relative redirect", func(f *Form) { f.RedirectURL = "/thanks" }, "page after sending"},
		{"origin with path", func(f *Form) { f.AllowedOrigins = []string{"https://aenix.io/"} }, "not a site address"},
		{"wildcard origin", func(f *Form) { f.AllowedOrigins = []string{"*"} }, "not a site address"},
		{"empty notify", func(f *Form) { f.Notify = []string{""} }, "people to notify is empty"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := goodForm()
			c.change(&f)
			err := ValidateForm(f, formsConfig())
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("want valid, got %v", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("want %q, got %v", c.want, err)
			}
		})
	}
}

func TestNormalizeSubmission(t *testing.T) {
	sel := []Option{{Value: "a", Label: "A"}, {Value: "b", Label: "B"}}
	cases := []struct {
		name    string
		field   FormField
		raw     any
		want    any // nil: no answer
		wantErr string
	}{
		{"text", FormField{Type: FieldText}, "  hi  ", "hi", ""},
		{"text from list", FormField{Type: FieldText}, []string{"x"}, "x", ""},
		{"empty optional", FormField{Type: FieldText}, " ", nil, ""},
		{"missing required", FormField{Type: FieldText, Required: true}, nil, nil, MsgRequired},
		{"text too long", FormField{Type: FieldText}, strings.Repeat("a", 501), nil, MsgTooLong},
		{"textarea long ok", FormField{Type: FieldTextarea}, strings.Repeat("a", 2000), strings.Repeat("a", 2000), ""},
		{"textarea too long", FormField{Type: FieldTextarea}, strings.Repeat("a", 10001), nil, MsgTooLong},
		{"number", FormField{Type: FieldNumber}, "1 200,5", 1200.5, ""},
		{"number from JSON", FormField{Type: FieldMoney}, 42.0, 42.0, ""},
		{"not a number", FormField{Type: FieldNumber}, "many", nil, MsgNumber},
		{"percent out of range", FormField{Type: FieldPercent}, "120", nil, MsgPercent},
		{"percent", FormField{Type: FieldPercent}, "35", 35.0, ""},
		{"date", FormField{Type: FieldDate}, "2027-03-01", "2027-03-01", ""},
		{"bad date", FormField{Type: FieldDate}, "01.03.2027", nil, MsgDate},
		{"select", FormField{Type: FieldSelect, Options: sel}, "b", "b", ""},
		{"select unknown", FormField{Type: FieldSelect, Options: sel}, "c", nil, MsgOption},
		{"multiselect", FormField{Type: FieldMultiselect, Options: sel}, []any{"a", "b", "a"}, []string{"a", "b"}, ""},
		{"multiselect unknown", FormField{Type: FieldMultiselect, Options: sel}, []string{"a", "z"}, nil, MsgOption},
		{"email", FormField{Type: FieldEmail}, "Anna@Acme.COM", "anna@acme.com", ""},
		{"email with name", FormField{Type: FieldEmail}, "Anna <anna@acme.com>", nil, MsgEmail},
		{"email without dot", FormField{Type: FieldEmail}, "anna@localhost", nil, MsgEmail},
		{"url without scheme", FormField{Type: FieldURL}, "acme.com/about", "https://acme.com/about", ""},
		{"url", FormField{Type: FieldURL}, "http://acme.com", "http://acme.com", ""},
		{"bad url", FormField{Type: FieldURL}, "javascript:alert(1)", nil, MsgURL},
		{"url with spaces", FormField{Type: FieldURL}, "acme com", nil, MsgURL},
		{"phone", FormField{Type: FieldPhone}, "+49 (30) 123-4567", "+49 (30) 123-4567", ""},
		{"short phone", FormField{Type: FieldPhone}, "12345", nil, MsgPhone},
		{"phone with letters", FormField{Type: FieldPhone}, "call me 1234567", nil, MsgPhone},
		{"checkbox on", FormField{Type: FieldCheckbox}, "on", true, ""},
		{"checkbox JSON false", FormField{Type: FieldCheckbox}, false, false, ""},
		{"checkbox absent", FormField{Type: FieldCheckbox}, nil, nil, ""},
		{"checkbox garbage", FormField{Type: FieldCheckbox}, "maybe", nil, MsgCheckbox},
		{"checkbox required", FormField{Type: FieldCheckbox, Required: true}, "false", nil, MsgRequired},
		{"consent given", FormField{Type: FieldConsent, Required: true}, true, true, ""},
		{"consent missing", FormField{Type: FieldConsent, Required: true}, nil, nil, MsgConsent},
		{"consent refused", FormField{Type: FieldConsent, Required: true}, "false", nil, MsgConsent},
		{"optional consent refused", FormField{Type: FieldConsent}, "0", false, ""},
		{"hidden default", FormField{Type: FieldHidden, Default: "site"}, nil, "site", ""},
		{"hidden given", FormField{Type: FieldHidden, Default: "site"}, "ad", "ad", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.field.Key, c.field.Label = "q", "Q"
			f := Form{Fields: []FormField{c.field}}
			raw := map[string]any{"other": "ignored"}
			if c.raw != nil {
				raw["q"] = c.raw
			}
			got, errs := NormalizeSubmission(f, raw)
			if c.wantErr != "" {
				if errs["q"] != FormMessage("en", c.wantErr) {
					t.Fatalf("error = %q, want %q", errs["q"], FormMessage("en", c.wantErr))
				}
				return
			}
			if errs != nil {
				t.Fatalf("unexpected errors %v", errs)
			}
			if _, ok := got["other"]; ok {
				t.Fatal("an unknown key was kept")
			}
			v, ok := got["q"]
			if c.want == nil {
				if ok {
					t.Fatalf("want no answer, got %#v", v)
				}
				return
			}
			if !reflect.DeepEqual(v, c.want) {
				t.Fatalf("got %#v, want %#v", v, c.want)
			}
		})
	}
}

func TestNormalizeSubmissionLanguageAndFormEncoded(t *testing.T) {
	f := Form{Language: "ru", Fields: []FormField{
		{Key: "email", Label: "Почта", Type: FieldEmail, Required: true},
		{Key: "topics", Label: "Темы", Type: FieldMultiselect, Options: []Option{{Value: "a"}, {Value: "b"}}},
	}}
	_, errs := NormalizeSubmission(f, map[string]any{})
	if errs["email"] != "Заполните это поле." {
		t.Fatalf("errors = %v", errs)
	}
	if !strings.Contains(errs.Error(), "email: ") {
		t.Fatalf("Error() = %q", errs.Error())
	}
	raw := map[string]any{}
	for k, v := range (url.Values{"email": {"x@y.io"}, "topics": {"a", "b"}}) {
		raw[k] = v
	}
	got, errs := NormalizeSubmission(f, raw)
	if errs != nil || got["email"] != "x@y.io" || !reflect.DeepEqual(got["topics"], []string{"a", "b"}) {
		t.Fatalf("got %v, %v", got, errs)
	}
	if FormMessage("xx", MsgRequired) != FormMessage("en", MsgRequired) || FormMessage("DE", MsgEmail) == FormMessage("en", MsgEmail) {
		t.Fatal("language fallback is wrong")
	}
}

func TestIsFreeMailDomain(t *testing.T) {
	for d, want := range map[string]bool{
		"gmail.com": true, "GMAIL.COM": true, "yahoo.co.uk": true, "hotmail.fr": true, "outlook.de": true,
		"mail.ru": true, "yandex.ru": true, "proton.me": true, "gmx.at": true, "qq.com": true,
		"acme.com": false, "mail.acme.com": false, "aenix.io": false, "yahooinc.com": false, "": false,
		"live.acme.co.uk": false,
	} {
		if got := IsFreeMailDomain(d); got != want {
			t.Errorf("IsFreeMailDomain(%q) = %v, want %v", d, got, want)
		}
	}
	if EmailDomain("a@Acme.COM") != "acme.com" || EmailDomain("nope") != "" {
		t.Fatal("EmailDomain")
	}
}

func TestValidOrigin(t *testing.T) {
	for o, want := range map[string]bool{
		"https://aenix.io": true, "http://localhost:1313": true, "https://aenix.io/": false,
		"aenix.io": false, "ftp://aenix.io": false, "https://user@aenix.io": false, "https://aenix.io?x": false,
	} {
		if ValidOrigin(o) != want {
			t.Errorf("ValidOrigin(%q) != %v", o, want)
		}
	}
}

func formsDataset() Dataset {
	return Dataset{
		Companies: []Company{
			{ID: "c-acme", Name: "Acme GmbH", Domain: "https://www.acme.com", Segment: SegmentDream100},
			{ID: "c-beta", Name: "Beta Inc.", Segment: SegmentIntegrator, Country: "France"},
		},
		People: []Person{
			{ID: "p-anna", Name: "Anna Berg", Email: "Anna@Acme.com", CompanyID: "c-acme"},
			{ID: "p-bo", Name: "Bo Chen", LinkedIn: "https://www.linkedin.com/in/bochen/", CompanyID: "c-beta", Title: "CTO"},
			{ID: "p-cy", Name: "Cy Dahl", CompanyID: "c-beta"},
			{ID: "p-dee", Name: "Dee Eck", Employer: "Gamma"},
			{ID: "p-eve", Name: "Eve Fox", Employer: "CNCF", Segment: SegmentFoundation},
		},
	}
}

var formsNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func planFor(t *testing.T, f Form, raw map[string]any) SubmissionPlan {
	t.Helper()
	answers, errs := NormalizeSubmission(f, raw)
	if errs != nil {
		t.Fatalf("answers: %v", errs)
	}
	return PlanSubmission(f, answers, UTM{Source: "google", Campaign: "q1"}, formsDataset(), formsNow)
}

func TestPlanSubmission(t *testing.T) {
	type want struct {
		personID, personMatch, personName string
		personNew, personChanged          bool
		companyID, companyMatch, company  string
		companyNew, companyChanged        bool
		title                             string
		noDeal, noPerson, noCompany       bool
	}
	cases := []struct {
		name   string
		change func(*Form)
		raw    map[string]any
		want   want
		check  func(*testing.T, SubmissionPlan)
	}{
		{
			name: "person by email, company by email domain",
			raw:  map[string]any{"name": "Anna B.", "email": "anna@acme.com", "consent": "on"},
			want: want{personID: "p-anna", personMatch: "email", personName: "Anna Berg", companyID: "c-acme", companyMatch: "domain", company: "Acme GmbH", title: "Acme GmbH — Demo request"},
		},
		{
			name: "person by LinkedIn fills empty fields",
			raw:  map[string]any{"name": "Bo", "email": "bo@gmail.com", "linkedin": "linkedin.com/in/bochen", "phone": "+33 1 23 45 67 89", "title": "CEO", "consent": true},
			want: want{personID: "p-bo", personMatch: "linkedin", personName: "Bo Chen", personChanged: true, companyID: "c-beta", companyMatch: "person", company: "Beta Inc.", title: "Beta Inc. — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Email != "bo@gmail.com" || p.Person.Phone != "+33 1 23 45 67 89" || p.Person.Title != "CTO" {
					t.Fatalf("person = %+v", p.Person)
				}
			},
		},
		{
			name: "person by name at a company matched by name",
			raw:  map[string]any{"name": "cy  dahl", "email": "cy@beta.fr", "company": "BETA", "country": "Spain", "consent": "1"},
			want: want{personID: "p-cy", personMatch: "name", personName: "Cy Dahl", personChanged: true, companyID: "c-beta", companyMatch: "name", company: "Beta Inc.", companyChanged: true, title: "Beta Inc. — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Company.Domain != "beta.fr" || p.Company.Country != "France" || p.Person.Email != "cy@beta.fr" {
					t.Fatalf("company %+v person %+v", p.Company, p.Person)
				}
			},
		},
		{
			name: "same name at another company is a new person",
			raw:  map[string]any{"name": "Cy Dahl", "email": "cy@acme.com", "consent": "1"},
			want: want{personNew: true, personName: "Cy Dahl", companyID: "c-acme", companyMatch: "domain", company: "Acme GmbH", title: "Acme GmbH — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.CompanyID != "c-acme" || p.Deal.CompanyID != "c-acme" {
					t.Fatalf("person %+v deal %+v", p.Person, p.Deal)
				}
			},
		},
		{
			name: "website domain wins over email domain",
			raw:  map[string]any{"name": "Zed", "email": "zed@beta.fr", "website": "https://acme.com/", "consent": "1"},
			want: want{personNew: true, personName: "Zed", companyID: "c-acme", companyMatch: "domain", company: "Acme GmbH", title: "Acme GmbH — Demo request"},
		},
		{
			name: "new person and new company by corporate domain",
			raw: map[string]any{"name": "Ola Nord", "email": "ola@nordic.no", "company": "Nordic AS", "website": "nordic.no",
				"country": "Norway", "budget": "5000", "github": "github.com/ola", "stack": "k8s", "consent": "on", "message": "hi"},
			want: want{personNew: true, personName: "Ola Nord", companyNew: true, company: "Nordic AS", title: "Nordic AS — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				c := p.Company
				if c.Domain != "nordic.no" || c.Country != "Norway" || c.Segment != SegmentOther || c.Owner != "tym83" || c.Source != "form:demo-request" || c.CreatedBy != FormBy {
					t.Fatalf("company = %+v", c)
				}
				if p.Person.Segment != "" || !p.linkPerson {
					t.Fatalf("person = %+v", p.Person)
				}
				if !reflect.DeepEqual(p.PersonFields, map[string]any{"github": "https://github.com/ola"}) ||
					!reflect.DeepEqual(p.CompanyFields, map[string]any{"stack": "k8s"}) ||
					!reflect.DeepEqual(p.Deal.Fields, map[string]any{"budget": 5000.0, "gdpr": true}) {
					t.Fatalf("fields: %v %v %v", p.PersonFields, p.CompanyFields, p.Deal.Fields)
				}
				d := p.Deal
				if d.Status != DealOpen || d.PipelineID != "sales" || d.StageID != "new" || d.Owner != "tym83" || d.Source != "inbound" ||
					d.DealType != "new_business" || d.FormID != "f1" || d.SourceDetail != "Demo request" || d.UTM.Campaign != "q1" ||
					len(d.StageHistory) != 1 || d.StageHistory[0].At != "2026-12-17T10:00:00Z" || d.StageHistory[0].By != FormBy {
					t.Fatalf("deal = %+v", d)
				}
				p.Link("p-new", "c-new", "s-1")
				if p.Person.ID != "p-new" || p.Person.CompanyID != "c-new" || p.Company.ID != "c-new" || p.Deal.CompanyID != "c-new" ||
					!reflect.DeepEqual(p.Deal.PersonIDs, []string{"p-new"}) || p.Deal.PrimaryPersonID != "p-new" || p.Deal.SubmissionID != "s-1" ||
					p.Touch.PersonID != "p-new" || p.Touch.CompanyID != "c-new" {
					t.Fatalf("linked: %+v %+v %+v %+v", p.Person, p.Company, p.Deal, p.Touch)
				}
			},
		},
		{
			name: "company named after its domain when no name is given",
			raw:  map[string]any{"name": "Ola", "email": "ola@nordic.no", "consent": "on"},
			want: want{personNew: true, personName: "Ola", companyNew: true, company: "nordic.no", title: "nordic.no — Demo request"},
		},
		{
			name: "free mail creates no company",
			raw:  map[string]any{"name": "Pat Doe", "email": "pat@gmail.com", "consent": "on"},
			want: want{personNew: true, personName: "Pat Doe", noCompany: true, title: "Pat Doe — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Segment != SegmentOther || p.Deal.CompanyID != "" || p.Deal.PrimaryPersonID != "" || p.Touch.CompanyID != "" {
					t.Fatalf("person %+v deal %+v", p.Person, p.Deal)
				}
			},
		},
		{
			name: "free mail with a company name matches by name",
			raw:  map[string]any{"name": "Pat Doe", "email": "pat@gmail.com", "company": "Acme", "consent": "on"},
			want: want{personNew: true, personName: "Pat Doe", companyID: "c-acme", companyMatch: "name", company: "Acme GmbH", title: "Acme GmbH — Demo request"},
		},
		{
			name: "existing person without company gets the email and the new company",
			raw:  map[string]any{"name": "Dee Eck", "company": "Gamma", "email": "dee@gamma.dev", "consent": "on"},
			want: want{personID: "p-dee", personMatch: "name", personName: "Dee Eck", personChanged: true, companyNew: true, company: "Gamma", title: "Gamma — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Email != "dee@gamma.dev" || p.Company.Domain != "gamma.dev" {
					t.Fatalf("person %+v company %+v", p.Person, p.Company)
				}
			},
		},
		{
			name: "name match on employer for a person without company",
			raw:  map[string]any{"name": "Dee Eck", "company": "Gamma", "consent": "on"},
			change: func(f *Form) {
				f.Fields[1].Required = false
			},
			want: want{personID: "p-dee", personMatch: "name", personName: "Dee Eck", personChanged: true, companyNew: true, company: "Gamma", title: "Gamma — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Employer != "" {
					t.Fatalf("employer kept: %+v", p.Person)
				}
				p.Link("ignored", "c-gamma", "s")
				if p.Person.ID != "p-dee" || p.Person.CompanyID != "c-gamma" || p.Deal.PrimaryPersonID != "p-dee" {
					t.Fatalf("linked %+v %+v", p.Person, p.Deal)
				}
			},
		},
		{
			name: "person-centred segment keeps the organisation as employer",
			change: func(f *Form) {
				f.Target = FormTarget{Kind: TargetLead, Segment: SegmentCommunity, TitleTemplate: "{person} ({company}) — {form}"}
			},
			raw:  map[string]any{"name": "Kim Lo", "email": "kim@kubeclub.org", "company": "Kube Club", "consent": "on"},
			want: want{personNew: true, personName: "Kim Lo", noCompany: true, title: "Kim Lo (Kube Club) — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Employer != "Kube Club" || p.Person.Segment != SegmentCommunity || p.Deal.Status != DealLead || p.Deal.PipelineID != "" || p.Deal.StageHistory != nil {
					t.Fatalf("person %+v deal %+v", p.Person, p.Deal)
				}
			},
		},
		{
			name: "person-centred name match by employer",
			change: func(f *Form) {
				f.Target = FormTarget{Kind: TargetLead, Segment: SegmentFoundation}
				f.Fields[1].Required = false
			},
			raw:  map[string]any{"name": "Eve Fox", "company": "CNCF", "consent": "on"},
			want: want{personID: "p-eve", personMatch: "name", personName: "Eve Fox", noCompany: true, title: "CNCF — Demo request"},
		},
		{
			name: "first and last name are joined, segment from target",
			change: func(f *Form) {
				f.Fields[0] = FormField{Key: "first", Label: "First", Type: FieldText, MapsTo: "person.first_name"}
				f.Fields = append(f.Fields, FormField{Key: "last", Label: "Last", Type: FieldText, MapsTo: "person.last_name"})
				f.Target.Segment = SegmentIntegrator
				f.Target.TitleTemplate = "{person} — {form}"
			},
			raw:  map[string]any{"first": "Ivo", "last": "Ra", "email": "ivo@integr8.eu", "consent": "on"},
			want: want{personNew: true, personName: "Ivo Ra", companyNew: true, company: "integr8.eu", title: "Ivo Ra — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Person.Segment != SegmentIntegrator || p.Company.Segment != SegmentIntegrator {
					t.Fatalf("segments %q %q", p.Person.Segment, p.Company.Segment)
				}
			},
		},
		{
			name:   "email only names the person",
			change: func(f *Form) { f.Fields[0].Required = false },
			raw:    map[string]any{"email": "solo@gmail.com", "consent": "on"},
			want:   want{personNew: true, personName: "solo@gmail.com", noCompany: true, title: "solo@gmail.com — Demo request"},
		},
		{
			name:   "deal title from an answer",
			change: func(f *Form) { f.Fields[11].MapsTo = "deal.title" },
			raw:    map[string]any{"name": "Anna", "email": "anna@acme.com", "message": "Pilot for 40 nodes", "consent": "on"},
			want:   want{personID: "p-anna", personMatch: "email", personName: "Anna Berg", companyID: "c-acme", companyMatch: "domain", company: "Acme GmbH", title: "Pilot for 40 nodes"},
		},
		{
			name: "no target creates no deal but still logs the touch",
			change: func(f *Form) {
				f.Target = FormTarget{Kind: TargetNone}
				f.Fields[8].MapsTo = ""
				f.Fields[12].MapsTo = ""
			},
			raw:  map[string]any{"name": "Anna", "email": "anna@acme.com", "consent": "on"},
			want: want{personID: "p-anna", personMatch: "email", personName: "Anna Berg", companyID: "c-acme", companyMatch: "domain", company: "Acme GmbH", noDeal: true},
		},
		{
			name: "nobody named: nothing but the submission",
			change: func(f *Form) {
				f.Fields[0].Required, f.Fields[1].Required = false, false
			},
			raw:  map[string]any{"message": "hello", "consent": "on"},
			want: want{noPerson: true, noCompany: true, noDeal: true},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Touch != nil {
					t.Fatal("a touch without anyone")
				}
			},
		},
		{
			name: "company only",
			change: func(f *Form) {
				f.Fields[0].Required, f.Fields[1].Required = false, false
			},
			raw:  map[string]any{"company": "Beta", "consent": "on"},
			want: want{noPerson: true, companyID: "c-beta", companyMatch: "name", company: "Beta Inc.", title: "Beta Inc. — Demo request"},
			check: func(t *testing.T, p SubmissionPlan) {
				if p.Touch.CompanyID != "c-beta" || p.Touch.PersonID != "" || p.Deal.PersonIDs != nil {
					t.Fatalf("touch %+v deal %+v", p.Touch, p.Deal)
				}
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := goodForm()
			if c.change != nil {
				c.change(&f)
			}
			if err := ValidateForm(f, formsConfig()); err != nil {
				t.Fatalf("the test form is invalid: %v", err)
			}
			p := planFor(t, f, c.raw)
			w := c.want
			if w.noPerson != (p.Person == nil) {
				t.Fatalf("person = %+v", p.Person)
			}
			if p.Person != nil {
				if p.Person.ID != w.personID || p.PersonMatch != w.personMatch || p.Person.Name != w.personName ||
					p.PersonNew != w.personNew || p.PersonChanged != w.personChanged {
					t.Fatalf("person %+v new %v changed %v match %q", p.Person, p.PersonNew, p.PersonChanged, p.PersonMatch)
				}
				if p.PersonNew && (p.Person.Owner != "" && p.Person.Owner != f.Target.Owner || p.Person.CreatedAt != "2026-12-17T10:00:00Z") {
					t.Fatalf("new person %+v", p.Person)
				}
			}
			if w.noCompany != (p.Company == nil) {
				t.Fatalf("company = %+v", p.Company)
			}
			if p.Company != nil {
				if p.Company.ID != w.companyID || p.CompanyMatch != w.companyMatch || p.Company.Name != w.company ||
					p.CompanyNew != w.companyNew || p.CompanyChanged != w.companyChanged {
					t.Fatalf("company %+v new %v changed %v match %q", p.Company, p.CompanyNew, p.CompanyChanged, p.CompanyMatch)
				}
			}
			if w.noDeal != (p.Deal == nil) {
				t.Fatalf("deal = %+v", p.Deal)
			}
			if p.Deal != nil {
				if p.Deal.Title != w.title {
					t.Fatalf("title %q, want %q", p.Deal.Title, w.title)
				}
				if p.Person != nil && p.Person.ID != "" && p.Deal.PrimaryPersonID != p.Person.ID {
					t.Fatalf("deal %+v not linked to %s", p.Deal, p.Person.ID)
				}
			}
			if (p.Person != nil || p.Company != nil) && (p.Touch == nil || p.Touch.Kind != TouchEngaged || p.Touch.Note != "Form: Demo request" || p.Touch.By != FormBy) {
				t.Fatalf("touch = %+v", p.Touch)
			}
			if c.check != nil {
				c.check(t, p)
			}
		})
	}
}

func TestPlanSubmissionDoesNotMutateDataset(t *testing.T) {
	d := formsDataset()
	f := goodForm()
	answers, _ := NormalizeSubmission(f, map[string]any{"name": "Cy", "email": "cy@beta.fr", "company": "Beta", "linkedin": "x.com/in/cy", "consent": "on"})
	p := PlanSubmission(f, answers, UTM{}, d, formsNow)
	p.Link("a", "b", "c")
	if !reflect.DeepEqual(d, formsDataset()) {
		t.Fatal("the plan changed the dataset")
	}
}

func TestDealTitleFallbacks(t *testing.T) {
	f := Form{Title: "CFP"}
	person := &Person{Name: "Ann"}
	company := &Company{Name: "Acme"}
	cases := []struct {
		tpl     string
		p       *Person
		c       *Company
		want    string
		comment string
	}{
		{"", person, company, "Acme — CFP", "default"},
		{"{company} — {form}", person, nil, "Ann — CFP", "person for company"},
		{"{person} / {company}", person, nil, "Ann", "dangling separator"},
		{"{person}: {form}", nil, company, "Acme: CFP", "company for person"},
		{"{company}", nil, nil, "CFP", "nothing at all"},
	}
	for _, c := range cases {
		f.Target.TitleTemplate = c.tpl
		if got := dealTitle(f, "", SubmissionPlan{Person: c.p, Company: c.c}); got != c.want {
			t.Errorf("%s: %q, want %q", c.comment, got, c.want)
		}
	}
}
