// Package statefile keeps the server's running state in files on the data
// volume, outside the data repository: what changes all the time and is
// not worth a commit.
package statefile

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Path is the file of an id under dir; empty, which keeps nothing, without
// a directory or for an id that is not a plain name.
func Path(dir, sub, id, ext string) string {
	if dir == "" || id == "" || strings.ContainsAny(id, `/\.`) {
		return ""
	}
	return filepath.Join(dir, sub, id+ext)
}

// Load reads a JSON file into v; ok is false when there is none.
func Load(path string, v any) (ok bool, err error) {
	if path == "" {
		return false, nil
	}
	raw, err := os.ReadFile(path) //nolint:gosec // Path keeps ids inside its directory
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(raw, v); err != nil {
		return false, err
	}
	return true, nil
}

// Save writes v as a JSON file, durably.
func Save(path string, v any) error {
	if path == "" {
		return nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return Write(path, raw)
}

// Remove removes a file; one that is not there is no error.
func Remove(path string) {
	if path != "" {
		_ = os.Remove(path)
	}
}

// Write replaces a file with data so that a crash leaves either
// the old or the new content: a synced temporary file renamed over it,
// then the directory synced.
func Write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
