package api_test

import (
	"context"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

// The fx table saved is the table: a currency left out or set to null is
// removed, a rate must be above 0, and each rate keeps the day it was set.
func TestSettingsFXTableOverHTTP(t *testing.T) {
	f := salestest.New(t)
	w := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	// A fresh repository's table took the day of its first commit.
	migrated := f.Store.Data().Settings.FXDates["EUR"]
	if migrated != time.Now().UTC().Format("2006-01-02") {
		t.Fatalf("the old table is dated by its commit: %v", f.Store.Data().Settings.FXDates)
	}

	code, out := call(t, w, "PATCH", "/api/settings", map[string]any{"currency": "USD", "fx": map[string]any{"EUR": 1.08, "GBP": 1.3}})
	if code != http.StatusOK {
		t.Fatalf("save: %d %v", code, out)
	}
	if !reflect.DeepEqual(out["fx"], map[string]any{"EUR": 1.08, "GBP": 1.3}) {
		t.Fatalf("CHF, left out, is removed: %v", out["fx"])
	}
	// EUR kept its rate and its day; GBP changed and takes today's.
	if !reflect.DeepEqual(out["fx_dates"], map[string]any{"EUR": migrated, "GBP": "2026-12-01"}) {
		t.Fatalf("dates: %v", out["fx_dates"])
	}
	code, out = call(t, w, "PATCH", "/api/settings", map[string]any{"fx": map[string]any{"EUR": 1.25, "GBP": nil}, "fx_dates": map[string]any{"EUR": "1999-01-01"}})
	if code != http.StatusOK || !reflect.DeepEqual(out["fx"], map[string]any{"EUR": 1.25}) ||
		!reflect.DeepEqual(out["fx_dates"], map[string]any{"EUR": "2026-12-01"}) {
		t.Fatalf("null removes, the dates are the server's: %d %v %v", code, out["fx"], out["fx_dates"])
	}
	for _, bad := range []map[string]any{{"EUR": 0}, {"EUR": -1}, {"eu": 1}, {"EUR": 1, "eur": 2}} {
		if code, out := call(t, w, "PATCH", "/api/settings", map[string]any{"fx": bad}); code != http.StatusBadRequest || out["code"] != "invalid" {
			t.Fatalf("%v is refused: %d %v", bad, code, out)
		}
	}
	// A body without fx leaves the table alone.
	if code, out := call(t, w, "PATCH", "/api/settings", map[string]any{"stale_days": 20}); code != http.StatusOK ||
		!reflect.DeepEqual(out["fx"], map[string]any{"EUR": 1.25}) || out["stale_days"] != 20.0 {
		t.Fatalf("without fx: %d %v", code, out)
	}
	// The table read back from the repository has no currency from the
	// defaults.
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := salestest.OpenAt(t, f.Remote).Data().Settings; !reflect.DeepEqual(got.FX, map[string]float64{"EUR": 1.25}) ||
		got.FXDates["EUR"] != "2026-12-01" {
		t.Fatalf("reopened: %v %v", got.FX, got.FXDates)
	}
	// An empty table clears it.
	if code, out := call(t, w, "PATCH", "/api/settings", map[string]any{"fx": map[string]any{}}); code != http.StatusOK || out["fx"] != nil {
		t.Fatalf("empty: %d %v", code, out["fx"])
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := salestest.OpenAt(t, f.Remote).Data().Settings.FX; len(got) != 0 {
		t.Fatalf("an emptied table stays empty: %v", got)
	}

	if code, out := call(t, w, "PATCH", "/api/settings", map[string]any{"week_start": "sunday"}); code != http.StatusOK || out["week_start"] != "sunday" {
		t.Fatalf("week start: %d %v", code, out)
	}
	if code, _ := call(t, w, "PATCH", "/api/settings", map[string]any{"week_start": "friday"}); code != http.StatusBadRequest {
		t.Fatalf("an unknown week start: %d", code)
	}
}

// A won deal keeps the rate fixed at its close on the dashboard after the
// table changes, the same number its card shows.
func TestDashboardKeepsTheCloseRateOverHTTP(t *testing.T) {
	f := salestest.New(t)
	w := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true})
	_, p := call(t, w, "POST", "/api/crm/pipelines", map[string]any{"name": "Sales", "stages": []any{
		map[string]any{"name": "Qualified", "probability": 20}, map[string]any{"name": "Won", "kind": "won"}}})
	_, co := call(t, w, "POST", "/api/companies", map[string]any{"name": "Acme", "segment": "dream100"})
	code, deal := call(t, w, "POST", "/api/crm/deals", map[string]any{"title": "Acme", "company_id": co["id"], "pipeline_id": p["id"], "amount": 1000, "currency": "EUR"})
	if code != http.StatusCreated {
		t.Fatalf("deal: %d %v", code, deal)
	}
	id := deal["id"].(string)
	if code, out := call(t, w, "POST", "/api/crm/deals/"+id+"/win", nil); code != http.StatusOK || out["amount_report"] != 1080.0 {
		t.Fatalf("win: %d %v", code, out)
	}
	won := func() float64 {
		_, d := call(t, w, "GET", "/api/crm/dashboard?from=2026-12-01", nil)
		return d["bookings"].(map[string]any)["total"].(map[string]any)["won"].(float64)
	}
	if got := won(); got != 1080 {
		t.Fatalf("won: %v", got)
	}
	call(t, w, "PATCH", "/api/settings", map[string]any{"fx": map[string]any{"EUR": 1.25}})
	if got := won(); got != 1080 {
		t.Fatalf("the rate change moved the won value: %v", got)
	}
	_, card := call(t, w, "GET", "/api/crm/deals/"+id, nil)
	fx := card["fx"].(map[string]any)
	if card["amount_report"] != 1080.0 || fx["fixed"] != true || fx["rate"] != 1.08 || fx["set_on"] != "2026-12-01" {
		t.Fatalf("card: %v %v", card["amount_report"], fx)
	}

	// A GBP deal with no rate counts at par and is named on the dashboard.
	call(t, w, "POST", "/api/crm/deals", map[string]any{"title": "Pounds", "company_id": co["id"], "pipeline_id": p["id"], "amount": 500, "currency": "GBP"})
	_, d := call(t, w, "GET", "/api/crm/dashboard?from=2026-12-01", nil)
	missing := d["fx_missing"].([]any)
	if len(missing) != 1 || missing[0].(map[string]any)["currency"] != "GBP" || missing[0].(map[string]any)["deals"] != 1.0 {
		t.Fatalf("fx missing: %v", d["fx_missing"])
	}
	if d["time_zone"] != "UTC" || d["week_start"] != "monday" {
		t.Fatalf("zone and week: %v %v", d["time_zone"], d["week_start"])
	}
}
