package api

import (
	"net/http"
	"strconv"

	"github.com/aenix-io/aemarket/internal/service"
)

// The data subject requests (an admin exports or erases a person) and the
// local demo's outbox of the fake relay.

func (h *Handler) registerCompliance(mux *http.ServeMux) {
	admin, read := h.admin, h.read
	mux.HandleFunc("GET "+Prefix+"/people/{id}/export", admin(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		b, name, err := h.svc.ExportPerson(r.PathValue("id"))
		if err != nil {
			reply(w, http.StatusOK, nil, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Content-Length", strconv.Itoa(len(b)))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(b)
	}))
	mux.HandleFunc("POST "+Prefix+"/people/{id}/erase", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.EraseInput
		if decode(w, r, &in) {
			res, err := h.svc.ErasePerson(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/dev/outbox", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		out, err := h.svc.DevOutbox()
		reply(w, http.StatusOK, out, err)
	}))
}
