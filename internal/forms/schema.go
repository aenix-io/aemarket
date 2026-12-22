package forms

import (
	"net/http"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/problem"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// schemaField is one question as a site that renders the form itself
// receives it: what the embed script gets, plus whether the field is
// optional by the form's rules.
type schemaField struct {
	Key          string         `json:"key"`
	Type         string         `json:"type"`
	Label        string         `json:"label,omitempty"`
	Required     bool           `json:"required"`
	Options      []sales.Option `json:"options,omitempty"`
	Placeholder  string         `json:"placeholder,omitempty"`
	Help         string         `json:"help,omitempty"`
	Default      string         `json:"default,omitempty"`
	InputType    string         `json:"input_type,omitempty"`
	InputMode    string         `json:"input_mode,omitempty"`
	Autocomplete string         `json:"autocomplete,omitempty"`
	// MaxItems is how many co-speakers a speakers field takes.
	MaxItems int `json:"max_items,omitempty"`
}

// schemaTurnstile says whether a submission needs a Cloudflare Turnstile
// response and with which site key the widget is rendered.
type schemaTurnstile struct {
	Required      bool   `json:"required"`
	SiteKey       string `json:"site_key,omitempty"`
	ResponseField string `json:"response_field,omitempty"`
}

// schemaDownload names what a lead-magnet form hands out; the file links
// come only with the answer to a submission.
type schemaDownload struct {
	Title string `json:"title"`
}

// formSchema is the answer of GET /f/{slug}.json: everything a site needs
// to render the form itself and post it here. It holds only what the
// form's own page shows; who is notified, the reviewers, the target and
// the mails stay on the server.
type formSchema struct {
	OK          bool          `json:"ok"`
	Slug        string        `json:"slug"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Language    string        `json:"language"`
	Fields      []schemaField `json:"fields"`
	SubmitLabel string        `json:"submit_label"`
	ThankYou    string        `json:"thank_you"`
	RedirectURL string        `json:"redirect_url,omitempty"`
	PrivacyURL  string        `json:"privacy_url,omitempty"`
	// Endpoint is where the answers go (POST, JSON or form-encoded).
	Endpoint string `json:"endpoint"`
	// Deadline (RFC 3339) closes the form; until it every submission gets
	// a private edit link (Editable).
	Deadline     string `json:"deadline,omitempty"`
	DeadlineText string `json:"deadline_text,omitempty"`
	Editable     bool   `json:"editable"`
	// Closed: past the deadline the site shows ClosedMessage instead of
	// the form; there is no token then.
	Closed        bool            `json:"closed"`
	ClosedMessage string          `json:"closed_message,omitempty"`
	Download      *schemaDownload `json:"download,omitempty"`
	// Token is the signed render token, sent back as TokenField. It is
	// issued like the token of the page and the embed script: it counts
	// the minimum fill time from now and sends at most MaxUses
	// submissions, so a site fetches it for each visitor, not at build
	// time.
	Token         string          `json:"token,omitempty"`
	TokenField    string          `json:"token_field"`
	HoneypotField string          `json:"honeypot_field"`
	Turnstile     schemaTurnstile `json:"turnstile"`
	// Words are the form's interface texts in its language, for a site
	// that wants the same wording as our own page.
	Words map[string]string `json:"words"`
}

// schema answers GET /f/{slug}.json, with CORS for the form's allowed
// origins like the submission.
func (h *Handler) schema(w http.ResponseWriter, r *http.Request, slug string) {
	w.Header().Add("Vary", "Origin")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	f, ok := h.activeForm(slug)
	if !ok {
		h.notFoundJSON(w, r, slug)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "null" {
		if !h.corsAllowed(r, f, origin) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "origin not allowed"})
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	writeJSON(w, http.StatusOK, h.schemaOf(r, f, h.c.Now()))
}

// schemaOf describes a form for a site that renders it.
func (h *Handler) schemaOf(r *http.Request, f sales.Form, now time.Time) formSchema {
	s := formSchema{OK: true, Slug: f.Slug, Title: f.Title, Description: f.Description, Language: lang(f),
		SubmitLabel: submitLabel(f), ThankYou: thankYou(f), RedirectURL: f.RedirectURL, PrivacyURL: f.PrivacyURL,
		Endpoint: h.origin(r) + "/f/" + f.Slug, TokenField: TokenField, HoneypotField: HoneypotField,
		Fields: []schemaField{},
		Words: map[string]string{
			"optional": word(f.Language, "optional"),
			"sending":  word(f.Language, "sending"),
			"failed":   sales.FormMessage(f.Language, sales.MsgFailed),
			"speaker":  word(f.Language, "speaker"),
			"name":     word(f.Language, "name"),
			"email":    word(f.Language, "email"),
			"bio":      word(f.Language, "bio"),
			"privacy":  word(f.Language, "privacy"),
			"download": word(f.Language, "download"),
			"honeypot": word(f.Language, "honeypot"),
		}}
	if t, ok := sales.FormDeadline(f); ok {
		s.Deadline, s.DeadlineText = t.UTC().Format(time.RFC3339), sales.DeadlineText(t, f.Language)
		s.Editable = sales.FormEditable(f, now)
	}
	if f.Download != nil && len(f.Download.Files) > 0 {
		s.Download = &schemaDownload{Title: f.Download.Title}
	}
	if key := h.siteKey(); key != "" {
		s.Turnstile = schemaTurnstile{Required: true, SiteKey: key, ResponseField: TurnstileField}
	}
	for _, ff := range f.Fields {
		pf := pageField{FormField: ff}
		sf := schemaField{Key: ff.Key, Type: string(ff.Type), Label: ff.Label, Required: ff.Required, Options: ff.Options,
			Placeholder: ff.Placeholder, Help: ff.Help, Default: ff.Default,
			InputType: pf.InputType(), InputMode: pf.InputMode(), Autocomplete: pf.Autocomplete()}
		switch ff.Type {
		case sales.FieldSpeakers:
			sf.MaxItems = sales.MaxCoSpeakers
			sf.InputType = ""
		case sales.FieldSelect, sales.FieldMultiselect, sales.FieldTextarea, sales.FieldCheckbox, sales.FieldConsent:
			// Not an <input type=…>: the type itself says how to render it.
			sf.InputType = ""
		}
		s.Fields = append(s.Fields, sf)
	}
	if sales.FormClosed(f, now) {
		s.Closed, s.ClosedMessage = true, sales.ClosedMessage(f)
		return s
	}
	s.Token = h.c.Guard.Token(f.Slug, now)
	return s
}

// notFoundJSON answers a schema request for a form that is switched off
// or unknown: a problem (RFC 7807, code formNotFound) with the same message as the page,
// readable from any site because it tells nothing a GET of the page would
// not.
func (h *Handler) notFoundJSON(w http.ResponseWriter, r *http.Request, slug string) {
	var f sales.Form
	found := false
	if sales.ValidSlug(slug) {
		f, found = h.c.Backend.FormBySlug(slug)
	}
	language := unavailableLanguage(f, found, r.Header.Get("Accept-Language"))
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "no-store")
	problem.Write(w, http.StatusNotFound, "formNotFound", word(language, "unavailable"))
}
