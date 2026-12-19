package assistant

import (
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// WidgetData is a widget evaluated for one user: a value (KPI), points
// (chart) or rows (table, list), each with its link.
type WidgetData struct {
	ID     string     `json:"id"`
	Kind   string     `json:"kind"`
	Title  string     `json:"title"`
	Size   string     `json:"size,omitempty"`
	Format string     `json:"format,omitempty"`
	Chart  string     `json:"chart,omitempty"`
	Value  *float64   `json:"value,omitempty"`
	Text   string     `json:"text,omitempty"`
	Link   string     `json:"link,omitempty"`
	Points []Point    `json:"points,omitempty"`
	Cols   []Column   `json:"columns,omitempty"`
	Rows   []TableRow `json:"rows,omitempty"`
	// Total is how many rows matched before the limit.
	Total int    `json:"total"`
	Error string `json:"error,omitempty"`
}

// Point is a chart's bar or point.
type Point struct {
	Key   string  `json:"key"`
	Value float64 `json:"value"`
	Link  string  `json:"link,omitempty"`
}

// TableRow is a row of a table or a list: its cells by field and its link.
type TableRow struct {
	Cells map[string]any `json:"cells"`
	Link  string         `json:"link,omitempty"`
}

// Lookup reads a dot path (deals.0.title, pipeline.by_stage) in a decoded
// JSON value; "" is the value itself.
func Lookup(v any, path string) (any, bool) {
	if path == "" {
		return v, true
	}
	for _, part := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			n, ok := x[part]
			if !ok {
				return nil, false
			}
			v = n
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// rowsOf turns the value at a widget's path into rows: a list is its
// items, an object of objects is one row per key (with key set), a single
// object is one row.
func rowsOf(v any) []map[string]any {
	switch x := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(x))
		for _, it := range x {
			if m, ok := it.(map[string]any); ok {
				out = append(out, m)
			} else {
				out = append(out, map[string]any{"value": it})
			}
		}
		return out
	case map[string]any:
		allObj := len(x) > 0
		for _, it := range x {
			if _, ok := it.(map[string]any); !ok {
				allObj = false
				break
			}
		}
		if !allObj {
			keys := sortedKeys(x)
			if allNumbers(x) {
				out := make([]map[string]any, 0, len(x))
				for _, k := range keys {
					out = append(out, map[string]any{"key": k, "value": x[k]})
				}
				return out
			}
			return []map[string]any{x}
		}
		out := make([]map[string]any, 0, len(x))
		for _, k := range sortedKeys(x) {
			m := map[string]any{"key": k}
			for kk, vv := range x[k].(map[string]any) {
				m[kk] = vv
			}
			out = append(out, m)
		}
		return out
	case nil:
		return nil
	default:
		return []map[string]any{{"value": x}}
	}
}

func allNumbers(m map[string]any) bool {
	for _, v := range m {
		if _, ok := num(v); !ok {
			return false
		}
	}
	return len(m) > 0
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// num reads a number: JSON numbers and numeric strings ("12.50", the
// decimal amounts the products send as strings).
func num(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	case bool:
		return 0, false
	}
	return 0, false
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// Match reports whether a row passes a filter; me is the user's login.
func Match(row map[string]any, f Filter, me string) bool {
	got, ok := Lookup(row, f.Field)
	want := f.Value
	if s, isStr := want.(string); isStr && s == "me" {
		want = me
	}
	switch f.Op {
	case "empty":
		return !ok || text(got) == "" || text(got) == "[]" || text(got) == "{}"
	case "notempty":
		return ok && text(got) != "" && text(got) != "[]" && text(got) != "{}"
	}
	if !ok {
		return f.Op == "ne"
	}
	switch f.Op {
	case "eq", "ne":
		eq := text(got) == text(want)
		if a, ok1 := num(got); ok1 {
			if b, ok2 := num(want); ok2 {
				eq = a == b
			}
		}
		if !eq && strings.EqualFold(text(got), text(want)) {
			eq = true
		}
		return eq == (f.Op == "eq")
	case "gt", "gte", "lt", "lte":
		a, ok1 := num(got)
		b, ok2 := num(want)
		if !ok1 || !ok2 {
			c := strings.Compare(text(got), text(want))
			return cmpOK(f.Op, float64(c), 0)
		}
		return cmpOK(f.Op, a, b)
	case "contains":
		if list, isList := got.([]any); isList {
			for _, it := range list {
				if strings.EqualFold(text(it), text(want)) {
					return true
				}
			}
			return false
		}
		return strings.Contains(strings.ToLower(text(got)), strings.ToLower(text(want)))
	case "in":
		list, _ := want.([]any)
		for _, it := range list {
			if s, isStr := it.(string); isStr && s == "me" {
				it = me
			}
			if strings.EqualFold(text(got), text(it)) {
				return true
			}
		}
		return false
	}
	return false
}

func cmpOK(op string, a, b float64) bool {
	switch op {
	case "gt":
		return a > b
	case "gte":
		return a >= b
	case "lt":
		return a < b
	default:
		return a <= b
	}
}

var holeRe = regexp.MustCompile(`\{([a-zA-Z0-9_.]+)\}`)

// fill puts a row's fields in a link template; a hole the row lacks makes
// no link.
func fill(tmpl string, row map[string]any) string {
	if tmpl == "" {
		return ""
	}
	missing := false
	out := holeRe.ReplaceAllStringFunc(tmpl, func(h string) string {
		v, ok := Lookup(row, h[1:len(h)-1])
		if !ok || text(v) == "" {
			missing = true
			return ""
		}
		return url.PathEscape(text(v))
	})
	if missing || !InternalLink(out) {
		return ""
	}
	return out
}

func aggregate(rows []map[string]any, agg, field string) float64 {
	if agg == "" || agg == "count" {
		if field == "" {
			return float64(len(rows))
		}
	}
	var vals []float64
	for _, r := range rows {
		v, ok := Lookup(r, field)
		if !ok {
			continue
		}
		if f, ok := num(v); ok {
			vals = append(vals, f)
		}
	}
	switch agg {
	case "", "count":
		return float64(len(vals))
	case "sum", "avg":
		s := 0.0
		for _, v := range vals {
			s += v
		}
		if agg == "avg" {
			if len(vals) == 0 {
				return 0
			}
			return s / float64(len(vals))
		}
		return s
	case "min", "max":
		if len(vals) == 0 {
			return 0
		}
		m := vals[0]
		for _, v := range vals[1:] {
			if (agg == "min" && v < m) || (agg == "max" && v > m) {
				m = v
			}
		}
		return m
	}
	return 0
}

// Evaluate shapes a tool's result into a widget's data for the user me,
// with the dashboard's filters applied to rows that carry their fields.
func Evaluate(w Widget, result any, dashFilters []Filter, me string) WidgetData {
	out := WidgetData{ID: w.ID, Kind: w.Kind, Title: w.Title, Size: w.Size, Format: w.Format, Chart: w.Chart, Cols: w.Columns}
	v, ok := Lookup(result, w.Source.Path)
	if !ok {
		out.Error = fmt.Sprintf("the result has no %q", w.Source.Path)
		return out
	}
	// A KPI on a single number is that number.
	if w.Kind == "kpi" && w.GroupBy == "" {
		if f, isNum := num(v); isNum && w.Field == "" {
			out.Value = &f
			out.Link = w.Link
			if !InternalLink(out.Link) {
				out.Link = ""
			}
			return out
		}
		if m, isMap := v.(map[string]any); isMap && w.Field != "" {
			if fv, found := Lookup(m, w.Field); found {
				if f, isNum := num(fv); isNum {
					out.Value = &f
					out.Link = fill(w.Link, m)
					return out
				}
			}
		}
	}
	rows := filterRows(rowsOf(v), w.Filters, dashFilters, me)
	out.Total = len(rows)
	switch w.Kind {
	case "kpi":
		f := aggregate(rows, w.Agg, w.Field)
		out.Value = &f
		out.Link = w.Link
		if strings.Contains(w.Link, "{") || !InternalLink(w.Link) {
			out.Link = ""
		}
		return out
	case "chart":
		out.Points = chartPoints(rows, w)
		return out
	}
	out.Cols, out.Rows = tableRows(rows, w)
	if w.GroupBy != "" {
		out.Total = len(out.Rows)
	}
	limit := w.Limit
	if limit == 0 {
		limit = 50
	}
	if len(out.Rows) > limit {
		out.Rows = out.Rows[:limit]
	}
	return out
}

// chartPoints are a chart's points: grouped, or one per row.
func chartPoints(rows []map[string]any, w Widget) []Point {
	var pts []Point
	if w.GroupBy != "" {
		pts = group(rows, w)
	} else {
		for _, r := range rows {
			x, _ := Lookup(r, w.X)
			y, _ := Lookup(r, w.Field)
			f, _ := num(y)
			pts = append(pts, Point{Key: text(x), Value: f, Link: fill(w.Link, r)})
		}
	}
	if w.Sort == "value" {
		sort.SliceStable(pts, func(i, j int) bool {
			if w.Desc {
				return pts[i].Value > pts[j].Value
			}
			return pts[i].Value < pts[j].Value
		})
	}
	if w.Limit > 0 && len(pts) > w.Limit {
		pts = pts[:w.Limit]
	}
	return pts
}

// tableRows are a table's or a list's columns and rows: grouped, or the
// rows sorted with the chosen (or guessed) columns.
func tableRows(rows []map[string]any, w Widget) ([]Column, []TableRow) {
	var out []TableRow
	if w.GroupBy != "" {
		label := w.Field
		if label == "" {
			label = "count"
		}
		for _, p := range group(rows, w) {
			out = append(out, TableRow{Cells: map[string]any{"key": p.Key, "value": p.Value}, Link: p.Link})
		}
		return []Column{{Field: "key", Label: w.GroupBy}, {Field: "value", Label: label, Format: w.Format}}, out
	}
	if w.Sort != "" {
		sort.SliceStable(rows, func(i, j int) bool {
			a, _ := Lookup(rows[i], w.Sort)
			b, _ := Lookup(rows[j], w.Sort)
			if w.Desc {
				return lessAny(b, a)
			}
			return lessAny(a, b)
		})
	}
	cols := w.Columns
	if len(cols) == 0 {
		cols = guessColumns(rows)
	}
	for _, r := range rows {
		cells := map[string]any{}
		for _, c := range cols {
			v, _ := Lookup(r, c.Field)
			cells[c.Field] = v
		}
		out = append(out, TableRow{Cells: cells, Link: fill(w.Link, r)})
	}
	return cols, out
}

// filterRows keeps the rows that pass the widget's filters and the
// dashboard's; a dashboard filter applies only where its field is.
func filterRows(rows []map[string]any, own, dash []Filter, me string) []map[string]any {
	filters := append(append([]Filter{}, own...), dash...)
	kept := rows[:0:0]
	for _, r := range rows {
		pass := true
		for i, f := range filters {
			if i >= len(own) {
				if _, has := Lookup(r, f.Field); !has {
					continue
				}
			}
			if !Match(r, f, me) {
				pass = false
				break
			}
		}
		if pass {
			kept = append(kept, r)
		}
	}
	return kept
}

func group(rows []map[string]any, w Widget) []Point {
	keys := []string{}
	by := map[string][]map[string]any{}
	for _, r := range rows {
		v, _ := Lookup(r, w.GroupBy)
		k := text(v)
		if k == "" {
			k = "(none)"
		}
		if _, seen := by[k]; !seen {
			keys = append(keys, k)
		}
		by[k] = append(by[k], r)
	}
	out := make([]Point, 0, len(keys))
	for _, k := range keys {
		link := ""
		if k != "(none)" {
			link = fill(w.Link, map[string]any{"key": k})
		}
		out = append(out, Point{Key: k, Value: aggregate(by[k], w.Agg, w.Field), Link: link})
	}
	return out
}

func lessAny(a, b any) bool {
	x, ok1 := num(a)
	y, ok2 := num(b)
	if ok1 && ok2 {
		return x < y
	}
	return text(a) < text(b)
}

// guessColumns picks up to five scalar fields of the first row, the name
// or title first.
func guessColumns(rows []map[string]any) []Column {
	if len(rows) == 0 {
		return nil
	}
	pref := []string{"name", "title", "label", "key"}
	var out []Column
	seen := map[string]bool{}
	for _, p := range pref {
		if v, ok := rows[0][p]; ok && scalar(v) {
			out = append(out, Column{Field: p})
			seen[p] = true
		}
	}
	for _, k := range sortedKeys(rows[0]) {
		if len(out) >= 5 {
			break
		}
		if seen[k] || k == "id" || !scalar(rows[0][k]) {
			continue
		}
		out = append(out, Column{Field: k})
	}
	return out
}

func scalar(v any) bool {
	switch v.(type) {
	case string, float64, bool, nil:
		return true
	}
	return false
}
