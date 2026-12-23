package sales

import (
	"fmt"
	"sort"
	"strings"
)

// The mail a form sends to the person who filled it in, and the answers it
// files as a note: pure rules the forms service applies after a
// submission is processed. Design: docs/design/crm.md, "Forms and
// submissions".

// MapsToNote is the maps_to of a field whose answer goes into a note on
// the lead or deal (on the person when the form opens none), as Pipedrive
// filed "Brief context" or "Customer base".
const MapsToNote = "note"

// mailPlaceholders are the placeholders every form mail may use besides
// the form's field keys.
var mailPlaceholders = map[string]bool{"name": true, "form": true, "downloads": true, "email": true, "edit_link": true}

// downloadMail is the standard mail of a lead-magnet form, by language:
// %[1]s is the resource's title.
var downloadMail = map[string]MailText{
	"en": {Subject: "Your copy: %[1]s", Body: "Hello {name},\n\nthank you for your interest. Here is your copy of %[1]s:\n\n{downloads}\n\nIf you have questions about it, reply to this email."},
	"de": {Subject: "Ihr Exemplar: %[1]s", Body: "Guten Tag {name},\n\nvielen Dank für Ihr Interesse. Hier ist Ihr Exemplar von %[1]s:\n\n{downloads}\n\nWenn Sie Fragen dazu haben, antworten Sie einfach auf diese E-Mail."},
	"ru": {Subject: "Ваш экземпляр: %[1]s", Body: "Здравствуйте, {name}!\n\nСпасибо за интерес. Вот ваш экземпляр материала «%[1]s»:\n\n{downloads}\n\nЕсли появятся вопросы, просто ответьте на это письмо."},
	"fr": {Subject: "Votre exemplaire : %[1]s", Body: "Bonjour {name},\n\nmerci de votre intérêt. Voici votre exemplaire de « %[1]s » :\n\n{downloads}\n\nSi vous avez des questions, répondez simplement à cet e-mail."},
}

// FormMailOf is the mail a processed submission sends to its sender: the
// form's confirmation mail, else the standard download mail of a
// lead-magnet form, with the placeholders filled in from the answers, the
// hidden fields' values and the person's name. {edit_link} becomes editLink;
// without one, the lines that use it are left out. ok is false when the form
// sends none.
func FormMailOf(f Form, answers map[string]any, name, editLink string) (MailText, bool) {
	var m MailText
	switch {
	case f.ConfirmationMail != nil && strings.TrimSpace(f.ConfirmationMail.Body) != "":
		m = *f.ConfirmationMail
	case f.Download != nil && len(f.Download.Files) > 0:
		t, ok := downloadMail[strings.ToLower(f.Language)]
		if !ok {
			t = downloadMail["en"]
		}
		m = MailText{Subject: fmt.Sprintf(t.Subject, f.Download.Title), Body: fmt.Sprintf(t.Body, f.Download.Title)}
	default:
		return MailText{}, false
	}
	if strings.TrimSpace(m.Subject) == "" {
		m.Subject = f.Title
	}
	if editLink == "" {
		m.Body = dropLines(m.Body, "{edit_link}")
	}
	vals := map[string]string{"edit_link": editLink, "form": f.Title, "name": strings.TrimSpace(name), "downloads": downloadLines(f.Download)}
	for _, ff := range f.Fields {
		if ff.Type == FieldHidden && ff.Default != "" {
			vals[ff.Key] = ff.Default
		}
		if v, ok := answers[ff.Key]; ok {
			if s := answerString(ff, v); s != "" {
				vals[ff.Key] = s
			}
		}
		if ff.MapsTo == "person.email" && vals["email"] == "" {
			vals["email"] = vals[ff.Key]
		}
	}
	fill := func(s string) string {
		return placeholderRe.ReplaceAllStringFunc(s, func(p string) string {
			return vals[strings.Trim(p, "{}")]
		})
	}
	m.Subject = strings.Join(strings.Fields(fill(m.Subject)), " ")
	m.Body = tidyGreeting(fill(m.Body))
	return m, true
}

// SendsMail reports a form that mails the person who filled it in. Pure.
func SendsMail(f Form) bool {
	_, ok := FormMailOf(f, nil, "", "")
	return ok
}

// UsesEditLink reports a form whose mail holds the sender's edit link.
func UsesEditLink(f Form) bool {
	return f.ConfirmationMail != nil && strings.Contains(f.ConfirmationMail.Body, "{edit_link}")
}

// dropLines leaves out the lines of a text that hold a placeholder, and the
// empty paragraph such a line leaves behind.
func dropLines(text, placeholder string) string {
	if !strings.Contains(text, placeholder) {
		return text
	}
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, placeholder) {
			if n := len(out); n > 0 && strings.TrimSpace(out[n-1]) == "" {
				out = out[:n-1]
			}
			continue
		}
		out = append(out, l)
	}
	return strings.TrimLeft(strings.Join(out, "\n"), "\n")
}

// tidyGreeting drops the space or comma a greeting keeps when the name is
// empty ("Hello ," becomes "Hello,").
func tidyGreeting(s string) string {
	r := strings.NewReplacer(", !", "!", " ,", ",", " !", "!")
	first, rest, found := strings.Cut(s, "\n")
	first = r.Replace(first)
	if found {
		return first + "\n" + rest
	}
	return first
}

// downloadLines lists a download's files, one "label: url" per line.
func downloadLines(d *FormDownload) string {
	if d == nil {
		return ""
	}
	var b strings.Builder
	for i, x := range d.Files {
		if i > 0 {
			b.WriteString("\n")
		}
		if x.Label != "" {
			b.WriteString(x.Label + ": ")
		}
		b.WriteString(x.URL)
	}
	return b.String()
}

// answerString is an answer as text: a list joined with commas, a tick as
// the field's label, a select as its option's label.
func answerString(ff FormField, v any) string {
	label := func(s string) string {
		for _, o := range ff.Options {
			if o.Value == s && o.Label != "" {
				return o.Label
			}
		}
		return s
	}
	switch x := v.(type) {
	case nil:
		return ""
	case bool:
		if x && (ff.Type == FieldCheckbox || ff.Type == FieldConsent) {
			return ff.Label
		}
		return ""
	case []string:
		out := make([]string, 0, len(x))
		for _, s := range x {
			out = append(out, label(s))
		}
		return strings.Join(out, ", ")
	case []any:
		out := make([]string, 0, len(x))
		for _, s := range x {
			out = append(out, label(fmt.Sprint(s)))
		}
		return strings.Join(out, ", ")
	}
	return strings.TrimSpace(label(fmt.Sprint(v)))
}

// NoteAnswers is the note a submission files for its fields that map to a
// note: "label: answer" per answered field, in the order of the form; ""
// when none was answered.
func NoteAnswers(f Form, answers map[string]any) string {
	var lines []string
	for _, ff := range f.Fields {
		if ff.MapsTo != MapsToNote {
			continue
		}
		s := answerString(ff, answers[ff.Key])
		if s == "" {
			continue
		}
		label := strings.TrimSpace(ff.Label)
		if label == "" {
			label = ff.Key
		}
		lines = append(lines, label+": "+s)
	}
	return strings.Join(lines, "\n")
}

// validateFormDelivery checks what the form hands out and mails: the
// download's files and the confirmation mail's placeholders.
func validateFormDelivery(f Form, add formProblem) {
	if d := f.Download; d != nil {
		if strings.TrimSpace(d.Title) == "" {
			add("The download needs a title.")
		}
		if len(d.Files) == 0 {
			add("The download needs at least one file.")
		}
		for i, x := range d.Files {
			if !httpURL(x.URL) {
				add("File %d of the download, \"%s\", must be a full address starting with http:// or https://.", i+1, x.URL)
			}
		}
	}
	if f.ReplyTo != "" {
		if _, ok := NormalizeEmail(f.ReplyTo); !ok {
			add("The address for replies, \"%s\", is not an email address.", f.ReplyTo)
		}
	}
	if f.PrivacyURL != "" && !httpURL(f.PrivacyURL) {
		add("The privacy notice, \"%s\", must be a full address starting with http:// or https://.", f.PrivacyURL)
	}
	m := f.ConfirmationMail
	if m == nil {
		return
	}
	if strings.TrimSpace(m.Body) == "" {
		add("The confirmation mail needs a text.")
	}
	keys := map[string]bool{}
	for _, ff := range f.Fields {
		keys[ff.Key] = true
	}
	var unknown []string
	for _, p := range placeholderRe.FindAllString(m.Subject+" "+m.Body, -1) {
		k := strings.Trim(p, "{}")
		if !mailPlaceholders[k] && !keys[k] && !hasString(unknown, p) {
			unknown = append(unknown, p)
		}
	}
	sort.Strings(unknown)
	for _, p := range unknown {
		add("The confirmation mail uses %s, which is neither a field of the form nor one of {name}, {email}, {form}, {downloads} and {edit_link}.", p)
	}
	if strings.Contains(m.Subject, "{edit_link}") {
		add("The edit link is private: put {edit_link} in the text of the confirmation mail, not in its subject.")
	}
	if strings.Contains(m.Subject+m.Body, "{downloads}") && f.Download == nil {
		add("The confirmation mail lists {downloads}, but the form hands out no download.")
	}
}
