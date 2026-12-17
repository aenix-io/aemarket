package api

import (
	"net/http"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The saved views of the CRM lists: GET lists the shared views and the
// caller's own, PUT creates or replaces one, DELETE removes one.
func (h *Handler) registerViews(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/crm/views", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		list, err := h.svc.Views(v.Login, r.URL.Query().Get("entity"))
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/views/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.SavedView
		if decode(w, r, &in) {
			if in.ID == "" {
				in.ID = r.PathValue("id")
			}
			if in.ID != r.PathValue("id") {
				WriteProblem(w, http.StatusBadRequest, "invalid", "the view's id is the one in the path")
				return
			}
			out, err := h.svc.PutView(v.Login, in)
			reply(w, http.StatusOK, out, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/crm/views/{id}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteView(v.Login, r.PathValue("id")))
	}))
}
