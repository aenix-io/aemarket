package gitdb

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
	"github.com/go-git/go-git/v5/storage"
	"github.com/go-git/go-git/v5/storage/filesystem"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// Reference writes that survive a crash. go-git's filesystem storer
// rewrites a ref file in place: it truncates the file, then writes the new
// hash. A process killed, or a volume filling up, between the two leaves
// the ref empty, and every later read of it fails with "ref file is empty".
// For the clone's branch that hides the acknowledged writes until the
// recovery in recover.go finds them again; for the data repository served
// in process (localgit.go) it breaks every fetch of every server that
// shares it.
//
// refStorer writes a ref the way git does: the new content goes to a
// temporary file, which is synced and then renamed over the ref, and the
// ref's directory is synced. A reader sees the old ref or the new one,
// never a part of either.

// refTempPrefix names the temporary files of ref writes. They are made in
// the repository's top directory, where go-git and git look for no refs,
// so a file a crash left behind is never read as a ref.
const refTempPrefix = "gitdb-ref-"

// beforeRefRename runs, when set, after a ref's new content is synced to
// its temporary file and before the rename: the crash tests kill the
// process there.
var beforeRefRename func(dir string, name plumbing.ReferenceName)

// refStorer is go-git's filesystem storer whose ref writes are atomic.
//
// A ref is replaced only after every object written before it is on disk
// (objects.go): the ref is what makes them part of the repository.
type refStorer struct {
	*filesystem.Storage
	dir string
	// objs are the objects written and not on disk yet.
	objs objectBatch
	// staged is a ref whose writes are kept in memory for now (stage).
	stagedMu sync.Mutex
	staged   *stagedRef
	// refMu serialises the check and the write of CheckAndSetReference
	// within the process; lockDir does it between processes.
	refMu sync.Mutex
}

func newRefStorer(dir string, o filesystem.Options) *refStorer {
	return newRefStorerCache(dir, o, cache.DefaultMaxSize)
}

func newRefStorerCache(dir string, o filesystem.Options, size cache.FileSize) *refStorer {
	return &refStorer{Storage: filesystem.NewStorageWithOptions(newDirFS(dir), cache.NewObjectLRU(size), o), dir: dir, objs: objectBatch{dir: dir}}
}

// stagedRef is a ref as a replay sees it; ref is nil until it is written.
type stagedRef struct {
	name plumbing.ReferenceName
	ref  *plumbing.Reference
}

// stage keeps the writes of the ref name in memory until commitStaged puts
// the last of them on disk, or dropStaged forgets them. A replay moves the
// branch to the remote's tip and then writes the local commits on top one
// by one: on disk, a crash in the middle would leave a branch without the
// commits not replayed yet, though they were acknowledged.
func (s *refStorer) stage(name plumbing.ReferenceName) {
	s.stagedMu.Lock()
	defer s.stagedMu.Unlock()
	s.staged = &stagedRef{name: name}
}

func (s *refStorer) dropStaged() {
	s.stagedMu.Lock()
	defer s.stagedMu.Unlock()
	s.staged = nil
}

// commitStaged writes the staged ref to disk and ends the staging. A reader
// sees the new value until then, and the one on disk after a failure.
func (s *refStorer) commitStaged() error {
	s.stagedMu.Lock()
	var r *plumbing.Reference
	if s.staged != nil {
		r = s.staged.ref
	}
	s.stagedMu.Unlock()
	defer s.dropStaged()
	if r == nil {
		return nil
	}
	return s.putRef(r, nil)
}

// Reference is the ref, as staged if it is.
func (s *refStorer) Reference(name plumbing.ReferenceName) (*plumbing.Reference, error) {
	s.stagedMu.Lock()
	if s.staged != nil && s.staged.name == name && s.staged.ref != nil {
		defer s.stagedMu.Unlock()
		return s.staged.ref, nil
	}
	s.stagedMu.Unlock()
	return s.Storage.Reference(name)
}

// SetReference writes r atomically.
func (s *refStorer) SetReference(r *plumbing.Reference) error {
	return s.writeRef(r, nil)
}

// CheckAndSetReference writes r atomically when the ref still holds old's
// hash, and returns storage.ErrReferenceHasChanged otherwise. A nil old
// writes r unconditionally.
func (s *refStorer) CheckAndSetReference(r, old *plumbing.Reference) error {
	return s.writeRef(r, old)
}

func (s *refStorer) writeRef(r, old *plumbing.Reference) error {
	s.stagedMu.Lock()
	if s.staged != nil && s.staged.name == r.Name() && old == nil {
		s.staged.ref = r
		s.stagedMu.Unlock()
		return nil
	}
	s.stagedMu.Unlock()
	return s.putRef(r, old)
}

func (s *refStorer) putRef(r, old *plumbing.Reference) error {
	name := r.Name()
	if !name.IsSafe() || name.Validate() != nil {
		return fmt.Errorf("gitdb: invalid reference name %q", name)
	}
	var content string
	switch r.Type() {
	case plumbing.HashReference:
		content = r.Hash().String() + "\n"
	case plumbing.SymbolicReference:
		content = "ref: " + r.Target().String() + "\n"
	default:
		return fmt.Errorf("gitdb: reference %s has no hash and no target", name)
	}
	s.refMu.Lock()
	defer s.refMu.Unlock()
	root, err := os.OpenRoot(s.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	unlock, err := lockDir(root)
	if err != nil {
		return fmt.Errorf("gitdb: lock the references of %s: %w", s.dir, err)
	}
	defer unlock()
	if old != nil {
		cur, err := s.Reference(old.Name())
		if err != nil {
			return err
		}
		if cur.Hash() != old.Hash() {
			return storage.ErrReferenceHasChanged
		}
	}
	return s.replaceRef(root, name, []byte(content))
}

// replaceRef puts data in the ref file of name inside root through a synced
// temporary file and a rename, then syncs the ref's directory so that the
// rename itself survives a power loss. The objects written so far are put
// on disk while the temporary file is synced, and the rename waits for both.
func (s *refStorer) replaceRef(root *os.Root, name plumbing.ReferenceName, data []byte) (err error) {
	rel := filepath.FromSlash(name.String())
	parent := filepath.Dir(rel)
	if err := mkdirIn(root, s.dir, parent); err != nil {
		return err
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmp := refTempPrefix + hex.EncodeToString(suffix)
	full := filepath.Join(s.dir, tmp)
	objects := make(chan error, 1)
	go func() { objects <- s.objs.flush() }()
	err = writeSynced(root, tmp, full, data)
	defer func() {
		if err != nil && root.Remove(tmp) == nil {
			fstrace.Did(fstrace.Op{Kind: fstrace.Remove, Path: full})
		}
	}()
	if oerr := <-objects; oerr != nil {
		return fmt.Errorf("gitdb: %s is not moved, its objects are not on disk: %w", name, oerr)
	}
	if err != nil {
		return err
	}
	if beforeRefRename != nil {
		beforeRefRename(s.dir, name)
	}
	if err := root.Rename(tmp, rel); err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Rename, Path: full, To: filepath.Join(s.dir, rel)})
	return syncDirIn(root, s.dir, parent)
}

// writeSynced makes the file tmp in root, whose path is full, with data.
func writeSynced(root *os.Root, tmp, full string, data []byte) error {
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Create, Path: full})
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	fstrace.DidWrite(full, data)
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.SyncFile, Path: full})
	return f.Close()
}

// mkdirIn makes the directory rel in root and those above it, each durable
// in its parent.
func mkdirIn(root *os.Root, dir, rel string) error {
	if rel == "." {
		return nil
	}
	if _, err := root.Stat(rel); err == nil {
		return nil
	}
	parent := filepath.Dir(rel)
	if err := mkdirIn(root, dir, parent); err != nil {
		return err
	}
	if err := root.Mkdir(rel, 0o750); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Mkdir, Path: filepath.Join(dir, rel)})
	return syncDirIn(root, dir, parent)
}

func syncDirIn(root *os.Root, dir, rel string) error {
	d, err := root.Open(rel)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.SyncDir, Path: filepath.Join(dir, rel)})
	return d.Close()
}

// removeRefTemps deletes the temporary files of ref writes that a crash
// left in dir. Only the owner of the directory calls it, when no write is
// running.
func removeRefTemps(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), refTempPrefix) {
			if err := durable.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// fileServer serves a data repository on the local disk in process, as
// go-git's server.DefaultServer does, with lockedStorer under it: a push the
// server is killed in the middle of leaves the repository's branch at its
// old hash or its new one, and a fetch goes on while git repacks the
// repository.
var fileServer = server.NewServer(refLoader{})

// refLoader is go-git's filesystem loader returning a lockedStorer.
type refLoader struct{}

// Load opens the repository at the endpoint's path: a bare repository, or
// the .git directory of one with a work tree.
func (refLoader) Load(ep *transport.Endpoint) (storer.Storer, error) {
	dir := ep.Path
	if _, err := os.Stat(filepath.Join(dir, "config")); err != nil {
		dir = filepath.Join(dir, ".git")
		if _, err := os.Stat(dir); err != nil {
			return nil, transport.ErrRepositoryNotFound
		}
	}
	return newStorer(dir), nil
}
