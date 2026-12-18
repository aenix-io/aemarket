package store

import "github.com/aenix-io/aeman/pkg/gitstore"

// CommitRaw writes a file as it is, the way a hand edit or a newer writer
// would, and reloads the cache: for tests.
func (s *Store) CommitRaw(path, data string) error {
	err := s.db.Locked(func() error {
		_, err := s.repo.Commit(gitstore.Action{Name: "test", Summary: "raw " + path}, []gitstore.FileWrite{{Path: path, Data: []byte(data)}})
		return err
	})
	if err != nil {
		return err
	}
	return s.db.Reload()
}
