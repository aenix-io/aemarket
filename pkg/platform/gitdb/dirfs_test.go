package gitdb_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// Temporary files that come and go beside a pack, as a repack makes them,
// neither fail the listing nor hide the pack.
func TestAListingSurvivesRemovedFiles(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pack"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stop, done := make(chan struct{}), make(chan error, 1)
	go func() {
		tmp := filepath.Join(dir, ".tmp")
		for {
			select {
			case <-stop:
				done <- nil
				return
			default:
			}
			if err := os.WriteFile(tmp, nil, 0o600); err != nil {
				done <- err
				return
			}
			if err := os.Remove(tmp); err != nil {
				done <- err
				return
			}
		}
	}()
	list := gitdb.NewDirFS(dir)
	for i := range 20000 {
		files, err := list.ReadDir(".")
		if err != nil {
			t.Fatalf("listing %d: %v", i, err)
		}
		if n := len(files); n == 0 || files[n-1].Name() != "pack" {
			t.Fatalf("listing %d misses the pack: %v", i, files)
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := list.ReadDir("none"); !os.IsNotExist(err) {
		t.Fatalf("a directory that is not there: %v", err)
	}
}
