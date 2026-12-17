package service

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The audit log (docs/design/crm.md, "Audit"): sign-ins, sign-outs and
// exports, each a record of its own in audit/<yyyy>/<mm>/ written in a
// commit by the user it is about. Changes to the data are audited by
// their commits already.

// RecordAudit writes one audit record.
func (s *Service) RecordAudit(actor string, kind model.AuditKind, what string, count int, detail string) (model.AuditEvent, error) {
	if actor == "" {
		actor = "anonymous"
	}
	e := model.AuditEvent{ID: newID(s.Now()), At: s.stamp(), Actor: actor, Kind: kind, What: trimTo(strings.TrimSpace(what), 100),
		Count: count, Detail: trimTo(strings.TrimSpace(detail), 500)}
	summary := fmt.Sprintf("audit: %s %s", kind, actor)
	if what != "" {
		summary += " " + e.What
	}
	return e, s.store.Apply(actor, summary, store.Change{CRM: store.CRMChange{Audit: []model.AuditEvent{e}}})
}

// ExportInput is an export the browser is about to build: the list, how
// many rows and the view or filter it came from.
type ExportInput struct {
	Entity string `json:"entity"`
	Count  int    `json:"count"`
	View   string `json:"view,omitempty"`
}

// exportEntities are what the CRM exports: its lists, and the dashboards'
// blocks ("dashboard"; their drill-downs are "deals").
var exportEntities = []string{"people", "companies", "deals", "submissions", "recipients", "accounts", "tasks", "dashboard"}

// RecordExport records an export before the browser builds the file:
// exports need edit access, so the browser asks the server first and
// builds nothing when it refuses.
func (s *Service) RecordExport(v Visitor, in ExportInput) (model.AuditEvent, error) {
	if !v.CanWrite {
		return model.AuditEvent{}, errf(http.StatusForbidden, "readOnly", "exporting a list needs edit access")
	}
	in.Entity = strings.TrimSpace(in.Entity)
	ok := false
	for _, e := range exportEntities {
		ok = ok || e == in.Entity
	}
	switch {
	case !ok:
		return model.AuditEvent{}, invalid("entity is one of %s", strings.Join(exportEntities, ", "))
	case in.Count < 0:
		return model.AuditEvent{}, invalid("count is not negative")
	}
	return s.RecordAudit(v.Login, model.AuditExport, in.Entity, in.Count, in.View)
}

// AuditFilter selects audit records: a month (YYYY-MM), a kind, an actor.
type AuditFilter struct {
	Month string `json:"month,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Actor string `json:"actor,omitempty"`
}

// AuditLog lists audit records, newest first, at most 1000.
func (s *Service) AuditLog(q AuditFilter) ([]model.AuditEvent, error) {
	if q.Month != "" && (len(q.Month) != 7 || !isDay(q.Month+"-01")) {
		return nil, invalid("month is YYYY-MM")
	}
	out := []model.AuditEvent{}
	for _, e := range s.store.Data().CRM.Audit {
		switch {
		case q.Month != "" && !strings.HasPrefix(e.At, q.Month):
			continue
		case q.Kind != "" && string(e.Kind) != q.Kind:
			continue
		case q.Actor != "" && e.Actor != q.Actor:
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At > out[j].At || (out[i].At == out[j].At && out[i].ID > out[j].ID) })
	if len(out) > 1000 {
		out = out[:1000]
	}
	return out, nil
}
