package durable_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// A file gets its name once its content is synced, and the directory is
// synced after; so is every directory made for it.
func TestAFileIsSyncedBeforeItGetsItsName(t *testing.T) {
	root := t.TempDir()
	var got []string
	fstrace.Set(func(o fstrace.Op) { got = append(got, o.Kind.String()) })
	defer fstrace.Set(nil)
	dir := filepath.Join(root, "a", "b")
	if err := durable.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "state.json")
	for _, content := range []string{"old", "new"} {
		if err := durable.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write := []string{"create", "write", "sync", "rename", "syncdir"}
	want := slices.Concat([]string{"mkdir", "syncdir", "mkdir", "syncdir"}, write, write)
	if !slices.Equal(got, want) {
		t.Fatalf("operations %v, want %v", got, want)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "new" {
		t.Fatalf("%q, %v", raw, err)
	}
	// A failed write leaves the old content and no temporary file.
	if err := durable.WriteFile(filepath.Join(dir, "none", "x"), nil, 0o600); err == nil {
		t.Fatal("wrote into a directory that is not there")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Fatalf("left behind: %v", entries)
	}
}
