package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
)

func TestBackupHookReadyzAndStatus(t *testing.T) {
	f := salestest.New(t)
	f.Svc.StateDir = filepath.Join(t.TempDir(), "state")
	srv := server.New(server.Config{DevLogin: "tim", UI: fstest.MapFS{"index.html": {Data: []byte("x")}}}, f.Svc)
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	post := func(token, body string) (int, string) {
		req, _ := http.NewRequest("POST", hs.URL+"/hooks/backup", strings.NewReader(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, string(raw)
	}
	if code, _ := post("x", `{"status":"ok"}`); code != http.StatusNotFound {
		t.Fatalf("without AEMARKET_OPS_TOKEN the route is off: %d", code)
	}
	f.Svc.Ops = service.OpsDeps{Token: "ops-s3cret", Admins: []string{"tim"}}
	if code, _ := post("wrong", `{"status":"ok"}`); code != http.StatusUnauthorized {
		t.Fatalf("a wrong token: %d", code)
	}
	if code, body := post("ops-s3cret", `{"status":"failed","step":"find pod","detail":"unreachable"}`); code != http.StatusOK {
		t.Fatalf("a report: %d %s", code, body)
	}
	if b := f.Svc.Notifications("tim", false); b.Unseen != 1 {
		t.Fatalf("the admin is told: %+v", b)
	}

	get := func(path string) (int, []byte) {
		resp, err := http.Get(hs.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp.StatusCode, raw
	}
	code, raw := get("/api/status")
	var st service.Status
	if err := json.Unmarshal(raw, &st); err != nil || code != http.StatusOK || !st.Red {
		t.Fatalf("status: %d %s", code, raw)
	}
	if code, _ := get("/readyz"); code != http.StatusOK {
		t.Fatalf("ready: %d", code)
	}
	srv.SetDraining()
	if code, _ := get("/readyz"); code != http.StatusServiceUnavailable {
		t.Fatalf("draining: %d", code)
	}
	if code, _ := get("/healthz"); code != http.StatusOK {
		t.Fatalf("still alive: %d", code)
	}
}
