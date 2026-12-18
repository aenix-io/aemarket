package forms

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// The words of the form's own interface, in the form's language.
var uiWords = map[string]map[string]string{
	"fr": {"privacy": "Politique de confidentialité", "download": "Votre téléchargement", "continue": "Continuer", "submit": "Envoyer", "sending": "Envoi…", "thanks": "Merci. Nous vous contacterons bientôt.", "unavailable": "Ce formulaire n'est pas disponible.", "optional": "facultatif",
		"edit": "Jusqu'au %s, vous pouvez modifier vos réponses avec ce lien personnel. Ne le partagez pas :", "save": "Enregistrer les modifications", "saved": "Vos modifications sont enregistrées.",
		"editGone": "Ce lien de modification ne fonctionne plus : le formulaire est clos ou le lien est erroné.", "notSetUp": "Ce formulaire n'est pas configuré pour ce site.",
		"speaker": "Co-intervenant %d", "name": "Nom", "email": "E-mail", "bio": "Biographie", "editing": "Vous modifiez vos réponses.",
		"honeypot":    "Laissez ce champ vide",
		"error_title": "Erreur", "fix_one": "Un champ est à corriger :", "fix_many": "%d champs sont à corriger :"},
	"en": {"privacy": "Privacy policy", "download": "Your download", "continue": "Continue", "submit": "Send", "sending": "Sending…", "thanks": "Thank you. We will be in touch soon.", "unavailable": "This form is not available.", "optional": "optional",
		"edit": "You can change your answers until %s at this private link. Keep it to yourself:", "save": "Save changes", "saved": "Your changes are saved.",
		"editGone": "This edit link does not work any more: the form is closed or the link is wrong.", "notSetUp": "This form is not set up for this site.",
		"speaker": "Co-speaker %d", "name": "Name", "email": "Email", "bio": "Bio", "editing": "You are changing your answers.",
		"honeypot":    "Leave this field empty",
		"error_title": "Error", "fix_one": "One field needs attention:", "fix_many": "%d fields need attention:"},
	"ru": {"privacy": "Политика конфиденциальности", "download": "Ваш файл", "continue": "Продолжить", "submit": "Отправить", "sending": "Отправляем…", "thanks": "Спасибо. Мы скоро свяжемся с вами.", "unavailable": "Эта форма недоступна.", "optional": "необязательно",
		"edit": "До %s ответы можно изменить по этой личной ссылке. Не передавайте её другим:", "save": "Сохранить изменения", "saved": "Изменения сохранены.",
		"editGone": "Эта ссылка для изменения больше не работает: форма закрыта или ссылка неверна.", "notSetUp": "Эта форма не настроена для этого сайта.",
		"speaker": "Содокладчик %d", "name": "Имя", "email": "Почта", "bio": "О себе", "editing": "Вы меняете свои ответы.",
		"honeypot":    "Оставьте это поле пустым",
		"error_title": "Ошибка", "fix_one": "Исправьте одно поле:", "fix_many": "Исправьте поля (%d):"},
	"de": {"privacy": "Datenschutzerklärung", "download": "Ihr Download", "continue": "Weiter", "submit": "Senden", "sending": "Wird gesendet…", "thanks": "Vielen Dank. Wir melden uns in Kürze.", "unavailable": "Dieses Formular ist nicht verfügbar.", "optional": "optional",
		"edit": "Bis zum %s können Sie Ihre Antworten über diesen privaten Link ändern. Geben Sie ihn nicht weiter:", "save": "Änderungen speichern", "saved": "Ihre Änderungen sind gespeichert.",
		"editGone": "Dieser Link zum Ändern funktioniert nicht mehr: Das Formular ist geschlossen oder der Link ist falsch.", "notSetUp": "Dieses Formular ist für diese Website nicht eingerichtet.",
		"speaker": "Ko-Referent %d", "name": "Name", "email": "E-Mail", "bio": "Kurzbiografie", "editing": "Sie ändern Ihre Antworten.",
		"honeypot":    "Lassen Sie dieses Feld leer",
		"error_title": "Fehler", "fix_one": "Ein Feld muss korrigiert werden:", "fix_many": "%d Felder müssen korrigiert werden:"},
}

// editText is the sentence before a speaker's edit link, with the
// deadline.
func editText(f sales.Form) string {
	t, _ := sales.FormDeadline(f)
	return fmt.Sprintf(word(f.Language, "edit"), sales.DeadlineText(t, f.Language))
}

func word(lang, key string) string {
	if m, ok := uiWords[strings.ToLower(lang)]; ok {
		if s, ok := m[key]; ok {
			return s
		}
	}
	return uiWords["en"][key]
}

func submitLabel(f sales.Form) string {
	if f.SubmitLabel != "" {
		return f.SubmitLabel
	}
	return word(f.Language, "submit")
}

func thankYou(f sales.Form) string {
	if f.ThankYou != "" {
		return f.ThankYou
	}
	if f.Marketing && f.DoubleOptInOn() {
		if w, ok := confirmWords[strings.ToLower(lang(f))]; ok {
			return w
		}
		return confirmWords["en"]
	}
	return word(f.Language, "thanks")
}

// confirmWords thank the visitor of a double opt-in newsletter form and
// send them to their inbox for the confirmation link.
var confirmWords = map[string]string{
	"en": "Thank you. We sent you an email: open the link in it to confirm your subscription.",
	"ru": "Спасибо. Мы отправили вам письмо: откройте ссылку в нём, чтобы подтвердить подписку.",
	"de": "Vielen Dank. Wir haben Ihnen eine E-Mail geschickt: Öffnen Sie den Link darin, um Ihr Abonnement zu bestätigen.",
	"fr": "Merci. Nous vous avons envoyé un e-mail : ouvrez le lien qu'il contient pour confirmer votre abonnement.",
}

// unavailableLanguage is the language of the page for a form that is
// switched off or unknown: the form's when it exists, else the first
// language of the visitor's browser the forms speak, else English.
func unavailableLanguage(f sales.Form, found bool, acceptLanguage string) string {
	if found {
		if _, ok := uiWords[strings.ToLower(f.Language)]; ok {
			return strings.ToLower(f.Language)
		}
		return "en"
	}
	best, bestQ := "en", 0.0
	for _, part := range strings.Split(acceptLanguage, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if x, err := strconv.ParseFloat(v, 64); err == nil {
				q = x
			}
		}
		base := strings.ToLower(tag)
		if i := strings.IndexAny(base, "-_"); i >= 0 {
			base = base[:i]
		}
		if _, ok := uiWords[base]; ok && q > bestQ {
			best, bestQ = base, q
		}
	}
	return best
}

func lang(f sales.Form) string {
	if f.Language == "" {
		return "en"
	}
	return f.Language
}

// FormCSS styles a form, on its own page and embedded. A site overrides the
// look with the --aemarket-form-* variables on any ancestor of the form;
// the defaults are our brand: Lato and the accent #0971EB.
const FormCSS = `.aemarket-form{--_font:var(--aemarket-form-font,Lato,"Helvetica Neue",Arial,sans-serif);--_text:var(--aemarket-form-text,#1a1f36);--_muted:var(--aemarket-form-muted,#5b6275);--_bg:var(--aemarket-form-bg,#fff);--_field-bg:var(--aemarket-form-field-bg,#fff);--_border:var(--aemarket-form-border,#c9cfdb);--_accent:var(--aemarket-form-accent,#0971EB);--_accent-text:var(--aemarket-form-accent-text,#fff);--_error:var(--aemarket-form-error,#c62828);--_radius:var(--aemarket-form-radius,8px);--_gap:var(--aemarket-form-gap,16px);font-family:var(--_font);color:var(--_text);background:var(--_bg);font-size:16px;line-height:1.5;max-width:var(--aemarket-form-max-width,560px);box-sizing:border-box}
.aemarket-form *,.aemarket-form *::before,.aemarket-form *::after{box-sizing:border-box}
.aemarket-form__title{font-size:1.75em;line-height:1.25;margin:0 0 .5em}
.aemarket-form__description{color:var(--_muted);margin:0 0 var(--_gap)}
.aemarket-form__form{display:flex;flex-direction:column;gap:var(--_gap);margin:0}
.aemarket-form__field{display:flex;flex-direction:column;gap:6px;border:0;margin:0;padding:0;min-width:0}
.aemarket-form__label{font-weight:700}
legend.aemarket-form__label{padding:0;margin-bottom:6px}
.aemarket-form__optional{font-weight:400;color:var(--_muted)}
.aemarket-form__help{color:var(--_muted);font-size:.875em}
.aemarket-form__input{font:inherit;color:inherit;background:var(--_field-bg);border:1px solid var(--_border);border-radius:var(--_radius);padding:10px 12px;width:100%;min-height:44px}
textarea.aemarket-form__input{min-height:120px;resize:vertical}
.aemarket-form__input:focus,.aemarket-form__check input:focus-visible{outline:2px solid var(--_accent);outline-offset:1px;border-color:var(--_accent)}
.aemarket-form__check{display:flex;gap:10px;align-items:flex-start;font-weight:400}
.aemarket-form__check input{width:20px;height:20px;margin:2px 0 0;flex:none;accent-color:var(--_accent)}
.aemarket-form__field[data-invalid] .aemarket-form__input{border-color:var(--_error)}
.aemarket-form__error{color:var(--_error);font-size:.875em;margin:0}
.aemarket-form__error:empty{display:none}
.aemarket-form__submit{font:inherit;font-weight:700;color:var(--_accent-text);background:var(--_accent);border:0;border-radius:var(--_radius);padding:12px 24px;min-height:48px;cursor:pointer;align-self:flex-start}
.aemarket-form__submit:hover{filter:brightness(1.08)}
.aemarket-form__submit:focus-visible{outline:2px solid var(--_text);outline-offset:2px}
.aemarket-form__submit[disabled]{opacity:.6;cursor:progress}
.aemarket-form__thanks{font-size:1.125em;margin:0}
.aemarket-form__hp{position:absolute!important;left:-10000px!important;width:1px;height:1px;overflow:hidden}
.aemarket-form__speaker{display:flex;flex-direction:column;gap:8px;border:1px solid var(--_border);border-radius:var(--_radius);padding:12px;margin:0 0 8px}
.aemarket-form__speaker legend{font-weight:700;padding:0 4px}
.aemarket-form__edit{margin:0;word-break:break-all}
.aemarket-form__edit a{color:var(--_accent)}
.aemarket-form[data-theme=dark]{--_text:var(--aemarket-form-text,#f1f5ff);--_muted:var(--aemarket-form-muted,#8f9db8);--_bg:var(--aemarket-form-bg,transparent);--_field-bg:var(--aemarket-form-field-bg,#101729);--_border:var(--aemarket-form-border,#2a3750);--_accent:var(--aemarket-form-accent,#0971eb);--_error:var(--aemarket-form-error,#ff8a8a);color-scheme:dark}
.aemarket-form__downloads{display:flex;flex-wrap:wrap;gap:12px;margin:0;padding:0;list-style:none}
.aemarket-form__download{display:inline-flex;align-items:center;font-weight:700;color:var(--_accent-text);background:var(--_accent);border-radius:var(--_radius);padding:12px 24px;min-height:48px;text-decoration:none}
.aemarket-form__download:focus-visible{outline:2px solid var(--_text);outline-offset:2px}
.aemarket-form__privacy{margin:0;font-size:.875em}
.aemarket-form__privacy a,.aemarket-form__description a{color:var(--aemarket-form-link,var(--_accent))}
@media (max-width:480px){.aemarket-form__submit{align-self:stretch}}`

// fontCSS loads the self-hosted Lato 2.0, which has Cyrillic (the Google
// build is version 1 and has none), from the server's /fonts/ for the
// form's own page. An embedded form uses the site's fonts.
const fontCSS = `@font-face{font-family:Lato;font-style:normal;font-weight:400;font-display:swap;src:url("/fonts/Lato-Regular.woff2") format("woff2")}
@font-face{font-family:Lato;font-style:italic;font-weight:400;font-display:swap;src:url("/fonts/Lato-Italic.woff2") format("woff2")}
@font-face{font-family:Lato;font-style:normal;font-weight:600;font-display:swap;src:url("/fonts/Lato-Semibold.woff2") format("woff2")}
@font-face{font-family:Lato;font-style:normal;font-weight:700;font-display:swap;src:url("/fonts/Lato-Bold.woff2") format("woff2")}
`

const pageCSS = `html{-webkit-text-size-adjust:100%}body{margin:0;background:var(--aemarket-form-page-bg,#f4f6fa)}
.aemarket-form-page{display:flex;justify-content:center;padding:32px 16px}
.aemarket-form-page .aemarket-form{width:100%;padding:32px;border-radius:var(--aemarket-form-radius,8px);box-shadow:0 1px 3px rgba(26,31,54,.12)}
@media (max-width:480px){.aemarket-form-page{padding:0}.aemarket-form-page .aemarket-form{padding:24px 16px;border-radius:0;box-shadow:none}}
.aemarket-form__summary{border:2px solid var(--aemarket-form-error,#c62828);border-radius:var(--aemarket-form-radius,8px);padding:12px 16px;margin:0 0 16px}
.aemarket-form__summary:focus{outline:3px solid var(--aemarket-form-accent,#0971EB);outline-offset:2px}
.aemarket-form__summary-title{font-weight:700;margin:0 0 4px}
.aemarket-form__summary ul{margin:0;padding-left:20px}
.aemarket-form__summary a{color:var(--aemarket-form-error,#c62828)}
.aemarket-form-page--embed{display:block;padding:0}
html[data-theme=dark] body{background:var(--aemarket-form-page-bg,#0b1020)}
html[data-theme=dark] .aemarket-form-page .aemarket-form{background:var(--aemarket-form-card-bg,#151d30);box-shadow:none}
body.aemarket-embed{background:transparent}
.aemarket-form-page--embed .aemarket-form{max-width:none;padding:0;border-radius:0;box-shadow:none}`

// pageStyle is the style sheet of the form's own pages: a constant, so the
// template inlines it unescaped with nothing a visitor controls in it.
const pageStyle template.CSS = fontCSS + FormCSS + "\n" + pageCSS

// pageField is one question as the page template renders it.
type pageField struct {
	sales.FormField
	ID       string
	Value    string
	Values   map[string]bool
	Checked  bool
	Error    string
	Optional string
	Speakers []speakerSlot
}

// speakerSlot is one co-speaker's inputs on the page.
type speakerSlot struct {
	ID, Key, Legend                 string
	NameLabel, EmailLabel, BioLabel string
	Name, Email, Bio                string
}

// inputType is the HTML input type of a field rendered as an input.
func (f pageField) InputType() string {
	switch f.Type {
	case sales.FieldEmail:
		return "email"
	case sales.FieldPhone:
		return "tel"
	case sales.FieldDate:
		return "date"
	case sales.FieldNumber, sales.FieldMoney, sales.FieldPercent:
		return "number"
	case sales.FieldHidden:
		return "hidden"
	}
	return "text" // url too: "acme.com" is a fine answer
}

// InputMode helps a phone keyboard.
func (f pageField) InputMode() string {
	switch f.Type {
	case sales.FieldURL:
		return "url"
	case sales.FieldNumber, sales.FieldMoney, sales.FieldPercent:
		return "decimal"
	}
	return ""
}

// Autocomplete is the autofill hint of a mapped field.
func (f pageField) Autocomplete() string {
	switch f.MapsTo {
	case "person.name":
		return "name"
	case "person.first_name":
		return "given-name"
	case "person.last_name":
		return "family-name"
	case "person.email":
		return "email"
	case "person.phone":
		return "tel"
	case "person.title":
		return "organization-title"
	case "company.name":
		return "organization"
	case "company.website":
		return "url"
	case "company.country":
		return "country-name"
	}
	return ""
}

// Describedby lists the ids of the help and the error.
func (f pageField) Describedby() string {
	var ids []string
	if f.Help != "" {
		ids = append(ids, f.ID+"-help")
	}
	if f.Error != "" {
		ids = append(ids, f.ID+"-error")
	}
	return strings.Join(ids, " ")
}

// pageData is what the page template renders.
type pageData struct {
	Form      sales.Form
	Lang      string
	Action    string
	Fields    []pageField
	EditURL   string // the private edit link, on the thank-you page
	EditText  string
	Notice    string // a line above the form (editing)
	FormError string
	// Summary lists the fields of a failed submission at the top of the
	// page; the page opens with focus on it (WCAG 3.3.1).
	Summary      []summaryItem
	SummaryTitle string
	TitlePrefix  string
	Submit       string
	Hidden       map[string]string // the guard's and the visit's fields
	Honeypot     string
	// HoneypotLabel names the trap field for screen readers that expose it.
	HoneypotLabel string
	SiteKey       string
	ThankYou      string
	Message       string // a page with a message only (unavailable)
	CSS           template.CSS
	// View is how the page shows: its theme, framed in a site's page,
	// without the form's title.
	View pageView
	// Download is what the thank-you hands out; DownloadLabel its heading.
	Download      *sales.FormDownload
	DownloadLabel string
	// PrivacyLabel names the form's privacy notice link.
	PrivacyLabel string
	// RedirectTop is where a framed form sends the whole page after a
	// submission; ContinueLabel the link for a browser without scripts.
	RedirectTop   string
	ContinueLabel string
}

// The service fields that carry the page's view through a submission.
const (
	fieldEmbed   = "_embed"
	fieldTheme   = "_theme"
	fieldNoTitle = "_notitle"
)

// pageView is how a form's own page shows. Embed is the page framed in a
// site's page (?embed=1): no page around the form, a transparent
// background, its height posted to the parent page, and the redirect
// after a submission taken by the whole page. Theme is light or dark
// (?theme=); HideTitle leaves out the form's title (?title=0), for a site
// whose card already has one.
type pageView struct {
	Theme     string
	Embed     bool
	HideTitle bool
}

// viewOf reads the view from the query or from a submission's service
// fields, by the names get looks up.
func viewOf(get func(string) string) pageView {
	v := pageView{Embed: get("embed") == "1", HideTitle: get("title") == "0"}
	if t := get("theme"); t == "dark" || t == "light" {
		v.Theme = t
	}
	return v
}

// viewHidden is the view as hidden fields, so the page after a submission
// shows the same.
func (v pageView) hidden(m map[string]string) {
	if v.Embed {
		m[fieldEmbed] = "1"
	}
	if v.Theme != "" {
		m[fieldTheme] = v.Theme
	}
	if v.HideTitle {
		m[fieldNoTitle] = "0"
	}
}

// viewFromFields reads the view from a submission's service fields.
func viewFromFields(get func(string) string) pageView {
	return viewOf(func(k string) string {
		switch k {
		case "embed":
			return get(fieldEmbed)
		case "theme":
			return get(fieldTheme)
		case "title":
			return get(fieldNoTitle)
		}
		return ""
	})
}

// withForm fills what every page of a form shows besides its fields: the
// privacy link's label and the view.
func (d pageData) withForm(f sales.Form, v pageView) pageData {
	d.View = v
	d.PrivacyLabel = word(f.Language, "privacy")
	return d
}

var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}"{{with .View.Theme}} data-theme="{{.}}"{{end}}>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.TitlePrefix}}{{if .Form.Title}}{{.Form.Title}}{{else}}{{.Message}}{{end}}</title>
<link rel="preload" href="/fonts/Lato-Regular.woff2" as="font" type="font/woff2" crossorigin>
<style>{{.CSS}}</style>
{{- if .SiteKey}}
<script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>
{{- end}}
</head>
<body{{if .View.Embed}} class="aemarket-embed"{{end}}>
<main class="aemarket-form-page{{if .View.Embed}} aemarket-form-page--embed{{end}}">
<div class="aemarket-form"{{with .View.Theme}} data-theme="{{.}}"{{end}}>
{{- if .Message}}
<h1 class="aemarket-form__title">{{.Message}}</h1>
{{- else if .RedirectTop}}
<p class="aemarket-form__thanks" role="status"><a href="{{.RedirectTop}}" target="_top">{{.ContinueLabel}}</a></p>
<script>window.top.location.href = {{.RedirectTop}};</script>
{{- else if .ThankYou}}
{{- if not .View.HideTitle}}
<h1 class="aemarket-form__title">{{.Form.Title}}</h1>
{{- end}}
<p class="aemarket-form__thanks" role="status">{{.ThankYou}}</p>
{{- with .Download}}
<p class="aemarket-form__description">{{$.DownloadLabel}}: {{.Title}}</p>
<ul class="aemarket-form__downloads">
{{- range .Files}}
<li><a class="aemarket-form__download" href="{{.URL}}" target="_blank" rel="noopener" download>{{.Label}}</a></li>
{{- end}}
</ul>
{{- end}}
{{- if .EditURL}}
<p class="aemarket-form__description">{{.EditText}}</p>
<p class="aemarket-form__edit"><a href="{{.EditURL}}" rel="nofollow">{{.EditURL}}</a></p>
{{- end}}
{{- else}}
{{- if not .View.HideTitle}}
<h1 class="aemarket-form__title">{{.Form.Title}}</h1>
{{- end}}
{{- if .Form.Description}}
<p class="aemarket-form__description">{{.Form.Description}}</p>
{{- end}}
{{- if .Notice}}
<p class="aemarket-form__description" role="status">{{.Notice}}</p>
{{- end}}
<form class="aemarket-form__form" method="post" action="{{.Action}}" accept-charset="utf-8" novalidate>
{{- if .Summary}}
<div class="aemarket-form__summary" id="aemarket-form-summary" role="alert" tabindex="-1" autofocus>
<p class="aemarket-form__summary-title">{{.SummaryTitle}}</p>
<ul>
{{- range .Summary}}
<li><a href="#{{.ID}}">{{.Label}}: {{.Error}}</a></li>
{{- end}}
</ul>
</div>
{{- end}}
<p class="aemarket-form__error" id="aemarket-form-error" role="alert">{{.FormError}}</p>
{{- range .Fields}}
{{- if eq .Type "hidden"}}
<input type="hidden" name="{{.Key}}" value="{{.Value}}">
{{- else if or (eq .Type "checkbox") (eq .Type "consent")}}
<div class="aemarket-form__field"{{if .Error}} data-invalid{{end}}>
<label class="aemarket-form__check" for="{{.ID}}"><input type="checkbox" id="{{.ID}}" name="{{.Key}}" value="true"{{if .Checked}} checked{{end}}{{if .Required}} required aria-required="true"{{end}}{{if .Error}} aria-invalid="true"{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}><span>{{.Label}}</span></label>
{{- if .Help}}<span class="aemarket-form__help" id="{{.ID}}-help">{{.Help}}</span>{{end}}
<p class="aemarket-form__error" id="{{.ID}}-error">{{.Error}}</p>
</div>
{{- else if eq .Type "speakers"}}
<fieldset class="aemarket-form__field"{{if .Error}} data-invalid{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}>
<legend class="aemarket-form__label">{{.Label}}{{if .Optional}} <span class="aemarket-form__optional">({{.Optional}})</span>{{end}}</legend>
{{- if .Help}}<span class="aemarket-form__help" id="{{.ID}}-help">{{.Help}}</span>{{end}}
{{- range .Speakers}}
<fieldset class="aemarket-form__speaker">
<legend>{{.Legend}}</legend>
<label class="aemarket-form__label" for="{{.ID}}-name">{{.NameLabel}}</label>
<input class="aemarket-form__input" type="text" id="{{.ID}}-name" name="{{.Key}}.name" value="{{.Name}}" autocomplete="off">
<label class="aemarket-form__label" for="{{.ID}}-email">{{.EmailLabel}}</label>
<input class="aemarket-form__input" type="email" id="{{.ID}}-email" name="{{.Key}}.email" value="{{.Email}}" autocomplete="off">
<label class="aemarket-form__label" for="{{.ID}}-bio">{{.BioLabel}}</label>
<textarea class="aemarket-form__input" id="{{.ID}}-bio" name="{{.Key}}.bio">{{.Bio}}</textarea>
</fieldset>
{{- end}}
<p class="aemarket-form__error" id="{{.ID}}-error">{{.Error}}</p>
</fieldset>
{{- else if eq .Type "multiselect"}}
<fieldset class="aemarket-form__field"{{if .Error}} data-invalid{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}>
<legend class="aemarket-form__label">{{.Label}}{{if .Optional}} <span class="aemarket-form__optional">({{.Optional}})</span>{{end}}</legend>
{{- if .Help}}<span class="aemarket-form__help" id="{{.ID}}-help">{{.Help}}</span>{{end}}
{{- $f := .}}
{{- range $i, $o := .Options}}
<label class="aemarket-form__check" for="{{$f.ID}}-{{$i}}"><input type="checkbox" id="{{$f.ID}}-{{$i}}" name="{{$f.Key}}" value="{{$o.Value}}"{{if index $f.Values $o.Value}} checked{{end}}><span>{{if $o.Label}}{{$o.Label}}{{else}}{{$o.Value}}{{end}}</span></label>
{{- end}}
<p class="aemarket-form__error" id="{{.ID}}-error">{{.Error}}</p>
</fieldset>
{{- else}}
<div class="aemarket-form__field"{{if .Error}} data-invalid{{end}}>
<label class="aemarket-form__label" for="{{.ID}}">{{.Label}}{{if .Optional}} <span class="aemarket-form__optional">({{.Optional}})</span>{{end}}</label>
{{- if .Help}}<span class="aemarket-form__help" id="{{.ID}}-help">{{.Help}}</span>{{end}}
{{- if eq .Type "textarea"}}
<textarea class="aemarket-form__input" id="{{.ID}}" name="{{.Key}}"{{with .Placeholder}} placeholder="{{.}}"{{end}}{{if .Required}} required aria-required="true"{{end}}{{if .Error}} aria-invalid="true"{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}>{{.Value}}</textarea>
{{- else if eq .Type "select"}}
<select class="aemarket-form__input" id="{{.ID}}" name="{{.Key}}"{{if .Required}} required aria-required="true"{{end}}{{if .Error}} aria-invalid="true"{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}>
<option value="">{{.Placeholder}}</option>
{{- $v := .Value}}
{{- range .Options}}
<option value="{{.Value}}"{{if eq .Value $v}} selected{{end}}>{{if .Label}}{{.Label}}{{else}}{{.Value}}{{end}}</option>
{{- end}}
</select>
{{- else}}
<input class="aemarket-form__input" type="{{.InputType}}" id="{{.ID}}" name="{{.Key}}" value="{{.Value}}"{{with .InputMode}} inputmode="{{.}}"{{end}}{{with .Autocomplete}} autocomplete="{{.}}"{{end}}{{if eq .InputType "number"}} step="any"{{end}}{{if eq .Type "percent"}} min="0" max="100"{{end}}{{with .Placeholder}} placeholder="{{.}}"{{end}}{{if .Required}} required aria-required="true"{{end}}{{if .Error}} aria-invalid="true"{{end}}{{with .Describedby}} aria-describedby="{{.}}"{{end}}>
{{- end}}
<p class="aemarket-form__error" id="{{.ID}}-error">{{.Error}}</p>
</div>
{{- end}}
{{- end}}
<div class="aemarket-form__hp" aria-hidden="true"><label for="aemarket-hp">{{.HoneypotLabel}}</label><input type="text" id="aemarket-hp" name="{{.Honeypot}}" tabindex="-1" autocomplete="off" value=""></div>
{{- range $k, $v := .Hidden}}
<input type="hidden" name="{{$k}}" value="{{$v}}">
{{- end}}
{{- if .SiteKey}}
<div class="cf-turnstile" data-sitekey="{{.SiteKey}}" data-language="{{.Lang}}"></div>
{{- end}}
<button class="aemarket-form__submit" type="submit">{{.Submit}}</button>
{{- with .Form.PrivacyURL}}
<p class="aemarket-form__privacy"><a href="{{.}}" target="_blank" rel="noopener">{{$.PrivacyLabel}}</a></p>
{{- end}}
</form>
{{- end}}
</div>
</main>
{{- if .View.Embed}}
<script>
(function () {
  if (window.parent === window) return;
  var slug = {{.Form.Slug}};
  function post() { window.parent.postMessage({ type: "aemarket-form-height", slug: slug, height: document.documentElement.scrollHeight }, "*"); }
  window.addEventListener("load", post);
  if (window.ResizeObserver) new ResizeObserver(post).observe(document.body);
  post();
})();
</script>
{{- end}}
</body>
</html>
`))

// renderPage writes the form's own page: with the visitor's values and the
// errors of a failed submission when there are any.
func renderPage(f sales.Form, values map[string][]string, errs sales.FieldErrors, hidden map[string]string, siteKey string) ([]byte, error) {
	return renderPageWith(f, values, errs, hidden, siteKey, "/f/"+f.Slug, "")
}

func renderPageWith(f sales.Form, values map[string][]string, errs sales.FieldErrors, hidden map[string]string, siteKey, action, notice string) ([]byte, error) {
	d := pageData{Form: f, Lang: lang(f), Action: action, Submit: submitLabel(f), Hidden: hidden, Notice: notice,
		Honeypot: HoneypotField, HoneypotLabel: word(f.Language, "honeypot"), SiteKey: siteKey, CSS: pageStyle}
	d = d.withForm(f, viewFromFields(func(k string) string { return hidden[k] }))
	d.FormError = errs[sales.FormErrorKey]
	for _, ff := range f.Fields {
		pf := pageField{FormField: ff, ID: "aemarket-" + f.Slug + "-" + ff.Key, Error: errs[ff.Key], Values: map[string]bool{}}
		if !ff.Required && ff.Type != sales.FieldCheckbox && ff.Type != sales.FieldConsent && ff.Type != sales.FieldHidden {
			pf.Optional = word(f.Language, "optional")
		}
		vs := values[ff.Key]
		if len(vs) > 0 {
			pf.Value = vs[0]
		} else if ff.Type == sales.FieldHidden {
			pf.Value = ff.Default
		}
		for _, v := range vs {
			pf.Values[v] = true
			if v == "true" || v == "on" || v == "1" {
				pf.Checked = true
			}
		}
		if ff.Type == sales.FieldSpeakers {
			for i := 0; i < sales.MaxCoSpeakers; i++ {
				k := fmt.Sprintf("%s.%d", ff.Key, i)
				first := func(x string) string {
					if v := values[k+"."+x]; len(v) > 0 {
						return v[0]
					}
					return ""
				}
				pf.Speakers = append(pf.Speakers, speakerSlot{ID: fmt.Sprintf("%s-%d", pf.ID, i), Key: k,
					Legend: fmt.Sprintf(word(f.Language, "speaker"), i+1), NameLabel: word(f.Language, "name"),
					EmailLabel: word(f.Language, "email"), BioLabel: word(f.Language, "bio"),
					Name: first("name"), Email: first("email"), Bio: first("bio")})
			}
		}
		d.Fields = append(d.Fields, pf)
		if pf.Error != "" {
			id := pf.ID
			if ff.Type == sales.FieldMultiselect && len(ff.Options) > 0 {
				id += "-0"
			}
			d.Summary = append(d.Summary, summaryItem{ID: id, Label: ff.Label, Error: pf.Error})
		}
	}
	if len(d.Summary) > 0 || d.FormError != "" {
		d.TitlePrefix = word(f.Language, "error_title") + ": "
	}
	switch n := len(d.Summary); {
	case n == 1:
		d.SummaryTitle = word(f.Language, "fix_one")
	case n > 1:
		d.SummaryTitle = fmt.Sprintf(word(f.Language, "fix_many"), n)
	}
	return execPage(d)
}

// summaryItem is one line of the error summary: a link to the field.
type summaryItem struct {
	ID, Label, Error string
}

// renderEditPage writes the page of a speaker's private edit link: the
// form with their answers, posting back to the link.
func renderEditPage(f sales.Form, values map[string][]string, errs sales.FieldErrors, token, editToken string) ([]byte, error) {
	g := f
	g.SubmitLabel = word(f.Language, "save")
	page, err := renderPageWith(g, values, errs, map[string]string{TokenField: token}, "", "/f/"+f.Slug+"/edit/"+editToken, word(f.Language, "editing"))
	return page, err
}

// renderSaved writes the page after an edit was saved, with the link.
func renderSaved(f sales.Form, editURL string) ([]byte, error) {
	return execPage(pageData{Form: f, Lang: lang(f), ThankYou: word(f.Language, "saved"), EditURL: editURL, EditText: editText(f),
		CSS: pageStyle})
}

// renderClosed writes the page of a form past its deadline.
func renderClosed(f sales.Form, msg string) ([]byte, error) {
	return execPage(pageData{Form: f, Lang: lang(f), ThankYou: msg, CSS: pageStyle})
}

// renderThanks writes the thank-you page of a form, with the private edit
// link when the form takes edits and the files of its download.
func renderThanks(f sales.Form, editURL string, v pageView) ([]byte, error) {
	d := pageData{Form: f, Lang: lang(f), ThankYou: thankYou(f), CSS: pageStyle, DownloadLabel: word(f.Language, "download")}.withForm(f, v)
	if f.Download != nil && len(f.Download.Files) > 0 {
		d.Download = f.Download
	}
	if editURL != "" {
		d.EditURL, d.EditText = editURL, editText(f)
	}
	return execPage(d)
}

// renderRedirectTop writes the page a framed form shows after a
// submission: it sends the whole page to the form's redirect address.
func renderRedirectTop(f sales.Form, url string, v pageView) ([]byte, error) {
	return execPage(pageData{Form: f, Lang: lang(f), CSS: pageStyle, RedirectTop: url, ContinueLabel: word(f.Language, "continue")}.withForm(f, v))
}

// renderMessage writes a page with a message only.
func renderMessage(language, msg string) ([]byte, error) {
	if language == "" {
		language = "en"
	}
	return execPage(pageData{Lang: language, Message: msg, CSS: pageStyle})
}

func execPage(d pageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := pageTmpl.Execute(&buf, d); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// scriptField is one question as the embed script receives it.
type scriptField struct {
	Key          string         `json:"key"`
	Label        string         `json:"label,omitempty"`
	Type         string         `json:"type"`
	Required     bool           `json:"required,omitempty"`
	Options      []sales.Option `json:"options,omitempty"`
	Placeholder  string         `json:"placeholder,omitempty"`
	Help         string         `json:"help,omitempty"`
	Default      string         `json:"default,omitempty"`
	InputType    string         `json:"input_type,omitempty"`
	InputMode    string         `json:"input_mode,omitempty"`
	Autocomplete string         `json:"autocomplete,omitempty"`
}

// scriptConfig is what the embed script renders.
type scriptConfig struct {
	Slug        string            `json:"slug"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Lang        string            `json:"lang"`
	Submit      string            `json:"submit"`
	Fields      []scriptField     `json:"fields"`
	Token       string            `json:"token"`
	TokenField  string            `json:"token_field"`
	Honeypot    string            `json:"honeypot"`
	SiteKey     string            `json:"site_key,omitempty"`
	CSS         string            `json:"css"`
	Words       map[string]string `json:"words"`
	// Server is the origin the script came from; Allowed the sites the
	// form may be embedded on besides it. On any other site the script
	// renders a notice instead of the form.
	Server  string   `json:"server"`
	Allowed []string `json:"allowed"`
	// Closed: past the deadline, the script shows ClosedText.
	Closed      bool   `json:"closed,omitempty"`
	ClosedText  string `json:"closed_text,omitempty"`
	MaxSpeakers int    `json:"max_speakers"`
	PrivacyURL  string `json:"privacy_url,omitempty"`
}

// renderScript writes the embed script of a form with a fresh token;
// server is the origin it is served from.
func renderScript(f sales.Form, token, siteKey, server string, closed bool) ([]byte, error) {
	c := scriptConfig{Slug: f.Slug, Title: f.Title, Description: f.Description, Lang: lang(f), Submit: submitLabel(f),
		Token: token, TokenField: TokenField, Honeypot: HoneypotField, SiteKey: siteKey, CSS: FormCSS,
		Server: server, Allowed: append([]string{}, f.AllowedOrigins...), MaxSpeakers: sales.MaxCoSpeakers,
		Words: map[string]string{
			"sending":  word(f.Language, "sending"),
			"thanks":   thankYou(f),
			"optional": word(f.Language, "optional"),
			"failed":   sales.FormMessage(f.Language, sales.MsgFailed),
			"notSetUp": word(f.Language, "notSetUp"),
			"speaker":  word(f.Language, "speaker"),
			"name":     word(f.Language, "name"),
			"email":    word(f.Language, "email"),
			"bio":      word(f.Language, "bio"),
			"honeypot": word(f.Language, "honeypot"),
			"privacy":  word(f.Language, "privacy"),
		}, PrivacyURL: f.PrivacyURL}
	if closed {
		c.Closed, c.ClosedText = true, sales.ClosedMessage(f)
	}
	for _, ff := range f.Fields {
		pf := pageField{FormField: ff}
		c.Fields = append(c.Fields, scriptField{Key: ff.Key, Label: ff.Label, Type: string(ff.Type), Required: ff.Required,
			Options: ff.Options, Placeholder: ff.Placeholder, Help: ff.Help, Default: ff.Default,
			InputType: pf.InputType(), InputMode: pf.InputMode(), Autocomplete: pf.Autocomplete()})
	}
	// json.Marshal escapes <, > and &, so the config cannot close a script
	// element or open a comment.
	cfg, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return []byte(fmt.Sprintf("/* aemarket form %s */\n(%s)(%s);\n", f.Slug, embedJS, cfg)), nil
}

// embedJS renders a form into every <div data-aemarket-form="slug"> of the
// page and posts it to the server the script came from. Vanilla JS, no
// dependencies; text goes in through textContent only.
const embedJS = `function (cfg) {
  "use strict";
  var script = document.currentScript;
  var base = script && script.src ? new URL(script.src, location.href).origin : location.origin;
  var endpoint = base + "/f/" + encodeURIComponent(cfg.slug);
  var token = cfg.token;
  var counter = 0;

  function el(tag, attrs, text) {
    var e = document.createElement(tag);
    for (var k in attrs) { if (attrs[k] !== undefined && attrs[k] !== null && attrs[k] !== false) e.setAttribute(k, attrs[k] === true ? "" : attrs[k]); }
    if (text) e.textContent = text;
    return e;
  }

  function addStyle() {
    if (document.getElementById("aemarket-form-style")) return;
    var s = el("style", { id: "aemarket-form-style" });
    s.textContent = cfg.css;
    (document.head || document.documentElement).appendChild(s);
  }

  function addTurnstile() {
    if (!cfg.site_key || document.getElementById("aemarket-turnstile")) return;
    var s = el("script", { id: "aemarket-turnstile", src: "https://challenges.cloudflare.com/turnstile/v0/api.js", async: true, defer: true });
    document.head.appendChild(s);
  }

  function labelText(f) {
    var frag = document.createDocumentFragment();
    frag.appendChild(document.createTextNode(f.label || f.key));
    if (!f.required && f.type !== "checkbox" && f.type !== "consent") {
      frag.appendChild(document.createTextNode(" "));
      frag.appendChild(el("span", { "class": "aemarket-form__optional" }, "(" + cfg.words.optional + ")"));
    }
    return frag;
  }

  function allowedHere() {
    var here = location.origin.toLowerCase();
    if (here === base.toLowerCase()) return true;
    for (var i = 0; i < (cfg.allowed || []).length; i++) { if (cfg.allowed[i].toLowerCase() === here) return true; }
    return false;
  }

  // The look the site asks for on the container: data-theme="dark" or
  // "light", and data-title="hide" when the site's card has its own title.
  function shell(root) {
    var theme = root.getAttribute("data-theme");
    var box = el("div", { "class": "aemarket-form", lang: cfg.lang, "data-theme": theme === "dark" || theme === "light" ? theme : null });
    if (root.getAttribute("data-title") !== "hide") box.appendChild(el("h2", { "class": "aemarket-form__title" }, cfg.title));
    return box;
  }

  function notice(root, text) {
    var box = shell(root);
    box.appendChild(el("p", { "class": "aemarket-form__description", role: "status" }, text));
    root.textContent = "";
    root.appendChild(box);
  }

  function render(root) {
    if (!allowedHere()) {
      if (window.console && console.error) {
        console.error("aemarket: the form \"" + cfg.slug + "\" is not set up for " + location.origin + ", so it is not shown and nothing can be submitted from here. " +
          "To embed it on this site, add " + location.origin + " to the form's allowed sites in aemarket (Forms → " + cfg.slug + " → Settings → Allowed sites) and publish.");
      }
      notice(root, cfg.words.notSetUp);
      return;
    }
    if (cfg.closed) { notice(root, cfg.closed_text); return; }
    var n = ++counter;
    var prefix = "aemarket-" + cfg.slug + "-" + n + "-";
    var box = shell(root);
    if (cfg.description) box.appendChild(el("p", { "class": "aemarket-form__description" }, cfg.description));
    var form = el("form", { "class": "aemarket-form__form", novalidate: true });
    var formError = el("p", { "class": "aemarket-form__error", role: "alert", id: prefix + "_form-error", tabindex: "-1" });
    form.appendChild(formError);
    var errors = {};
    var fieldsBox = {};

    cfg.fields.forEach(function (f) {
      var id = prefix + f.key;
      if (f.type === "hidden") {
        form.appendChild(el("input", { type: "hidden", name: f.key, value: f.default || "" }));
        return;
      }
      var wrap, err = el("p", { "class": "aemarket-form__error", id: id + "-error" });
      var help = f.help ? el("span", { "class": "aemarket-form__help", id: id + "-help" }, f.help) : null;
      var described = (help ? id + "-help " : "") + id + "-error";
      if (f.type === "speakers") {
        wrap = el("fieldset", { "class": "aemarket-form__field", "aria-describedby": described });
        var lg = el("legend", { "class": "aemarket-form__label" });
        lg.appendChild(labelText(f));
        wrap.appendChild(lg);
        if (help) wrap.appendChild(help);
        for (var si = 0; si < cfg.max_speakers; si++) {
          var sp = el("fieldset", { "class": "aemarket-form__speaker", "data-speaker": String(si) });
          sp.appendChild(el("legend", {}, cfg.words.speaker.replace("%d", String(si + 1))));
          [["name", "text", cfg.words.name], ["email", "email", cfg.words.email], ["bio", "", cfg.words.bio]].forEach(function (p) {
            var sid = id + "-" + si + "-" + p[0];
            sp.appendChild(el("label", { "class": "aemarket-form__label", "for": sid }, p[2]));
            sp.appendChild(p[0] === "bio" ? el("textarea", { "class": "aemarket-form__input", id: sid, name: f.key + "." + si + ".bio" })
              : el("input", { "class": "aemarket-form__input", type: p[1], id: sid, name: f.key + "." + si + "." + p[0], autocomplete: "off" }));
          });
          wrap.appendChild(sp);
        }
      } else if (f.type === "checkbox" || f.type === "consent") {
        wrap = el("div", { "class": "aemarket-form__field" });
        var lab = el("label", { "class": "aemarket-form__check", "for": id });
        lab.appendChild(el("input", { type: "checkbox", id: id, name: f.key, value: "true", required: f.required, "aria-required": f.required ? "true" : null, "aria-describedby": described }));
        lab.appendChild(el("span", {}, f.label));
        wrap.appendChild(lab);
        if (help) wrap.appendChild(help);
      } else if (f.type === "multiselect") {
        wrap = el("fieldset", { "class": "aemarket-form__field", "aria-describedby": described });
        var legend = el("legend", { "class": "aemarket-form__label" });
        legend.appendChild(labelText(f));
        wrap.appendChild(legend);
        if (help) wrap.appendChild(help);
        (f.options || []).forEach(function (o, i) {
          var l = el("label", { "class": "aemarket-form__check", "for": id + "-" + i });
          l.appendChild(el("input", { type: "checkbox", id: id + "-" + i, name: f.key, value: o.value }));
          l.appendChild(el("span", {}, o.label || o.value));
          wrap.appendChild(l);
        });
      } else {
        wrap = el("div", { "class": "aemarket-form__field" });
        var label = el("label", { "class": "aemarket-form__label", "for": id });
        label.appendChild(labelText(f));
        wrap.appendChild(label);
        if (help) wrap.appendChild(help);
        var common = { "class": "aemarket-form__input", id: id, name: f.key, required: f.required, "aria-required": f.required ? "true" : null, "aria-describedby": described };
        var input;
        if (f.type === "textarea") {
          input = el("textarea", common);
          if (f.placeholder) input.setAttribute("placeholder", f.placeholder);
        } else if (f.type === "select") {
          input = el("select", common);
          input.appendChild(el("option", { value: "" }, f.placeholder || ""));
          (f.options || []).forEach(function (o) { input.appendChild(el("option", { value: o.value }, o.label || o.value)); });
        } else {
          common.type = f.input_type || "text";
          common.inputmode = f.input_mode;
          common.autocomplete = f.autocomplete;
          common.placeholder = f.placeholder;
          if (common.type === "number") common.step = "any";
          if (f.type === "percent") { common.min = "0"; common.max = "100"; }
          input = el("input", common);
        }
        wrap.appendChild(input);
      }
      wrap.appendChild(err);
      errors[f.key] = err;
      fieldsBox[f.key] = wrap;
      form.appendChild(wrap);
    });

    var widget = null;
    var hp = el("div", { "class": "aemarket-form__hp", "aria-hidden": "true" });
    hp.appendChild(el("input", { type: "text", name: cfg.honeypot, tabindex: "-1", autocomplete: "off", "aria-hidden": "true", "aria-label": cfg.words.honeypot }));
    form.appendChild(hp);
    if (cfg.site_key) {
      addTurnstile();
      widget = el("div", { "class": "cf-turnstile", "data-sitekey": cfg.site_key, "data-language": cfg.lang });
      form.appendChild(widget);
    }
    var button = el("button", { "class": "aemarket-form__submit", type: "submit" }, cfg.submit);
    form.appendChild(button);
    if (cfg.privacy_url) {
      var pp = el("p", { "class": "aemarket-form__privacy" });
      pp.appendChild(el("a", { href: cfg.privacy_url, target: "_blank", rel: "noopener" }, cfg.words.privacy));
      form.appendChild(pp);
    }
    box.appendChild(form);
    root.textContent = "";
    root.appendChild(box);
    if (widget && window.turnstile) { try { window.turnstile.render(widget); } catch (e) {} }

    function clearErrors() {
      formError.textContent = "";
      for (var k in errors) {
        errors[k].textContent = "";
        fieldsBox[k].removeAttribute("data-invalid");
        var inp = fieldsBox[k].querySelector("input,select,textarea");
        if (inp) inp.removeAttribute("aria-invalid");
      }
    }

    function showErrors(errs) {
      var first = null;
      for (var k in errs) { if (!errors[k]) formError.textContent = errs[k]; }
      // In the order of the form, so the focus lands on the first problem.
      cfg.fields.forEach(function (f) {
        var k = f.key;
        if (!errs[k] || !errors[k]) return;
        errors[k].textContent = errs[k];
        fieldsBox[k].setAttribute("data-invalid", "");
        var inp = fieldsBox[k].querySelector("input,select,textarea");
        if (inp) { inp.setAttribute("aria-invalid", "true"); if (!first) first = inp; }
      });
      if (first) first.focus(); else if (formError.textContent) formError.focus();
    }

    function collect() {
      var data = {};
      cfg.fields.forEach(function (f) {
        var inputs = form.querySelectorAll("[name=\"" + f.key + "\"]");
        if (f.type === "speakers") {
          data[f.key] = [];
          for (var si = 0; si < cfg.max_speakers; si++) {
            var g = function (p) { var i = form.querySelector("[name=\"" + f.key + "." + si + "." + p + "\"]"); return i ? i.value : ""; };
            var c = { name: g("name"), email: g("email"), bio: g("bio") };
            if (c.name || c.email || c.bio) data[f.key].push(c);
          }
        } else if (f.type === "multiselect") {
          data[f.key] = [];
          inputs.forEach(function (i) { if (i.checked) data[f.key].push(i.value); });
        } else if (f.type === "checkbox" || f.type === "consent") {
          data[f.key] = inputs.length ? inputs[0].checked : false;
        } else if (inputs.length) {
          data[f.key] = inputs[0].value;
        }
      });
      data[cfg.honeypot] = form.querySelector("[name=\"" + cfg.honeypot + "\"]").value;
      data[cfg.token_field] = token;
      var ts = form.querySelector("[name=\"cf-turnstile-response\"]");
      if (ts) data["cf-turnstile-response"] = ts.value;
      var q = new URLSearchParams(location.search);
      ["source", "medium", "campaign", "content", "term"].forEach(function (k) {
        var v = q.get("utm_" + k);
        if (v) data["_utm_" + k] = v;
      });
      data._page = location.href;
      data._referrer = document.referrer || "";
      return data;
    }

    form.addEventListener("submit", function (ev) {
      ev.preventDefault();
      clearErrors();
      button.disabled = true;
      button.textContent = cfg.words.sending;
      fetch(endpoint, {
        method: "POST",
        mode: "cors",
        credentials: "omit",
        headers: { "Content-Type": "application/json", "Accept": "application/json" },
        body: JSON.stringify(collect())
      }).then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (body) { return { status: r.status, body: body }; });
      }).then(function (res) {
        var b = res.body || {};
        if (b.token) token = b.token;
        if (res.status === 200 && b.ok) {
          if (b.redirect_url) { location.href = b.redirect_url; return; }
          var thanks = el("div", { role: "status", tabindex: "-1" });
          thanks.appendChild(el("p", { "class": "aemarket-form__thanks" }, b.thank_you || cfg.words.thanks));
          if (b.download && b.download.files && b.download.files.length) {
            thanks.appendChild(el("p", { "class": "aemarket-form__description" }, (b.download_label || "") + ": " + b.download.title));
            var dl = el("ul", { "class": "aemarket-form__downloads" });
            b.download.files.forEach(function (x) {
              if (!/^https?:\/\//i.test(x.url)) return;
              var li = el("li");
              li.appendChild(el("a", { "class": "aemarket-form__download", href: x.url, target: "_blank", rel: "noopener", download: true }, x.label));
              dl.appendChild(li);
            });
            thanks.appendChild(dl);
          }
          if (b.edit_url) {
            thanks.appendChild(el("p", { "class": "aemarket-form__description" }, b.edit_text || ""));
            var ep = el("p", { "class": "aemarket-form__edit" });
            ep.appendChild(el("a", { href: b.edit_url, rel: "nofollow" }, b.edit_url));
            thanks.appendChild(ep);
          }
          box.replaceChild(thanks, form);
          thanks.focus();
          return;
        }
        if (b.errors) showErrors(b.errors); else formError.textContent = cfg.words.failed;
        if (window.turnstile && cfg.site_key) { try { window.turnstile.reset(); } catch (e) {} }
      }).catch(function () {
        formError.textContent = cfg.words.failed;
      }).then(function () {
        button.disabled = false;
        button.textContent = cfg.submit;
      });
    });
  }

  function mount() {
    addStyle();
    var roots = document.querySelectorAll("[data-aemarket-form]");
    for (var i = 0; i < roots.length; i++) {
      var r = roots[i];
      if (r.getAttribute("data-aemarket-form") === cfg.slug && !r.hasAttribute("data-aemarket-mounted")) {
        r.setAttribute("data-aemarket-mounted", "");
        render(r);
      }
    }
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", mount); else mount();
}`
