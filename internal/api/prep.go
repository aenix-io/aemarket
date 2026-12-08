package api

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
)

// registerPrep adds what an assistant prepares for the owner's day:
// excluding people, the post to comment on, and today's rows marked as
// prepared. Design: docs/design/assistant-prep.md.
func (h *Handler) registerPrep(mux *http.ServeMux) {
	write := h.write

	mux.HandleFunc("POST "+Prefix+"/people/{id}/exclude", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ExcludeInput
		if decode(w, r, &in) {
			p, err := h.svc.ExcludePerson(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/people/{id}/restore", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		p, err := h.svc.RestorePerson(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("PUT "+Prefix+"/people/{id}/post", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.PostInput
		if decode(w, r, &in) {
			p, err := h.svc.SetPost(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/people/{id}/post", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		p, err := h.svc.ClearPost(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/people/{id}/snooze", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.SnoozeInput
		if decode(w, r, &in) {
			p, err := h.svc.SnoozePerson(v.Login, r.PathValue("id"), in)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/people/{id}/unsnooze", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		p, err := h.svc.UnsnoozePerson(v.Login, r.PathValue("id"))
		reply(w, http.StatusOK, p, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/signals/{id}/to-person", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			PersonID string `json:"person_id"`
		}
		if decode(w, r, &in) {
			p, err := h.svc.SignalToPerson(v.Login, r.PathValue("id"), in.PersonID)
			reply(w, http.StatusOK, p, err)
		}
	}))
	mux.HandleFunc("POST "+Prefix+"/prepare", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			For   string             `json:"for"`
			Items []service.PrepItem `json:"items"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.Prepare(v.Login, in.For, in.Items)
			reply(w, http.StatusOK, res, err)
		}
	}))
	mux.HandleFunc("DELETE "+Prefix+"/prepare", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Items []service.PrepItem `json:"items"`
		}
		if decode(w, r, &in) {
			res, err := h.svc.Unprepare(v.Login, in.Items)
			reply(w, http.StatusOK, res, err)
		}
	}))
}
