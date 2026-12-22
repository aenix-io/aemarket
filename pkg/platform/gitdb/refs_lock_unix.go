//go:build unix

package gitdb

import (
	"os"
	"syscall"
)

// lockDir takes an exclusive flock on the repository's top directory, so
// that a check and a write of a ref by two processes do not interleave.
// The kernel drops the lock when the process dies.
func lockDir(root *os.Root) (func(), error) {
	d, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	fd := int(d.Fd()) //nolint:gosec // a file descriptor fits in an int
	if err := syscall.Flock(fd, syscall.LOCK_EX); err != nil {
		_ = d.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = d.Close()
	}, nil
}
