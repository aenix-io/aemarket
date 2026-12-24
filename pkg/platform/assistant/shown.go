package assistant

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// A proposal is applied on the strength of what the user reads. So an
// action takes only the input its tool advertises, whatever the product's
// own structure would accept, and the platform's proposals list every part
// of the change.

// checkInput refuses an input that does not fit the action's schema. A field
// the schema does not name is an error also when the schema does not say so.
func (act Action) checkInput(raw json.RawMessage) error {
	var s jsonschema.Schema
	if err := json.Unmarshal(act.InputSchema, &s); err != nil {
		return fmt.Errorf("the schema of %s does not read: %w", act.Name, err)
	}
	if s.AdditionalProperties == nil {
		s.AdditionalProperties = &jsonschema.Schema{Not: &jsonschema.Schema{}}
	}
	known, err := s.Resolve(nil)
	if err != nil {
		return fmt.Errorf("the schema of %s does not read: %w", act.Name, err)
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the input is not a JSON object: %w", err)
	}
	if err := known.Validate(in); err != nil {
		return fmt.Errorf("the input of %s is not what the tool describes: %w", act.Name, err)
	}
	return nil
}

// label is how a catalogue names an id; the id itself when it does not.
func label(of []Option, id string) string {
	if i := slices.IndexFunc(of, func(o Option) bool { return o.ID == id }); i >= 0 {
		return of[i].Label
	}
	return id
}

func labels(of []Option, ids []string) string {
	if len(ids) == 0 {
		return "none"
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = label(of, id)
	}
	return strings.Join(out, ", ")
}

func eventOptions(c Catalog) []Option {
	out := make([]Option, len(c.Events))
	for i, e := range c.Events {
		out[i] = Option{ID: e.ID, Label: e.Label}
	}
	return out
}

func filterWords(fs []Filter) []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.Field + " " + f.Op
		if f.Value != nil {
			out[i] += fmt.Sprintf(" %v", f.Value)
		}
	}
	return out
}

// dashboardWords is the summary of a proposed dashboard.
func dashboardWords(verb string, d Dashboard) string {
	out := fmt.Sprintf("%s the dashboard “%s” with %d widgets", verb, d.Name, len(d.Widgets))
	if d.Pinned {
		out += ", pinned to the sidebar"
	}
	return out
}

// dashboardDetails are the parts of a proposed dashboard.
func dashboardDetails(d Dashboard) []string {
	out := make([]string, 0, len(d.Widgets)+1)
	for _, w := range d.Widgets {
		out = append(out, fmt.Sprintf("%s (%s)", w.Title, w.Kind))
	}
	if len(d.Filters) > 0 {
		out = append(out, "Every widget shows only: "+strings.Join(filterWords(d.Filters), ", "))
	}
	return out
}

// patchDetails are the settings a proposed patch changes, each with its new
// value. The summary of such a proposal is the assistant's own sentence.
func patchDetails(p PrefsPatch, c Catalog, dashboards []Dashboard) []string {
	pins, landings := slices.Clone(c.Sections), slices.Clone(c.Landings)
	for _, d := range dashboards {
		pins = append(pins, Option{ID: "dashboard:" + d.ID, Label: "the dashboard “" + d.Name + "”"})
		landings = append(landings, Option{ID: "/my/dashboards/" + d.ID, Label: "the dashboard “" + d.Name + "”"})
	}
	var out []string
	if p.Landing != nil {
		at := "as usual"
		if *p.Landing != "" {
			at = label(landings, *p.Landing)
		}
		out = append(out, "First screen: "+at)
	}
	if p.Hidden != nil {
		out = append(out, "Hidden in the sidebar: "+labels(c.Sections, *p.Hidden))
	}
	if p.Pinned != nil {
		out = append(out, "Pinned in the sidebar: "+labels(pins, *p.Pinned))
	}
	if p.Density != nil {
		density := *p.Density
		if density == "" {
			density = "as usual"
		}
		out = append(out, "Density: "+density)
	}
	for _, id := range slices.Sorted(maps.Keys(p.Screens)) {
		out = append(out, screenDetails(id, p.Screens[id], c)...)
	}
	return out
}

func screenDetails(id string, p *ScreenPrefs, c Catalog) []string {
	screen := Screen{ID: id, Label: id}
	if i := slices.IndexFunc(c.Screens, func(s Screen) bool { return s.ID == id }); i >= 0 {
		screen = c.Screens[i]
	}
	if p == nil || len(p.Filters)+len(p.Columns)+len(p.FieldOrder) == 0 {
		return []string{screen.Label + ": without defaults of your own"}
	}
	var out []string
	for _, k := range slices.Sorted(maps.Keys(p.Filters)) {
		f := ScreenFilter{ID: k, Label: k}
		if i := slices.IndexFunc(screen.Filters, func(f ScreenFilter) bool { return f.ID == k }); i >= 0 {
			f = screen.Filters[i]
		}
		out = append(out, fmt.Sprintf("%s, %s: %s", screen.Label, f.Label, label(f.Values, p.Filters[k])))
	}
	if len(p.Columns) > 0 {
		out = append(out, screen.Label+", columns: "+labels(screen.Columns, p.Columns))
	}
	if len(p.FieldOrder) > 0 {
		out = append(out, screen.Label+", order of the fields: "+labels(screen.Fields, p.FieldOrder))
	}
	return out
}
