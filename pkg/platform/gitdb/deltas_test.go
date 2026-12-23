package gitdb_test

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// deltaOn is a storer that gives one object as a delta on another, so that
// an encoder writes the pack with that delta.
type deltaOn struct {
	*memory.Storage
	object, base plumbing.Hash
}

type delta struct {
	plumbing.EncodedObject
	hash, base plumbing.Hash
	size       int64
}

func (d delta) Type() plumbing.ObjectType { return plumbing.REFDeltaObject }
func (d delta) BaseHash() plumbing.Hash   { return d.base }
func (d delta) ActualHash() plumbing.Hash { return d.hash }
func (d delta) ActualSize() int64         { return d.size }

func (s deltaOn) DeltaObject(t plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	o, err := s.EncodedObject(t, h)
	if err != nil || h != s.object {
		return o, err
	}
	base, err := s.EncodedObject(t, s.base)
	if err != nil {
		return nil, err
	}
	d, err := packfile.GetDelta(base, o)
	return delta{EncodedObject: d, hash: h, base: s.base, size: o.Size()}, err
}

// cyclicRepo is a repository with pairs of objects, each pair in two packs:
// A as a delta on B in one, B as a delta on A in the other.
func cyclicRepo(t *testing.T, pairs int) (dir string, hashes []plumbing.Hash, contents map[plumbing.Hash][]byte) {
	t.Helper()
	dir = t.TempDir()
	st := gitdb.NewStorer(dir)
	contents = map[plumbing.Hash][]byte{}
	r := rand.New(rand.NewPCG(1, 1))
	for i := range pairs {
		text := make([]byte, 4000)
		for k := range text {
			text[k] = byte('a' + r.IntN(26))
		}
		mem := memory.NewStorage()
		var pair [2]plumbing.Hash
		for k := range pair {
			o := &plumbing.MemoryObject{}
			o.SetType(plumbing.BlobObject)
			body := append(bytes.Clone(text), fmt.Sprintf(" %d %d", i, k)...)
			if _, err := o.Write(body); err != nil {
				t.Fatal(err)
			}
			h, err := mem.SetEncodedObject(o)
			if err != nil {
				t.Fatal(err)
			}
			pair[k], contents[h] = h, body
			hashes = append(hashes, h)
		}
		for k := range pair {
			w, err := st.(storer.PackfileWriter).PackfileWriter()
			if err != nil {
				t.Fatal(err)
			}
			// With a window of 1 the encoder makes no deltas of its own.
			if _, err := packfile.NewEncoder(w, deltaOn{mem, pair[k], pair[1-k]}, false).Encode(pair[:], 1); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if packs, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "pack-*.pack")); err != nil || len(packs) != 2*pairs {
		t.Fatalf("%d packs, want two for each pair: %v", len(packs), err)
	}
	return dir, hashes, contents
}

// Two packs that hold A as a delta on B and B as a delta on A: without the
// storer's care go-git's encoder follows them round until the stack
// overflows, and the process dies.
func TestEncodeWithDeltaCyclesAcrossPacks(t *testing.T) {
	dir, hashes, contents := cyclicRepo(t, 12)
	deltas := 0
	for range 5 {
		st := gitdb.NewStorer(dir)
		for _, h := range hashes {
			o, err := st.(storer.DeltaObjectStorer).DeltaObject(plumbing.AnyObject, h)
			if err != nil {
				t.Fatal(err)
			}
			if o.Type().IsDelta() {
				deltas++
			}
		}
		// Again and by the same storer: what it gave out before still counts.
		for range 2 {
			var pack bytes.Buffer
			if _, err := packfile.NewEncoder(&pack, st, false).Encode(hashes, 10); err != nil {
				t.Fatal(err)
			}
			out := memory.NewStorage()
			if err := packfile.UpdateObjectStorage(out, &pack); err != nil {
				t.Fatal(err)
			}
			for h, want := range contents {
				o, err := out.EncodedObject(plumbing.AnyObject, h)
				if err != nil {
					t.Fatal(err)
				}
				rd, err := o.Reader()
				if err != nil {
					t.Fatal(err)
				}
				if got, err := io.ReadAll(rd); err != nil || !bytes.Equal(got, want) {
					t.Fatalf("%s is not the object it was: %v", h, err)
				}
			}
		}
	}
	if deltas == 0 {
		t.Fatal("the packs hold no deltas: the test shows nothing")
	}
}
