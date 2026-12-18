package sales

import (
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The command palette's record search (docs/design/crm-ux.md 3.2): one
// query over deals, companies, people, forms, campaigns, playbooks and the
// articles of Content (which the service adds, see SearchMore), matched without
// regard to case or accents (Fold), so "muller" finds "Müller". Pure.

// SearchKinds are the record kinds the search returns, in the order of the
// prefixes the palette offers.
var SearchKinds = []string{"deal", "company", "person", "form", "campaign", "playbook", "article"}

// SearchHit is one record that matches a query.
type SearchHit struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Score  int    `json:"-"`
}

// matchScore scores a folded query against a folded label and keywords:
// a prefix of the label beats a word start, which beats any position; a
// keyword match scores below a label match. Every word of the query must
// appear somewhere; 0 means no match.
func matchScore(q []string, label string, keywords []string) int {
	hay := label + " " + strings.Join(keywords, " ")
	for _, w := range q {
		if !strings.Contains(hay, w) {
			return 0
		}
	}
	whole := strings.Join(q, " ")
	switch at := strings.Index(label, whole); {
	case at == 0:
		return 1000 - len(label)
	case at > 0 && isWordStart(label, at):
		return 800 - at
	case at > 0:
		return 600 - at
	}
	if strings.Contains(label, q[0]) {
		return 500
	}
	return 300
}

func isWordStart(s string, at int) bool {
	r, _ := utf8.DecodeLastRuneInString(s[:at])
	return !unicode.IsLetter(r) && !unicode.IsDigit(r)
}

// Search finds the records whose name, title, email, domain or slug holds
// every word of q, best first, at most limit (20 when limit <= 0). kinds
// narrows the kinds searched; empty searches all of SearchKinds.
func Search(d Dataset, q string, kinds []string, limit int) []SearchHit {
	words := strings.Fields(Fold(q))
	if len(words) == 0 {
		return []SearchHit{}
	}
	if limit <= 0 {
		limit = 20
	}
	want := map[string]bool{}
	for _, k := range kinds {
		want[k] = true
	}
	on := func(k string) bool { return len(want) == 0 || want[k] }
	companies := make(map[string]string, len(d.Companies))
	for _, c := range d.Companies {
		companies[c.ID] = c.Name
	}
	var out []SearchHit
	add := func(kind, id, label, detail string, keywords ...string) {
		fk := make([]string, 0, len(keywords))
		for _, k := range keywords {
			if k != "" {
				fk = append(fk, Fold(k))
			}
		}
		if s := matchScore(words, Fold(label), fk); s > 0 {
			out = append(out, SearchHit{Kind: kind, ID: id, Label: label, Detail: detail, Score: s})
		}
	}
	if on("deal") {
		for _, x := range d.CRM.Deals {
			co := companies[x.CompanyID]
			add("deal", x.ID, x.Title, join("deal", string(x.Status), co), co)
		}
	}
	if on("company") {
		for _, c := range d.Companies {
			add("company", c.ID, c.Name, join("company", c.Domain), c.Domain)
		}
	}
	if on("person") {
		for _, p := range d.People {
			co := companies[p.CompanyID]
			if co == "" {
				co = p.Employer
			}
			add("person", p.ID, p.Name, join("person", p.Title, co), p.Email, co)
		}
	}
	if on("form") {
		for _, f := range d.CRM.Forms {
			add("form", f.ID, f.Title, join("form", f.Slug), f.Slug)
		}
	}
	if on("campaign") {
		for _, c := range d.CRM.Campaigns {
			add("campaign", c.ID, c.Name, join("campaign", string(c.Status)))
		}
	}
	if on("playbook") {
		for _, p := range d.Playbooks {
			add("playbook", p.ID, p.Name, join("playbook", p.ID), p.ID)
		}
	}
	return rankHits(out, limit)
}

// SearchItem is a record kept outside the dataset (an article of Content)
// for SearchMore.
type SearchItem struct {
	Kind, ID, Label, Detail string
	Keywords                []string
}

// SearchMore adds the items matching q to the hits of Search, ranked
// together, at most limit (20 when limit <= 0).
func SearchMore(hits []SearchHit, q string, items []SearchItem, limit int) []SearchHit {
	words := strings.Fields(Fold(q))
	if len(words) == 0 {
		return hits
	}
	if limit <= 0 {
		limit = 20
	}
	out := append([]SearchHit(nil), hits...)
	for _, it := range items {
		fk := make([]string, 0, len(it.Keywords))
		for _, k := range it.Keywords {
			if k != "" {
				fk = append(fk, Fold(k))
			}
		}
		if sc := matchScore(words, Fold(it.Label), fk); sc > 0 {
			out = append(out, SearchHit{Kind: it.Kind, ID: it.ID, Label: it.Label, Detail: it.Detail, Score: sc})
		}
	}
	return rankHits(out, limit)
}

// rankHits sorts the hits best first and keeps at most limit.
func rankHits(out []SearchHit, limit int) []SearchHit {
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return slices.Index(SearchKinds, out[i].Kind) < slices.Index(SearchKinds, out[j].Kind)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	if out == nil {
		out = []SearchHit{}
	}
	return out
}

func join(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, " · ")
}
