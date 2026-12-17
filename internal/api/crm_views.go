package api

import "net/http"

// registerViews adds the removal of one saved view to the list routes in
// crm_accounts.go (GET and PUT /api/crm/views/{entity}).
func (h *Handler) registerViews(mux *http.ServeMux) {
	mux.HandleFunc("DELETE "+Prefix+"/crm/views/{entity}/{id}", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteView(v.Login, r.PathValue("entity"), r.PathValue("id")))
	}))
}
