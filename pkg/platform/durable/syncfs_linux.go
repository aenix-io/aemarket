package durable

import (
	"os"

	"golang.org/x/sys/unix"
)

// SyncAll makes everything on the file system of dir durable, whoever wrote
// it.
func SyncAll(dir string) error {
	d, err := os.Open(dir) //nolint:gosec // the caller's own directory
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	return unix.Syncfs(int(d.Fd())) //nolint:gosec // a file descriptor fits in an int
}
