package gitdb

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
)

// Loose objects, one batch of syncs a commit. A commit writes a blob, the
// trees along its path and the commit object, and then moves a ref to it.
// Synced one by one they would cost a write of the file system's journal
// each; go-git does not sync them at all, so after a power loss the ref can
// name objects that are empty or missing.
//
// objectBatch keeps the objects in memory until a ref is written. Then all
// of them are written to temporary files, the files are synced together,
// renamed to their names, and the directories are synced together. Only
// after that is the ref replaced. An object therefore never has its final
// name with a content that is not on disk, so one that a crash left behind
// is whole, and a later write of the same content may rely on it.
//
// An object stays in the batch until it is on disk: after a failed sync the
// next ref write puts it into a new file from memory, and does not ask the
// kernel about the old one again.
type objectBatch struct {
	dir string
	// flushMu is held by one flush at a time: a ref written meanwhile waits
	// for it, as the flush may hold its objects.
	flushMu sync.Mutex
	mu      sync.Mutex
	objs    map[plumbing.Hash]pendingObject
	size    int
}

type pendingObject struct {
	t    plumbing.ObjectType
	data []byte
}

const (
	// batchObjects and batchBytes bound what waits in memory; past either
	// the batch goes to disk before its ref. Objects no ref names yet do no
	// harm there.
	batchObjects = 1024
	batchBytes   = 16 << 20
	// syncsAtOnce bounds the syncs running together.
	syncsAtOnce = 16
)

// add puts an object into the batch.
func (b *objectBatch) add(o plumbing.EncodedObject) (plumbing.Hash, error) {
	switch o.Type() {
	case plumbing.CommitObject, plumbing.TreeObject, plumbing.BlobObject, plumbing.TagObject:
	default:
		return plumbing.ZeroHash, plumbing.ErrInvalidType
	}
	r, err := o.Reader()
	if err != nil {
		return plumbing.ZeroHash, err
	}
	data, err := io.ReadAll(r)
	if cerr := r.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return plumbing.ZeroHash, err
	}
	h := plumbing.ComputeHash(o.Type(), data)
	b.mu.Lock()
	if _, ok := b.objs[h]; !ok {
		if b.objs == nil {
			b.objs = map[plumbing.Hash]pendingObject{}
		}
		b.objs[h] = pendingObject{t: o.Type(), data: data}
		b.size += len(data)
	}
	full := len(b.objs) >= batchObjects || b.size >= batchBytes
	b.mu.Unlock()
	if full {
		return h, b.flush()
	}
	return h, nil
}

// get is an object of the batch, a copy the caller may keep.
func (b *objectBatch) get(h plumbing.Hash) (plumbing.EncodedObject, bool) {
	b.mu.Lock()
	p, ok := b.objs[h]
	b.mu.Unlock()
	if !ok {
		return nil, false
	}
	m := &plumbing.MemoryObject{}
	m.SetType(p.t)
	_, _ = m.Write(p.data) // appends to memory
	return m, true
}

// withPrefix lists the objects of the batch whose hash begins with prefix.
func (b *objectBatch) withPrefix(prefix []byte) []plumbing.Hash {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []plumbing.Hash
	for h := range b.objs {
		if bytes.HasPrefix(h[:], prefix) {
			out = append(out, h)
		}
	}
	return out
}

// flush puts every object added before the call on disk.
func (b *objectBatch) flush() error {
	b.flushMu.Lock()
	defer b.flushMu.Unlock()
	b.mu.Lock()
	hashes := make([]plumbing.Hash, 0, len(b.objs))
	objs := make([]pendingObject, 0, len(b.objs))
	for h, o := range b.objs {
		hashes, objs = append(hashes, h), append(objs, o)
	}
	b.mu.Unlock()
	if len(hashes) == 0 {
		return nil
	}
	temps := make([]string, len(hashes))
	err := together(len(hashes), func(i int) (err error) {
		temps[i], err = b.writeTemp(hashes[i], objs[i])
		return err
	})
	if err == nil {
		err = b.place(hashes, temps)
	}
	if err != nil {
		for _, t := range temps {
			if t != "" {
				_ = durable.Remove(t) // gone if it was renamed
			}
		}
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, h := range hashes {
		delete(b.objs, h)
		b.size -= len(objs[i].data)
	}
	return nil
}

// writeTemp writes one object to a synced temporary file.
func (b *objectBatch) writeTemp(h plumbing.Hash, o pendingObject) (string, error) {
	var buf bytes.Buffer
	w := objfile.NewWriter(&buf)
	if err := w.WriteHeader(o.t, int64(len(o.data))); err != nil {
		return "", err
	}
	if _, err := w.Write(o.data); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	if w.Hash() != h {
		return "", errors.New("gitdb: object " + h.String() + " changed in memory")
	}
	dir := filepath.Join(b.dir, "objects", "pack")
	if err := durable.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := durable.CreateTemp(dir, "tmp_obj_*")
	if err != nil {
		return "", err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Discard()
		return "", err
	}
	if err := f.Finish(); err != nil {
		return "", err
	}
	return f.Name(), os.Chmod(f.Name(), 0o444) //nolint:gosec // git's own mode of an object
}

// place gives the synced files their names and syncs the directories they
// went to. An object that is there already is replaced by the same content:
// the file there may be one an earlier version left torn.
func (b *objectBatch) place(hashes []plumbing.Hash, temps []string) error {
	made := map[string]bool{}
	var dirs []string
	for i, h := range hashes {
		s := h.String()
		dir := filepath.Join(b.dir, "objects", s[:2])
		if err := placeOne(temps[i], dir, s[2:]); err != nil {
			return err
		}
		if !made[dir] {
			made[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return together(len(dirs), func(i int) error {
		err := durable.SyncDir(dirs[i])
		if errors.Is(err, fs.ErrNotExist) {
			// An outside repack removes a directory it emptied: the objects
			// that were in it are in its pack, which it synced.
			return nil
		}
		return err
	})
}

// placeOne renames one object. An outside git repack -d removes the
// directories of loose objects it emptied, and when it does so between the
// making of the directory and the rename, the rename fails with "no such
// file or directory"; both are then done again.
func placeOne(temp, dir, name string) error {
	var err error
	for range looseWriteAttempts {
		if err = durable.MkdirAll(dir, 0o755); err == nil {
			err = durable.Move(temp, filepath.Join(dir, name))
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return err
}

// looseWriteAttempts bounds the renames of one loose object whose directory
// an outside repack removed meanwhile.
const looseWriteAttempts = 5

// together runs f for 0..n-1, several at a time, and returns the first
// error once all have ended.
func together(n int, f func(int) error) error {
	if n == 1 {
		return f(0)
	}
	var wg sync.WaitGroup
	errs := make([]error, n)
	slots := make(chan struct{}, syncsAtOnce)
	for i := range n {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			errs[i] = f(i)
			<-slots
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}
