package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/salestest"
	sales "github.com/aenix-io/aemarket/pkg/sales"
)

func captureStdout(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	old := stdout
	stdout = &b
	t.Cleanup(func() { stdout = old })
	return &b
}

func TestImportFlags(t *testing.T) {
	if _, err := parseImport(nil, envOf(map[string]string{"AEMARKET_REPO": "/r"}), io.Discard); err == nil {
		t.Error("no --dump: no error")
	}
	if _, err := parseImport([]string{"--dump", "d"}, envOf(nil), io.Discard); err == nil {
		t.Error("no repository: no error")
	}
	if _, err := parseImport([]string{"--dump", "d", "--user-map", "x=y"}, envOf(map[string]string{"AEMARKET_REPO": "/r"}), io.Discard); err == nil {
		t.Error("a bad user map: no error")
	}
	c, err := parseImport([]string{"--dump", "d", "--dry-run", "--user-map", "1=tym83, 2=anna", "--form-field", "GDPR Consent", "--form-field", "abc"},
		envOf(map[string]string{"AEMARKET_REPO": "/r", "AEMARKET_GIT_TOKEN": "tok"}), io.Discard)
	if err != nil || !c.DryRun || c.RepoURL != "/r" || c.GitToken != "tok" || c.Options.UserMap[2] != "anna" ||
		c.Options.Actor != "tym83" || len(c.Options.FormFields) != 2 {
		t.Fatalf("%+v %v", c, err)
	}
}

func fixtureDump(t *testing.T) string {
	t.Helper()
	return filepath.Join("..", "..", "internal", "pdimport", "testdata", "dump")
}

func TestImportDryRun(t *testing.T) {
	out := captureStdout(t)
	remote := salestest.BareRemote(t)
	salestest.OpenAt(t, remote) // seeds the repository
	err := run([]string{"crm", "import-pipedrive", "--dump", fixtureDump(t), "--dry-run", "--data", t.TempDir()},
		envOf(map[string]string{"AEMARKET_REPO": remote.URL}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Pipedrive import plan", "deals by status", "Dry run: nothing written."} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("report lacks %q:\n%s", want, out.String())
		}
	}
}

func TestImportWritesThroughTheWriter(t *testing.T) {
	out := captureStdout(t)
	remote := salestest.BareRemote(t)
	salestest.OpenAt(t, remote)
	data := t.TempDir()
	env := envOf(map[string]string{"AEMARKET_REPO": remote.URL})
	if err := run([]string{"crm", "import-pipedrive", "--dump", fixtureDump(t), "--data", data}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Written:") {
		t.Fatalf("report:\n%s", out.String())
	}
	// The records are in the repository: a fresh clone reads them, and a
	// second import against it writes nothing.
	st := salestest.OpenAt(t, remote)
	if len(st.Data().CRM.Deals) == 0 || len(st.Data().CRM.Config.Pipelines) == 0 {
		t.Fatalf("nothing imported: %d deals", len(st.Data().CRM.Deals))
	}
	out.Reset()
	if err := run([]string{"crm", "import-pipedrive", "--dump", fixtureDump(t), "--data", t.TempDir(), "--dry-run"}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Written:") {
		t.Fatal("a dry run wrote")
	}
}

func TestDumpCommand(t *testing.T) {
	out := captureStdout(t)
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("x-api-token"))
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": []any{}})
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "dump")
	if err := run([]string{"crm", "dump-pipedrive", "--out", dir}, envOf(nil), io.Discard); err == nil {
		t.Error("no token: no error")
	}
	err := run([]string{"crm", "dump-pipedrive", "--out", dir, "--api", srv.URL + "/api"},
		envOf(map[string]string{"AEMARKET_PIPEDRIVE_TOKEN": "tok"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range auth {
		if a != "tok" {
			t.Fatalf("a request without the token: %v", auth)
		}
	}
	for _, f := range []string{pdimport.FileDeals, pdimport.FilePipelines, pdimport.FileMailThreads, pdimport.FileFiles} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	if _, err := pdimport.Load(dir); err != nil {
		t.Error(err)
	}
	if !strings.Contains(out.String(), "dump in") {
		t.Error(out.String())
	}
	if err := run([]string{"crm", "nope"}, envOf(nil), io.Discard); err == nil {
		t.Error("an unknown command: no error")
	}
}

// The import writes the deal targets the settings lack and keeps the ones
// an admin set.
func TestImportWritesTargets(t *testing.T) {
	st := salestest.OpenAt(t, salestest.BareRemote(t))
	w := importWriter{st: st}
	if err := w.applyTargets("tym83", map[string]sales.CRMTarget{"dream100": {PipelineID: "pd-17", StageID: "pd-99"}}); err != nil {
		t.Fatal(err)
	}
	if got := st.Data().Settings.CRMTargets["dream100"]; got.StageID != "pd-99" {
		t.Fatalf("targets %+v", st.Data().Settings.CRMTargets)
	}
	if err := w.applyTargets("tym83", map[string]sales.CRMTarget{"dream100": {PipelineID: "pd-1"}, "integrator": {PipelineID: "pd-11", StageID: "pd-62"}}); err != nil {
		t.Fatal(err)
	}
	got := st.Data().Settings.CRMTargets
	if got["dream100"].PipelineID != "pd-17" || got["integrator"].StageID != "pd-62" {
		t.Fatalf("targets %+v", got)
	}
}
