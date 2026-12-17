package service

import (
	"strings"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Dashboard derives the CRM's Dashboards screen (docs/design/crm.md,
// "Dashboards") for a period and filters, as of now.
func (s *Service) Dashboard(q model.DashboardQuery) (model.Dashboard, error) {
	for _, day := range []string{q.From, q.To} {
		if day != "" && !isDay(day) {
			return model.Dashboard{}, invalid("The period is not a pair of dates. Pick them again.")
		}
	}
	if q.From != "" && q.To != "" && q.From > q.To {
		return model.Dashboard{}, invalid("The start date must not be after the end date.")
	}
	for _, sg := range q.Segments {
		if sg != model.SegmentNone && !sg.Valid() {
			return model.Dashboard{}, invalid("unknown segment \"%s\"", sg)
		}
	}
	d := s.store.Data()
	for _, id := range q.PipelineIDs {
		if _, ok := d.CRM.Config.Pipeline(id); !ok {
			return model.Dashboard{}, NotFound("pipeline", id)
		}
	}
	q.Location = s.Location
	return model.BuildCRMDashboard(d, q, s.Now()), nil
}

// SplitList reads a filter given as repeated or comma-separated values.
func SplitList(vals []string) []string {
	var out []string
	for _, v := range vals {
		for _, x := range strings.Split(v, ",") {
			if x = strings.TrimSpace(x); x != "" {
				out = append(out, x)
			}
		}
	}
	return out
}
