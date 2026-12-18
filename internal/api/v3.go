package api

import (
	"encoding/json"
	"html"
	"net/http"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// registerV3 adds the connectors, enrichment, mailboxes, playbooks,
// templates, sequences and drafts.
func (h *Handler) registerV3(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/connectors", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Connectors())
	}))

	// ---- enrichment ----
	mux.HandleFunc("POST "+Prefix+"/enrich/companies/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Source string `json:"source"`
			DryRun bool   `json:"dry_run"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.EnrichCompany(r.Context(), v.Login, r.PathValue("id"), in.Source, in.DryRun)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/enrich/find", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			CompanyID   string   `json:"company_id"`
			Titles      []string `json:"titles"`
			Seniorities []string `json:"seniorities"`
			Limit       int      `json:"limit"`
			Source      string   `json:"source"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.FindPeople(r.Context(), v.Login, in.CompanyID, in.Source, in.Titles, in.Seniorities, in.Limit)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/enrich/people", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			PersonIDs []string `json:"person_ids"`
			Source    string   `json:"source"`
			DryRun    bool     `json:"dry_run"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.EnrichPeople(r.Context(), v.Login, in.PersonIDs, in.Source, in.DryRun)
			reply(w, http.StatusOK, res, err)
		}
	}))

	h.registerMailboxes(mux)
	h.registerSequences(mux)
}

// redirectURI is where Google sends the visitor back: the public address
// when one is configured, else the address the request came to.
func (h *Handler) redirectURI(r *http.Request) string {
	base := strings.TrimRight(h.PublicURL, "/")
	if base == "" {
		proto := "http"
		if r.TLS != nil {
			proto = "https"
		}
		if p := r.Header.Get("X-Forwarded-Proto"); p == "https" || p == "http" {
			proto = p
		}
		host := r.Host
		if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
			host = strings.TrimSpace(strings.Split(fh, ",")[0])
		}
		base = proto + "://" + host
	}
	return base + Prefix + "/mailboxes/callback"
}

func (h *Handler) registerMailboxes(mux *http.ServeMux) {
	write := h.write

	mux.HandleFunc("POST "+Prefix+"/mailboxes/connect", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Email string `json:"email"`
		}
		if decode(w, r, &in) {
			u, err := h.svc.ConnectMailboxAs(v, in.Email, h.redirectURI(r))
			reply(w, http.StatusOK, map[string]string{"url": u}, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/mailboxes/callback", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		if e := q.Get("error"); e != "" {
			callbackPage(w, false, "", "Google did not grant access: "+e)
			return
		}
		m, err := h.svc.FinishMailbox(r.Context(), v.Login, q.Get("state"), q.Get("code"))
		if err != nil {
			detail := err.Error()
			if e, ok := service.AsError(err); ok {
				detail = e.Detail
			}
			callbackPage(w, false, "", detail)
			return
		}
		callbackPage(w, true, m.Email, "")
	}))
	mux.HandleFunc("PATCH "+Prefix+"/mailboxes/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.MailboxInput
		if decode(w, r, &in) {
			m, err := h.svc.UpdateMailboxAs(r.Context(), v, r.PathValue("id"), in)
			reply(w, http.StatusOK, m, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/mailboxes/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.RemoveMailboxAs(r.Context(), v, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+Prefix+"/mailboxes/refresh", h.admin(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		replyEmpty(w, h.svc.RefreshMailboxes(r.Context()))
	}))
}

// callbackPage closes the sign-in popup and tells the Mailboxes screen.
func callbackPage(w http.ResponseWriter, ok bool, email, detail string) {
	msg, _ := json.Marshal(map[string]any{"type": "aemarket-mailbox", "ok": ok, "email": email, "detail": detail})
	text := "Connected " + email + ". This window closes by itself."
	if !ok {
		text = "The mailbox was not connected: " + detail
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'")
	// The message is JSON (quotes and angle brackets escaped by the
	// encoder), placed in a script; the text is HTML-escaped.
	_, _ = w.Write([]byte(`<!doctype html><meta charset="utf-8"><title>Mailbox</title>` +
		`<body style="font:15px system-ui;margin:3em;color:#333"><p>` + html.EscapeString(text) + `</p>` +
		`<script>var m=` + string(msg) + `;try{if(window.opener){window.opener.postMessage(m,location.origin)}}catch(e){}` +
		`if(m.ok){setTimeout(function(){window.close();location.replace("/mailboxes")},400)}</script></body>`))
}

func (h *Handler) registerSequences(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/playbooks/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		p, err := h.svc.PlaybookYAML(r.PathValue("id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/playbooks/check", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		var in struct {
			ID   string `json:"id"`
			YAML string `json:"yaml"`
		}
		if decode(w, r, &in) {
			writeJSON(w, http.StatusOK, h.svc.CheckPlaybook(in.ID, in.YAML))
		}
	}))
	mux.HandleFunc("PUT "+Prefix+"/playbooks/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			YAML string `json:"yaml"`
		}
		if decode(w, r, &in) {
			p, err := h.svc.SavePlaybook(v.Login, r.PathValue("id"), in.YAML)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/playbooks/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeletePlaybook(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("PUT "+Prefix+"/templates/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.TemplateInput
		if decode(w, r, &in) {
			t, err := h.svc.SaveTemplate(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/templates/{id}/approve", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		t, err := h.svc.ApproveTemplate(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("DELETE "+Prefix+"/templates/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteTemplate(v.Login, r.PathValue("id")))
	}))

	mux.HandleFunc("GET "+Prefix+"/sequences/plan", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		writeJSON(w, http.StatusOK, h.svc.Plan(days))
	}))
	mux.HandleFunc("POST "+Prefix+"/sequences/tick", write(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		res, err := h.svc.Tick(r.Context())
		reply(w, http.StatusOK, res, err)
	}))
	// Enrolment of many companies at once: the ids named, else every
	// company the CRM list's filter in the query string selects
	// (?segment=dream100&tier=1&tag=…, as GET /crm/companies reads it).
	mux.HandleFunc("POST "+Prefix+"/sequences/enrol", write(h.enrolSequences))
	mux.HandleFunc("POST "+Prefix+"/sequences/{company}/{action}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Playbook string `json:"playbook"`
			PersonID string `json:"person_id"`
			Reason   string `json:"reason"`
		}
		if !decode(w, r, &in) {
			return
		}
		company := r.PathValue("company")
		switch r.PathValue("action") {
		case "start":
			q, err := h.svc.StartSequence(v.Login, company, in.Playbook)
			reply(w, http.StatusOK, q, err)
		case "pause", "resume":
			q, err := h.svc.SetSequencePaused(v.Login, company, r.PathValue("action") == "pause", in.Reason)
			reply(w, http.StatusOK, q, err)
		case "switch":
			q, err := h.svc.SwitchSequence(v.Login, company, in.PersonID, in.Reason)
			reply(w, http.StatusOK, q, err)
		case "task-done":
			t, err := h.svc.TaskDone(v.Login, company, in.PersonID)
			reply(w, http.StatusOK, t, err)
		default:
			WriteProblem(w, http.StatusNotFound, "unknownRoute", "no such route: "+r.Method+" "+r.URL.Path)
		}
	}))

	mux.HandleFunc("GET "+Prefix+"/drafts", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Drafts(r.URL.Query().Get("status")))
	}))
	mux.HandleFunc("PATCH "+Prefix+"/drafts/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DraftInput
		if decode(w, r, &in) {
			d, err := h.svc.EditDraft(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, d, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/drafts/{id}/approve", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.DraftInput
		if decode(w, r, &in) {
			res, err := h.svc.ApproveDraft(r.Context(), v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/drafts/{id}/skip", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		d, err := h.svc.SkipDraft(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, d, err)
	}))

	// The local demo's fake reply: answered only while the dev fakes are on.
	mux.HandleFunc("POST "+Prefix+"/dev/reply", write(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		var in struct {
			DraftID string `json:"draft_id"`
			Kind    string `json:"kind"`
			Text    string `json:"text"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.FakeReply(r.Context(), in.DraftID, in.Kind, in.Text)
			reply(w, http.StatusOK, res, err)
		}
	}))
}

// enrolSequences is POST /sequences/enrol: the companies named, or every
// company the CRM list's filter in the query string selects.
func (h *Handler) enrolSequences(w http.ResponseWriter, r *http.Request, v Visitor) {
	var in struct {
		Playbook   string   `json:"playbook"`
		CompanyIDs []string `json:"company_ids"`
		DryRun     bool     `json:"dry_run"`
	}
	if !decode(w, r, &in) {
		return
	}
	ids := in.CompanyIDs
	if len(ids) == 0 {
		lq, bad := listQuery(r.URL.Query())
		if bad != "" {
			WriteProblem(w, http.StatusBadRequest, "badQuery", bad)
			return
		}
		for lq.Offset, lq.Limit = 0, model.MaxPage; ; lq.Offset += lq.Limit {
			page := h.svc.Accounts(lq)
			for _, row := range page.Items {
				ids = append(ids, row.ID)
			}
			if lq.Offset+lq.Limit >= page.Total {
				break
			}
		}
	}
	res, err := h.svc.EnrolSequences(v.Login, in.Playbook, ids, in.DryRun)
	reply(w, http.StatusOK, res, err)
}
