package gitdb

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/osfs"
)

// dirFS is the repository's directory as go-git reads it, with a listing
// that a file removed meanwhile does not break. go-billy's ReadDir reads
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

// removedFile is what the directory said of a file that is gone.
type removedFile struct{ fs.DirEntry }

func (r removedFile) Mode() fs.FileMode { return r.Type() }
func (removedFile) Size() int64         { return 0 }
func (removedFile) ModTime() time.Time  { return time.Time{} }
func (removedFile) Sys() any            { return nil }
