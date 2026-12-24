//go:build !linux

package durable

import (
	"io/fs"
	"path/filepath"
)

// SyncAll makes everything under dir durable, whoever wrote it.
func SyncAll(dir string) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			return SyncDir(p)
		case d.Type().IsRegular():
			return SyncFile(p)
		}
		return nil
	})
}
