package assistant

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Space is one user's personal part of a product: their dashboards and
// views, their preferences and alert rules, and the log of the changes
// applied to them. It never holds anything another user sees.
type Space struct {
	Dashboards []Dashboard `yaml:"dashboards,omitempty" json:"dashboards"`
	Prefs      Prefs       `yaml:"prefs,omitempty" json:"prefs"`
	Rules      []Rule      `yaml:"rules,omitempty" json:"rules"`
	Changes    []Change    `yaml:"changes,omitempty" json:"changes"`
}

// Dashboard is a personal dashboard or view: widgets drawn from the
// product's read tools.
type Dashboard struct {
	ID      string   `yaml:"id" json:"id"`
	Name    string   `yaml:"name" json:"name"`
	Pinned  bool     `yaml:"pinned,omitempty" json:"pinned"`
	Filters []Filter `yaml:"filters,omitempty" json:"filters"`
	Widgets []Widget `yaml:"widgets" json:"widgets"`
	// By is "assistant" when the assistant proposed it, else the login.
	By      string `yaml:"by,omitempty" json:"by,omitempty"`
	Updated string `yaml:"updated,omitempty" json:"updated,omitempty"`
}

// Widget is one tile of a dashboard. Its rows come from a read tool called
// as the user; filters, grouping, sort and limit shape them.
type Widget struct {
	ID    string `yaml:"id" json:"id"`
	Kind  string `yaml:"kind" json:"kind"` // kpi, chart, table, list
	Title string `yaml:"title" json:"title"`
	// Size is the width on the grid: s (a quarter), m (a half), l (whole).
	Size    string   `yaml:"size,omitempty" json:"size,omitempty"`
	Source  Source   `yaml:"source" json:"source"`
	Filters []Filter `yaml:"filters,omitempty" json:"filters,omitempty"`
	// GroupBy groups the rows by a field; Agg (count, sum, avg, min, max)
	// of Field is the value of each group. A KPI aggregates every row.
	GroupBy string `yaml:"group_by,omitempty" json:"group_by,omitempty"`
	Agg     string `yaml:"agg,omitempty" json:"agg,omitempty"`
	Field   string `yaml:"field,omitempty" json:"field,omitempty"`
	// Chart is bar or line; X is the category field of ungrouped rows and
	// Field the value.
	Chart   string   `yaml:"chart,omitempty" json:"chart,omitempty"`
	X       string   `yaml:"x,omitempty" json:"x,omitempty"`
	Columns []Column `yaml:"columns,omitempty" json:"columns,omitempty"`
	Sort    string   `yaml:"sort,omitempty" json:"sort,omitempty"`
	Desc    bool     `yaml:"desc,omitempty" json:"desc,omitempty"`
	Limit   int      `yaml:"limit,omitempty" json:"limit,omitempty"`
	// Format of the value: number, money, percent, days or text.
	Format string `yaml:"format,omitempty" json:"format,omitempty"`
	// Link is a route template inside the product with {field} holes,
	// e.g. /crm/deals/{id}; a grouped row fills {key}.
	Link string `yaml:"link,omitempty" json:"link,omitempty"`
}

// Source is the read tool behind a widget: its name, arguments and the
// dot path of the value or the rows in its result ("" is the whole result).
type Source struct {
	Tool string         `yaml:"tool" json:"tool"`
	Args map[string]any `yaml:"args,omitempty" json:"args,omitempty"`
	Path string         `yaml:"path,omitempty" json:"path,omitempty"`
}

// Column is a table column: a field of the row, its heading and format.
type Column struct {
	Field  string `yaml:"field" json:"field"`
	Label  string `yaml:"label,omitempty" json:"label,omitempty"`
	Format string `yaml:"format,omitempty" json:"format,omitempty"`
}

// Filter keeps the rows whose field compares with the value: eq, ne, gt,
// gte, lt, lte, contains, in (a list), empty, notempty. The value "me" is
// the user's login.
type Filter struct {
	Field string `yaml:"field" json:"field"`
	Op    string `yaml:"op" json:"op"`
	Value any    `yaml:"value,omitempty" json:"value,omitempty"`
}

// Prefs are how the product behaves for one user.
type Prefs struct {
	// Landing is the route opened at /.
	Landing string `yaml:"landing,omitempty" json:"landing,omitempty"`
	// Hidden are sidebar sections the user does not want to see; Pinned
	// come first (a section id, or dashboard:<id>).
	Hidden  []string `yaml:"hidden,omitempty" json:"hidden"`
	Pinned  []string `yaml:"pinned,omitempty" json:"pinned"`
	Density string   `yaml:"density,omitempty" json:"density,omitempty"` // comfortable or compact
	// Screens are per screen id: default filters, columns and field order.
	Screens map[string]ScreenPrefs `yaml:"screens,omitempty" json:"screens"`
}

// ScreenPrefs are one screen's defaults for one user.
type ScreenPrefs struct {
	Filters    map[string]string `yaml:"filters,omitempty" json:"filters,omitempty"`
	Columns    []string          `yaml:"columns,omitempty" json:"columns,omitempty"`
	FieldOrder []string          `yaml:"field_order,omitempty" json:"field_order,omitempty"`
}

// Rule sends the user an alert when an event of the product matches.
type Rule struct {
	ID         string   `yaml:"id" json:"id"`
	Name       string   `yaml:"name" json:"name"`
	Event      string   `yaml:"event" json:"event"`
	Conditions []Filter `yaml:"conditions,omitempty" json:"conditions"`
}

// Change is an applied change of the space, with what it replaced, so it
// can be undone.
type Change struct {
	ID      string `yaml:"id" json:"id"`
	At      string `yaml:"at" json:"at"`
	Summary string `yaml:"summary" json:"summary"`
	// Kind of the change; Before is the space's part it replaced
	// (dashboard, prefs or rule) or the product action's undo data.
	Kind     string `yaml:"kind" json:"kind"`
	Before   any    `yaml:"before,omitempty" json:"-"`
	Target   string `yaml:"target,omitempty" json:"target,omitempty"`
	Undone   bool   `yaml:"undone,omitempty" json:"undone"`
	ByAgent  bool   `yaml:"by_assistant,omitempty" json:"by_assistant"`
	Undoable bool   `yaml:"-" json:"undoable"`
}

// maxChanges is how many applied changes the space remembers.
const maxChanges = 50

// Catalog is what a product lets a user personalise: its sidebar sections,
// its screens with their filters, columns and fields, the routes a user
// may land on and the events a rule may watch.
type Catalog struct {
	Sections []Option `json:"sections"`
	Landings []Option `json:"landings"`
	Screens  []Screen `json:"screens"`
	Events   []Event  `json:"events"`
}

// Option is an id with its label.
type Option struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// Screen is a screen whose defaults a user may set.
type Screen struct {
	ID      string         `json:"id"`
	Label   string         `json:"label"`
	Filters []ScreenFilter `json:"filters,omitempty"`
	Columns []Option       `json:"columns,omitempty"`
	Fields  []Option       `json:"fields,omitempty"`
}

// ScreenFilter is a default filter of a screen and its allowed values.
type ScreenFilter struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Values []Option `json:"values"`
}

// Event is an event a rule may watch and the fields it carries.
type Event struct {
	ID     string   `json:"id"`
	Label  string   `json:"label"`
	Fields []Option `json:"fields"`
}

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)

// WidgetKinds, Aggs, Ops and Formats are the allowed values.
var (
	WidgetKinds = []string{"kpi", "chart", "table", "list"}
	Aggs        = []string{"", "count", "sum", "avg", "min", "max"}
	Ops         = []string{"eq", "ne", "gt", "gte", "lt", "lte", "contains", "in", "empty", "notempty"}
	Formats     = []string{"", "number", "money", "percent", "days", "date", "text"}
	Sizes       = []string{"", "s", "m", "l"}
)

// ValidateDashboard checks a dashboard against the read tools the user has.
func ValidateDashboard(d Dashboard, tools []string) []string {
	var out []string
	if !idRe.MatchString(d.ID) {
		out = append(out, "id: lowercase letters, digits and dashes")
	}
	if strings.TrimSpace(d.Name) == "" || len(d.Name) > 80 {
		out = append(out, "name: 1 to 80 characters")
	}
	if len(d.Widgets) == 0 || len(d.Widgets) > 24 {
		out = append(out, "widgets: 1 to 24")
	}
	out = append(out, validateFilters("filters", d.Filters)...)
	ids := map[string]bool{}
	for i, w := range d.Widgets {
		at := fmt.Sprintf("widgets[%d]", i)
		if !idRe.MatchString(w.ID) || ids[w.ID] {
			out = append(out, at+".id: unique, lowercase letters, digits and dashes")
		}
		ids[w.ID] = true
		if !slices.Contains(WidgetKinds, w.Kind) {
			out = append(out, at+".kind: one of "+strings.Join(WidgetKinds, ", "))
		}
		if strings.TrimSpace(w.Title) == "" {
			out = append(out, at+".title: required")
		}
		if !slices.Contains(tools, w.Source.Tool) {
			out = append(out, fmt.Sprintf("%s.source.tool: %q is not a read tool of this product", at, w.Source.Tool))
		}
		if !slices.Contains(Aggs, w.Agg) {
			out = append(out, at+".agg: one of count, sum, avg, min, max")
		}
		if (w.Agg == "sum" || w.Agg == "avg" || w.Agg == "min" || w.Agg == "max") && w.Field == "" {
			out = append(out, at+".field: required with "+w.Agg)
		}
		if w.Kind == "chart" && w.GroupBy == "" && (w.X == "" || w.Field == "") {
			out = append(out, at+": a chart needs group_by, or x and field")
		}
		if w.Chart != "" && w.Chart != "bar" && w.Chart != "line" {
			out = append(out, at+".chart: bar or line")
		}
		if !slices.Contains(Formats, w.Format) {
			out = append(out, at+".format: number, money, percent, days, date or text")
		}
		if !slices.Contains(Sizes, w.Size) {
			out = append(out, at+".size: s, m or l")
		}
		if w.Limit < 0 || w.Limit > 500 {
			out = append(out, at+".limit: 0 to 500")
		}
		if w.Link != "" && !InternalLink(w.Link) {
			out = append(out, at+".link: a route inside the product, starting with /")
		}
		for j, c := range w.Columns {
			if c.Field == "" || !slices.Contains(Formats, c.Format) {
				out = append(out, fmt.Sprintf("%s.columns[%d]: a field and a known format", at, j))
			}
		}
		out = append(out, validateFilters(at+".filters", w.Filters)...)
	}
	return out
}

func validateFilters(at string, fs []Filter) []string {
	var out []string
	for i, f := range fs {
		if f.Field == "" || !slices.Contains(Ops, f.Op) {
			out = append(out, fmt.Sprintf("%s[%d]: a field and one of %s", at, i, strings.Join(Ops, ", ")))
		}
	}
	return out
}

// InternalLink reports a route inside the product: it starts with one
// slash and carries no scheme.
func InternalLink(s string) bool {
	return strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") && !strings.Contains(s, "\\") && !strings.ContainsAny(s, " \t\n<>\"")
}

// ValidatePrefs checks preferences against the product's catalogue and the
// user's dashboards.
func ValidatePrefs(p Prefs, c Catalog, dashboards []Dashboard) []string {
	var out []string
	has := func(opts []Option, id string) bool {
		return slices.ContainsFunc(opts, func(o Option) bool { return o.ID == id })
	}
	dash := func(id string) bool {
		return slices.ContainsFunc(dashboards, func(d Dashboard) bool { return "dashboard:"+d.ID == id })
	}
	if p.Landing != "" && !has(c.Landings, p.Landing) && !dash(strings.Replace(p.Landing, "/my/dashboards/", "dashboard:", 1)) {
		out = append(out, fmt.Sprintf("landing: %q is not a screen of this product", p.Landing))
	}
	for _, s := range p.Hidden {
		if !has(c.Sections, s) {
			out = append(out, fmt.Sprintf("hidden: %q is not a section", s))
		}
	}
	for _, s := range p.Pinned {
		if !has(c.Sections, s) && !dash(s) {
			out = append(out, fmt.Sprintf("pinned: %q is not a section or a dashboard", s))
		}
	}
	if p.Density != "" && p.Density != "comfortable" && p.Density != "compact" {
		out = append(out, "density: comfortable or compact")
	}
	for id, sp := range p.Screens {
		i := slices.IndexFunc(c.Screens, func(s Screen) bool { return s.ID == id })
		if i < 0 {
			out = append(out, fmt.Sprintf("screens: %q is not a screen with defaults", id))
			continue
		}
		sc := c.Screens[i]
		for k, v := range sp.Filters {
			j := slices.IndexFunc(sc.Filters, func(f ScreenFilter) bool { return f.ID == k })
			if j < 0 {
				out = append(out, fmt.Sprintf("screens.%s.filters: %q is not a filter of %s", id, k, sc.Label))
				continue
			}
			if !has(sc.Filters[j].Values, v) {
				out = append(out, fmt.Sprintf("screens.%s.filters.%s: %q is not a value", id, k, v))
			}
		}
		for _, col := range sp.Columns {
			if !has(sc.Columns, col) {
				out = append(out, fmt.Sprintf("screens.%s.columns: %q is not a column", id, col))
			}
		}
		for _, f := range sp.FieldOrder {
			if !has(sc.Fields, f) {
				out = append(out, fmt.Sprintf("screens.%s.field_order: %q is not a field", id, f))
			}
		}
	}
	return out
}

// ValidateRule checks an alert rule against the product's events.
func ValidateRule(r Rule, c Catalog) []string {
	var out []string
	if !idRe.MatchString(r.ID) {
		out = append(out, "id: lowercase letters, digits and dashes")
	}
	if strings.TrimSpace(r.Name) == "" {
		out = append(out, "name: required")
	}
	i := slices.IndexFunc(c.Events, func(e Event) bool { return e.ID == r.Event })
	if i < 0 {
		return append(out, fmt.Sprintf("event: %q is not an event of this product", r.Event))
	}
	for j, f := range r.Conditions {
		if !slices.ContainsFunc(c.Events[i].Fields, func(o Option) bool { return o.ID == f.Field }) {
			out = append(out, fmt.Sprintf("conditions[%d]: %q is not a field of %s", j, f.Field, r.Event))
		}
	}
	return append(out, validateFilters("conditions", r.Conditions)...)
}

// remember adds a change to the log, newest last, keeping maxChanges.
func (s *Space) remember(c Change) {
	s.Changes = append(s.Changes, c)
	if len(s.Changes) > maxChanges {
		s.Changes = s.Changes[len(s.Changes)-maxChanges:]
	}
}

func (s *Space) dashboard(id string) (int, *Dashboard) {
	for i := range s.Dashboards {
		if s.Dashboards[i].ID == id {
			return i, &s.Dashboards[i]
		}
	}
	return -1, nil
}

func stamp(now time.Time) string { return now.UTC().Format(time.RFC3339) }
