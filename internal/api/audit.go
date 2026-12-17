package api

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
)

// The audit routes: an export is recorded on the server before the
// browser builds the file (edit access), and admins read the log.
func (h *Handler) registerAudit(mux *http.ServeMux) {
	mux.HandleFunc("POST "+Prefix+"/crm/exports", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ExportInput
		if decode(w, r, &in) {
			e, err := h.svc.RecordExport(v, in)
			reply(w, http.StatusCreated, e, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/audit", h.read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		if !v.CanAdmin {
			WriteProblem(w, http.StatusForbidden, "adminRequired", "admin access required")
			return
		}
		q := r.URL.Query()
		list, err := h.svc.AuditLog(service.AuditFilter{Month: q.Get("month"), Kind: q.Get("kind"), Actor: q.Get("actor")})
		reply(w, http.StatusOK, list, err)
	}))
}
