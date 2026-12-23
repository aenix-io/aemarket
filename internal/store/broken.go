package store

import (
	"fmt"
	"path"
	"strings"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Files that did not decode. The store skips such a file when it loads,
// so the rest of the data stays usable, but it must not hide it: the
// record or the configuration it holds is missing from every screen, and
// the next write to it would replace what is in it with defaults or with
// a record rebuilt from nothing. So the health check names the broken
// files, and a write that would touch one is refused with an error that
// names it; once the file is fixed in the repository and the server has
// read it again, writes go through.

// BrokenFile is a file of the data repository that did not decode.
type BrokenFile struct {
	Path string `json:"path"`
	Err  string `json:"error"`
}

// BrokenFileError refuses a write to a file that did not decode.
type BrokenFileError struct {
	Path string
	Err  string
}

func (e *BrokenFileError) Error() string {
	return fmt.Sprintf("the file %s in the data repository could not be read (%s), so it is not changed here: fix the file in the repository, then try again", e.Path, e.Err)
}

// BrokenFiles lists the files that did not decode at the last load.
func (s *Store) BrokenFiles() []BrokenFile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]BrokenFile(nil), s.broken...)
}

// DamagedFiles lists the files that hold strings an earlier version wrote
// wrong (pkg/platform/yamlsafe). They are read repaired, and a write of the
// record, or `aemarket data repair`, puts them right in the repository.
func (s *Store) DamagedFiles() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]string(nil), s.damaged...)
}

// refuseBroken refuses writes that would touch a broken file: the same
// path, or a record with the same id in the same directory (a dated record
// the store has no path for would otherwise be written a second time
// under another month). The caller holds mu.
func (s *Store) refuseBroken(writes []gitstore.FileWrite) error {
	if len(s.broken) == 0 {
		return nil
	}
	for _, w := range writes {
		for _, b := range s.broken {
			if w.Path == b.Path || sameRecord(w.Path, b.Path) {
				return &BrokenFileError{Path: b.Path, Err: b.Err}
			}
		}
	}
	return nil
}

// sameRecord reports whether two paths name the same record: the same top
// directory and the same record id as the file name. Only id-like names
// count (ULIDs and the like): a name such as en.md repeats across records.
func sameRecord(a, b string) bool {
	ta, _, okA := strings.Cut(a, "/")
	tb, _, okB := strings.Cut(b, "/")
	if !okA || !okB || ta != tb {
		return false
	}
	sa := stem(a)
	return len(sa) >= minIDLen && sa == stem(b)
}

// minIDLen is the shortest file name taken for a record id; a ULID has 26
// characters.
const minIDLen = 20

func stem(p string) string {
	base := path.Base(p)
	return strings.TrimSuffix(base, path.Ext(base))
}
