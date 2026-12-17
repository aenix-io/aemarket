package server_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
)

// /healthz answers 200 while the server serves, so the readiness probe
// keeps it in the service, and says in its body what is wrong: a pending
// sync, and the data files that did not decode.
func TestHealthzNamesBrokenFilesAndStaysReady(t *testing.T) {
	f := salestest.New(t)
	broken := []string{}
	srv := httptest.NewServer(server.New(server.Config{
		DevLogin:    "dev",
		Health:      func() error { return errors.New("remote down") },
		BrokenFiles: func() []string { return broken },
	}, f.Svc).Handler())
	t.Cleanup(srv.Close)
	get := func() (int, map[string]any) {
		t.Helper()
		resp, err := srv.Client().Get(srv.URL + "/healthz")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	code, out := get()
	if code != http.StatusOK || out["status"] != "ok" || out["sync"] != "synchronization pending" || out["broken_files"] != nil {
		t.Fatalf("healthy: %d %v", code, out)
	}
	broken = []string{"crm/pipelines.yaml"}
	code, out = get()
	files, _ := out["broken_files"].([]any)
	if code != http.StatusOK || out["status"] != "degraded" || len(files) != 1 || files[0] != "crm/pipelines.yaml" {
		t.Fatalf("degraded: %d %v", code, out)
	}
}
