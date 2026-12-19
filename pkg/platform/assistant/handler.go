package assistant

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// Prefix is where the assistant's routes live.
const Prefix = "/api/assistant"

// Who resolves the signed-in caller of a request.
type Who func(r *http.Request) (Caller, error)

// Status is what the panel needs to start.
type Status struct {
	Connected   bool     `json:"connected"`
	Model       string   `json:"model,omitempty"`
	Product     string   `json:"product"`
	Suggestions []string `json:"suggestions"`
	Catalog     Catalog  `json:"catalog"`
	CanWrite    bool     `json:"can_write"`
}

// Register adds the routes to mux. The product's own guard has already
// checked the sign-in and the request's origin for writes; every route
// here needs read access and acts only on the caller's own space.
func (a *Assistant) Register(mux *http.ServeMux, who Who) {
	route := func(pattern string, fn func(w http.ResponseWriter, r *http.Request, c Caller)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			c, err := who(r)
			if err != nil {
				problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "Sign in first.")
				return
			}
			if !c.Read {
				problem.Write(w, http.StatusForbidden, "noAccess", "This account has no access.")
				return
			}
			fn(w, r, c)
		})
	}
	route("GET "+Prefix+"/status", func(w http.ResponseWriter, r *http.Request, c Caller) {
		st := Status{Connected: a.Connected(), Model: a.cfg.ModelID, Product: a.cfg.Product.Name, Suggestions: a.cfg.Product.Suggestions, Catalog: a.cfg.Product.Catalog, CanWrite: c.Write}
		if st.Suggestions == nil {
			st.Suggestions = []string{}
		}
		problem.JSON(w, http.StatusOK, st)
	})
	route("POST "+Prefix+"/ask", a.ask)
	route("GET "+Prefix+"/conversations", func(w http.ResponseWriter, r *http.Request, c Caller) {
		list, err := a.cfg.Files.Conversations(c.Login)
		reply(w, map[string]any{"conversations": list}, err)
	})
	route("GET "+Prefix+"/conversations/{id}", func(w http.ResponseWriter, r *http.Request, c Caller) {
		conv, err := a.cfg.Files.Conversation(c.Login, r.PathValue("id"))
		reply(w, conv, err)
	})
	route("DELETE "+Prefix+"/conversations/{id}", func(w http.ResponseWriter, r *http.Request, c Caller) {
		reply(w, map[string]bool{"deleted": true}, a.cfg.Files.DeleteConversation(c.Login, r.PathValue("id")))
	})
	route("POST "+Prefix+"/conversations/{id}/proposals/{pid}/apply", func(w http.ResponseWriter, r *http.Request, c Caller) {
		p, ch, err := a.ApplyProposal(r.Context(), c, r.PathValue("id"), r.PathValue("pid"))
		reply(w, map[string]any{"proposal": p, "change": ch}, err)
	})
	route("POST "+Prefix+"/conversations/{id}/proposals/{pid}/discard", func(w http.ResponseWriter, r *http.Request, c Caller) {
		p, err := a.DiscardProposal(c, r.PathValue("id"), r.PathValue("pid"))
		reply(w, map[string]any{"proposal": p}, err)
	})
	route("GET "+Prefix+"/space", func(w http.ResponseWriter, r *http.Request, c Caller) {
		s, err := a.Space(c)
		reply(w, spaceOut(s), err)
	})
	route("PUT "+Prefix+"/dashboards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller) {
		var d Dashboard
		if !decode(w, r, &d) {
			return
		}
		d.ID = r.PathValue("id")
		s, err := a.SaveDashboard(r.Context(), c, d)
		reply(w, spaceOut(s), err)
	})
	route("DELETE "+Prefix+"/dashboards/{id}", func(w http.ResponseWriter, r *http.Request, c Caller) {
		s, err := a.DeleteDashboard(c, r.PathValue("id"))
		reply(w, spaceOut(s), err)
	})
	route("POST "+Prefix+"/dashboards/order", func(w http.ResponseWriter, r *http.Request, c Caller) {
		var x struct {
			IDs []string `json:"ids"`
		}
		if !decode(w, r, &x) {
			return
		}
		s, err := a.OrderDashboards(c, x.IDs)
		reply(w, spaceOut(s), err)
	})
	route("GET "+Prefix+"/dashboards/{id}/data", func(w http.ResponseWriter, r *http.Request, c Caller) {
		data, err := a.DashboardData(r.Context(), c, r.PathValue("id"))
		reply(w, map[string]any{"widgets": data}, err)
	})
	route("PUT "+Prefix+"/prefs", func(w http.ResponseWriter, r *http.Request, c Caller) {
		var x struct {
			Prefs   Prefs  `json:"prefs"`
			Summary string `json:"summary"`
		}
		if !decode(w, r, &x) {
			return
		}
		s, err := a.SetPrefs(c, x.Prefs, x.Summary)
		reply(w, spaceOut(s), err)
	})
	route("DELETE "+Prefix+"/rules/{id}", func(w http.ResponseWriter, r *http.Request, c Caller) {
		s, err := a.DeleteRule(c, r.PathValue("id"))
		reply(w, spaceOut(s), err)
	})
	route("POST "+Prefix+"/changes/{id}/undo", func(w http.ResponseWriter, r *http.Request, c Caller) {
		s, err := a.Undo(r.Context(), c, r.PathValue("id"))
		reply(w, spaceOut(s), err)
	})
	route("GET "+Prefix+"/alerts", func(w http.ResponseWriter, r *http.Request, c Caller) {
		list, err := a.Alerts(c)
		unread := 0
		for _, al := range list {
			if !al.Read {
				unread++
			}
		}
		reply(w, map[string]any{"alerts": list, "unread": unread}, err)
	})
	route("POST "+Prefix+"/alerts/read", func(w http.ResponseWriter, r *http.Request, c Caller) {
		var x struct {
			IDs []string `json:"ids"`
		}
		if !decode(w, r, &x) {
			return
		}
		reply(w, map[string]bool{"ok": true}, a.ReadAlerts(c, x.IDs))
	})
}

func spaceOut(s Space) Space {
	if s.Dashboards == nil {
		s.Dashboards = []Dashboard{}
	}
	if s.Rules == nil {
		s.Rules = []Rule{}
	}
	if s.Changes == nil {
		s.Changes = []Change{}
	}
	if s.Prefs.Hidden == nil {
		s.Prefs.Hidden = []string{}
	}
	if s.Prefs.Pinned == nil {
		s.Prefs.Pinned = []string{}
	}
	if s.Prefs.Screens == nil {
		s.Prefs.Screens = map[string]ScreenPrefs{}
	}
	for i := range s.Dashboards {
		if s.Dashboards[i].Filters == nil {
			s.Dashboards[i].Filters = []Filter{}
		}
	}
	for i := range s.Rules {
		if s.Rules[i].Conditions == nil {
			s.Rules[i].Conditions = []Filter{}
		}
	}
	return s
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v); err != nil {
		problem.Write(w, http.StatusBadRequest, "badBody", "The body is not the expected JSON: "+err.Error())
		return false
	}
	return true
}

func reply(w http.ResponseWriter, v any, err error) {
	var p *Problem
	switch {
	case err == nil:
		problem.JSON(w, http.StatusOK, v)
	case errors.Is(err, ErrNotFound):
		problem.Write(w, http.StatusNotFound, "notFound", "Not found: it may have been deleted.")
	case errors.As(err, &p):
		code := "invalid"
		if p.Status == http.StatusForbidden {
			code = "forbidden"
		}
		problem.Write(w, p.Status, code, p.Detail)
	default:
		problem.Write(w, http.StatusInternalServerError, "failed", err.Error())
	}
}

// ask answers a question as a stream of server-sent events.
func (a *Assistant) ask(w http.ResponseWriter, r *http.Request, c Caller) {
	var in struct {
		Conversation string `json:"conversation"`
		Text         string `json:"text"`
		Route        string `json:"route"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !a.Connected() {
		problem.Write(w, http.StatusServiceUnavailable, "notConnected", "The assistant is not connected: an administrator adds the Claude API key.")
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		problem.Write(w, http.StatusInternalServerError, "noStream", "This server cannot stream the answer.")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()
	emit := func(event string, data any) {
		raw, err := json.Marshal(data)
		if err != nil {
			return
		}
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		fl.Flush()
	}
	if err := a.Ask(r.Context(), c, in.Conversation, in.Text, in.Route, emit); err != nil {
		if errors.Is(err, ErrNotFound) {
			err = errors.New("this conversation no longer exists; start a new one")
		}
		a.cfg.Log.Info("assistant: answer failed", "login", c.Login, "err", err)
		emit("error", map[string]string{"detail": err.Error()})
	}
}
