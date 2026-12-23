package forms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/sales"
)

// SubmissionMeta is what a submission carries besides the answers.
type SubmissionMeta struct {
	At        time.Time
	UTM       sales.UTM
	Page      string // the page the form was on
	Referrer  string // the page before it
	IP        string
	UserAgent string
	Origin    string // the embedding site, when the form was embedded
	// Spam marks a submission the guard caught (a filled honeypot, a form
	// sent sooner than a person can fill it in); SpamReason says which.
	// The visitor sees a success; the service stores it with status spam
	// and creates nothing from it.
	Spam       bool
	SpamReason string
	// Signals are the guard's doubts about the submission (sales.SignalTooFast,
	// sales.SignalHoneypot): the service adds the answers' own and scores
	// them (sales.ScreenVerdict) into spam, held for review, or normal.
	Signals []string
	// Note is a remark for whoever reviews the submission, such as a
	// captcha that could not be checked because Cloudflare was unreachable.
	Note string
}

// Backend is what the form endpoints need from the CRM service.
type Backend interface {
	// FormBySlug finds a form; inactive forms are returned too, the
	// handler answers 404 for them.
	FormBySlug(slug string) (sales.Form, bool)
	// Submit stores a submission whose answers passed
	// sales.NormalizeSubmission (for spam: whatever passed) and, unless
	// it is spam, applies sales.PlanSubmission. It returns the stored
	// submission. A sales.FieldErrors error is shown to the visitor as
	// field errors (422); any other error is a failure (500).
	Submit(ctx context.Context, form sales.Form, answers map[string]any, meta SubmissionMeta) (sales.Submission, error)
	// EditableSubmission finds the submission a private edit link's
	// token opens, while the form takes edits (its deadline ahead).
	EditableSubmission(form sales.Form, token string) (sales.Submission, bool)
	// EditSubmission replaces the answers of that submission.
	EditSubmission(ctx context.Context, form sales.Form, token string, answers map[string]any) (sales.Submission, error)
}

// Config sets up the form endpoints.
type Config struct {
	Backend Backend
	// Guard signs and checks the render token; required.
	Guard *Guard
	// Limiter limits submissions per IP; NewRateLimiter() when nil.
	Limiter *RateLimiter
	// FormLimiter limits submissions per form, whatever their address, so
	// a script spread over many addresses still cannot fill the CRM;
	// NewRateLimiter(DefaultFormRates...) when nil.
	FormLimiter *RateLimiter
	// Turnstile, when set, puts the Cloudflare widget into the forms and
	// verifies its response on submission.
	Turnstile *Turnstile
	// TrustedProxies are the networks of our own proxies (the ingress).
	// Only a request whose direct peer is in them has its X-Forwarded-For,
	// X-Forwarded-Proto and X-Forwarded-Host read: the visitor is the
	// rightmost X-Forwarded-For hop that is not one of our proxies.
	// Empty trusts no header and takes the peer's address.
	TrustedProxies []netip.Prefix
	// Now is the clock; time.Now when nil.
	Now func() time.Time
	// Logger logs failures; slog.Default() when nil.
	Logger *slog.Logger
}

// Handler serves the public form endpoints:
//
//	GET     /f/{slug}     the form as a page of its own
//	GET     /f/{slug}.js  the embed script
//	GET     /f/{slug}.json  the form's description and a fresh token, for a
//	                        site that renders the form itself
//	POST    /f/{slug}     a submission, JSON or form-encoded
//	OPTIONS /f/{slug}     the CORS preflight of an embedded form
//	GET     /f/{slug}/edit/{token}  a speaker's private edit page
//	POST    /f/{slug}/edit/{token}  the edited answers
type Handler struct {
	c   Config
	mux *http.ServeMux
}

// maxBody is the largest submission body accepted.
const maxBody = 256 << 10

// NewHandler makes the form endpoints.
func NewHandler(c Config) *Handler {
	if c.Guard == nil {
		panic("forms: a Guard is required")
	}
	if c.Limiter == nil {
		c.Limiter = NewRateLimiter()
	}
	if c.FormLimiter == nil {
		c.FormLimiter = NewRateLimiter(DefaultFormRates...)
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Logger == nil {
		c.Logger = slog.Default()
	}
	h := &Handler{c: c, mux: http.NewServeMux()}
	h.Register(h.mux)
	return h
}

// Router takes routes: an *http.ServeMux, or one that also lists them.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Register adds the routes to a mux.
func (h *Handler) Register(mux Router) {
	mux.HandleFunc("GET /f/{name}", h.get)
	mux.HandleFunc("POST /f/{slug}", h.post)
	mux.HandleFunc("OPTIONS /f/{slug}", h.preflight)
	mux.HandleFunc("GET /f/{slug}/edit/{token}", h.getEdit)
	mux.HandleFunc("POST /f/{slug}/edit/{token}", h.postEdit)
}

// ServeHTTP serves the routes on their own.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.mux.ServeHTTP(w, r) }

func (h *Handler) siteKey() string {
	if h.c.Turnstile == nil {
		return ""
	}
	return h.c.Turnstile.SiteKey
}

// activeForm finds an active form.
func (h *Handler) activeForm(slug string) (sales.Form, bool) {
	if !sales.ValidSlug(slug) {
		return sales.Form{}, false
	}
	f, ok := h.c.Backend.FormBySlug(slug)
	if !ok || !f.Active || f.Slug != slug {
		return sales.Form{}, false
	}
	return f, true
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if slug, ok := strings.CutSuffix(name, ".js"); ok {
		h.script(w, r, slug)
		return
	}
	if slug, ok := strings.CutSuffix(name, ".json"); ok {
		h.schema(w, r, slug)
		return
	}
	f, ok := h.activeForm(name)
	if !ok {
		h.notFoundPage(w, r, name)
		return
	}
	if sales.FormClosed(f, h.c.Now()) {
		h.closedPage(w, r, f, http.StatusOK)
		return
	}
	q := r.URL.Query()
	hidden := map[string]string{TokenField: h.c.Guard.Token(f.Slug, h.c.Now())}
	for _, k := range utmKeys {
		if v := q.Get("utm_" + k); v != "" {
			hidden["_utm_"+k] = v
		}
	}
	if ref := r.Referer(); ref != "" {
		hidden["_referrer"] = ref
	}
	viewOf(q.Get).hidden(hidden)
	// Answers can be prefilled from the query, such as ?email=…
	values := map[string][]string{}
	for _, ff := range f.Fields {
		if vs, ok := q[ff.Key]; ok {
			values[ff.Key] = vs
		}
	}
	page, err := renderPage(f, values, nil, hidden, h.siteKey())
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	frameFor(w, f)
	writeHTML(w, http.StatusOK, page)
}

// frameFor lets only the form's own server and its allowed sites frame its
// pages (the ?embed=1 page in a site's iframe).
func frameFor(w http.ResponseWriter, f sales.Form) {
	anc := []string{"'self'"}
	for _, o := range f.AllowedOrigins {
		if sales.ValidOrigin(o) {
			anc = append(anc, o)
		}
	}
	w.Header().Set("Content-Security-Policy", "frame-ancestors "+strings.Join(anc, " "))
}

func (h *Handler) script(w http.ResponseWriter, r *http.Request, slug string) {
	f, ok := h.activeForm(slug)
	if !ok {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, "/* aemarket: no such form */\n")
		return
	}
	js, err := renderScript(f, h.c.Guard.Token(f.Slug, h.c.Now()), h.siteKey(), h.origin(r), sales.FormClosed(f, h.c.Now()))
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	// The script carries a token signed with the render time.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// renderScript escapes what it embeds (the config is JSON-encoded).
	_, _ = bytes.NewReader(js).WriteTo(w)
}

// notFoundPage answers for a form that is switched off or unknown: in the
// form's language when it exists, else in the visitor's.
func (h *Handler) notFoundPage(w http.ResponseWriter, r *http.Request, slug string) {
	var f sales.Form
	found := false
	if sales.ValidSlug(slug) {
		f, found = h.c.Backend.FormBySlug(slug)
	}
	language := unavailableLanguage(f, found, r.Header.Get("Accept-Language"))
	page, err := renderMessage(language, word(language, "unavailable"))
	if err != nil {
		http.NotFound(w, nil)
		return
	}
	writeHTML(w, http.StatusNotFound, page)
}

// closedPage answers for a form past its deadline.
func (h *Handler) closedPage(w http.ResponseWriter, r *http.Request, f sales.Form, status int) {
	msg := sales.ClosedMessage(f)
	if r.Method == http.MethodPost && wantsJSON(r) {
		writeJSON(w, status, map[string]any{"ok": false, "closed": true, "errors": sales.FieldErrors{sales.FormErrorKey: msg}})
		return
	}
	page, err := renderClosed(f, msg)
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	writeHTML(w, status, page)
}

func writeHTML(w http.ResponseWriter, status int, page []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if w.Header().Get("Content-Security-Policy") == "" {
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
	}
	if w.Header().Get("Referrer-Policy") == "" {
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	}
	w.WriteHeader(status)
	// The page is html/template output: what a visitor sent is escaped.
	_, _ = bytes.NewReader(page).WriteTo(w)
}

// origin is the request's own origin, as the visitor's browser sees it.
func (h *Handler) origin(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if h.trusted(peerAddr(r)) {
		if p := r.Header.Get("X-Forwarded-Proto"); p == "https" || p == "http" {
			scheme = p
		}
		if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
			host = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
	}
	return scheme + "://" + host
}

// corsAllowed reports whether a cross-site request from origin may reach
// the form: same origin, or one of the form's allowed origins.
func (h *Handler) corsAllowed(r *http.Request, f sales.Form, origin string) bool {
	if strings.EqualFold(origin, h.origin(r)) {
		return true
	}
	for _, o := range f.AllowedOrigins {
		if strings.EqualFold(o, origin) {
			return true
		}
	}
	return false
}

func (h *Handler) preflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Origin")
	f, ok := h.activeForm(r.PathValue("slug"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	origin := r.Header.Get("Origin")
	if origin == "" || !h.corsAllowed(r, f, origin) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Accept")
	w.Header().Set("Access-Control-Max-Age", "600")
	w.WriteHeader(http.StatusNoContent)
}

// wantsJSON reports a caller that reads JSON: the embed script, an API
// client. A browser posting the form's own page gets HTML.
func wantsJSON(r *http.Request) bool {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return ct == "application/json" || strings.Contains(r.Header.Get("Accept"), "application/json")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

var utmKeys = []string{"source", "medium", "campaign", "content", "term"}

// The meta fields a submission body carries besides the answers.
const (
	fieldPage     = "_page"
	fieldReferrer = "_referrer"
)

// readBody reads a JSON object or a form-encoded body into raw answers:
// JSON values as decoded, form values as string lists.
func readBody(r *http.Request) (map[string]any, error) {
	ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch ct {
	case "application/json":
		var raw map[string]any
		dec := json.NewDecoder(r.Body)
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		if raw == nil {
			raw = map[string]any{}
		}
		return raw, nil
	case "multipart/form-data":
		mr, err := r.MultipartReader()
		if err != nil {
			return nil, err
		}
		form, err := mr.ReadForm(maxBody)
		if err != nil {
			return nil, err
		}
		defer func() { _ = form.RemoveAll() }()
		raw := map[string]any{}
		for k, v := range form.Value {
			raw[k] = v
		}
		return raw, nil
	case "application/x-www-form-urlencoded", "":
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		raw := map[string]any{}
		for k, v := range r.PostForm {
			raw[k] = v
		}
		return raw, nil
	}
	return nil, errors.New("unsupported content type " + ct)
}

// str reads a single string from a raw value.
func str(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case []string:
		if len(x) > 0 {
			return strings.TrimSpace(x[0])
		}
	case []any:
		if len(x) > 0 {
			return str(x[0])
		}
	case bool:
		if x {
			return "true"
		}
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

// peerAddr is the address of the request's direct peer.
func peerAddr(r *http.Request) netip.Addr {
	if ap, err := netip.ParseAddrPort(r.RemoteAddr); err == nil {
		return ap.Addr().Unmap()
	}
	a, _ := netip.ParseAddr(r.RemoteAddr)
	return a.Unmap()
}

// trusted reports an address in one of our proxies' networks.
func (h *Handler) trusted(a netip.Addr) bool {
	if !a.IsValid() {
		return false
	}
	for _, p := range h.c.TrustedProxies {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// ClientIP is the visitor's address by the same rule as the forms' (see
// clientIP), for the other public pages that record it, such as the
// double opt-in confirmation.
func ClientIP(r *http.Request, proxies []netip.Prefix) string {
	return (&Handler{c: Config{TrustedProxies: proxies}}).clientIP(r)
}

// clientIP is the visitor's address. A peer that is not one of our
// proxies is the visitor, whatever headers it sends. Behind our proxies
// the X-Forwarded-For hops are read from the right, each appended by the
// proxy before it: the first hop that is not ours is the visitor. A hop
// that is not an address stops the walk at the proxy that appended it,
// and a chain of our proxies only gives the leftmost of them.
func (h *Handler) clientIP(r *http.Request) string {
	peer := peerAddr(r)
	if !peer.IsValid() {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	}
	if !h.trusted(peer) {
		return peer.String()
	}
	hops := []string{}
	for _, v := range r.Header.Values("X-Forwarded-For") {
		hops = append(hops, strings.Split(v, ",")...)
	}
	visitor := peer
	for i := len(hops) - 1; i >= 0; i-- {
		a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
		if err != nil {
			break
		}
		visitor = a.Unmap()
		if !h.trusted(visitor) {
			break
		}
	}
	return visitor.String()
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

func (h *Handler) post(w http.ResponseWriter, r *http.Request) {
	w.Header().Add("Vary", "Origin")
	asJSON := wantsJSON(r)
	f, ok := h.activeForm(r.PathValue("slug"))
	if !ok {
		if asJSON {
			writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "not found"})
		} else {
			h.notFoundPage(w, r, r.PathValue("slug"))
		}
		return
	}
	origin := r.Header.Get("Origin")
	if origin != "" && origin != "null" {
		if !h.corsAllowed(r, f, origin) {
			writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "origin not allowed"})
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", origin)
	}
	now := h.c.Now()
	if sales.FormClosed(f, now) {
		h.closedPage(w, r, f, http.StatusGone)
		return
	}
	ip := h.clientIP(r)
	if h.limited(w, f, ip, now, asJSON) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "cannot read the submission"})
		return
	}
	meta := h.submissionMeta(r, raw, origin, ip, now)
	if !h.screen(w, r, f, raw, &meta, asJSON) {
		return
	}

	answers, errs := sales.NormalizeSubmission(f, raw)
	if errs != nil && !meta.Spam {
		h.reject(w, r, f, raw, errs, asJSON)
		return
	}
	sub, err := h.c.Backend.Submit(r.Context(), f, answers, meta)
	if err != nil {
		var fe sales.FieldErrors
		if errors.As(err, &fe) && !meta.Spam {
			h.reject(w, r, f, raw, fe, asJSON)
			return
		}
		if !meta.Spam {
			h.fail(w, r, f, err)
			return
		}
		h.c.Logger.Warn("forms: storing spam failed", "form", f.Slug, "err", err)
	}
	editURL := ""
	if sub.EditToken != "" && !meta.Spam {
		editURL = h.origin(r) + "/f/" + f.Slug + "/edit/" + sub.EditToken
	}
	h.accepted(w, r, f, sub, meta, editURL, asJSON, viewFromFields(func(k string) string { return str(raw[k]) }))
}

// accepted answers a stored submission: JSON with the thank-you text (or
// the redirect) and the edit link, or the thank-you page.
func (h *Handler) accepted(w http.ResponseWriter, r *http.Request, f sales.Form, sub sales.Submission, meta SubmissionMeta, editURL string, asJSON bool, v pageView) {
	if asJSON {
		out := map[string]any{"ok": true}
		// A speaker who may edit sees the link instead of leaving for
		// the thank-you page.
		if f.RedirectURL != "" && editURL == "" {
			out["redirect_url"] = f.RedirectURL
		} else {
			out["thank_you"] = thankYou(f)
		}
		if sub.ID != "" && !meta.Spam {
			out["submission_id"] = sub.ID
		}
		if editURL != "" {
			out["edit_url"] = editURL
			out["edit_text"] = editText(f)
		}
		if f.Download != nil && len(f.Download.Files) > 0 {
			out["download"] = f.Download
			out["download_label"] = word(f.Language, "download")
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	frameFor(w, f)
	if f.RedirectURL != "" && editURL == "" {
		if v.Embed {
			// In a site's frame, the whole page goes to the thank-you
			// page, not the frame.
			page, err := renderRedirectTop(f, f.RedirectURL, v)
			if err != nil {
				h.fail(w, r, f, err)
				return
			}
			writeHTML(w, http.StatusOK, page)
			return
		}
		http.Redirect(w, r, f.RedirectURL, http.StatusSeeOther)
		return
	}
	page, err := renderThanks(f, editURL, v)
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	writeHTML(w, http.StatusOK, page)
}

// limited answers 429 when the visitor or the form sent too many
// submissions lately, and says so.
func (h *Handler) limited(w http.ResponseWriter, f sales.Form, ip string, now time.Time, asJSON bool) bool {
	ok, wait := h.c.Limiter.Allow(ip, now)
	if ok {
		ok, wait = h.c.FormLimiter.Allow(f.Slug, now)
	}
	if ok {
		return false
	}
	secs := int(wait.Seconds() + 0.999)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	if asJSON {
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "too many submissions, try again later"})
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "Too many submissions. Please try again later.\n")
	}
	return true
}

// submissionMeta is what the server knows of a submission besides its
// answers: when, from where, the page and the campaign tags.
func (h *Handler) submissionMeta(r *http.Request, raw map[string]any, origin, ip string, now time.Time) SubmissionMeta {
	meta := SubmissionMeta{At: now, IP: ip, UserAgent: clip(r.UserAgent(), 512), Page: clip(str(raw[fieldPage]), 2048),
		Referrer: clip(str(raw[fieldReferrer]), 2048)}
	if origin != "" && !strings.EqualFold(origin, h.origin(r)) {
		meta.Origin = origin
	}
	if meta.Page == "" {
		meta.Page = clip(r.Referer(), 2048)
	}
	meta.UTM = sales.UTM{Source: clip(str(raw["_utm_source"]), 200), Medium: clip(str(raw["_utm_medium"]), 200),
		Campaign: clip(str(raw["_utm_campaign"]), 200), Content: clip(str(raw["_utm_content"]), 200), Term: clip(str(raw["_utm_term"]), 200)}
	if meta.UTM.Empty() {
		meta.UTM = utmFromURL(meta.Page)
	}
	return meta
}

// screen runs the guard: it records the spam signals in meta, and answers
// (returning false) a submission with an expired token or a failed
// captcha.
func (h *Handler) screen(w http.ResponseWriter, r *http.Request, f sales.Form, raw map[string]any, meta *SubmissionMeta, asJSON bool) bool {
	formErr := func(msg string) sales.FieldErrors {
		return sales.FieldErrors{sales.FormErrorKey: sales.FormMessage(f.Language, msg)}
	}
	now := meta.At
	// The guard's signals: a filled honeypot is spam on its own; a form
	// sent sooner than a person fills it in (or a browser's autofill) is
	// held for review unless the honeypot agrees (sales.ScreenVerdict).
	if str(raw[HoneypotField]) != "" {
		meta.Signals = append(meta.Signals, sales.SignalHoneypot)
	}
	token := str(raw[TokenField])
	err := h.c.Guard.Check(f.Slug, token, now)
	if err == nil || errors.Is(err, ErrTooFast) {
		// One rendered form sends a few times at most (a visitor who
		// corrects an answer); more is a script replaying it.
		err = errors.Join(err, h.c.Guard.Use(token, now))
	}
	switch {
	case errors.Is(err, ErrTooFast) && !errors.Is(err, ErrUsedUp):
		meta.Signals = append(meta.Signals, sales.SignalTooFast)
	case err != nil:
		h.reject(w, r, f, raw, formErr(sales.MsgExpired), asJSON)
		return false
	}
	if sales.ScreenVerdict(meta.Signals) == sales.SubmissionSpam {
		meta.Spam, meta.SpamReason = true, strings.Join(meta.Signals, ", ")
	}
	if !meta.Spam && h.c.Turnstile != nil {
		switch err := h.c.Turnstile.Verify(r.Context(), str(raw[TurnstileField]), meta.IP); {
		case errors.Is(err, ErrCaptcha):
			h.reject(w, r, f, raw, formErr(sales.MsgCaptcha), asJSON)
			return false
		case err != nil:
			// Cloudflare is unreachable: a lost lead costs more than a
			// spam submission the other checks let through.
			h.c.Logger.Warn("forms: turnstile unavailable", "form", f.Slug, "err", err)
			meta.Note = "captcha not verified: " + err.Error()
		}
	}
	return true
}

// reject answers a submission with errors: 422 with the errors and a fresh
// token as JSON, or the page again with the visitor's values.
func (h *Handler) reject(w http.ResponseWriter, r *http.Request, f sales.Form, raw map[string]any, errs sales.FieldErrors, asJSON bool) {
	token := h.c.Guard.Token(f.Slug, h.c.Now())
	if asJSON {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"ok": false, "errors": errs, "token": token})
		return
	}
	values := map[string][]string{}
	for _, ff := range f.Fields {
		if vs := rawStrings(raw[ff.Key]); len(vs) > 0 {
			values[ff.Key] = vs
		}
	}
	hidden := map[string]string{TokenField: token}
	for k, v := range raw {
		if strings.HasPrefix(k, "_utm_") || k == fieldReferrer || k == fieldEmbed || k == fieldTheme || k == fieldNoTitle {
			if s := str(v); s != "" {
				hidden[k] = s
			}
		}
	}
	page, err := renderPage(f, values, errs, hidden, h.siteKey())
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	frameFor(w, f)
	writeHTML(w, http.StatusUnprocessableEntity, page)
}

func rawStrings(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		var out []string
		for _, e := range x {
			out = append(out, str(e))
		}
		return out
	case nil:
		return nil
	}
	if s := str(v); s != "" {
		return []string{s}
	}
	return nil
}

// fail answers an internal failure without its details.
func (h *Handler) fail(w http.ResponseWriter, r *http.Request, f sales.Form, err error) {
	h.c.Logger.Error("forms: failure", "form", f.Slug, "err", err)
	if wantsJSON(r) {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"ok": false,
			"errors": sales.FieldErrors{sales.FormErrorKey: sales.FormMessage(f.Language, sales.MsgFailed)}})
		return
	}
	page, perr := renderMessage(lang(f), sales.FormMessage(f.Language, sales.MsgFailed))
	if perr != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	writeHTML(w, http.StatusInternalServerError, page)
}

// utmFromURL reads the UTM parameters of a page address.
func utmFromURL(page string) sales.UTM {
	u, err := url.Parse(page)
	if err != nil {
		return sales.UTM{}
	}
	q := u.Query()
	return sales.UTM{Source: clip(q.Get("utm_source"), 200), Medium: clip(q.Get("utm_medium"), 200),
		Campaign: clip(q.Get("utm_campaign"), 200), Content: clip(q.Get("utm_content"), 200), Term: clip(q.Get("utm_term"), 200)}
}

// editTarget finds the form and the submission of an edit link.
func (h *Handler) editTarget(w http.ResponseWriter, r *http.Request) (sales.Form, sales.Submission, string, bool) {
	f, ok := h.activeForm(r.PathValue("slug"))
	if !ok {
		h.notFoundPage(w, r, r.PathValue("slug"))
		return f, sales.Submission{}, "", false
	}
	token := r.PathValue("token")
	if sales.FormClosed(f, h.c.Now()) {
		h.closedPage(w, r, f, http.StatusGone)
		return f, sales.Submission{}, "", false
	}
	sub, ok := h.c.Backend.EditableSubmission(f, token)
	if !ok {
		page, err := renderMessage(lang(f), word(f.Language, "editGone"))
		if err != nil {
			http.NotFound(w, r)
			return f, sub, "", false
		}
		writeHTML(w, http.StatusNotFound, page)
		return f, sub, "", false
	}
	return f, sub, token, true
}

// getEdit shows a speaker's submission with its answers, to change them.
func (h *Handler) getEdit(w http.ResponseWriter, r *http.Request) {
	f, sub, token, ok := h.editTarget(w, r)
	if !ok {
		return
	}
	page, err := renderEditPage(f, answerValues(f, sub.Answers), nil, h.c.Guard.Token(f.Slug, h.c.Now()), token)
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	writeHTML(w, http.StatusOK, page)
}

// postEdit saves the edited answers of a speaker's submission.
func (h *Handler) postEdit(w http.ResponseWriter, r *http.Request) {
	asJSON := wantsJSON(r)
	f, _, token, ok := h.editTarget(w, r)
	if !ok {
		return
	}
	if o := r.Header.Get("Origin"); o != "" && o != "null" && !strings.EqualFold(o, h.origin(r)) {
		writeJSON(w, http.StatusForbidden, map[string]any{"ok": false, "error": "origin not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": "cannot read the submission"})
		return
	}
	again := func(errs sales.FieldErrors) {
		if asJSON {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"ok": false, "errors": errs, "token": h.c.Guard.Token(f.Slug, h.c.Now())})
			return
		}
		values := map[string][]string{}
		for k, v := range raw {
			if vs := rawStrings(v); len(vs) > 0 {
				values[k] = vs
			}
		}
		page, err := renderEditPage(f, values, errs, h.c.Guard.Token(f.Slug, h.c.Now()), token)
		if err != nil {
			h.fail(w, r, f, err)
			return
		}
		writeHTML(w, http.StatusUnprocessableEntity, page)
	}
	// The render token proves the page was ours; an edit is not timed.
	if err := h.c.Guard.Check(f.Slug, str(raw[TokenField]), h.c.Now().Add(h.c.Guard.MinFill)); err != nil {
		again(sales.FieldErrors{sales.FormErrorKey: sales.FormMessage(f.Language, sales.MsgExpired)})
		return
	}
	answers, errs := sales.NormalizeSubmission(f, raw)
	if errs != nil {
		again(errs)
		return
	}
	if _, err := h.c.Backend.EditSubmission(r.Context(), f, token, answers); err != nil {
		h.fail(w, r, f, err)
		return
	}
	editURL := h.origin(r) + "/f/" + f.Slug + "/edit/" + token
	if asJSON {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "thank_you": word(f.Language, "saved"), "edit_url": editURL, "edit_text": editText(f)})
		return
	}
	page, err := renderSaved(f, editURL)
	if err != nil {
		h.fail(w, r, f, err)
		return
	}
	writeHTML(w, http.StatusOK, page)
}

// answerValues are stored answers as the page's form values.
func answerValues(f sales.Form, answers map[string]any) map[string][]string {
	values := map[string][]string{}
	for _, ff := range f.Fields {
		v, ok := answers[ff.Key]
		if !ok {
			continue
		}
		if ff.Type == sales.FieldSpeakers {
			for i, c := range sales.CoSpeakersOf(v) {
				p := ff.Key + "." + strconv.Itoa(i) + "."
				values[p+"name"], values[p+"email"], values[p+"bio"] = []string{c.Name}, []string{c.Email}, []string{c.Bio}
			}
			continue
		}
		switch x := v.(type) {
		case []string:
			values[ff.Key] = x
		case []any:
			for _, y := range x {
				values[ff.Key] = append(values[ff.Key], str(y))
			}
		case bool:
			if x {
				values[ff.Key] = []string{"true"}
			}
		case float64:
			values[ff.Key] = []string{strconv.FormatFloat(x, 'f', -1, 64)}
		case int:
			values[ff.Key] = []string{strconv.Itoa(x)}
		default:
			values[ff.Key] = []string{str(v)}
		}
	}
	return values
}
