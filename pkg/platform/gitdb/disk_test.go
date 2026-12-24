package gitdb_test

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/internal/fstrace"
)

// disk is a directory as a file system that promises only what POSIX does
// would hold it: a file's content is on the disk once the file was synced,
// a name once its directory was.
type disk struct{ root *node }

type node struct {
	dir bool
	// data is the content in memory, synced what is on the disk.
	data, synced []byte
	// live are the names in memory, kept those on the disk.
	live, kept map[string]*node
}

func newDir() *node { return &node{dir: true, live: map[string]*node{}, kept: map[string]*node{}} }

// readDisk is the directory as it is now, all of it on the disk.
func readDisk(t testing.TB, root string) *disk {
	t.Helper()
	d := &disk{root: newDir()}
	err := filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == root {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		n := newDir()
		if !e.IsDir() {
			raw, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			n = &node{data: raw, synced: raw}
		}
		dir, name := d.parent(rel)
		dir.live[name], dir.kept[name] = n, n
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func (d *disk) find(rel string) *node {
	n := d.root
	for _, part := range strings.Split(rel, "/") {
		if part == "." || n == nil {
			continue
		}
		n = n.live[part]
	}
	return n
}

func (d *disk) parent(rel string) (*node, string) {
	return d.find(filepath.Dir(rel)), filepath.Base(rel)
}

// apply does one recorded operation; the paths are relative to the root.
func (d *disk) apply(o fstrace.Op) {
	dir, name := d.parent(o.Path)
	switch o.Kind {
	case fstrace.Create:
		dir.live[name] = &node{}
	case fstrace.Mkdir:
		dir.live[name] = newDir()
	case fstrace.Write:
		n := dir.live[name]
		n.data = append(slices.Clip(n.data), o.Data...)
	case fstrace.SyncFile:
		n := dir.live[name]
		n.synced = n.data
	case fstrace.SyncDir:
		n := d.find(o.Path)
		n.kept = maps.Clone(n.live)
	case fstrace.Rename:
		to, toName := d.parent(o.To)
		to.live[toName] = dir.live[name]
		delete(dir.live, name)
	case fstrace.Remove:
		delete(dir.live, name)
	}
}

// loss is what a power loss does to that which was not synced.
type loss struct {
	name string
	// names picks the names that are there afterwards.
	names func(n *node) map[string]*node
	// content is what a file holds afterwards.
	content func(n *node) []byte
}

func synced(n *node) []byte { return n.synced }

var losses = []loss{
	{"names kept, content dropped", func(n *node) map[string]*node { return n.live }, synced},
	{"names kept, content cut in half", func(n *node) map[string]*node { return n.live }, func(n *node) []byte {
		if len(n.synced) == len(n.data) {
			return n.data
		}
		return n.data[:len(n.synced)+(len(n.data)-len(n.synced))/2]
	}},
	{"names kept, content zeroed", func(n *node) map[string]*node { return n.live }, func(n *node) []byte {
		return append(slices.Clone(n.synced), make([]byte, len(n.data)-len(n.synced))...)
	}},
	{"names and content dropped", func(n *node) map[string]*node { return n.kept }, synced},
	{"removals kept, new names dropped", func(n *node) map[string]*node {
		out := map[string]*node{}
		for name, x := range n.kept {
			if n.live[name] != nil {
				out[name] = x
			}
		}
		return out
	}, synced},
}

// write makes the directory as the loss leaves it.
func (l loss) write(d *disk, to string) error { return l.writeNode(d.root, to) }

func (l loss) writeNode(n *node, to string) error {
	if !n.dir {
		return os.WriteFile(to, l.content(n), 0o644)
	}
	if err := os.Mkdir(to, 0o755); err != nil {
		return err
	}
	for name, x := range l.names(n) {
		if err := l.writeNode(x, filepath.Join(to, name)); err != nil {
			return err
		}
	}
	return nil
}

// sum tells states apart.
func (l loss) sum(d *disk) string {
	h := sha256.New()
	var add func(n *node, path string)
	add = func(n *node, path string) {
		if !n.dir {
			c := l.content(n)
			_, _ = fmt.Fprintf(h, "%q %d\n", path, len(c))
			_, _ = h.Write(c)
			return
		}
		_, _ = fmt.Fprintf(h, "%q/\n", path)
		names := l.names(n)
		for _, name := range slices.Sorted(maps.Keys(names)) {
			add(names[name], path+"/"+name)
		}
	}
	add(d.root, "")
	return string(h.Sum(nil))
}

// recording are the operations under a directory, in order, with the writes
// acknowledged among them.
type recording struct {
	root  string
	start *disk
	mu    sync.Mutex
	steps []step
}

type step struct {
	op fstrace.Op
	// ack is a write that was acknowledged here; no operation then.
	ack string
}

func record(t testing.TB, root string) *recording {
	r := &recording{root: root, start: readDisk(t, root)}
	rel := func(p string) string {
		if p == "" {
			return ""
		}
		s, err := filepath.Rel(root, p)
		if err != nil || strings.HasPrefix(s, "..") {
			return ".."
		}
		return s
	}
	fstrace.Set(func(o fstrace.Op) {
		o.Path, o.To = rel(o.Path), rel(o.To)
		if o.Path == ".." || o.To == ".." {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		// The parts of one file written in a row are one operation: what a
		// power loss leaves of them is up to the loss.
		if n := len(r.steps); o.Kind == fstrace.Write && n > 0 {
			if last := &r.steps[n-1].op; r.steps[n-1].ack == "" && last.Kind == fstrace.Write && last.Path == o.Path {
				last.Data = append(last.Data, o.Data...)
				return
			}
		}
		r.steps = append(r.steps, step{op: o})
	})
	t.Cleanup(func() { fstrace.Set(nil) })
	return r
}

func (r *recording) ack(ids ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range ids {
		r.steps = append(r.steps, step{ack: id})
	}
}

func (r *recording) stop() { fstrace.Set(nil) }
