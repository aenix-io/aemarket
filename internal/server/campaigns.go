package server

import (
	"html/template"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/mailrender"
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
<html lang="{{.Lang}}"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>body{font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,Helvetica,Arial,sans-serif;color:#1d2433;background:#f4f6fa;margin:0}
main{max-width:480px;margin:12vh auto;background:#fff;border-radius:12px;padding:32px;box-shadow:0 1px 3px rgba(0,0,0,.08)}
h1{font-size:22px;margin:0 0 12px}p{margin:0 0 16px;color:#4a5468}
button{font:inherit;font-weight:600;color:#fff;background:#0971EB;border:0;border-radius:8px;padding:12px 20px;cursor:pointer}
@media (prefers-color-scheme:dark){body{background:#12151c;color:#e8ecf3}main{background:#1b2029}p{color:#b6bfcf}}</style></head>
<body><main><h1>{{.Heading}}</h1><p>{{.Body}}</p>{{if .Note}}<p>{{.Note}}</p>{{end}}
{{if .Button}}<form method="post"><button type="submit">{{.Button}}</button></form>{{end}}</main></body></html>`))

// unsubscribeWords is the unsubscribe page in one language. In the
// sentences, %[1]s is the address and %[2]s the company; the "Neutral"
// forms serve when no company name is known.
type unsubscribeWords struct {
	Title, DoneTitle          string
	Heading, HeadingNeutral   string
	Body, BodyNeutral         string
	Button                    string
	DoneHeading               string
	DoneBody, DoneBodyNeutral string
	Test                      string
	ErrorTitle, ErrorHeading  string
	ErrorBody                 string
	// The Anon forms serve an opaque link that names no address (a
	// sequence email): the page cannot say which address it is.
	BodyAnon, DoneBodyAnon string
}

var unsubscribeLanguages = map[string]unsubscribeWords{
	"en": {
		Title: "Unsubscribe", DoneTitle: "Unsubscribed",
		Heading: "Unsubscribe from %[2]s", HeadingNeutral: "Unsubscribe from these emails",
		Body: "%[1]s will no longer receive emails from %[2]s.", BodyNeutral: "%[1]s will no longer receive these emails.",
		Button:      "Unsubscribe",
		DoneHeading: "You are unsubscribed",
		DoneBody:    "%[1]s will no longer receive emails from %[2]s.", DoneBodyNeutral: "You will no longer receive these emails.",
		Test:       "This was a test message, so nothing has changed.",
		ErrorTitle: "Unsubscribe", ErrorHeading: "This link does not work",
		ErrorBody: "The link is damaged or incomplete. Reply to the email you received and ask to be taken off the list.",
		BodyAnon:  "The address this email went to will no longer receive these emails.", DoneBodyAnon: "You will no longer receive these emails.",
	},
	"de": {
		Title: "Abmelden", DoneTitle: "Abgemeldet",
		Heading: "Von %[2]s abmelden", HeadingNeutral: "Von diesen E-Mails abmelden",
		Body: "An %[1]s werden keine E-Mails von %[2]s mehr geschickt.", BodyNeutral: "An %[1]s werden diese E-Mails nicht mehr geschickt.",
		Button:      "Abmelden",
		DoneHeading: "Sie sind abgemeldet",
		DoneBody:    "An %[1]s werden keine E-Mails von %[2]s mehr geschickt.", DoneBodyNeutral: "Sie erhalten diese E-Mails nicht mehr.",
		Test:       "Dies war eine Testnachricht, daher hat sich nichts geändert.",
		ErrorTitle: "Abmelden", ErrorHeading: "Dieser Link funktioniert nicht",
		ErrorBody: "Der Link ist beschädigt oder unvollständig. Antworten Sie auf die E-Mail, die Sie erhalten haben, und bitten Sie darum, aus dem Verteiler genommen zu werden.",
		BodyAnon:  "An die Adresse, an die diese E-Mail ging, werden diese E-Mails nicht mehr geschickt.", DoneBodyAnon: "Sie erhalten diese E-Mails nicht mehr.",
	},
	"ru": {
		Title: "Отписка от рассылки", DoneTitle: "Вы отписались",
		Heading: "Отписаться от писем %[2]s", HeadingNeutral: "Отписаться от этих писем",
		Body: "На адрес %[1]s больше не будут приходить письма от %[2]s.", BodyNeutral: "На адрес %[1]s больше не будут приходить эти письма.",
		Button:      "Отписаться",
		DoneHeading: "Вы отписались",
		DoneBody:    "На адрес %[1]s больше не будут приходить письма от %[2]s.", DoneBodyNeutral: "Вы больше не будете получать эти письма.",
		Test:       "Это было тестовое письмо, поэтому ничего не изменилось.",
		ErrorTitle: "Отписка от рассылки", ErrorHeading: "Ссылка не работает",
		ErrorBody: "Ссылка повреждена или неполная. Ответьте на полученное письмо и попросите исключить вас из рассылки.",
		BodyAnon:  "На адрес, на который пришло это письмо, такие письма больше приходить не будут.", DoneBodyAnon: "Вы больше не будете получать эти письма.",
	},
	"fr": {
		Title: "Désabonnement", DoneTitle: "Désabonné",
		Heading: "Se désabonner de %[2]s", HeadingNeutral: "Se désabonner de ces e-mails",
		Body: "%[1]s ne recevra plus d'e-mails de %[2]s.", BodyNeutral: "%[1]s ne recevra plus ces e-mails.",
		Button:      "Se désabonner",
		DoneHeading: "Vous êtes désabonné",
		DoneBody:    "%[1]s ne recevra plus d'e-mails de %[2]s.", DoneBodyNeutral: "Vous ne recevrez plus ces e-mails.",
		Test:       "Il s'agissait d'un message de test : rien n'a changé.",
		ErrorTitle: "Désabonnement", ErrorHeading: "Ce lien ne fonctionne pas",
		ErrorBody: "Le lien est endommagé ou incomplet. Répondez à l'e-mail reçu et demandez à être retiré de la liste.",
		BodyAnon:  "L'adresse à laquelle cet e-mail a été envoyé ne recevra plus ces e-mails.", DoneBodyAnon: "Vous ne recevrez plus ces e-mails.",
	},
}

// unsubscribePageView is what the page template prints.
type unsubscribePageView struct {
	Lang, Title, Heading, Body, Note, Button string
}

// pageLanguage is the language the page answers in: the link's lang, else
// the campaign's, else the browser's first language the page speaks, else
// English.
func pageLanguage(r *http.Request, campaign string) string {
	if l := r.URL.Query().Get("lang"); l != "" {
		return mailrender.BaseLanguage(l)
	}
	if campaign != "" {
		return mailrender.BaseLanguage(campaign)
	}
	return acceptLanguage(r.Header.Get("Accept-Language"))
}

// acceptLanguage picks the first language of an Accept-Language header
// that the page speaks, by the listed weights; English otherwise.
func acceptLanguage(h string) string {
	best, bestQ := "en", 0.0
	for _, part := range strings.Split(h, ",") {
		tag, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if v, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				q = f
			}
		}
		base := strings.ToLower(tag)
		if i := strings.IndexAny(base, "-_"); i >= 0 {
			base = base[:i]
		}
		if _, ok := unsubscribeLanguages[base]; ok && q > bestQ {
			best, bestQ = base, q
		}
	}
	return best
}

func (s *Server) renderUnsubscribe(w http.ResponseWriter, r *http.Request, status int, info service.UnsubscribeInfo, failed bool) {
	lang := pageLanguage(r, info.Language)
	t := unsubscribeLanguages[lang]
	v := unsubscribePageView{Lang: lang}
	company := strings.TrimSpace(info.Company)
	fill := strings.NewReplacer("%[1]s", info.Email, "%[2]s", company)
	pick := func(withCompany, neutral string) string {
		if info.Email == "" {
			// An opaque link that names no address.
			if withCompany == t.DoneBody {
				return t.DoneBodyAnon
			}
			if withCompany == t.Body {
				return t.BodyAnon
			}
		}
		if company == "" {
			return fill.Replace(neutral)
		}
		return fill.Replace(withCompany)
	}
	switch {
	case failed:
		v.Title, v.Heading, v.Body = t.ErrorTitle, t.ErrorHeading, t.ErrorBody
	case info.Done:
		v.Title, v.Heading, v.Body = t.DoneTitle, t.DoneHeading, pick(t.DoneBody, t.DoneBodyNeutral)
		if info.Test {
			v.Note = t.Test
		}
	default:
		v.Title, v.Heading, v.Body, v.Button = t.Title, pick(t.Heading, t.HeadingNeutral), pick(t.Body, t.BodyNeutral), t.Button
	}
	if company != "" && !failed {
		v.Title += " — " + company
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Language", lang)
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
		s.renderUnsubscribe(w, r, http.StatusBadRequest, service.UnsubscribeInfo{}, true)
		return
	}
	s.renderUnsubscribe(w, r, http.StatusOK, info, false)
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
			api.WriteProblemDebug(w, http.StatusBadRequest, "badToken", "The unsubscribe link is not valid.", err.Error())
			return
		}
		s.renderUnsubscribe(w, r, http.StatusBadRequest, service.UnsubscribeInfo{}, true)
		return
	}
	if oneClick {
		w.WriteHeader(http.StatusOK)
		return
	}
	s.renderUnsubscribe(w, r, http.StatusOK, info, false)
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
			api.WriteProblemDebug(w, e.Status, e.Code, e.Detail, e.Debug)
			return
		}
		s.cfg.Logger.Warn("ses webhook", "err", err)
		api.WriteProblem(w, http.StatusInternalServerError, "internal", "the notification could not be recorded")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"result": what})
}
