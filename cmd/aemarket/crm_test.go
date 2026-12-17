package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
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

// A re-run through the real store keeps a deal edited in aemarket, and
// --undo puts back what the run changed: it refuses while a later commit
// changed a file of the run, and with --partial undoes the rest, keeps the
// edited deal and removes the copied file bytes.
func TestImportReRunAndUndo(t *testing.T) {
	out := captureStdout(t)
	remote := salestest.BareRemote(t)
	seed := salestest.OpenAt(t, remote)
	people := len(seed.Data().People)
	files := filepath.Join(t.TempDir(), "files")
	env := envOf(map[string]string{"AEMARKET_REPO": remote.URL, "AEMARKET_FILES_DIR": files, "AEMARKET_TZ": "Europe/Madrid"})
	if err := run([]string{"crm", "import-pipedrive", "--dump", fixtureDump(t), "--data", t.TempDir()}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
	st := salestest.OpenAt(t, remote)
	var edited sales.Deal
	for _, d := range st.Data().CRM.Deals {
		if d.PipedriveID == 1 {
			edited = d
		}
	}
	if edited.PipedriveSync == nil {
		t.Fatalf("an imported deal carries what the import wrote: %+v", edited)
	}
	for _, f := range st.Data().CRM.Files {
		if !blobExists(files, f.SHA256) {
			t.Fatalf("blob %s not copied", f.SHA256)
		}
	}
	edited.Title = "Acme (edited in aemarket)"
	if err := st.Apply("anna", "edit deal", store.Change{CRM: store.CRMChange{Deals: []sales.Deal{edited}}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}

	out.Reset()
	if err := run([]string{"crm", "import-pipedrive", "--dump", fixtureDump(t), "--data", t.TempDir()}, env, io.Discard); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Written: 0 records, 0 files") {
		t.Fatalf("the re-run wrote:\n%s", out.String())
	}
	st = salestest.OpenAt(t, remote)
	for _, d := range st.Data().CRM.Deals {
		if d.PipedriveID == 1 && d.Title != "Acme (edited in aemarket)" {
			t.Fatalf("the edit is overwritten: %+v", d)
		}
	}

	out.Reset()
	err := run([]string{"crm", "import-pipedrive", "--undo", "--data", t.TempDir()}, env, io.Discard)
	if !errors.Is(err, errUndoBlocked) || !strings.Contains(out.String(), "deals/"+edited.ID+".yaml") ||
		!strings.Contains(out.String(), `"sales: edit deal"`) {
		t.Fatalf("undo with a later edit: %v\n%s", err, out.String())
	}
	out.Reset()
	if err := run([]string{"crm", "import-pipedrive", "--undo", "--partial", "--data", t.TempDir()}, env, io.Discard); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "Undone:") {
		t.Fatal(out.String())
	}
	st = salestest.OpenAt(t, remote)
	d := st.Data()
	if len(d.CRM.Deals) != 1 || d.CRM.Deals[0].ID != edited.ID || len(d.CRM.Activities)+len(d.CRM.Notes)+len(d.CRM.Mail)+len(d.CRM.Files) != 0 ||
		len(d.CRM.Config.Pipelines) != 0 || len(d.People) != people || len(d.Settings.CRMTargets) != 0 {
		t.Fatalf("after the undo: %d deals, %d activities, %d pipelines, %d people", len(d.CRM.Deals), len(d.CRM.Activities),
			len(d.CRM.Config.Pipelines), len(d.People))
	}
	entries, _ := os.ReadDir(files)
	for _, e := range entries {
		if sub, _ := os.ReadDir(filepath.Join(files, e.Name())); e.Name() != "tmp" && len(sub) != 0 {
			t.Fatalf("file bytes left in %s: %v", e.Name(), sub)
		}
	}
	out.Reset()
	if err := run([]string{"crm", "import-pipedrive", "--undo", "--data", t.TempDir()}, env, io.Discard); !errors.Is(err, pdimport.ErrNoRun) {
		t.Fatalf("a second undo: %v\n%s", err, out.String())
	}
}

func blobExists(dir, sha string) bool {
	_, err := os.Stat(filepath.Join(dir, sha[:2], sha))
	return err == nil
}

func TestUndoFlags(t *testing.T) {
	env := envOf(map[string]string{"AEMARKET_REPO": "/r"})
	if _, err := parseImport([]string{"--undo"}, env, io.Discard); err != nil {
		t.Errorf("--undo needs no dump: %v", err)
	}
	if _, err := parseImport([]string{"--dump", "d", "--partial"}, env, io.Discard); err == nil {
		t.Error("--partial without --undo: no error")
	}
	if _, err := parseImport([]string{"--dump", "d", "--tz", "Mars/Olympus"}, env, io.Discard); err == nil {
		t.Error("a bad zone: no error")
	}
	c, err := parseImport([]string{"--dump", "d", "--own-domain", "aenix.io", "--own-domain", "aenix.eu"}, envOf(map[string]string{"AEMARKET_REPO": "/r", "AEMARKET_TZ": "Europe/Madrid"}), io.Discard)
	if err != nil || c.Options.Location.String() != "Europe/Madrid" || len(c.Options.OwnDomains) != 2 {
		t.Fatalf("%+v %v", c.Options, err)
	}
}
