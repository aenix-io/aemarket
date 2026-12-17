package sales

import (
	"fmt"
	"slices"
	"strings"
)

// Saved views of the CRM's record lists (crm-ux.md 4.2): the columns with
// their widths, the filters, the sorts and the footer aggregates of a
// table, shared with everyone or personal to one login. They live in
// crm/views.yaml.

// ViewEntities are the lists a view can belong to.
var ViewEntities = []string{"company", "person", "deal", "task", "submission", "article"}

// ViewLayouts are how a view draws its list.
var ViewLayouts = []string{"table", "board"}

// ViewColumn is one visible column and its width in pixels.
type ViewColumn struct {
	Key   string `yaml:"key" json:"key"`
	Width int    `yaml:"width" json:"width"`
}

// ViewFilter is one filter chip: field, operator and its values.
type ViewFilter struct {
	Field  string   `yaml:"field" json:"field"`
	Op     string   `yaml:"op" json:"op"`
	Values []string `yaml:"values,omitempty" json:"values"`
}

// ViewSort is one sort key.
type ViewSort struct {
	Field string `yaml:"field" json:"field"`
	Dir   string `yaml:"dir" json:"dir"` // asc or desc
}

// SavedView is one saved view of a list.
type SavedView struct {
	ID     string `yaml:"id" json:"id"`
	Entity string `yaml:"entity" json:"entity"`
	Name   string `yaml:"name" json:"name"`
	// Shared views are everyone's; a personal one is Owner's alone.
	Shared     bool              `yaml:"shared,omitempty" json:"shared"`
	Owner      string            `yaml:"owner,omitempty" json:"owner,omitempty"`
	Columns    []ViewColumn      `yaml:"columns" json:"columns"`
	Filters    []ViewFilter      `yaml:"filters,omitempty" json:"filters"`
	Sorts      []ViewSort        `yaml:"sorts,omitempty" json:"sorts"`
	Aggregates map[string]string `yaml:"aggregates,omitempty" json:"aggregates,omitempty"`
	// Layout is how the list draws the view: a table (empty) or a board
	// (the deals' pipeline board).
	Layout string `yaml:"layout,omitempty" json:"layout,omitempty"`
	// Default marks the view a list opens with (for the owner when
	// personal, for everyone when shared).
	Default bool `yaml:"default,omitempty" json:"isDefault,omitempty"`
}

// ValidateViews checks a list's views as one client sends them: names,
// unique ids, columns, the directions of the sorts and at most one
// default; problems are listed in order.
func ValidateViews(entity string, views []SavedView) []string {
	var out []string
	if !slices.Contains(ViewEntities, entity) {
		return []string{fmt.Sprintf("unknown list %q (%s)", entity, strings.Join(ViewEntities, ", "))}
	}
	ids := map[string]bool{}
	defaults := 0
	for i, v := range views {
		at := fmt.Sprintf("view %d", i+1)
		switch {
		case strings.TrimSpace(v.ID) == "":
			out = append(out, at+": an id is required")
		case ids[v.ID]:
			out = append(out, fmt.Sprintf("%s: the id %q is used twice", at, v.ID))
		}
		ids[v.ID] = true
		if strings.TrimSpace(v.Name) == "" {
			out = append(out, at+": a name is required")
		}
		if len(v.Columns) == 0 {
			out = append(out, at+": at least one column")
		}
		for _, c := range v.Columns {
			if c.Key == "" || c.Width < 0 {
				out = append(out, at+": a column needs a key and a width of 0 or more")
				break
			}
		}
		for _, f := range v.Filters {
			if f.Field == "" || f.Op == "" {
				out = append(out, at+": a filter needs a field and an operator")
				break
			}
		}
		for _, s := range v.Sorts {
			if s.Field == "" || (s.Dir != "asc" && s.Dir != "desc") {
				out = append(out, at+": a sort needs a field and asc or desc")
				break
			}
		}
		if v.Layout != "" && !slices.Contains(ViewLayouts, v.Layout) {
			out = append(out, fmt.Sprintf("%s: unknown layout %q (%s)", at, v.Layout, strings.Join(ViewLayouts, ", ")))
		}
		if v.Default {
			defaults++
		}
	}
	if defaults > 1 {
		out = append(out, "only one view is the default")
	}
	return out
}

// ViewsFor are the views a login sees on a list: the shared ones and their
// own personal ones, in stored order.
func ViewsFor(all []SavedView, entity, login string) []SavedView {
	out := []SavedView{}
	for _, v := range all {
		if v.Entity == entity && (v.Shared || v.Owner == login) {
			out = append(out, v)
		}
	}
	return out
}

// ReplaceViews puts a login's edit of a list's views in place of what they
// saw: the list's shared views and their own personal ones are replaced by
// the given ones (personal ones get the login as owner); other lists and
// other people's personal views stay.
func ReplaceViews(all []SavedView, entity, login string, views []SavedView) []SavedView {
	out := []SavedView{}
	for _, v := range all {
		if v.Entity != entity || (!v.Shared && v.Owner != login) {
			out = append(out, v)
		}
	}
	for _, v := range views {
		v.Entity = entity
		v.Owner = ""
		if !v.Shared {
			v.Owner = login
		}
		out = append(out, v)
	}
	return out
}

// RemoveView takes one view off a list as a login sees it: a shared view or
// their own personal one. It reports false when the login sees no such
// view (another person's personal views are not theirs to remove).
func RemoveView(all []SavedView, entity, login, id string) ([]SavedView, bool) {
	out := []SavedView{}
	found := false
	for _, v := range all {
		if v.Entity == entity && v.ID == id && (v.Shared || v.Owner == login) {
			found = true
			continue
		}
		out = append(out, v)
	}
	return out, found
}
