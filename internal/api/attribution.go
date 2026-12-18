package api

import "net/http"

// registerAttribution adds the marketing report: GET /attribution?from=&to=&by=first|last.
func (h *Handler) registerAttribution(mux *http.ServeMux) {
	mux.HandleFunc("GET "+Prefix+"/attribution", h.read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		rep, err := h.svc.Attribution(q.Get("from"), q.Get("to"), q.Get("by"))
		reply(w, http.StatusOK, rep, err)
	}))
}
