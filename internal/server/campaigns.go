package server

import (
	"html/template"
	"io"
	"net/http"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/service"
)

// The newsletter's public routes: the unsubscribe page behind every
// campaign link, and the relay's bounce and complaint notifications.

func (s *Server) registerCampaigns(mux *http.ServeMux) {
	mux.HandleFunc("GET /u", s.unsubscribePage)
	mux.HandleFunc("GET /u/{token}", s.unsubscribePage)
	mux.HandleFunc("POST /u", s.unsubscribe)
	mux.HandleFunc("POST /u/{token}", s.unsubscribe)
	mux.HandleFunc("POST /hooks/ses", s.sesHook)
	s.registerCompliance(mux)
}

func unsubscribeToken(r *http.Request) string {
	if t := r.PathValue("token"); t != "" {
		return t
	}
	return r.URL.Query().Get("t")
}

var unsubscribeTmpl = template.Must(template.New("u").Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{if .Done}}Unsubscribed{{else}}Unsubscribe{{end}} — {{.Company}}</title>
<style>body{font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#1d2433;background:#f4f6fa;margin:0}
main{max-width:480px;margin:12vh auto;background:#fff;border-radius:12px;padding:32px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 12px}p{margin:0 0 16px;color:#4a5468}
button{font:inherit;font-weight:600;color:#fff;background:#0971EB;border:0;border-radius:8px;padding:12px 20px;cursor:pointer}
@media (prefers-color-scheme:dark){body{background:#12151c;color:#e8ecf3}main{background:#1b2029}p{color:#b6bfcf}}</style></head>
<body><main>{{if .Error}}<h1>This link does not work</h1><p>{{.Error}}</p>
{{else if .Done}}<h1>You are unsubscribed</h1><p>{{if .Email}}{{.Email}}{{else}}This address{{end}} will get no more email from {{.Company}}.{{if .Test}} This was a test message, so nothing changed.{{end}}</p>
{{else}}<h1>Unsubscribe from {{.Company}}</h1><p>{{if .Email}}{{.Email}}{{else}}This address{{end}} will get no more email from us{{if .Campaign}}, starting with “{{.Campaign}}”{{end}}.</p>
<form method="post"><button type="submit">Unsubscribe</button></form>{{end}}</main></body></html>`))

type unsubscribeView struct {
	service.UnsubscribeInfo
	Error string
}

func (s *Server) renderUnsubscribe(w http.ResponseWriter, status int, v unsubscribeView) {
	if v.Company == "" {
		v.Company = "us"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.WriteHeader(status)
	_ = unsubscribeTmpl.Execute(w, v)
}

// unsubscribePage shows the confirmation: opening a link changes nothing,
// because mail scanners open every link.
func (s *Server) unsubscribePage(w http.ResponseWriter, r *http.Request) {
	info, err := s.svc.UnsubscribeLookup(unsubscribeToken(r))
	if err != nil {
		s.renderUnsubscribe(w, http.StatusBadRequest, unsubscribeView{Error: "The link is broken or was not made by us. Reply to the newsletter and we will take you off the list."})
		return
	}
	s.renderUnsubscribe(w, http.StatusOK, unsubscribeView{UnsubscribeInfo: info})
}

// unsubscribe takes the address off the list: the mailbox's one-click POST
// (RFC 8058, body List-Unsubscribe=One-Click) or the page's button.
func (s *Server) unsubscribe(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	info, err := s.svc.Unsubscribe(unsubscribeToken(r))
	oneClick := r.PostFormValue("List-Unsubscribe") == "One-Click"
	if err != nil {
		if _, ok := service.AsError(err); !ok {
			s.cfg.Logger.Warn("unsubscribe", "err", err)
		}
		if oneClick {
			api.WriteProblem(w, http.StatusBadRequest, "badToken", "the unsubscribe link is not valid")
			return
		}
		s.renderUnsubscribe(w, http.StatusBadRequest, unsubscribeView{Error: "The link is broken or was not made by us. Reply to the newsletter and we will take you off the list."})
		return
	}
	if oneClick {
		w.WriteHeader(http.StatusOK)
		return
	}
	s.renderUnsubscribe(w, http.StatusOK, unsubscribeView{UnsubscribeInfo: info})
}

// sesHook takes Amazon SNS's posts for the relay's bounces, complaints and
// deliveries; it is off without AEMARKET_SES_TOPIC_ARNS, and every post is
// checked against SNS's signature.
func (s *Server) sesHook(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		api.WriteProblem(w, http.StatusBadRequest, "badBody", "the body could not be read")
		return
	}
	what, err := s.svc.HandleSNS(r.Context(), raw)
	if err != nil {
		if e, ok := service.AsError(err); ok {
			api.WriteProblem(w, e.Status, e.Code, e.Detail)
			return
		}
		s.cfg.Logger.Warn("ses webhook", "err", err)
		api.WriteProblem(w, http.StatusInternalServerError, "internal", "the notification could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": what})
}
