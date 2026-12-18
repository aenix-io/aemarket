package service

import (
	"slices"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Search finds deals, companies, people, forms, campaigns, playbooks and
// the articles of Content for the command palette (docs/design/crm-ux.md
// 3.2); kinds narrows the search.
func (s *Service) Search(q string, kinds []string, limit int) ([]model.SearchHit, error) {
	for _, k := range kinds {
		if !slices.Contains(model.SearchKinds, k) {
			return nil, invalid("unknown kind %q: use deal, company, person, form, campaign, playbook or article", k)
		}
	}
	if limit > 100 {
		limit = 100
	}
	if limit <= 0 {
		limit = 20
	}
	hits := model.Search(s.store.Data(), q, kinds, 100)
	if len(kinds) == 0 || slices.Contains(kinds, "article") {
		var items []model.SearchItem
		if arts, err := s.ContentArticles(ArticleFilter{}); err == nil {
			for _, a := range arts {
				items = append(items, model.SearchItem{Kind: "article", ID: a.ID, Label: a.Title, Detail: "article · " + string(a.Stage),
					Keywords: []string{a.Slug, a.Project}})
			}
		}
		return model.SearchMore(hits, q, items, limit), nil
	}
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}
