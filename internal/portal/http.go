package portal

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/aenix-io/aemarket/pkg/platform/authn"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// Prefix is where the module's routes live.
const Prefix = "/api/portal/"

// Caller is the employee behind a request.
type Caller struct {
	Login string
	// Read is the right to see the CRM, Portal to decide what guests see.
	Read, Portal, Admin bool
}

// Access is how the server knows its callers.
type Access struct {
	// Who is the signed-in employee; an error means nobody is.
	Who func(r *http.Request) (Caller, error)
	// SameOrigin reports a request sent from a page of the CRM itself.
	SameOrigin func(r *http.Request) bool
}

// Router takes the routes.
type Router interface {
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

type operation func(r *http.Request, c Caller) (any, error)

// Register adds the module's routes.
func (m *Module) Register(mux Router, a Access) {
	read := func(pattern string, fn operation) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			c, err := a.Who(r)
			switch {
			case err != nil:
				problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "Sign in first.")
			case !c.Read:
				problem.Write(w, http.StatusForbidden, "noAccess", "This account cannot see the CRM.")
			default:
				answer(w, r, c, fn)
			}
		})
	}
	// Whatever changes what a guest sees is a person's decision. An
	// assistant holds a token with its user's own rights, so the rights
	// alone do not tell the two apart: the request must come from the page.
	decide := func(pattern string, allowed func(Caller) bool, fn operation) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !authn.FromBrowser(r) || !a.SameOrigin(r) {
				problem.Write(w, http.StatusForbidden, "browserRequired", "Only a person can decide this, in the browser.")
				return
			}
			c, err := a.Who(r)
			switch {
			case err != nil:
				problem.Write(w, http.StatusUnauthorized, "notAuthenticated", "Sign in first.")
			case !allowed(c):
				problem.Write(w, http.StatusForbidden, "portalRequired", "This account may not manage the portals. An administrator can give this right in Access.")
			default:
				answer(w, r, c, fn)
			}
		})
	}
	manages := func(c Caller) bool { return c.Portal }
	administers := func(c Caller) bool { return c.Admin }

	read("GET "+Prefix+"spaces", func(*http.Request, Caller) (any, error) { return m.list() })
	read("GET "+Prefix+"companies/{company_id}", func(r *http.Request, c Caller) (any, error) {
		v, err := m.Company(r.PathValue("company_id"))
		return struct {
			CompanyView
			CanManage bool `json:"can_manage"`
			CanDecide bool `json:"can_confirm"`
		}{v, c.Portal, c.Admin}, err
	})
	decide("POST "+Prefix+"companies/{company_id}/invitations", manages, func(r *http.Request, c Caller) (any, error) {
		var in Invitation
		if err := body(r, &in); err != nil {
			return nil, err
		}
		in.CompanyID = r.PathValue("company_id")
		return m.Invite(r.Context(), c.Login, in)
	})
	decide("POST "+Prefix+"members/{member_id}/extend", manages, func(r *http.Request, c Caller) (any, error) {
		var in struct {
			Days int `json:"days"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return m.Extend(r.Context(), c.Login, r.PathValue("member_id"), in.Days)
	})
	decide("POST "+Prefix+"members/{member_id}/close", manages, func(r *http.Request, c Caller) (any, error) {
		return m.closed(m.Close(r.Context(), c.Login, r.PathValue("member_id")))
	})
	decide("PATCH "+Prefix+"spaces/{space_id}", manages, func(r *http.Request, c Caller) (any, error) {
		var in SpaceChange
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return m.SetSpace(r.Context(), c.Login, r.PathValue("space_id"), in)
	})
	decide("POST "+Prefix+"spaces/{space_id}/close", manages, func(r *http.Request, c Caller) (any, error) {
		return m.CloseSpace(r.Context(), c.Login, r.PathValue("space_id"))
	})
	decide("POST "+Prefix+"links/{face}/confirm", administers, func(r *http.Request, c Caller) (any, error) {
		var in struct {
			Difference string `json:"difference"`
		}
		if err := body(r, &in); err != nil {
			return nil, err
		}
		return m.Confirm(r.Context(), c.Login, portal.Face(r.PathValue("face")), in.Difference)
	})
}

type listing struct {
	Links  []LinkState `json:"links"`
	Spaces []SpaceView `json:"spaces"`
}

func (m *Module) list() (listing, error) {
	spaces, err := m.Spaces()
	return listing{m.Links(), spaces}, err
}

// Closing answers a request to close an access.
type Closing struct {
	portal.Membership
	// Closed is true only when the portal confirmed it.
	Closed bool   `json:"closed"`
	Detail string `json:"detail"`
}

func (m *Module) closed(x portal.Membership, err error) (Closing, error) {
	if err != nil {
		return Closing{}, err
	}
	if x.ConfirmedAt == "" {
		return Closing{x, false, "The portal has not confirmed yet that the access is closed. It is being told again until it does."}, nil
	}
	return Closing{x, true, "The access is closed."}, nil
}

func body(r *http.Request, into any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil && !errors.Is(err, io.EOF) {
		return &Error{Status: http.StatusBadRequest, Code: "badJSON", Detail: "The request does not read.", Cause: err}
	}
	return nil
}

// refusal is a problem with the warnings to confirm.
type refusal struct {
	Type     string   `json:"type"`
	Title    string   `json:"title"`
	Status   int      `json:"status"`
	Detail   string   `json:"detail"`
	Code     string   `json:"code"`
	Warnings []string `json:"warnings,omitempty"`
	Debug    string   `json:"debug,omitempty"`
}

func answer(w http.ResponseWriter, r *http.Request, c Caller, fn operation) {
	out, err := fn(r, c)
	if err == nil {
		problem.JSON(w, http.StatusOK, out)
		return
	}
	p := refusal{Type: "about:blank", Status: http.StatusInternalServerError, Code: "internal", Detail: "Something went wrong on the server. Try again; if it keeps happening, tell an administrator.", Debug: err.Error()}
	var e *Error
	if errors.As(err, &e) {
		p.Status, p.Code, p.Detail, p.Warnings, p.Debug = e.Status, e.Code, e.Detail, e.Warnings, ""
		if e.Cause != nil {
			p.Debug = e.Cause.Error()
		}
	}
	p.Title = http.StatusText(p.Status)
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(p)
}
