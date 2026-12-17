package store

import (
	"io"
	"sync"
	"time"

	"github.com/go-git/go-billy/v5/osfs"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
)

// lockedStorer is the clone's on-disk storer with its object store made
// safe for concurrent use. go-git's filesystem storer keeps its pack index
// in a plain map that a read fills lazily, a new pack adds to and Reindex
// drops, so a commit, a push, a fetch and a repack running at the same time
// could corrupt it. Each object operation takes mu; the references are
// files written whole by one owner each (the branch by commits and replays
// under writeMu, the tracking and push refs by the sync under syncMu) and
// pass straight through.
type lockedStorer struct {
	*filesystem.Storage
	mu sync.Mutex
}

func newStorer(dir string) *lockedStorer {
	return &lockedStorer{Storage: filesystem.NewStorage(osfs.New(dir), cache.NewObjectLRUDefault())}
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

func (s *lockedStorer) SetEncodedObject(o plumbing.EncodedObject) (plumbing.Hash, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Storage.SetEncodedObject(o)
}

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
