package gitdb

import (
	"errors"
	"io"
	"io/fs"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/storer"
)

// lockedStorer is the clone's on-disk storer with its object store made
// safe for concurrent use. go-git's filesystem storer keeps its pack index
// in a plain map that a read fills lazily, a new pack adds to and Reindex
// drops, so a commit, a push, a fetch and a repack running at the same time
// could corrupt it. Each object operation takes mu; the references are
// written atomically by refStorer (refs.go), one owner each (the branch by
// commits and replays under writeMu, the tracking and push refs by the
// sync under syncMu).
type lockedStorer struct {
	*refStorer
	mu sync.Mutex
}

func newStorer(dir string) *lockedStorer {
	return &lockedStorer{refStorer: newRefStorer(dir)}
}

func (s *lockedStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.EncodedObject(t, h)
}

func (s *lockedStorer) DeltaObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.DeltaObject(t, h)
}

// SetEncodedObject writes a loose object. go-git creates the object's
// fan-out directory (objects/xx) and then renames the finished temporary
// file into it; an outside git repack -d removes the fan-out directories it
// emptied, and when it does so between the two steps the rename fails with
// "no such file or directory". git itself creates the directory again and
// renames once more in that case; this does the same by writing the object
// again, a bounded number of times.
func (s *lockedStorer) SetEncodedObject(o plumbing.EncodedObject) (h plumbing.Hash, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for range looseWriteAttempts {
		h, err = s.Storage.SetEncodedObject(o)
		if !errors.Is(err, fs.ErrNotExist) {
			return h, err
		}
	}
	return h, err
}

// looseWriteAttempts bounds the writes of one loose object whose fan-out
// directory an outside repack removed meanwhile.
const looseWriteAttempts = 5

func (s *lockedStorer) HasEncodedObject(h plumbing.Hash) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.HasEncodedObject(h)
}

func (s *lockedStorer) EncodedObjectSize(h plumbing.Hash) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.EncodedObjectSize(h)
}

func (s *lockedStorer) IterEncodedObjects(t plumbing.ObjectType) (storer.EncodedObjectIter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.IterEncodedObjects(t)
}

func (s *lockedStorer) HashesWithPrefix(prefix []byte) ([]plumbing.Hash, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.HashesWithPrefix(prefix)
}

func (s *lockedStorer) ForEachObjectHash(fun func(plumbing.Hash) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.ForEachObjectHash(fun)
}

func (s *lockedStorer) LooseObjectTime(h plumbing.Hash) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.LooseObjectTime(h)
}

func (s *lockedStorer) DeleteLooseObject(h plumbing.Hash) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.DeleteLooseObject(h)
}

func (s *lockedStorer) ObjectPacks() ([]plumbing.Hash, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.ObjectPacks()
}

func (s *lockedStorer) DeleteOldObjectPackAndIndex(h plumbing.Hash, t time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.DeleteOldObjectPackAndIndex(h, t)
}

// Reindex drops the pack index, to be read again on the next lookup.
func (s *lockedStorer) Reindex() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Storage.Reindex()
}

// PackfileWriter is go-git's pack writer whose Close, which adds the new
// pack to the index, takes the lock. The pack's bytes are written without
// it: they go to a temporary file nothing else reads.
func (s *lockedStorer) PackfileWriter() (io.WriteCloser, error) {
	s.mu.Lock()
	w, err := s.Storage.PackfileWriter()
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return &lockedPackWriter{WriteCloser: w, s: s}, nil
}

type lockedPackWriter struct {
	io.WriteCloser
	s *lockedStorer
}

// Close finishes the pack and adds it to the index. go-git's writer adds
// it to the index map it saw when it was made: a Reindex since then left
// that map nil, and the write would panic. Looking up an object that is
// not there builds the index again first.
func (w *lockedPackWriter) Close() error {
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	_ = w.s.Storage.HasEncodedObject(plumbing.ZeroHash)
	return w.WriteCloser.Close()
}

// LazyWriter (promoted) writes a new loose object file and touches no
// shared state, so it needs no lock.
