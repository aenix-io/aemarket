package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The CRM's Companies and People lists and records; docs/design/crm.md,
// "REST", lists them.

// multi reads a parameter given repeated or comma-separated, without
// empty parts.
func multi(q url.Values, key string) []string {
	var out []string
	for _, v := range q[key] {
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

// flag reads a yes/no parameter: 1, true, yes or 0, false, no; nil when
// absent or anything else.
func flag(q url.Values, key string) *bool {
	switch strings.ToLower(q.Get(key)) {
	case "1", "true", "yes":
		t := true
		return &t
	case "0", "false", "no":
		f := false
		return &f
	}
	return nil
}

// listQuery reads a list request's filter, sort and page from the query
// string; a malformed tier, offset or limit is a 400.
func listQuery(q url.Values) (service.ListQuery, string) {
	f := model.ListFilter{
		Query: q.Get("q"), Segments: multi(q, "segment"), Owners: multi(q, "owner"), Countries: multi(q, "country"),
		Industries: multi(q, "industry"), Tags: multi(q, "tag"), OpenDeal: flag(q, "open_deal"),
		ActiveSince: q.Get("active_since"), InactiveSince: q.Get("inactive_since"), CompanyID: q.Get("company_id"),
		NoCompany: q.Get("no_company") != "" && q.Get("no_company") != "0", Roles: multi(q, "role"), Stages: multi(q, "stage"),
		Consents: multi(q, "consent"), Alumni: flag(q, "alumni"), Excluded: flag(q, "excluded"),
	}
	for _, t := range multi(q, "tier") {
		n, err := strconv.Atoi(t)
		if err != nil || n < 0 || n > 3 {
			return service.ListQuery{}, "tier is 0 (none) to 3"
		}
		f.Tiers = append(f.Tiers, n)
	}
	for k := range q {
		if key, ok := strings.CutPrefix(k, "field."); ok && key != "" {
			if f.Fields == nil {
				f.Fields = map[string][]string{}
			}
			vals := multi(q, k)
			if len(vals) == 0 {
				vals = []string{""} // field.x= asks for an empty field
			}
			f.Fields[key] = vals
		}
	}
	for _, d := range []string{f.ActiveSince, f.InactiveSince} {
		if _, ok := model.Day(d); d != "" && !ok {
			return service.ListQuery{}, "active_since and inactive_since are days (2026-12-01)"
		}
	}
	lq := service.ListQuery{Filter: f, Sort: q.Get("sort")}
	for _, p := range []struct {
		key string
		dst *int
	}{{"offset", &lq.Offset}, {"limit", &lq.Limit}} {
		if v := q.Get(p.key); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 {
				return service.ListQuery{}, p.key + " is a number of rows, 0 or more"
			}
			*p.dst = n
		}
	}
	return lq, ""
}

func (h *Handler) registerAccounts(mux *http.ServeMux) {
	read, write := h.read, h.write

	mux.HandleFunc("GET "+Prefix+"/crm/config", read(func(w http.ResponseWriter, _ *http.Request, _ Visitor) {
		writeJSON(w, http.StatusOK, h.svc.CRMConfiguration())
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/views/{entity}", read(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		x, err := h.svc.Views(r.PathValue("entity"), v.Login)
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("PUT "+Prefix+"/crm/views/{entity}", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in struct {
			Views []model.SavedView `json:"views"`
		}
		if decode(w, r, &in) {
			x, err := h.svc.PutViews(v.Login, r.PathValue("entity"), in.Views)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/companies", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		lq, bad := listQuery(r.URL.Query())
		if bad != "" {
			WriteProblem(w, http.StatusBadRequest, "invalid", bad)
			return
		}
		writeJSON(w, http.StatusOK, h.svc.Accounts(lq))
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/companies/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		x, err := h.svc.Account(r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/companies/bulk", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.BulkInput
		if decode(w, r, &in) {
			x, err := h.svc.BulkCompanies(v.Login, in)
			reply(w, http.StatusOK, x, err)
		}
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/people", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		lq, bad := listQuery(r.URL.Query())
		if bad != "" {
			WriteProblem(w, http.StatusBadRequest, "invalid", bad)
			return
		}
		writeJSON(w, http.StatusOK, h.svc.Contacts(lq))
	}))
	mux.HandleFunc("GET "+Prefix+"/crm/people/{id}", read(func(w http.ResponseWriter, r *http.Request, _ Visitor) {
		x, err := h.svc.Contact(r.PathValue("id"))
		reply(w, http.StatusOK, x, err)
	}))
	mux.HandleFunc("POST "+Prefix+"/crm/people/bulk", write(func(w http.ResponseWriter, r *http.Request, v Visitor) {
		var in service.BulkInput
		if decode(w, r, &in) {
			x, err := h.svc.BulkPeople(v.Login, in)
			reply(w, http.StatusOK, x, err)
		}
	}))
}
