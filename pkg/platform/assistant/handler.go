package assistant

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/aenix-io/aemarket/pkg/platform/authn"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// Prefix is where the assistant's routes live.
const Prefix = "/api/assistant"

// Who resolves the signed-in caller of a request.
type Who func(r *http.Request) (Caller, error)

// Status is what the UI needs to start: the product, what may be
// personalised, the MCP endpoint the user's Claude connects to and how many
// proposals wait.
type Status struct {
	Product  string  `json:"product"`
	Title    string  `json:"title"`
	Catalog  Catalog `json:"catalog"`
	CanWrite bool    `json:"can_write"`
	Admin    bool    `json:"admin"`
	MCPURL   string  `json:"mcp_url,omitempty"`
	Pending  int     `json:"pending"`
	// Prompts are the prompt templates the user's Claude will list.
	Prompts []PromptInfo `json:"prompts"`
}

// PromptInfo is a prompt as the "Connect your Claude" page lists it.
type PromptInfo struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// Router takes routes: an *http.ServeMux, or one that also lists them.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// Register adds the routes to mux. The product's own guard has already
// checked the sign-in and the request's origin for writes; every route
// here needs read access and acts only on the caller's own space.
func (a *Assistant) Register(mux Router, who Who) {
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
		n, err := a.PendingCount(c)
		if err != nil {
			reply(w, nil, err)
			return
		}
		st := Status{Product: a.cfg.Product.Name, Title: a.cfg.Product.Title, Catalog: a.cfg.Product.Catalog, CanWrite: c.Write, Admin: c.Admin, MCPURL: a.cfg.MCPURL, Pending: n, Prompts: []PromptInfo{}}
		for _, p := range a.Prompts(c) {
			st.Prompts = append(st.Prompts, PromptInfo{Name: p.Name, Title: p.Title, Description: p.Description})
		}
		problem.JSON(w, http.StatusOK, st)
	})
	route("GET "+Prefix+"/proposals", func(w http.ResponseWriter, r *http.Request, c Caller) {
		list, err := a.Proposals(c, r.URL.Query().Get("status"))
		reply(w, map[string]any{"proposals": list}, err)
	})
	route("POST "+Prefix+"/proposals/{id}/apply", func(w http.ResponseWriter, r *http.Request, c Caller) {
		// Rights alone do not tell the user from their assistant: its
		// token carries the same ones.
		if !authn.FromBrowser(r) {
			problem.Write(w, http.StatusForbidden, "browserRequired", "Only the user can apply a proposal, in the browser.")
			return
		}
		p, ch, err := a.ApplyProposal(r.Context(), c, r.PathValue("id"))
		reply(w, map[string]any{"proposal": p, "change": ch}, err)
	})
	route("POST "+Prefix+"/proposals/{id}/discard", func(w http.ResponseWriter, r *http.Request, c Caller) {
		var x struct {
			Reason string `json:"reason"`
		}
		if !decode(w, r, &x) {
			return
		}
		p, err := a.DiscardProposal(c, r.PathValue("id"), x.Reason)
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
