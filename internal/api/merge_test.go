package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestMergeOverHTTP: the duplicates list, a preview, a merge refused on an
// old version with 409 recordChanged, the merge, the old address opening
// the survivor, and the undo from the Trash.
func TestMergeOverHTTP(t *testing.T) {
	f := salestest.New(t)
	tim := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	if err := f.Store.Apply("seed", "seed", store.Change{Companies: []model.Company{
		{ID: "a", Name: "Carahsoft Technology Corp", Domain: "carahsoft.com", Segment: model.SegmentOther},
		{ID: "b", Name: "Carahsoft", Domain: "www.carahsoft.com", Segment: model.SegmentDream100}}}); err != nil {
		t.Fatal(err)
	}
	a, b := map[string]any{"id": "a"}, map[string]any{"id": "b"}
	code, list := call(t, tim, "GET", "/api/crm/duplicates?kind=company", nil)
	if code != http.StatusOK || list["total"] != 1.0 {
		t.Fatalf("duplicates: %d %v", code, list)
	}
	q := "?kind=company&keep=" + a["id"].(string) + "&other=" + b["id"].(string)
	code, pv := call(t, tim, "GET", "/api/crm/merge/preview"+q, nil)
	if code != http.StatusOK || len(pv["fields"].([]any)) != 3 {
		t.Fatalf("preview: %d %v", code, pv)
	}
	in := map[string]any{"kind": "company", "keep_id": a["id"], "other_id": b["id"],
		"keep_version": pv["keep"].(map[string]any)["version"], "other_version": "0000", "choices": map[string]string{"segment": "keep"}}
	if code, out := call(t, tim, "POST", "/api/crm/merge", in); code != http.StatusConflict || out["code"] != "recordChanged" {
		t.Fatalf("stale merge: %d %v", code, out)
	}
	in["other_version"] = pv["other"].(map[string]any)["version"]
	code, res := call(t, tim, "POST", "/api/crm/merge", in)
	if code != http.StatusOK || res["id"] != a["id"] {
		t.Fatalf("merge: %d %v", code, res)
	}
	if code, c := call(t, tim, "GET", "/api/crm/companies/"+b["id"].(string), nil); code != http.StatusOK ||
		c["company"].(map[string]any)["id"] != a["id"] || c["company"].(map[string]any)["segment"] != "other" {
		t.Fatalf("old address: %d %v", code, c)
	}
	if code, out := call(t, tim, "POST", "/api/crm/undo/"+res["undo_id"].(string)+"/revert", nil); code != http.StatusOK || out["restored"] == 0.0 {
		t.Fatalf("undo: %d %v", code, out)
	}
	if code, c := call(t, tim, "GET", "/api/crm/companies/"+b["id"].(string), nil); code != http.StatusOK || c["company"].(map[string]any)["id"] != b["id"] {
		t.Fatalf("restored: %d %v", code, c)
	}
	code, out := call(t, tim, "POST", "/api/crm/duplicates/dismiss", map[string]any{"pairs": []map[string]any{{"kind": "company", "id": b["id"], "of_id": a["id"]}}})
	if code != http.StatusOK || out["dismissed"] != 1.0 {
		t.Fatalf("dismiss: %d %v", code, out)
	}
	if _, list := call(t, tim, "GET", "/api/crm/duplicates?kind=company", nil); list["total"] != 0.0 {
		t.Fatalf("after dismissal: %v", list)
	}
}
