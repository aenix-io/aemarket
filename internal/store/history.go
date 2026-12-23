package store

import (
	"strings"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
)

// Commit is one commit of the data repository as History reads it.
type Commit = gitdb.Commit

// History visits the commits from the head back along first parents,
// newest first; fn returns false to stop.
func (s *Store) History(fn func(Commit) (bool, error)) error { return s.db.History(fn) }

// FileAt reads a file as it was at a commit; ok is false when the file
// was not there ("" is the empty tree before the first commit).
func (s *Store) FileAt(hash, p string) ([]byte, bool, error) { return s.db.FileAt(hash, p) }

// WriteFiles commits files as they are given (nil data deletes one) as
// one commit by actor and reloads the cache from the new head. It is for
// restoring earlier contents, such as undoing an import, as they were but
// for strings written wrong (yamlsafe.Repair); record writes go through
// Apply.
func (s *Store) WriteFiles(actor, summary string, files []gitstore.FileWrite) error {
	if len(files) == 0 {
		return nil
	}
	for i, f := range files {
		if strings.HasSuffix(f.Path, ".yaml") && f.Data != nil {
			files[i].Data, _ = yamlsafe.Repair(f.Data)
		}
	}
	return s.db.Locked(func() error {
		if err := s.db.CommitHeld(actor, summary, files, nil); err != nil {
			return err
		}
		return s.reindexed("reload", func() error { return s.reloadFrom(s.repo) })
	})
}
