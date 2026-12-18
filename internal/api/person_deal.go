package api

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
)

// registerPersonDeal adds "Create deal" for a person without a company of
// ours: POST /people/{id}/deal.
func (h *Handler) registerPersonDeal(mux *http.ServeMux) {
	mux.HandleFunc("POST "+Prefix+"/people/{id}/deal", h.write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.HandoverInput
		if decode(w, r, &in) {
			x, err := h.svc.CreatePersonDeal(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusCreated, x, err)
		}
	}))
}
