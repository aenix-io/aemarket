package server

import (
	"html/template"
	"net"
	"net/http"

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
	http.Redirect(w, r, target, http.StatusFound)
}

var confirmTmpl = template.Must(template.New("k").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{if .Done}}Subscription confirmed{{else}}Confirm your subscription{{end}} — {{.Company}}</title>
<style>body{font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#1d2433;background:#f4f6fa;margin:0}
main{max-width:480px;margin:12vh auto;background:#fff;border-radius:12px;padding:32px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 12px}p{margin:0 0 16px;color:#4a5468}
button{font:inherit;font-weight:600;color:#fff;background:#0971EB;border:0;border-radius:8px;padding:12px 20px;cursor:pointer}
@media (prefers-color-scheme:dark){body{background:#12151c;color:#e8ecf3}main{background:#1b2029}p{color:#b6bfcf}}</style></head>
<body><main>{{if .Error}}<h1>This link does not work</h1><p>{{.Error}}</p>
{{else if .Done}}<h1>Your subscription is confirmed</h1><p>You will get email from {{.Company}}. Every message has a link to unsubscribe.</p>
{{else}}<h1>Confirm your subscription</h1><p>Press the button to start getting email from {{.Company}}.</p>
<form method="post"><button type="submit">Confirm my subscription</button></form>{{end}}</main></body></html>`))

type confirmView struct {
	service.ConsentInfo
	Error string
}

func (s *Server) renderConfirm(w http.ResponseWriter, status int, v confirmView) {
	if v.Company == "" {
		v.Company = "us"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = confirmTmpl.Execute(w, v)
}

const confirmBroken = "The link is broken, expired or was not made by us. Fill in the form again and we will send a new one."

// confirmPage shows the button: opening the link changes nothing, because
// mail scanners open every link.
func (s *Server) confirmPage(w http.ResponseWriter, r *http.Request) {
	info, err := s.svc.ConsentLookup(r.URL.Query().Get("t"))
	if err != nil {
		s.renderConfirm(w, http.StatusBadRequest, confirmView{Error: confirmBroken})
		return
	}
	s.renderConfirm(w, http.StatusOK, confirmView{ConsentInfo: info})
}

// confirm records the click of the button.
func (s *Server) confirm(w http.ResponseWriter, r *http.Request) {
	ip := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		ip = h
	}
	info, err := s.svc.ConfirmConsent(r.URL.Query().Get("t"), ip)
	if err != nil {
		if _, ok := service.AsError(err); !ok {
			s.cfg.Logger.Warn("confirm consent", "err", err)
		}
		s.renderConfirm(w, http.StatusBadRequest, confirmView{Error: confirmBroken})
		return
	}
	s.renderConfirm(w, http.StatusOK, confirmView{ConsentInfo: info})
}
