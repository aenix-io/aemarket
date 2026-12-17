package sales

import (
	"strings"
	"testing"
)

func TestCheckView(t *testing.T) {
	big := map[string]any{"x": strings.Repeat("a", MaxViewState)}
	for _, tc := range []struct {
		name string
		v    SavedView
		err  string
	}{
		{"ok", SavedView{ID: "all-open", Entity: "deal", Name: " All open ", Layout: "table"}, ""},
		{"board", SavedView{ID: "b", Entity: "deal", Name: "Board", Layout: "board", State: map[string]any{"pipeline": "p1"}}, ""},
		{"bad id", SavedView{ID: "a/b", Entity: "deal", Name: "x"}, "view id"},
		{"empty id", SavedView{Entity: "deal", Name: "x"}, "view id"},
		{"unknown list", SavedView{ID: "a", Entity: "invoice", Name: "x"}, "unknown list"},
		{"no name", SavedView{ID: "a", Entity: "deal", Name: "  "}, "needs a name"},
		{"long name", SavedView{ID: "a", Entity: "deal", Name: strings.Repeat("n", 81)}, "at most 80"},
		{"layout", SavedView{ID: "a", Entity: "deal", Name: "x", Layout: "calendar"}, "table or board"},
		{"big state", SavedView{ID: "a", Entity: "deal", Name: "x", State: big}, "bytes, at most"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := tc.v
			err := CheckView(&v)
			if tc.err == "" {
				if err != nil {
					t.Fatal(err)
				}
				if v.Name != strings.TrimSpace(tc.v.Name) {
					t.Fatalf("name %q", v.Name)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("want %q, got %v", tc.err, err)
			}
		})
	}
}

func TestVisibleViews(t *testing.T) {
	all := []SavedView{
		{ID: "c", Entity: "deal", Name: "Zeta", Shared: true},
		{ID: "a", Entity: "deal", Name: "mine", Owner: "tim"},
		{ID: "b", Entity: "deal", Name: "theirs", Owner: "kvaps"},
		{ID: "d", Entity: "company", Name: "Other list", Shared: true},
		{ID: "e", Entity: "deal", Name: "Alpha", Shared: true, Order: 5},
	}
	got := VisibleViews(all, "deal", "tim")
	var ids []string
	for _, v := range got {
		ids = append(ids, v.ID)
	}
	if strings.Join(ids, ",") != "a,c,e" {
		t.Fatalf("views %v", ids)
	}
	if !CanChangeView(all[0], "kvaps") || CanChangeView(all[1], "kvaps") || !CanChangeView(all[1], "tim") {
		t.Fatal("a shared view is anyone's, a personal one its owner's")
	}
}

func TestCleanPersonRoles(t *testing.T) {
	people := []string{"anna", "max"}
	got, err := CleanPersonRoles(map[string][]string{"anna": {"champion", "champion", " technical "}, "max": {}, "gone": {"finance"}}, people)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || strings.Join(got["anna"], ",") != "champion,technical" {
		t.Fatalf("roles %v", got)
	}
	if _, err := CleanPersonRoles(map[string][]string{"anna": {"boss"}}, people); err == nil || !strings.Contains(err.Error(), "unknown role") {
		t.Fatalf("an unknown role: %v", err)
	}
	if got, err := CleanPersonRoles(nil, people); err != nil || got != nil {
		t.Fatalf("no roles: %v %v", got, err)
	}
}

func TestCleanKeyFields(t *testing.T) {
	got, err := CleanKeyFields([]string{" amount ", "", "amount", "expected_close"})
	if err != nil || strings.Join(got, ",") != "amount,expected_close" {
		t.Fatalf("keys %v %v", got, err)
	}
	if _, err := CleanKeyFields([]string{"a", "b", "c", "d", "e", "f"}); err == nil {
		t.Fatal("six key fields")
	}
}
