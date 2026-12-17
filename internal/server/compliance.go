package server

import (
	"html/template"

	"net/http"
	"strings"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/service"
)

// The public routes of the mail compliance: the click redirect of tracked
// campaign links and the double opt-in confirmation page.

func (s *Server) registerCompliance(mux *http.ServeMux) {
	mux.HandleFunc("GET /c", s.click)
	mux.HandleFunc("GET /confirm", s.confirmPage)
	mux.HandleFunc("POST /confirm", s.confirm)
}

// click records a tracked link's click and redirects to its target; a
// token the server did not sign gets a 400 and no redirect.
func (s *Server) click(w http.ResponseWriter, r *http.Request) {
	target, err := s.svc.ClickRedirect(r.URL.Query().Get("t"))
	if err != nil {
		if _, ok := service.AsError(err); !ok {
			s.cfg.Logger.Warn("click", "err", err)
		}
		if target == "" {
			http.Error(w, "The link is broken or was not made by us.", http.StatusBadRequest)
			return
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// The target is an absolute URL taken from a token signed by us, so it
	// goes to Location as it is: http.Redirect would only add a body that no
	// client of a tracked link reads.
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusFound)
}

var confirmTmpl = template.Must(template.New("k").Parse(`<!DOCTYPE html>
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>body{font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#1d2433;background:#f4f6fa;margin:0}
main{max-width:480px;margin:12vh auto;background:#fff;border-radius:12px;padding:32px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 12px}p{margin:0 0 16px;color:#4a5468}
button{font:inherit;font-weight:600;color:#fff;background:#0971EB;border:0;border-radius:8px;padding:12px 20px;cursor:pointer}
@media (prefers-color-scheme:dark){body{background:#12151c;color:#e8ecf3}main{background:#1b2029}p{color:#b6bfcf}}</style></head>
<body><main><h1>{{.Heading}}</h1><p>{{.Body}}</p>
{{if .Button}}<form method="post"><button type="submit">{{.Button}}</button></form>{{end}}</main></body></html>`))

type confirmView struct {
	Lang, Title, Heading, Body, Button string
}

// renderConfirm writes the page in the form's language, else the link's,
// else the browser's.
func (s *Server) renderConfirm(w http.ResponseWriter, r *http.Request, status int, info service.ConsentInfo, failed bool) {
	lang := info.Language
	if lang == "" {
		lang = pageLanguage(r, "")
	}
	t := service.ConsentWordsOf(lang)
	co := info.Company
	if co == "" {
		co = t.Us
	}
	fill := strings.NewReplacer("%[1]s", co)
	v := confirmView{Lang: t.Lang}
	switch {
	case failed:
		v.Title, v.Heading, v.Body = t.ErrorHeading, t.ErrorHeading, t.ErrorBody
	case info.Done:
		v.Title, v.Heading, v.Body = t.DoneTitle+" — "+co, t.DoneHeading, fill.Replace(t.DoneBody)
	default:
		v.Title, v.Heading, v.Body, v.Button = t.Title+" — "+co, t.Heading, fill.Replace(t.Body), t.Button
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", t.Lang)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = confirmTmpl.Execute(w, v)
}

// confirmPage shows the button: opening the link changes nothing, because
// mail scanners open every link.
func (s *Server) confirmPage(w http.ResponseWriter, r *http.Request) {
	info, err := s.svc.ConsentLookup(r.URL.Query().Get("t"))
	if err != nil {
		s.renderConfirm(w, r, http.StatusBadRequest, info, true)
		return
	}
	s.renderConfirm(w, r, http.StatusOK, info, false)
}

// confirm records the click of the button.
func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	// The address goes into the consent record: behind our proxies it is
	// read from X-Forwarded-For, as the forms read it.
	ip := forms.ClientIP(r, s.cfg.TrustedProxies)
	info, err := s.svc.ConfirmConsent(r.URL.Query().Get("t"), ip)
	if err != nil {
		if _, ok := service.AsError(err); !ok {
			s.cfg.Logger.Warn("confirm consent", "err", err)
		}
		s.renderConfirm(w, r, http.StatusBadRequest, info, true)
		return
	}
	s.renderConfirm(w, r, http.StatusOK, info, false)
}
