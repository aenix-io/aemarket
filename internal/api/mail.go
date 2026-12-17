package api

import (
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/service"
)

// The mail routes of the CRM (docs/design/crm.md, "REST"): the caller's
// mailboxes and their sync, a thread's links, and writing with undo.

func (h *Handler) registerMail(mux *http.ServeMux) {
	read, write := h.read, h.write
	base := Prefix + "/crm/mail"

	mux.HandleFunc("GET "+base+"/mailboxes", read(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.svc.CRMMailboxes(v.Login))
	}))
	mux.HandleFunc("POST "+base+"/mailboxes/{id}/reconsent", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		u, err := h.svc.ReconsentMailbox(v.Login, r.PathValue("id"), h.redirectURI(r))
		reply(w, http.StatusOK, map[string]string{"url": u}, err)
	}))
	mux.HandleFunc("POST "+base+"/sync", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if err := h.svc.SyncMail(r.Context(), v.Login); err != nil {
			writeErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, h.svc.CRMMailboxes(v.Login))
	}))
	mux.HandleFunc("GET "+base+"/threads", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err := h.svc.MailThreads(v.Login, service.MailThreadFilter{Query: q.Get("q"), DealID: q.Get("deal_id"), CompanyID: q.Get("company_id"),
			PersonID: q.Get("person_id"), MailboxID: q.Get("mailbox_id"), Mine: q.Get("mine") == "1", Link: q.Get("link"), Offset: offset, Limit: limit})
		reply(w, http.StatusOK, page, err)
	}))
	mux.HandleFunc("GET "+base+"/threads/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		t, err := h.svc.MailThreadWithFiles(r.PathValue("id"))
		reply(w, http.StatusOK, t, err)
	}))
	mux.HandleFunc("PATCH "+base+"/threads/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ThreadLinkInput
		if decode(w, r, &in) {
			t, err := h.svc.LinkThread(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/draft", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.MailDraftInput
		if decode(w, r, &in) {
			c, err := h.svc.MailDraft(v.Login, in)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("POST "+base+"/send", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.MailSendInput
		if decode(w, r, &in) {
			p, err := h.svc.SendMail(v.Login, in)
			reply(w, http.StatusAccepted, p, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{pending_id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		p, err := h.svc.PendingMailStatus(v.Login, r.PathValue("pending_id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("POST "+base+"/{pending_id}/cancel", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		p, err := h.svc.CancelMail(v.Login, r.PathValue("pending_id"))
		reply(w, http.StatusOK, p, err)
	}))
}
