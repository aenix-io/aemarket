package api_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestComplianceRoutesNeedAnAdmin(t *testing.T) {
	f := salestest.New(t)
	admin := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})

	// An editor changes the ordinary settings, not the sending ones.
	if code, out := call(t, writer, "PATCH", "/api/settings", map[string]any{"stale_days": 21}); code != http.StatusOK || out["stale_days"] != float64(21) {
		t.Fatalf("ordinary settings: %d %v", code, out)
	}
	if code, out := call(t, writer, "PATCH", "/api/settings", map[string]any{"campaigns": map[string]any{"seed_addresses": []string{"x@gmail.com"}}}); code != http.StatusForbidden || out["code"] != "adminRequired" {
		t.Fatalf("sending settings: %d %v", code, out)
	}
	if code, out := call(t, admin, "PATCH", "/api/settings", map[string]any{"campaigns": map[string]any{"postal_address": "Prague"}}); code != http.StatusBadRequest {
		t.Fatalf("a postal address is checked: %d %v", code, out)
	}
	if code, out := call(t, admin, "PATCH", "/api/settings", map[string]any{"campaigns": map[string]any{"postal_address": "Ænix s.r.o.\nNa Poříčí 1\n110 00 Prague\nCzech Republic"}}); code != http.StatusOK {
		t.Fatalf("admin: %d %v", code, out)
	}
	if code, _ := call(t, writer, "POST", "/api/crm/deliverability/resume", map[string]any{"reason": "x"}); code != http.StatusForbidden {
		t.Fatalf("resume: %d", code)
	}
	if code, out := call(t, admin, "POST", "/api/crm/deliverability/resume", map[string]any{"reason": "x"}); code != http.StatusConflict || out["code"] != "notHeld" {
		t.Fatalf("nothing held: %d %v", code, out)
	}

	_, co := call(t, writer, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	_, p := call(t, writer, "POST", "/api/people", map[string]any{"name": "Bob", "email": "bob@acme.com", "company_id": co["id"],
		"legal_basis": map[string]any{"basis": "legitimate_interest", "note": "a customer"}})
	if lb, _ := p["legal_basis"].(map[string]any); lb["basis"] != "legitimate_interest" || lb["source"] != "manual:kvaps" {
		t.Fatalf("legal basis: %v", p["legal_basis"])
	}
	id := p["id"].(string)
	if code, _ := call(t, writer, "GET", "/api/people/"+id+"/export", nil); code != http.StatusForbidden {
		t.Fatalf("export: %d", code)
	}
	resp, err := http.Get(admin.URL + "/api/people/" + id + "/export")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/zip" {
		t.Fatalf("export: %d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if _, err := zip.NewReader(bytes.NewReader(b), int64(len(b))); err != nil {
		t.Fatal(err)
	}
	if code, _ := call(t, writer, "POST", "/api/people/"+id+"/erase", map[string]any{"reason": "DSR-1", "confirm": true}); code != http.StatusForbidden {
		t.Fatalf("erase: %d", code)
	}
	if code, out := call(t, admin, "POST", "/api/people/"+id+"/erase", map[string]any{"reason": "DSR-1", "confirm": true}); code != http.StatusOK || out["person_id"] != id {
		t.Fatalf("erase: %d %v", code, out)
	}
	if code, _ := call(t, admin, "GET", "/api/people/"+id, nil); code != http.StatusNotFound {
		t.Fatalf("erased: %d", code)
	}
	if code, _ := call(t, admin, "GET", "/api/dev/outbox", nil); code != http.StatusNotFound {
		t.Fatalf("no outbox without the dev relay: %d", code)
	}
}

func TestImportNamesALegalBasis(t *testing.T) {
	f := salestest.New(t)
	writer := serve(t, f, service.Visitor{Login: "kvaps", CanRead: true, CanWrite: true})
	csv := "company,name,email\nAcme,Bob,bob@acme.com\n"
	if code, out := call(t, writer, "POST", "/api/import", map[string]any{"csv": csv, "segment": "dream100"}); code != http.StatusBadRequest {
		t.Fatalf("an import without a legal basis: %d %v", code, out)
	}
	if code, out := call(t, writer, "POST", "/api/import", map[string]any{"csv": csv, "segment": "dream100", "legal_basis": "legitimate_interest", "legal_note": "met at KubeCon"}); code != http.StatusOK {
		t.Fatalf("import: %d %v", code, out)
	}
	for _, p := range f.Store.Data().People {
		if p.Email == "bob@acme.com" && (p.LegalBasis == nil || p.LegalBasis.Note != "met at KubeCon" || p.LegalBasis.Source != "import:kvaps") {
			t.Fatalf("basis: %+v", p.LegalBasis)
		}
	}
}
