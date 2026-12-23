package api

import (
	"mime"
	"net/http"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// registerConferences serves the company's own conferences. A reviewer
// reaches the list and a conference, narrowed by the service to the calls
// for papers naming them; the speakers and the schedule are the team's.
func (h *Handler) registerConferences(mux Router) {
	read, admin := h.read, h.admin
	review := func(fn route) http.HandlerFunc { return h.reviewing(false, fn) }
	base := Prefix + "/crm/conferences"

	mux.HandleFunc("GET "+base, review(func(w http.ResponseWriter, _ *http.Request, v Visitor) {
		writeJSON(w, http.StatusOK, h.svc.Conferences(v))
	}))
	mux.HandleFunc("GET "+base+"/{id}", review(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		c, err := h.svc.Conference(v, r.PathValue("id"))
		reply(w, http.StatusOK, c, err)
	}))
	mux.HandleFunc("POST "+base, admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ConferenceInput
		if decode(w, r, &in) {
			c, err := h.svc.CreateConference(v, in)
			reply(w, http.StatusCreated, c, err)
		}
	}))
	mux.HandleFunc("PATCH "+base+"/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.ConferenceInput
		if decode(w, r, &in) {
			c, err := h.svc.UpdateConference(v, r.PathValue("id"), in)
			reply(w, http.StatusOK, c, err)
		}
	}))
	mux.HandleFunc("DELETE "+base+"/{id}", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		replyEmpty(w, h.svc.DeleteConference(v.Login, r.PathValue("id")))
	}))
	mux.HandleFunc("GET "+base+"/{id}/speakers", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.ConferenceSpeakers(v, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("GET "+base+"/{id}/schedule", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.ConferenceSchedule(v, r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("PUT "+base+"/{id}/schedule", admin(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in model.ConferenceSchedule
		if decode(w, r, &in) {
			x, err := h.svc.SetSchedule(v, r.PathValue("id"), in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("GET "+base+"/{id}/schedule.ics", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		data, name, err := h.svc.ScheduleCalendar(v, r.PathValue("id"))
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(data)
	}))
}
