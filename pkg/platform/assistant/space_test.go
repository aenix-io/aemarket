package assistant

import (
	"strings"
	"testing"
)

func TestEvaluateShapes(t *testing.T) {
	result := map[string]any{
		"by_stage": map[string]any{"open": map[string]any{"count": 3.0, "amount": 10.0}, "won": map[string]any{"count": 1.0, "amount": 5.0}},
		"months":   map[string]any{"2026-01": 1.0, "2026-02": 2.5},
		"cash":     "1234.50",
		"rows":     []any{map[string]any{"id": "a", "n": 1.0, "tags": []any{"x"}}, map[string]any{"id": "b", "n": 3.0, "tags": []any{}}},
	}
	kpi := Evaluate(Widget{ID: "k", Kind: "kpi", Source: Source{Path: "cash"}}, result, nil, "me")
	if kpi.Value == nil || *kpi.Value != 1234.5 {
		t.Fatalf("a numeric string is a KPI: %+v", kpi)
	}
	ch := Evaluate(Widget{ID: "c", Kind: "chart", Source: Source{Path: "by_stage"}, X: "key", Field: "amount", Link: "/s/{key}"}, result, nil, "me")
	if len(ch.Points) != 2 || ch.Points[0].Key != "open" || ch.Points[0].Link != "/s/open" {
		t.Fatalf("an object of objects is one row per key: %+v", ch.Points)
	}
	m := Evaluate(Widget{ID: "m", Kind: "chart", Source: Source{Path: "months"}, X: "key", Field: "value"}, result, nil, "me")
	if len(m.Points) != 2 || m.Points[1].Value != 2.5 {
		t.Fatalf("a map of numbers is a series: %+v", m.Points)
	}
	tb := Evaluate(Widget{ID: "t", Kind: "table", Source: Source{Path: "rows"}, Filters: []Filter{{Field: "tags", Op: "contains", Value: "x"}}}, result, nil, "me")
	if tb.Total != 1 || tb.Rows[0].Cells["n"] != 1.0 {
		t.Fatalf("contains on a list: %+v", tb)
	}
	g := Evaluate(Widget{ID: "g", Kind: "list", Source: Source{Path: "rows"}, GroupBy: "id", Agg: "sum", Field: "n"}, result, []Filter{{Field: "n", Op: "gte", Value: 2}, {Field: "absent", Op: "eq", Value: 1}}, "me")
	if g.Total != 1 || g.Rows[0].Cells["key"] != "b" {
		t.Fatalf("a dashboard filter applies where the field is: %+v", g)
	}
	bad := Evaluate(Widget{ID: "x", Kind: "kpi", Source: Source{Path: "nope"}}, result, nil, "me")
	if bad.Error == "" {
		t.Fatal("a missing path is an error")
	}
	if fill("https://evil/{id}", map[string]any{"id": "1"}) != "" || fill("/d/{id}", map[string]any{"id": "a/b"}) != "/d/a%2Fb" {
		t.Fatal("links stay inside the product and are escaped")
	}
}

func TestMatchOps(t *testing.T) {
	row := map[string]any{"owner": "alice", "amount": "50000", "stage": "Won", "empty": ""}
	cases := []struct {
		f    Filter
		want bool
	}{
		{Filter{Field: "owner", Op: "eq", Value: "me"}, true},
		{Filter{Field: "stage", Op: "eq", Value: "won"}, true},
		{Filter{Field: "amount", Op: "gt", Value: 49999}, true},
		{Filter{Field: "amount", Op: "lt", Value: 49999}, false},
		{Filter{Field: "owner", Op: "in", Value: []any{"bob", "me"}}, true},
		{Filter{Field: "empty", Op: "empty"}, true},
		{Filter{Field: "missing", Op: "notempty"}, false},
		{Filter{Field: "missing", Op: "ne", Value: "x"}, true},
		{Filter{Field: "owner", Op: "contains", Value: "LIC"}, true},
	}
	for _, c := range cases {
		if got := Match(row, c.f, "alice"); got != c.want {
			t.Errorf("%+v = %v", c.f, got)
		}
	}
}

func TestValidatePrefsAndPatch(t *testing.T) {
	cat := (&testProduct{}).product().Catalog
	dash := []Dashboard{{ID: "mine"}}
	ok := Prefs{Landing: "/my/dashboards/mine", Hidden: []string{"sales"}, Pinned: []string{"crm", "dashboard:mine"}, Density: "compact",
		Screens: map[string]ScreenPrefs{"deals": {Filters: map[string]string{"owner": "me"}, Columns: []string{"amount"}, FieldOrder: []string{"stage", "amount"}}}}
	if p := ValidatePrefs(ok, cat, dash); len(p) != 0 {
		t.Fatal(p)
	}
	bad := Prefs{Landing: "https://x", Density: "huge", Screens: map[string]ScreenPrefs{"deals": {Filters: map[string]string{"owner": "everyone"}, Columns: []string{"x"}}, "nope": {}}}
	if p := ValidatePrefs(bad, cat, dash); len(p) != 5 {
		t.Fatalf("%d problems: %s", len(p), strings.Join(p, "; "))
	}
	land := "/crm/deals"
	next := PrefsPatch{Landing: &land, Screens: map[string]*ScreenPrefs{"deals": nil}}.Apply(ok)
	if next.Landing != land || len(next.Screens) != 0 || len(ok.Screens) != 1 || next.Density != "compact" {
		t.Fatalf("patch: %+v (old %+v)", next, ok)
	}
}

func TestValidateDashboard(t *testing.T) {
	d := Dashboard{ID: "Bad ID", Name: "", Widgets: []Widget{{ID: "a", Kind: "pie", Source: Source{Tool: "x"}, Agg: "sum", Link: "//evil"}, {ID: "a", Kind: "chart", Title: "t", Source: Source{Tool: "deals"}}}}
	p := strings.Join(ValidateDashboard(d, []string{"deals"}), "\n")
	for _, want := range []string{"id:", "name:", "kind:", "title:", "not a read tool", "field: required with sum", "link:", "unique", "a chart needs"} {
		if !strings.Contains(p, want) {
			t.Errorf("missing %q in\n%s", want, p)
		}
	}
}

func TestUndoableOnlyLatestOfATarget(t *testing.T) {
	ch := Undoable([]Change{{ID: "1", Kind: "dashboard", Target: "a"}, {ID: "2", Kind: "delete_dashboard", Target: "a"}, {ID: "3", Kind: "prefs"}, {ID: "4", Kind: "prefs", Undone: true}})
	if ch[0].Undoable || !ch[1].Undoable || !ch[2].Undoable || ch[3].Undoable {
		t.Fatalf("%+v", ch)
	}
}
