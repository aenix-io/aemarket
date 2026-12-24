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
type refStorer struct {
	*filesystem.Storage
	dir string
	// refMu serialises the check and the write of CheckAndSetReference
	// within the process; lockDir does it between processes.
	refMu sync.Mutex
}

func newRefStorer(dir string, o filesystem.Options) *refStorer {
	return &refStorer{Storage: filesystem.NewStorageWithOptions(newDirFS(dir), cache.NewObjectLRUDefault(), o), dir: dir}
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
	return replaceFile(root, s.dir, name, []byte(content))
}

// replaceFile puts data in the ref file of name inside root through a
// synced temporary file and a rename, then syncs the ref's directory so
// that the rename itself survives a power loss.
func replaceFile(root *os.Root, dir string, name plumbing.ReferenceName, data []byte) (err error) {
	rel := filepath.FromSlash(name.String())
	parent := filepath.Dir(rel)
	if err := root.MkdirAll(parent, 0o750); err != nil {
		return err
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		return err
	}
	tmp := refTempPrefix + hex.EncodeToString(suffix)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if beforeRefRename != nil {
		beforeRefRename(dir, name)
	}
	if err := root.Rename(tmp, rel); err != nil {
		return err
	}
	d, err := root.Open(parent)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		_ = d.Close()
		return err
	}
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
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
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
