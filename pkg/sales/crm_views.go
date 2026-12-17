package sales

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// SavedView is a saved view of a CRM list (crm-ux.md 4.2): its layout and
// the state the screen restores (columns, filters, sorts, aggregates, the
// pipeline of a board). A shared view is everyone's; a personal one is its
// owner's alone. The state is the screen's own shape and is kept as it
// came, within a size bound.
type SavedView struct {
	ID     string `yaml:"id" json:"id"`
	Entity string `yaml:"entity" json:"entity"` // deal, company, person, task, submission
	Name   string `yaml:"name" json:"name"`
	Owner  string `yaml:"owner" json:"owner"`
	Shared bool   `yaml:"shared,omitempty" json:"shared"`
	// Layout is table or board.
	Layout string `yaml:"layout,omitempty" json:"layout,omitempty"`
	// Default marks the view a list opens with.
	Default bool `yaml:"default,omitempty" json:"default,omitempty"`
	// Hidden takes a view the screen ships with off the tabs.
	Hidden    bool           `yaml:"hidden,omitempty" json:"hidden,omitempty"`
	Order     int            `yaml:"order,omitempty" json:"order,omitempty"`
	State     map[string]any `yaml:"state,omitempty" json:"state,omitempty"`
	UpdatedAt string         `yaml:"updated_at,omitempty" json:"updated_at,omitempty"`
	UpdatedBy string         `yaml:"updated_by,omitempty" json:"updated_by,omitempty"`
}

// ViewEntities are the lists a view can belong to.
var ViewEntities = []string{"deal", "lead", "company", "person", "task", "submission", "campaign"}

// MaxViewState bounds a view's state as JSON.
const MaxViewState = 64 << 10

var viewIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,79}$`)

// CheckView validates a view and trims its name. Pure.
func CheckView(v *SavedView) error {
	v.Name = strings.TrimSpace(v.Name)
	switch {
	case !viewIDRe.MatchString(v.ID):
		return fmt.Errorf("a view id is 1 to 80 letters, digits, dots, dashes or underscores")
	case !containsString(ViewEntities, v.Entity):
		return fmt.Errorf("unknown list %q (%s)", v.Entity, strings.Join(ViewEntities, ", "))
	case v.Name == "":
		return fmt.Errorf("a view needs a name")
	case len(v.Name) > 80:
		return fmt.Errorf("a view name is at most 80 characters")
	case v.Layout != "" && v.Layout != "table" && v.Layout != "board":
		return fmt.Errorf("a view's layout is table or board")
	}
	raw, err := json.Marshal(v.State)
	if err != nil {
		return fmt.Errorf("the view's state is not JSON: %v", err)
	}
	if len(raw) > MaxViewState {
		return fmt.Errorf("the view's state is %d bytes, at most %d", len(raw), MaxViewState)
	}
	return nil
}

// VisibleViews are the views of a list one user sees: the shared ones and
// their own, by order then name. Pure.
func VisibleViews(all []SavedView, entity, login string) []SavedView {
	out := []SavedView{}
	for _, v := range all {
		if v.Entity == entity && (v.Shared || v.Owner == login) {
			out = append(out, v)
		}
	}
	sortViews(out)
	return out
}

// CanChangeView says whether a user may replace or remove a view: a
// shared view is any writer's, a personal one only its owner's.
func CanChangeView(v SavedView, login string) bool {
	return v.Shared || v.Owner == login
}

func sortViews(vs []SavedView) {
	for i := 1; i < len(vs); i++ {
		for j := i; j > 0 && viewLess(vs[j], vs[j-1]); j-- {
			vs[j], vs[j-1] = vs[j-1], vs[j]
		}
	}
}

func viewLess(a, b SavedView) bool {
	if a.Order != b.Order {
		return a.Order < b.Order
	}
	return strings.ToLower(a.Name) < strings.ToLower(b.Name)
}

func containsString(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
