package gitdb

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"sync"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/filesystem"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
)

// lockedStorer is the clone's on-disk storer with its object store made
// safe for concurrent use. go-git's filesystem storer keeps its pack index
// in a plain map that a read fills lazily, a new pack adds to and Reindex
// drops, so a commit, a push, a fetch and a repack running at the same time
// could corrupt it. Each object operation takes mu; the references are
// written atomically by refStorer (refs.go), one owner each (the branch by
// commits and replays under writeMu, the tracking and push refs by the
// sync under syncMu).
//
// Its reads also survive an outside git repack or gc (see read).
type lockedStorer struct {
	*refStorer
	mu sync.Mutex
	// packs are the packs that were on disk just before the pack index was
	// last dropped to be built again; nil before that. Guarded by mu.
	packs []plumbing.Hash
	// deltas are the deltas given out (deltas.go).
	deltas deltaGraph
}

// newStorer opens the pack anew for every object it reads and keeps nothing
// open.
func newStorer(dir string) *lockedStorer {
	return &lockedStorer{refStorer: newRefStorer(dir, filesystem.Options{})}
}

// newCloneStorer is the storer of a DB's clone. It keeps a pack open after
// the first read from it: a load reads every file of the head, and opening
// the pack for each of them is a good part of its time. An open pack that
// an outside repack deleted still reads right, but it holds its space on
// the disk, so whoever read a lot calls closePacks: the load, each sync
// round, and every rebuild of the pack index.
func newCloneStorer(dir string) *lockedStorer {
	return &lockedStorer{refStorer: newRefStorer(dir, filesystem.Options{KeepDescriptors: true})}
}

// closePacks closes the packs kept open; the next read opens what it needs.
func (s *lockedStorer) closePacks() {
	s.mu.Lock()
	defer s.mu.Unlock()
	// The packs were only read, so a failed close loses nothing.
	_ = s.Close()
}

// readAttempts bounds the tries of one read while an outside git replaces
// the packs; the pause before a try doubles from readPause, so a read gives
// up after about 150 ms.
const (
	readAttempts = 6
	readPause    = 5 * time.Millisecond
)

// read runs one read of the object store under mu, again when an outside
// git repack or gc got in its way. go-git lists the packs once, keeps their
// indexes for the life of the storer and opens a pack at each read. git
// writes a new pack and deletes the old ones, so in between
//   - a pack that was listed is gone, or its index is (git deletes the index
//     first and adds it last): "packfile not found" or a file that does not
//     exist;
//   - an object that was loose is in a pack that was not listed: "object not
//     found".
//
// In both cases the object is in a pack that is on disk now, so the pack
// index is dropped, to be built from a new listing, and the read runs
// again. git's own readers do the same. An object that is not found while
// the packs on disk are the listed ones is really missing and is reported
// at once, as go-git's callers expect it: plumbing.ErrObjectNotFound itself.
func read[T any](s *lockedStorer, f func() (T, error)) (T, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pause := readPause
	for attempt := 1; ; attempt++ {
		v, err := f()
		if err == nil {
			return v, nil
		}
		notFound := errors.Is(err, plumbing.ErrObjectNotFound)
		if notFound && (attempt == readAttempts || !s.packsChanged()) {
			return v, err
		}
		// go-git keeps an index whose build failed half-way, and would then
		// answer "object not found" for what is in the part it did not read.
		s.reindex()
		if notFound {
			continue
		}
		if !errors.Is(err, dotgit.ErrPackfileNotFound) && !errors.Is(err, fs.ErrNotExist) {
			return v, err
		}
		if attempt == readAttempts {
			return v, fmt.Errorf("gitdb: a pack in %s or its index is still missing after %d attempts; check it with git -C %s fsck: %w", s.dir, attempt, s.dir, err)
		}
		time.Sleep(pause)
		pause *= 2
	}
}

// packsChanged reports whether the packs on disk are other than those the
// pack index was last built from. A pack this storer wrote itself counts as
// a change once; that costs one build of the index. The caller holds mu.
func (s *lockedStorer) packsChanged() bool {
	now, err := s.Storage.ObjectPacks()
	return err != nil || !slices.Equal(now, s.packs)
}

// reindex drops the pack index, to be built again by the next lookup, and
// closes the packs that are open: some of them may be gone by now. The
// packs are listed before that build, so a repack between the two shows as
// a change. The caller holds mu.
func (s *lockedStorer) reindex() {
	s.packs, _ = s.Storage.ObjectPacks()
	s.Storage.Reindex()
	_ = s.Close() // as in closePacks
}

func (s *lockedStorer) EncodedObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	return read(s, func() (plumbing.EncodedObject, error) { return inMemory(s.Storage.EncodedObject(t, h)) })
}

// DeltaObject is the object as its pack stores it, a delta when it is one;
// the whole object when the delta would close a cycle (deltas.go).
func (s *lockedStorer) DeltaObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := read(s, func() (plumbing.EncodedObject, error) { return inMemory(s.Storage.DeltaObject(t, h)) })
	if d, ok := o.(plumbing.DeltaObject); err == nil && ok && !s.deltas.add(h, d.BaseHash()) {
		return s.EncodedObject(t, h)
	}
	return o, err
}

// inMemory reads the content of an object go-git only located: for one over
// 16 KiB in a pack it returns the pack's path and the offset, and opens the
// pack when the content is asked for, which may be after a repack deleted
// it. Read here, the content is under the same retries as the lookup.
func inMemory(o plumbing.EncodedObject, err error) (plumbing.EncodedObject, error) {
	located, ok := o.(*packfile.FSObject)
	if err != nil || !ok {
		return o, err
	}
	r, err := located.Reader()
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	m := &plumbing.MemoryObject{}
	m.SetType(located.Type())
	if _, err := io.Copy(m, r); err != nil {
		return nil, err
	}
	return m, nil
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
	_, err := read(s, func() (struct{}, error) { return struct{}{}, s.Storage.HasEncodedObject(h) })
	return err
}

func (s *lockedStorer) EncodedObjectSize(h plumbing.Hash) (int64, error) {
	return read(s, func() (int64, error) { return s.Storage.EncodedObjectSize(h) })
}

// IterEncodedObjects visits the objects of type t. go-git's own iterator
// opens the packs one by one as it goes, without mu and from the listing it
// began with; this one lists the hashes first and looks each object up as
// any other read does.
func (s *lockedStorer) IterEncodedObjects(t plumbing.ObjectType) (storer.EncodedObjectIter, error) {
	hashes, err := s.HashesWithPrefix(nil)
	if err != nil {
		return nil, err
	}
	return &objectIter{s: s, t: t, hashes: hashes}, nil
}

type objectIter struct {
	s      *lockedStorer
	t      plumbing.ObjectType
	hashes []plumbing.Hash
}

// Next is the next object of the type; an object that was listed and cannot
// be read is an error.
func (it *objectIter) Next() (plumbing.EncodedObject, error) {
	for len(it.hashes) > 0 {
		h := it.hashes[0]
		it.hashes = it.hashes[1:]
		o, err := it.s.EncodedObject(plumbing.AnyObject, h)
		if err != nil {
			return nil, fmt.Errorf("object %s: %w", h, err)
		}
		if it.t == plumbing.AnyObject || o.Type() == it.t {
			return o, nil
		}
	}
	return nil, io.EOF
}

func (it *objectIter) ForEach(fn func(plumbing.EncodedObject) error) error {
	return storer.ForEachIterator(it, fn)
}

func (it *objectIter) Close() { it.hashes = nil }

// HashesWithPrefix lists the objects whose hash begins with prefix, each
// once. The packs are listed anew and after the loose objects: an object a
// repack moves meanwhile is in one of the two lists.
func (s *lockedStorer) HashesWithPrefix(prefix []byte) ([]plumbing.Hash, error) {
	hashes, err := read(s, func() ([]plumbing.Hash, error) {
		s.reindex()
		hashes, err := s.Storage.HashesWithPrefix(prefix)
		if err == nil && s.packsChanged() {
			// The recovery of a clone takes an empty list for a clone that
			// may be deleted, so only a list of packs that held still counts.
			err = fmt.Errorf("the packs changed while they were listed: %w", dotgit.ErrPackfileNotFound)
		}
		return hashes, err
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(hashes, func(a, b plumbing.Hash) int { return bytes.Compare(a[:], b[:]) })
	return slices.Compact(hashes), nil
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
	s.reindex()
}

// PackfileWriter is go-git's pack writer whose Close, which adds the new
// pack to the index, takes the lock. The pack's bytes are written without
// it: they go to a temporary file nothing else reads.
func (s *lockedStorer) PackfileWriter() (io.WriteCloser, error) {
	w, err := read(s, s.Storage.PackfileWriter)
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
	built := w.s.Storage.HasEncodedObject(plumbing.ZeroHash)
	err := w.WriteCloser.Close()
	if !errors.Is(built, plumbing.ErrObjectNotFound) {
		// The build failed half-way (a repack took a pack from under it):
		// the pack is on disk, so let the next lookup build the index again.
		w.s.reindex()
	}
	return err
}

// LazyWriter (promoted) writes a new loose object file and touches no
// shared state, so it needs no lock.
