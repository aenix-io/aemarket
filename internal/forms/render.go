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
	"en": {"submit": "Send", "sending": "Sending…", "thanks": "Thank you. We will be in touch soon.", "unavailable": "This form is not available.", "optional": "optional",
		"honeypot": "Leave this field empty"},
	"ru": {"submit": "Отправить", "sending": "Отправляем…", "thanks": "Спасибо. Мы скоро свяжемся с вами.", "unavailable": "Эта форма недоступна.", "optional": "необязательно",
		"honeypot": "Оставьте это поле пустым"},
	"de": {"submit": "Senden", "sending": "Wird gesendet…", "thanks": "Vielen Dank. Wir melden uns in Kürze.", "unavailable": "Dieses Formular ist nicht verfügbar.", "optional": "optional",
		"honeypot": "Lassen Sie dieses Feld leer"},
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
	return word(f.Language, "thanks")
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
@media (max-width:480px){.aemarket-form-page{padding:0}.aemarket-form-page .aemarket-form{padding:24px 16px;border-radius:0;box-shadow:none}}`

// pageField is one question as the page template renders it.
type pageField struct {
	sales.FormField
	ID       string
	Value    string
	Values   map[string]bool
	Checked  bool
	Error    string
	Optional string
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
	FormError string
	Submit    string
	Hidden    map[string]string // the guard's and the visit's fields
	Honeypot  string
	// HoneypotLabel names the trap field for screen readers that expose it.
	HoneypotLabel string
	SiteKey       string
	ThankYou      string
	Message       string // a page with a message only (unavailable)
	CSS           template.CSS
}

var pageTmpl = template.Must(template.New("page").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="robots" content="noindex">
<title>{{if .Form.Title}}{{.Form.Title}}{{else}}{{.Message}}{{end}}</title>
<link rel="preload" href="/fonts/Lato-Regular.woff2" as="font" type="font/woff2" crossorigin>
<style>{{.CSS}}</style>
{{- if .SiteKey}}
<script src="https://challenges.cloudflare.com/turnstile/v0/api.js" async defer></script>
{{- end}}
</head>
<body>
<main class="aemarket-form-page">
<div class="aemarket-form">
{{- if .Message}}
<h1 class="aemarket-form__title">{{.Message}}</h1>
{{- else if .ThankYou}}
<h1 class="aemarket-form__title">{{.Form.Title}}</h1>
<p class="aemarket-form__thanks" role="status">{{.ThankYou}}</p>
{{- else}}
<h1 class="aemarket-form__title">{{.Form.Title}}</h1>
{{- if .Form.Description}}
<p class="aemarket-form__description">{{.Form.Description}}</p>
{{- end}}
<form class="aemarket-form__form" method="post" action="{{.Action}}" accept-charset="utf-8" novalidate>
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
</form>
{{- end}}
</div>
</main>
</body>
</html>
`))

// renderPage writes the form's own page: with the visitor's values and the
// errors of a failed submission when there are any.
func renderPage(f sales.Form, values map[string][]string, errs sales.FieldErrors, hidden map[string]string, siteKey string) ([]byte, error) {
	d := pageData{Form: f, Lang: lang(f), Action: "/f/" + f.Slug, Submit: submitLabel(f), Hidden: hidden,
		Honeypot: HoneypotField, HoneypotLabel: word(f.Language, "honeypot"), SiteKey: siteKey, CSS: template.CSS(fontCSS + FormCSS + "\n" + pageCSS)}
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
		d.Fields = append(d.Fields, pf)
	}
	return execPage(d)
}

// renderThanks writes the thank-you page of a form.
func renderThanks(f sales.Form) ([]byte, error) {
	return execPage(pageData{Form: f, Lang: lang(f), ThankYou: thankYou(f), CSS: template.CSS(fontCSS + FormCSS + "\n" + pageCSS)})
}

// renderMessage writes a page with a message only.
func renderMessage(language, msg string) ([]byte, error) {
	if language == "" {
		language = "en"
	}
	return execPage(pageData{Lang: language, Message: msg, CSS: template.CSS(fontCSS + FormCSS + "\n" + pageCSS)})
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
}

// renderScript writes the embed script of a form with a fresh token.
func renderScript(f sales.Form, token, siteKey string) ([]byte, error) {
	c := scriptConfig{Slug: f.Slug, Title: f.Title, Description: f.Description, Lang: lang(f), Submit: submitLabel(f),
		Token: token, TokenField: TokenField, Honeypot: HoneypotField, SiteKey: siteKey, CSS: FormCSS,
		Words: map[string]string{
			"sending":  word(f.Language, "sending"),
			"thanks":   thankYou(f),
			"optional": word(f.Language, "optional"),
			"failed":   sales.FormMessage(f.Language, sales.MsgFailed),
			"honeypot": word(f.Language, "honeypot"),
		}}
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

  function render(root) {
    var n = ++counter;
    var prefix = "aemarket-" + cfg.slug + "-" + n + "-";
    var box = el("div", { "class": "aemarket-form", lang: cfg.lang });
    box.appendChild(el("h2", { "class": "aemarket-form__title" }, cfg.title));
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
      if (f.type === "checkbox" || f.type === "consent") {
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
        if (f.type === "multiselect") {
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
          var thanks = el("p", { "class": "aemarket-form__thanks", role: "status", tabindex: "-1" }, b.thank_you || cfg.words.thanks);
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
