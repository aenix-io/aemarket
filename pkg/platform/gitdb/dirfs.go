package gitdb

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// dirFS is the repository's directory as go-git reads and writes it.
//
// go-git writes its files without a sync, so after a power loss a pack or
// the config can come back empty under its final name. Through dirFS a file
// gets its final name only once its content is on disk, and the name is on
// disk when the call returns: Create and Rename do both. The loose objects
// of a commit do not come this way; they are synced in one batch
// (objects.go).
//
// Its listing is not broken by a file removed meanwhile. go-billy's ReadDir reads
// the names and then stats each one, and fails with "does not exist" when
// one of them is gone by then, be it a temporary file of a git repack.
// go-git takes that error of objects/pack for a repository without packs,
// so every object reads as missing and the clone looks empty.
type dirFS struct {
	billy.Filesystem
	dir string
}

func newDirFS(dir string) dirFS { return dirFS{Filesystem: osfs.New(dir), dir: dir} }

// Capabilities are those of the file system underneath.
func (f dirFS) Capabilities() billy.Capability { return billy.Capabilities(f.Filesystem) }

// ReadDir lists a directory as it was when its names were read: a file
// removed since is still listed, and opening it reports that it is gone.
// The error is fs.ErrNotExist only when the directory itself is not there.
func (f dirFS) ReadDir(path string) ([]os.FileInfo, error) {
	entries, err := os.ReadDir(filepath.Join(f.dir, filepath.Clean(string(filepath.Separator)+path)))
	if err != nil {
		return nil, err
	}
	infos := make([]os.FileInfo, 0, len(entries))
	for _, e := range entries {
		fi, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			fi, err = removedFile{e}, nil
		}
		if err != nil {
			return nil, err
		}
		infos = append(infos, fi)
	}
	return infos, nil
}

// real is the path outside the file system.
func (f dirFS) real(path string) string {
	if path == f.dir || strings.HasPrefix(path, f.dir+string(filepath.Separator)) {
		return path
	}
	return filepath.Join(f.dir, filepath.Clean(string(filepath.Separator)+path))
}

// Create writes a file whole: it appears under its name, or replaces the
// one there, when it is closed.
func (f dirFS) Create(path string) (billy.File, error) {
	to := f.real(path)
	if err := durable.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return nil, err
	}
	tmp, err := durable.CreateTemp(filepath.Dir(to), ".tmp-"+filepath.Base(to)+"-*")
	if err != nil {
		return nil, err
	}
	return &newFile{File: tmp, path: path, to: to}, nil
}

// OpenFile opens a file; one opened to be written anew is Create, and any
// other that may be written is synced when it is closed.
func (f dirFS) OpenFile(path string, flag int, perm os.FileMode) (billy.File, error) {
	const anew = os.O_CREATE | os.O_TRUNC
	if flag&anew == anew && flag&os.O_EXCL == 0 {
		return f.Create(path)
	}
	file, err := f.Filesystem.OpenFile(path, flag, perm)
	if err != nil || flag&(os.O_WRONLY|os.O_RDWR) == 0 {
		return file, err
	}
	return &tracedFile{File: file, real: f.real(path), sync: true}, nil
}

// TempFile makes a temporary file; its content is synced by the Rename that
// gives it a lasting name.
func (f dirFS) TempFile(dir, prefix string) (billy.File, error) {
	if dir != "" {
		if err := durable.MkdirAll(f.real(dir), 0o755); err != nil {
			return nil, err
		}
	}
	file, err := f.Filesystem.TempFile(dir, prefix)
	if err != nil {
		return nil, err
	}
	real := f.real(file.Name())
	fstrace.Did(fstrace.Op{Kind: fstrace.Create, Path: real})
	return &tracedFile{File: file, real: real}, nil
}

// Rename syncs the content of from, renames it and syncs the directory.
func (f dirFS) Rename(from, to string) error {
	src, dst := f.real(from), f.real(to)
	if err := durable.SyncFile(src); err != nil {
		return err
	}
	if err := durable.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return durable.Rename(src, dst)
}

// Remove deletes a file.
func (f dirFS) Remove(path string) error { return durable.Remove(f.real(path)) }

// MkdirAll makes a directory and those above it.
func (f dirFS) MkdirAll(path string, perm os.FileMode) error {
	return durable.MkdirAll(f.real(path), perm.Perm())
}

// newFile is a file Create makes.
type newFile struct {
	*durable.File
	path, to string
	failed   bool
	closed   bool
}

// Name is the name it will have.
func (n *newFile) Name() string { return n.path }

func (n *newFile) Write(p []byte) (int, error) {
	k, err := n.File.Write(p)
	n.failed = n.failed || err != nil
	return k, err
}

// Close gives the file its name. go-git closes a file it failed to write as
// well as one it finished, so after a failed write the file is dropped and
// what was under the name before stays; so is a pack index nothing was
// written to, which go-git leaves when it could not build one.
func (n *newFile) Close() error {
	if n.closed {
		return os.ErrClosed
	}
	n.closed = true
	if n.failed || n.Size() == 0 && strings.HasSuffix(n.to, ".idx") {
		n.Discard()
		return errors.New("the file was not written whole")
	}
	return n.CommitTo(n.to)
}

func (*newFile) Read([]byte) (int, error)          { return 0, billy.ErrNotSupported }
func (*newFile) ReadAt([]byte, int64) (int, error) { return 0, billy.ErrNotSupported }
func (*newFile) Seek(int64, int) (int64, error)    { return 0, billy.ErrNotSupported }
func (*newFile) Lock() error                       { return nil }
func (*newFile) Unlock() error                     { return nil }
func (*newFile) Truncate(int64) error              { return billy.ErrNotSupported }

// tracedFile is a file go-git writes, seen by the tests' recorder.
type tracedFile struct {
	billy.File
	real string
	// sync makes Close sync the content first.
	sync bool
}

func (t *tracedFile) Write(p []byte) (int, error) {
	n, err := t.File.Write(p)
	if n > 0 {
		fstrace.DidWrite(t.real, p[:n])
	}
	return n, err
}

func (t *tracedFile) Close() error {
	if err := t.File.Close(); err != nil || !t.sync {
		return err
	}
	return durable.SyncFile(t.real)
}

// removedFile is what the directory said of a file that is gone.
type removedFile struct{ fs.DirEntry }

func (r removedFile) Mode() fs.FileMode { return r.Type() }
func (removedFile) Size() int64         { return 0 }
func (removedFile) ModTime() time.Time  { return time.Time{} }
func (removedFile) Sys() any            { return nil }
