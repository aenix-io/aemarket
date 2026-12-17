package api_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func patchIfMatch(t *testing.T, url, version string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest("PATCH", url, bytes.NewReader(b))
	if version != "" {
		req.Header.Set("If-Match", `"`+version+`"`)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// TestIfMatchOverHTTP: an edit made on an older version of a deal merges
// when the fields differ and answers 409 recordChanged with the current
// deal when they clash.
func TestIfMatchOverHTTP(t *testing.T) {
	f := salestest.New(t)
	tim := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})
	kate := serve(t, f, service.Visitor{Login: "kate", CanRead: true, CanWrite: true})
	_, co := call(t, tim, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	code, deal := call(t, tim, "POST", "/api/crm/deals", map[string]any{"title": "Cloud", "company_id": co["id"]})
	if code != http.StatusCreated || deal["version"] == "" {
		t.Fatalf("create: %d %v", code, deal)
	}
	id, v0 := deal["id"].(string), deal["version"].(string)
	url := tim.URL + "/api/crm/deals/" + id
	if code, out := patchIfMatch(t, kate.URL+"/api/crm/deals/"+id, v0, map[string]any{"next_step": "kate's"}); code != http.StatusOK || out["version"] == v0 {
		t.Fatalf("an edit on the current version: %d %v", code, out)
	}
	if code, out := patchIfMatch(t, url, v0, map[string]any{"source_detail": "tim's"}); code != http.StatusOK || out["next_step"] != "kate's" || out["source_detail"] != "tim's" {
		t.Fatalf("different fields merge: %d %v", code, out)
	}
	code, out := patchIfMatch(t, url, v0, map[string]any{"next_step": "tim's"})
	if code != http.StatusConflict || out["code"] != "recordChanged" || out["by"] != "kate" || out["version"] == "" {
		t.Fatalf("a clash: %d %v", code, out)
	}
	cur, _ := out["current"].(map[string]any)
	if cur["next_step"] != "kate's" || cur["id"] != id {
		t.Fatalf("the 409 carries the current deal: %v", out["current"])
	}
	if fields, _ := out["fields"].([]any); len(fields) != 1 || fields[0] != "next_step" {
		t.Fatalf("the 409 names the field: %v", out["fields"])
	}
	// Keep mine: resend on the version the 409 gave.
	if code, out := call(t, tim, "PATCH", "/api/crm/deals/"+id, map[string]any{"next_step": "tim's", "base_version": out["version"]}); code != http.StatusOK || out["next_step"] != "tim's" {
		t.Fatalf("keep mine: %d %v", code, out)
	}
	// Custom field values carry the version too.
	_, v := call(t, tim, "GET", "/api/crm/deals/"+id, nil)
	if code, out := patchIfMatch(t, tim.URL+"/api/crm/values/deal/"+id, v["version"].(string), map[string]any{"fields": map[string]any{}}); code != http.StatusOK || out["version"] == "" {
		t.Fatalf("values: %d %v", code, out)
	}
}
