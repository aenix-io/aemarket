package blobstore_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

func TestPutOpenAndDeduplicate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "files")
	s, err := blobstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("hello"))
	want := hex.EncodeToString(sum[:])
	sha, n, err := s.Put(strings.NewReader("hello"), 0)
	if err != nil || sha != want || n != 5 {
		t.Fatalf("put = %s %d %v", sha, n, err)
	}
	again, _, err := s.Put(strings.NewReader("hello"), 10)
	if err != nil || again != sha {
		t.Fatalf("the same content again = %s %v", again, err)
	}
	f, err := s.Open(sha)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if b, _ := io.ReadAll(f); string(b) != "hello" || !s.Has(sha) {
		t.Fatalf("read %q", b)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, "tmp")); len(left) != 0 {
		t.Fatalf("temporary files left: %v", left)
	}
}

func TestTooLargeAndUnknownBlobsAreRefused(t *testing.T) {
	s, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Put(strings.NewReader("123456"), 5); !errors.Is(err, blobstore.ErrTooLarge) {
		t.Fatalf("over the limit: %v", err)
	}
	if _, _, err := s.Put(strings.NewReader("12345"), 5); err != nil {
		t.Fatalf("at the limit: %v", err)
	}
	for _, sha := range []string{"../../etc/passwd", strings.Repeat("A", 64), strings.Repeat("0", 64)} {
		if _, err := s.Open(sha); !errors.Is(err, blobstore.ErrNotFound) {
			t.Fatalf("%q: %v", sha, err)
		}
	}
}

func TestRemove(t *testing.T) {
	s, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sha, _, err := s.Put(strings.NewReader("bytes"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(sha); err != nil || s.Has(sha) {
		t.Fatalf("removed: %v, still there %v", err, s.Has(sha))
	}
	if err := s.Remove(sha); err != nil {
		t.Fatalf("removing again is no error: %v", err)
	}
	if err := s.Remove("../x"); !errors.Is(err, blobstore.ErrNotFound) {
		t.Fatalf("a bad name: %v", err)
	}
}

// A blob a power loss left empty under its name is whole again after the
// same file is uploaded once more.
func TestATornBlobIsReplaced(t *testing.T) {
	dir := t.TempDir()
	s, err := blobstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	sha, _, err := s.Put(strings.NewReader("bytes"), 100)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(dir, sha[:2], sha), 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Put(strings.NewReader("bytes"), 100); err != nil {
		t.Fatal(err)
	}
	f, err := s.Open(sha)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if raw, err := io.ReadAll(f); err != nil || string(raw) != "bytes" {
		t.Fatalf("%q, %v", raw, err)
	}
}
