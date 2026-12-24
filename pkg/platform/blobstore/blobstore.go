// Package blobstore keeps file bytes outside git, addressed by their
// SHA-256: a directory on a volume, one file per content, written once.
// The metadata (name, type, links) lives in the sales repository under
// files/. Design: docs/design/crm.md, "Storage".
package blobstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
)

// ErrNotFound is a blob that is not in the store.
var ErrNotFound = errors.New("blobstore: no such blob")

// ErrTooLarge is a blob over the store's limit.
var ErrTooLarge = errors.New("blobstore: the file is too large")

var shaRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ValidSHA reports a lower-case hex SHA-256.
func ValidSHA(sha string) bool { return shaRe.MatchString(sha) }

// Store is a content-addressed directory: <dir>/<sha[:2]>/<sha>.
type Store struct {
	dir string
}

// New opens (and creates) the directory.
func New(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("blobstore: no directory")
	}
	if err := durable.MkdirAll(filepath.Join(dir, "tmp"), 0o750); err != nil {
		return nil, fmt.Errorf("blobstore: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Dir is where the blobs live.
func (s *Store) Dir() string { return s.dir }

func (s *Store) path(sha string) string { return filepath.Join(s.dir, sha[:2], sha) }

// Put stores what r yields, at most max bytes (0: no limit), and returns
// its SHA-256 and size. The same content stored twice is one blob. The blob
// is on the disk when Put returns, since the record that names it is.
func (s *Store) Put(r io.Reader, max int64) (string, int64, error) {
	tmp, err := durable.CreateTemp(filepath.Join(s.dir, "tmp"), "put-*")
	if err != nil {
		return "", 0, fmt.Errorf("blobstore: %w", err)
	}
	defer tmp.Discard()
	h := sha256.New()
	src := r
	if max > 0 {
		src = io.LimitReader(r, max+1)
	}
	n, err := io.Copy(io.MultiWriter(tmp, h), src)
	if err != nil {
		return "", 0, fmt.Errorf("blobstore: %w", err)
	}
	if max > 0 && n > max {
		return "", 0, ErrTooLarge
	}
	sha := hex.EncodeToString(h.Sum(nil))
	dst := s.path(sha)
	// A blob that is there already is replaced by itself: an earlier version
	// may have left it torn by a power loss.
	if err := durable.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return "", 0, fmt.Errorf("blobstore: %w", err)
	}
	if err := tmp.CommitTo(dst); err != nil {
		return "", 0, fmt.Errorf("blobstore: %w", err)
	}
	return sha, n, nil
}

// Open reads a blob; ErrNotFound when it is not stored.
func (s *Store) Open(sha string) (*os.File, error) {
	if !ValidSHA(sha) {
		return nil, ErrNotFound
	}
	f, err := os.Open(s.path(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	return f, err
}

// Has reports a stored blob.
func (s *Store) Has(sha string) bool {
	if !ValidSHA(sha) {
		return false
	}
	_, err := os.Stat(s.path(sha))
	return err == nil
}

// Remove deletes a blob; one that is not stored is no error. The caller
// makes sure no record points at it any more.
func (s *Store) Remove(sha string) error {
	if !ValidSHA(sha) {
		return ErrNotFound
	}
	err := os.Remove(s.path(sha))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
