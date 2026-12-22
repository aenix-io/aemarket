//go:build !unix

package gitdb

import "os"

// lockDir has no lock between processes where flock is missing; refMu
// still serialises the writes of one process.
func lockDir(*os.Root) (func(), error) {
	return func() {}, nil
}
