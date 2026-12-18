package service

import (
	"time"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// attributionDays is the default period of the attribution report.
const attributionDays = 90

// Attribution is the marketing report: which channel, sequence, campaign,
// article or form brought the meetings, leads and deals between from and
// to (days; the last 90 days by default), by the first or the last touch.
func (s *Service) Attribution(from, to, by string) (model.AttributionReport, error) {
	today := s.Today()
	if to == "" {
		to = today
	}
	if from == "" {
		t, _ := model.Day(to)
		from = t.AddDate(0, 0, -attributionDays+1).Format("2006-01-02")
	}
	if _, ok := model.Day(from); !ok {
		return model.AttributionReport{}, invalid("The start of the period is not a date: %q.", from)
	}
	if _, ok := model.Day(to); !ok {
		return model.AttributionReport{}, invalid("The end of the period is not a date: %q.", to)
	}
	if from > to {
		return model.AttributionReport{}, invalid("The period starts after it ends.")
	}
	if by != "" && by != model.AttrFirst && by != model.AttrLast {
		return model.AttributionReport{}, invalid("Credit by the first or the last touch, not %q.", by)
	}
	d := s.store.Data()
	return model.Attribution(d, d.Settings, from, to, by, s.Now().In(time.UTC)), nil
}
