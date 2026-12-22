package gitdb

import "github.com/go-git/go-git/v5/plumbing"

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
