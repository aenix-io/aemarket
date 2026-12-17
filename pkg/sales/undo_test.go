package sales

import (
	"reflect"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestRecordSetKeepsIDsInYAML(t *testing.T) {
	in := UndoEntry{Kind: UndoDelete, Summary: "delete deal Acme", At: "2026-12-01T10:00:00Z", By: "tim",
		Before: RecordSet{Deals: []Deal{{ID: "d1", Title: "Acme"}}, Activities: []Activity{{ID: "a1", Subject: "Call", DealID: "d1"}}},
		After:  RecordSet{Activities: []Activity{{ID: "a1", Subject: "Call"}}}}
	raw, err := yaml.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out UndoEntry
	if err := yaml.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out.Before.Deals[0].ID != "d1" || out.Before.Activities[0].ID != "a1" || out.After.Activities[0].ID != "a1" || out.Before.Activities[0].DealID != "d1" {
		t.Fatalf("%s\n%+v", raw, out)
	}
}

func TestPlanRevert(t *testing.T) {
	e := UndoEntry{Kind: UndoDelete,
		Before: RecordSet{
			Deals:      []Deal{{ID: "d1", Title: "Acme"}, {ID: "d2", Title: "Back"}},
			Activities: []Activity{{ID: "a1", Subject: "Call", DealID: "d1"}, {ID: "a2", Subject: "Mail", DealID: "d1"}, {ID: "a3", Subject: "Gone", DealID: "d1"}},
		},
		After: RecordSet{Activities: []Activity{{ID: "a1", Subject: "Call"}, {ID: "a2", Subject: "Mail"}, {ID: "a3", Subject: "Gone"}}},
	}
	cur := RecordSet{
		Deals: []Deal{{ID: "d2", Title: "Back"}}, // came back with its id
		// a1 as the delete left it; a2 edited since; a3 deleted since
		Activities: []Activity{{ID: "a1", Subject: "Call"}, {ID: "a2", Subject: "Mail", Done: true}},
	}
	p := PlanRevert(e, cur)
	if len(p.Put.Deals) != 1 || p.Put.Deals[0].ID != "d1" || len(p.Put.Activities) != 1 || p.Put.Activities[0].DealID != "d1" {
		t.Fatalf("put: %+v", p.Put)
	}
	want := []string{"activity Gone was deleted since", "activity Mail was edited since", "deal Back exists again"}
	if !reflect.DeepEqual(p.Skipped, want) {
		t.Fatalf("skipped: %v", p.Skipped)
	}
}

func TestUndoEntryWindow(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	del := UndoEntry{Kind: UndoDelete, At: at.Format(time.RFC3339)}
	bulk := UndoEntry{Kind: UndoBulk, At: at.Format(time.RFC3339)}
	for _, c := range []struct {
		e          UndoEntry
		after      time.Duration
		reversible bool
	}{
		{del, 29 * 24 * time.Hour, true}, {del, 30 * 24 * time.Hour, false},
		{bulk, 6 * 24 * time.Hour, true}, {bulk, 7 * 24 * time.Hour, false},
	} {
		if got := c.e.Reversible(at.Add(c.after)); got != c.reversible || c.e.Expired(at.Add(c.after)) == got {
			t.Errorf("%s after %v: %v", c.e.Kind, c.after, got)
		}
	}
	r := del
	r.RevertedAt = "x"
	if r.Reversible(at) {
		t.Error("a reverted entry is not reversible again")
	}
}
