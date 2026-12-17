package api

import (
	"net/http"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// registerOps: the operations status, the Trash and the activity log, for
// admins (service/status.go, service/undo.go).
func (h *Handler) registerOps(mux *http.ServeMux) {
	admin := h.admin
	mux.HandleFunc("GET "+Prefix+"/status", admin(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.OpsStatus())
	}))
	// The Trash is for editors too: each sees the deletes they may read.
	mux.HandleFunc("GET "+Prefix+"/crm/trash", h.write(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		out, err := h.svc.UndoList(v, model.UndoDelete)
		reply(w, http.StatusOK, out, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/activity-log", admin(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		out, err := h.svc.UndoList(v, model.UndoBulk)
		reply(w, http.StatusOK, out, err)
	}))
	// Who may revert which change is the service's rule (RevertUndo).
	mux.HandleFunc("POST "+Prefix+"/crm/undo/{id}/revert", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		out, err := h.svc.RevertUndo(v, r.PathValue("id"))
		reply(w, http.StatusOK, out, err)
	}))
}
