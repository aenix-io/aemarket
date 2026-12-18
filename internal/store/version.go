package store

import (
	"github.com/go-git/go-git/v5/plumbing"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Version is a number that changes whenever the cache does: after every
// write and every reload. Whatever is computed from the data (the derived
// view, the encoded state) can be kept until it moves.
func (s *Store) Version() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
}

// DataVersion is Data together with the version it was read at.
func (s *Store) DataVersion() (model.Dataset, uint64) {
	s.mu.RLock()
	v := s.version
	s.mu.RUnlock()
	d := s.Data()
	// A write between the two reads makes the data newer than the version:
	// the next call sees the new version and computes again.
	return d, v
}

// lockedHead is the head as it stands between two writes.
func (s *Store) lockedHead() plumbing.Hash {
	var h plumbing.Hash
	_ = s.db.Locked(func() error { h = s.repo.Head(); return nil })
	return h
}
