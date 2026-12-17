package service

import (
	"slices"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Search finds deals, companies, people, forms and campaigns for the
// command palette (docs/design/crm-ux.md 3.2); kinds narrows the search.
func (s *Service) Search(q string, kinds []string, limit int) ([]model.SearchHit, error) {
	for _, k := range kinds {
		if !slices.Contains(model.SearchKinds, k) {
			return nil, invalid("unknown kind %q: use deal, company, person, form or campaign", k)
		}
	}
	if limit > 100 {
		limit = 100
	}
	return model.Search(s.store.Data(), q, kinds, limit), nil
}
