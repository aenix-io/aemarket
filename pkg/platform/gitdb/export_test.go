package gitdb

import (
	"context"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
)

// LooseObjects counts the loose objects of a clone directory: for tests.
func LooseObjects(dir string) int {
	h, _ := looseObjects(dir)
	return len(h)
}

// FileServer is the in-process server of the file protocol: for the test
// transports that wrap it.
var FileServer = fileServer

// SetBeforeRefRename sets the hook run between a ref's synced temporary
// file and its rename: for the crash tests.
func SetBeforeRefRename(f func(dir, name string)) {
	if f == nil {
		beforeRefRename = nil
		return
	}
	beforeRefRename = func(dir string, name plumbing.ReferenceName) { f(dir, name.String()) }
}

// NewStorer is the clone's storer: for the tests that read a damaged clone.
func NewStorer(dir string) storage.Storer { return newStorer(dir) }

// NewDirFS is the file system the storers read a repository through.
func NewDirFS(dir string) billy.Filesystem { return newDirFS(dir) }

// Maintain packs the clone as the background loop does after a push.
func Maintain(d *DB) error { return d.maintain(context.Background()) }
