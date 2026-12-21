package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"gopkg.in/yaml.v3"
)

// PrefsPatch changes some preferences: a field left out stays; a screen
// set to null drops its defaults.
type PrefsPatch struct {
	Landing *string                 `json:"landing,omitempty"`
	Hidden  *[]string               `json:"hidden,omitempty"`
	Pinned  *[]string               `json:"pinned,omitempty"`
	Density *string                 `json:"density,omitempty"`
	Screens map[string]*ScreenPrefs `json:"screens,omitempty"`
}

// Apply returns the preferences with the patch applied.
func (p PrefsPatch) Apply(old Prefs) Prefs {
	out := old
	out.Hidden = slices.Clone(old.Hidden)
	out.Pinned = slices.Clone(old.Pinned)
	if p.Landing != nil {
		out.Landing = *p.Landing
	}
	if p.Hidden != nil {
		out.Hidden = *p.Hidden
	}
	if p.Pinned != nil {
		out.Pinned = *p.Pinned
	}
	if p.Density != nil {
		out.Density = *p.Density
	}
	if len(p.Screens) > 0 {
		screens := map[string]ScreenPrefs{}
		for k, v := range old.Screens {
			screens[k] = v
		}
		for k, v := range p.Screens {
			if v == nil {
				delete(screens, k)
			} else {
				screens[k] = *v
			}
		}
		out.Screens = screens
	}
	return out
}

// decodeStrict decodes JSON and refuses unknown fields, so a misspelt
// field is reported to the model instead of being dropped.
func decodeStrict(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v)
}

func names(ts []Tool) []string {
	out := make([]string, 0, len(ts))
	for _, t := range ts {
		out = append(out, t.Name)
	}
	return out
}

// evaluate runs a dashboard's widgets for the caller; a tool called with
// the same arguments twice is called once.
func (a *Assistant) evaluate(ctx context.Context, c Caller, read []Tool, d Dashboard) []WidgetData {
	cache := map[string]any{}
	errs := map[string]error{}
	out := make([]WidgetData, 0, len(d.Widgets))
	for _, w := range d.Widgets {
		key, _ := json.Marshal([]any{w.Source.Tool, w.Source.Args})
		k := string(key)
		if _, done := cache[k]; !done && errs[k] == nil {
			i := slices.IndexFunc(read, func(t Tool) bool { return t.Name == w.Source.Tool })
			if i < 0 {
				errs[k] = fmt.Errorf("%s is not available to this account", w.Source.Tool)
			} else {
				args, _ := json.Marshal(w.Source.Args)
				if w.Source.Args == nil {
					args = []byte("{}")
				}
				v, err := read[i].Run(ctx, args)
				if err != nil {
					errs[k] = err
				} else {
					cache[k] = v
				}
			}
		}
		if err := errs[k]; err != nil {
			out = append(out, WidgetData{ID: w.ID, Kind: w.Kind, Title: w.Title, Size: w.Size, Error: err.Error()})
			continue
		}
		out = append(out, Evaluate(w, cache[k], d.Filters, c.Login))
	}
	return out
}

// DashboardData evaluates one of the caller's dashboards.
func (a *Assistant) DashboardData(ctx context.Context, c Caller, id string) ([]WidgetData, error) {
	s, err := a.cfg.Spaces.Get(c.Login)
	if err != nil {
		return nil, err
	}
	_, d := s.dashboard(id)
	if d == nil {
		return nil, ErrNotFound
	}
	set, err := a.cfg.Product.Tools(ctx, c)
	if err != nil {
		return nil, err
	}
	defer set.Close()
	return a.evaluate(ctx, c, set.Tools, *d), nil
}

// ReadToolNames are the read tools the caller has.
func (a *Assistant) ReadToolNames(ctx context.Context, c Caller) ([]string, error) {
	set, err := a.cfg.Product.Tools(ctx, c)
	if err != nil {
		return nil, err
	}
	defer set.Close()
	return names(set.Tools), nil
}

// reshape round-trips a stored Before value (decoded from YAML as maps)
// into its type.
func reshape(v any, into any) error {
	raw, err := yaml.Marshal(v)
	if err != nil {
		return err
	}
	return yaml.Unmarshal(raw, into)
}
