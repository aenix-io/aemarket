package sales

import (
	"reflect"
	"strings"
	"testing"
)

func TestValidateViews(t *testing.T) {
	col := []ViewColumn{{Key: "name", Width: 200}}
	cases := []struct {
		name   string
		entity string
		views  []SavedView
		want   string
	}{
		{"fine", "company", []SavedView{{ID: "a", Name: "All", Columns: col, Sorts: []ViewSort{{Field: "name", Dir: "desc"}}}}, ""},
		{"unknown list", "planet", nil, "unknown list"},
		{"no id", "company", []SavedView{{Name: "All", Columns: col}}, "an id is required"},
		{"same id", "company", []SavedView{{ID: "a", Name: "x", Columns: col}, {ID: "a", Name: "y", Columns: col}}, "used twice"},
		{"no name", "person", []SavedView{{ID: "a", Columns: col}}, "a name is required"},
		{"no columns", "person", []SavedView{{ID: "a", Name: "x"}}, "at least one column"},
		{"bad sort", "person", []SavedView{{ID: "a", Name: "x", Columns: col, Sorts: []ViewSort{{Field: "name", Dir: "up"}}}}, "asc or desc"},
		{"bad filter", "person", []SavedView{{ID: "a", Name: "x", Columns: col, Filters: []ViewFilter{{Field: "name"}}}}, "an operator"},
		{"two defaults", "deal", []SavedView{{ID: "a", Name: "x", Columns: col, Default: true}, {ID: "b", Name: "y", Columns: col, Default: true}}, "only one view"},
	}
	for _, c := range cases {
		got := strings.Join(ValidateViews(c.entity, c.views), "; ")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestViewsForAndReplace(t *testing.T) {
	all := []SavedView{
		{ID: "s", Entity: "company", Name: "Shared", Shared: true},
		{ID: "t", Entity: "company", Name: "Tim's", Owner: "tim"},
		{ID: "k", Entity: "company", Name: "Kvaps's", Owner: "kvaps"},
		{ID: "p", Entity: "person", Name: "People", Shared: true},
	}
	ids := func(vs []SavedView) []string {
		out := []string{}
		for _, v := range vs {
			out = append(out, v.ID)
		}
		return out
	}
	if got := ids(ViewsFor(all, "company", "tim")); !reflect.DeepEqual(got, []string{"s", "t"}) {
		t.Fatalf("tim sees: %v", got)
	}
	next := ReplaceViews(all, "company", "tim", []SavedView{{ID: "t2", Name: "New mine", Owner: "kvaps"}, {ID: "s", Name: "Shared", Shared: true, Owner: "x"}})
	if got := ids(next); !reflect.DeepEqual(got, []string{"k", "p", "t2", "s"}) {
		t.Fatalf("after tim's edit: %v", got)
	}
	if next[2].Owner != "tim" || next[2].Entity != "company" || next[3].Owner != "" {
		t.Fatalf("owners: %+v", next)
	}
	if got := ids(ViewsFor(next, "company", "kvaps")); !reflect.DeepEqual(got, []string{"k", "s"}) {
		t.Fatalf("kvaps keeps his own: %v", got)
	}
}

func TestViewLayoutAndRemove(t *testing.T) {
	cols := []ViewColumn{{Key: "title", Width: 200}}
	if p := ValidateViews("deal", []SavedView{{ID: "b", Name: "Board", Columns: cols, Layout: "board"}}); len(p) != 0 {
		t.Fatalf("a board view: %v", p)
	}
	if p := ValidateViews("deal", []SavedView{{ID: "b", Name: "Board", Columns: cols, Layout: "gallery"}}); len(p) != 1 {
		t.Fatalf("an unknown layout: %v", p)
	}
	all := []SavedView{
		{ID: "s", Entity: "deal", Shared: true},
		{ID: "m", Entity: "deal", Owner: "tim"},
		{ID: "m", Entity: "company", Owner: "tim"},
	}
	if _, ok := RemoveView(all, "deal", "kvaps", "m"); ok {
		t.Fatal("another person's personal view")
	}
	left, ok := RemoveView(all, "deal", "tim", "m")
	if !ok || len(left) != 2 || left[1].Entity != "company" {
		t.Fatalf("left %+v", left)
	}
	if left, ok = RemoveView(all, "deal", "kvaps", "s"); !ok || len(left) != 2 {
		t.Fatalf("a shared view: %+v", left)
	}
}
