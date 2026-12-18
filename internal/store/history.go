package store

import (
	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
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
// restoring earlier contents verbatim, such as undoing an import; record
// writes go through Apply.
func (s *Store) WriteFiles(actor, summary string, files []gitstore.FileWrite) error {
	if len(files) == 0 {
		return nil
	}
	return s.db.Locked(func() error {
		if err := s.db.CommitHeld(actor, summary, files, nil); err != nil {
			return err
		}
		return s.reindexed("reload", func() error { return s.reloadFrom(s.repo) })
	})
}
