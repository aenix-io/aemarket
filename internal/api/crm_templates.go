package api

import (
	"net/http"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// registerMailTemplates serves the one-to-one email templates: anyone who
// can edit the CRM writes them; bringing them from Pipedrive is an
// administrator's step.
func (h *Handler) registerMailTemplates(mux *http.ServeMux) {
	base := Prefix + "/crm/mail-templates"
	mux.HandleFunc("GET "+base, h.read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.MailTemplates())
	}))
	mux.HandleFunc("POST "+base, h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.MailTemplate
		if decode(w, r, &in) {
			in.ID = ""
			t, err := h.svc.PutMailTemplate(v.Login, in)
			reply(w, http.StatusCreated, t, err)
		}
	}))
	mux.HandleFunc("PUT "+base+"/{id}", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.MailTemplate
		if decode(w, r, &in) {
			in.ID = r.PathValue("id")
			t, err := h.svc.PutMailTemplate(v.Login, in)
			reply(w, http.StatusOK, t, err)
		}
	}))
	mux.HandleFunc("DELETE "+base+"/{id}", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteMailTemplate(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("POST "+base+"/import-pipedrive", h.admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		res, err := h.svc.ImportPipedriveTemplates(r.Context(), v.Login)
		reply(w, http.StatusOK, res, err)
	}))
	mux.HandleFunc("POST /api/crm/labels/import-pipedrive", h.admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		res, err := h.svc.ImportPipedriveLabels(r.Context(), v.Login)
		reply(w, http.StatusOK, res, err)
	}))
}
