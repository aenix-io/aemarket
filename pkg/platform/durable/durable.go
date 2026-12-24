// Package durable changes files so that the change survives a power loss.
// A file system keeps what was written in memory and may write names and
// contents to the disk in any order: a file that was renamed into place
// without a sync can come back empty, and a new name can be missing though
// the call that made it returned. Here the content is synced before it gets
// its name, and the directory after.
package durable

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// WriteFile replaces path with data: after a power loss the file holds the
// old content or the new one, and once WriteFile returned, the new one.
// The directory must exist (MkdirAll).
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	f, err := CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.f.Chmod(perm)
	}
	if err != nil {
		f.Discard()
		return err
	}
	return f.CommitTo(path)
}

// File is a temporary file on its way to a name of its own. It ends with
// CommitTo or Discard.
type File struct {
	f    *os.File
	name string
	// n is how many bytes were written.
	n int64
}

// CreateTemp makes a temporary file in dir, as os.CreateTemp does. dir must
// be on the file system of the final name.
func CreateTemp(dir, pattern string) (*File, error) {
	f, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return nil, err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Create, Path: f.Name()})
	return &File{f: f, name: f.Name()}, nil
}

// Name is the temporary file's path.
func (f *File) Name() string { return f.name }

// Size is how many bytes were written.
func (f *File) Size() int64 { return f.n }

// Write appends p.
func (f *File) Write(p []byte) (int, error) {
	n, err := f.f.Write(p)
	f.n += int64(n)
	if n > 0 {
		fstrace.DidWrite(f.name, p[:n])
	}
	return n, err
}

// Finish syncs the content and closes the file, which keeps its temporary
// name. On an error the file is removed: what a failed sync left in memory
// cannot be trusted, and a second sync of the same file may report success
// for content that was lost.
func (f *File) Finish() error {
	err := syncFile(f.f, f.name)
	if cerr := f.f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = Remove(f.name)
	}
	return err
}

// CommitTo syncs the content, gives the file its final name and syncs the
// directory. On an error before the rename the temporary file is removed.
func (f *File) CommitTo(path string) error {
	if err := f.Finish(); err != nil {
		return err
	}
	if err := Rename(f.name, path); err != nil {
		_ = Remove(f.name)
		return err
	}
	return nil
}

// Discard closes and removes the file; after CommitTo or Finish it only
// removes what is still under the temporary name.
func (f *File) Discard() {
	_ = f.f.Close()
	_ = Remove(f.name)
}

// Rename moves a file whose content is synced and syncs the directory it
// went to.
func Rename(from, to string) error {
	if err := Move(from, to); err != nil {
		return err
	}
	return SyncDir(filepath.Dir(to))
}

// Move renames without a sync, for a caller that syncs the directory once
// after several of them.
func Move(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Rename, Path: from, To: to})
	return nil
}

// Remove deletes a file. The removal is not synced: a file that comes back
// after a power loss is only removed again.
func Remove(path string) error {
	if err := os.Remove(path); err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Remove, Path: path})
	return nil
}

// RemoveAll deletes a file or a directory with all it holds.
func RemoveAll(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Remove, Path: path})
	return nil
}

// SyncFile makes the content of a closed file durable.
func SyncFile(path string) error {
	f, err := os.Open(path) //nolint:gosec // the caller's own file
	if err != nil {
		return err
	}
	err = syncFile(f, path)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func syncFile(f *os.File, path string) error {
	if err := f.Sync(); err != nil {
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.SyncFile, Path: path})
	return nil
}

// SyncDir makes the names in a directory durable.
func SyncDir(path string) error {
	d, err := os.Open(path) //nolint:gosec // the caller's own directory
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		fstrace.Did(fstrace.Op{Kind: fstrace.SyncDir, Path: path})
	}
	return err
}

// MkdirAll makes a directory and the missing ones above it, each durable in
// its parent.
func MkdirAll(path string, perm fs.FileMode) error {
	path = filepath.Clean(path)
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		return nil
	}
	parent := filepath.Dir(path)
	if parent != path {
		if err := MkdirAll(parent, perm); err != nil {
			return err
		}
	}
	if err := os.Mkdir(path, perm); err != nil {
		if fi, serr := os.Stat(path); errors.Is(err, fs.ErrExist) && serr == nil && fi.IsDir() {
			// Another goroutine made it; its name may not be on disk yet.
			return SyncDir(parent)
		}
		return err
	}
	fstrace.Did(fstrace.Op{Kind: fstrace.Mkdir, Path: path})
	return SyncDir(parent)
}
