package sales

import (
	"strings"
	"testing"
)

func magnet(lang string) Form {
	return Form{Slug: "dora", Title: "DORA", Language: lang,
		Fields:   []FormField{{Key: "email", Label: "Email", Type: FieldEmail, MapsTo: "person.email"}},
		Download: &FormDownload{Title: "DORA Checklist", Files: []DownloadFile{{Label: "PDF", URL: "https://aenix.io/a.pdf"}, {Label: "CSV", URL: "https://aenix.io/a.csv"}}}}
}

func TestFormMailOf(t *testing.T) {
	tests := []struct {
		name     string
		form     Form
		answers  map[string]any
		person   string
		ok       bool
		subject  string
		contains []string
	}{
		{"no mail without a download or a confirmation", Form{Title: "Demo"}, nil, "Ann", false, "", nil},
		{"the English download mail", magnet("en"), map[string]any{"email": "a@b.com"}, "Ann", true, "Your copy: DORA Checklist",
			[]string{"Hello Ann,", "PDF: https://aenix.io/a.pdf\nCSV: https://aenix.io/a.csv"}},
		{"without a name the greeting stays clean", magnet("en"), nil, "", true, "Your copy: DORA Checklist", []string{"Hello,\n"}},
		{"German", magnet("de"), nil, "Ann", true, "Ihr Exemplar: DORA Checklist", []string{"Guten Tag Ann,"}},
		{"Russian", magnet("ru"), nil, "", true, "Ваш экземпляр: DORA Checklist", []string{"Здравствуйте!", "«DORA Checklist»"}},
		{"French", magnet("fr"), nil, "Ann", true, "Votre exemplaire : DORA Checklist", []string{"Bonjour Ann,"}},
		{"an unknown language falls back to English", magnet("xx"), nil, "Ann", true, "Your copy: DORA Checklist", nil},
		{"a confirmation with answers, hidden values and labels", Form{Title: "Workshop", Language: "en",
			Fields: []FormField{{Key: "email", Type: FieldEmail, MapsTo: "person.email"},
				{Key: "attend", Type: FieldSelect, Options: []Option{{Value: "in", Label: "In person"}}},
				{Key: "date", Type: FieldHidden, Default: "Mon, 19 Oct"},
				{Key: "colleague", Label: "With a colleague", Type: FieldCheckbox}},
			ConfirmationMail: &MailText{Body: "{name}: {form} on {date}, {attend}, {colleague}, to {email}, {unknown}."}},
			map[string]any{"email": "a@b.com", "attend": "in", "colleague": true}, "Ann", true, "Workshop",
			[]string{"Ann: Workshop on Mon, 19 Oct, In person, With a colleague, to a@b.com, ."}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, ok := FormMailOf(tt.form, tt.answers, tt.person)
			if ok != tt.ok {
				t.Fatalf("ok = %v", ok)
			}
			if !ok {
				return
			}
			if m.Subject != tt.subject {
				t.Errorf("subject %q", m.Subject)
			}
			for _, c := range tt.contains {
				if !strings.Contains(m.Body, c) {
					t.Errorf("body lacks %q:\n%s", c, m.Body)
				}
			}
		})
	}
}

func TestNoteAnswers(t *testing.T) {
	f := Form{Fields: []FormField{
		{Key: "size", Label: "Estate size", Type: FieldSelect, MapsTo: MapsToNote, Options: []Option{{Value: "s", Label: "<50 hosts"}}},
		{Key: "skip", Label: "Not a note", Type: FieldText},
		{Key: "interests", Label: "", Type: FieldMultiselect, MapsTo: MapsToNote},
		{Key: "empty", Label: "Empty", Type: FieldText, MapsTo: MapsToNote},
	}}
	got := NoteAnswers(f, map[string]any{"size": "s", "skip": "x", "interests": []any{"AI", "Support"}, "empty": ""})
	if got != "Estate size: <50 hosts\ninterests: AI, Support" {
		t.Fatalf("%q", got)
	}
	if NoteAnswers(f, nil) != "" {
		t.Fatal("nothing answered, no note")
	}
}

func TestValidateFormDelivery(t *testing.T) {
	cfg := CRMConfig{}
	base := func() Form {
		return Form{Slug: "x", Title: "X", Target: FormTarget{Kind: TargetNone},
			Fields: []FormField{{Key: "email", Label: "Email", Type: FieldEmail, MapsTo: "person.email"}}}
	}
	tests := []struct {
		name string
		edit func(*Form)
		want string
	}{
		{"a valid download", func(f *Form) { f.Download = magnet("en").Download }, ""},
		{"a download without files", func(f *Form) { f.Download = &FormDownload{Title: "T"} }, "at least one file"},
		{"a download without a title", func(f *Form) { f.Download = &FormDownload{Files: []DownloadFile{{URL: "https://a.b/c"}}} }, "needs a title"},
		{"a relative file", func(f *Form) {
			f.Download = &FormDownload{Title: "T", Files: []DownloadFile{{URL: "/downloads/a.pdf"}}}
		}, "full address"},
		{"a relative privacy notice", func(f *Form) { f.PrivacyURL = "/privacy-policy/" }, "privacy notice"},
		{"an unknown placeholder", func(f *Form) { f.ConfirmationMail = &MailText{Body: "Hi {budget}"} }, "{budget}"},
		{"known placeholders", func(f *Form) { f.ConfirmationMail = &MailText{Subject: "{form}", Body: "Hi {name}, {email}"} }, ""},
		{"downloads without a download", func(f *Form) { f.ConfirmationMail = &MailText{Body: "{downloads}"} }, "hands out no download"},
		{"an empty confirmation", func(f *Form) { f.ConfirmationMail = &MailText{Subject: "S"} }, "needs a text"},
		{"several note fields", func(f *Form) {
			f.Fields = append(f.Fields, FormField{Key: "a", Label: "A", Type: FieldText, MapsTo: MapsToNote}, FormField{Key: "b", Label: "B", Type: FieldTextarea, MapsTo: MapsToNote})
		}, ""},
		{"a tick into a note", func(f *Form) {
			f.Fields = append(f.Fields, FormField{Key: "a", Label: "A", Type: FieldCheckbox, MapsTo: MapsToNote})
		}, "a note takes text"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := base()
			tt.edit(&f)
			err := ValidateForm(f, cfg)
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("unexpected: %v", err)
			case tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("want %q, got %v", tt.want, err)
			}
		})
	}
}
