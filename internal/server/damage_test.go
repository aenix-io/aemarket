package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A damaged object in the history, which no screen reads, is said by the
// probes and named by the status; the server stays in service.
func TestADamagedRepositoryIsNotHidden(t *testing.T) {
	f := salestest.New(t)
	for _, name := range []string{"One", "Two"} {
		if err := f.Store.Apply("t", "add", store.Change{Companies: []model.Company{{ID: "01KDAMAGE" + strings.Repeat("0", 14) + name, Name: name}}}); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(server.New(server.Config{
		DevLogin: "dev", Damaged: func() bool { return f.Store.DB().Health().Degraded() },
	}, f.Svc).Handler())
	t.Cleanup(srv.Close)
	get := func(path string, v any) {
		t.Helper()
		resp, err := srv.Client().Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if err := json.NewDecoder(resp.Body).Decode(v); err != nil || resp.StatusCode != http.StatusOK {
			t.Fatalf("%s: %d %v", path, resp.StatusCode, err)
		}
	}
	item := func() service.StatusItem {
		t.Helper()
		for _, it := range f.Svc.OpsStatus().Items {
			if it.Key == "repository" {
				return it
			}
		}
		t.Fatal("no line about the repository")
		return service.StatusItem{}
	}
	check := func() {
		t.Helper()
		if err := f.Store.DB().CheckHistory(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	check()
	ready := map[string]string{}
	get("/readyz", &ready)
	if it := item(); it.State != service.StatusOK || it.At == "" || ready["repository"] != "" {
		t.Fatalf("whole: %+v %v", it, ready)
	}
	dir := f.Store.DB().Repo().Dir()
	out, err := exec.Command("git", "--git-dir="+dir, "rev-parse", "HEAD~1^{tree}").Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(string(out))
	if err := os.Remove(filepath.Join(dir, "objects", hash[:2], hash[2:])); err != nil {
		t.Fatal(err)
	}
	check()
	health := map[string]string{}
	get("/readyz", &ready)
	get("/healthz", &health)
	if ready["status"] != "ready" || ready["repository"] != "damaged" || health["status"] != "degraded" || health["repository"] != "damaged" {
		t.Fatalf("damaged: %v %v", ready, health)
	}
	if it := item(); it.State != service.StatusRed || !strings.Contains(it.Detail, hash) {
		t.Fatalf("damaged: %+v", it)
	}
}
