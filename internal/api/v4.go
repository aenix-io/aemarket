package api

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
)

// registerV4 adds the routes of signals v4: linking a signal to a person,
// adding a tender's buyer as a company, listing the events and recording
// the integrators companies bought through.
func (h *Handler) registerV4(mux Router) {
	read, write := h.read, h.write

	mux.HandleFunc("POST "+Prefix+"/signals/{id}/person", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			PersonID string `json:"person_id"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.LinkSignalPerson(v.Login, r.PathValue("id"), in.PersonID)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/signals/{id}/buyer", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		res, err := h.svc.AddTenderBuyer(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, res, err)
	}))
	mux.HandleFunc("GET "+Prefix+"/events", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		q := r.URL.Query()
		list, err := h.svc.Events(service.EventFilter{From: q.Get("from"), Kind: q.Get("kind"), Region: q.Get("region")})
		reply(w, http.StatusOK, list, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/events/{id}/attendees", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Names     []service.AttendeeName    `json:"names"`
			Companies []service.AttendeeCompany `json:"companies"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.MatchEventAttendees(v.Login, "manual", r.PathValue("id"), in.Names, in.Companies)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/integrator-links", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Links []service.IntegratorLinkInput `json:"links"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.AddIntegratorLinks(v.Login, in.Links)
			reply(w, http.StatusOK, res, err)
		}
	}))
}
