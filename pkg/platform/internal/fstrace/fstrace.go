// Package fstrace lets a test see the order in which the platform changes
// files: every write, sync, rename and removal made through
// pkg/platform/durable and the git engine is reported to the recorder a test
// installed. Without one, a report is a load of a nil pointer.
package fstrace

import "sync/atomic"

// Kind is what an operation did.
type Kind int

// The kinds of operations.
const (
	// Create makes an empty file at Path.
	Create Kind = iota
	// Write appends Data to the file at Path.
	Write
	// SyncFile makes the content of the file at Path durable, not its name.
	SyncFile
	// Mkdir makes the directory Path.
	Mkdir
	// SyncDir makes the names in the directory Path durable.
	SyncDir
	// Rename moves Path to To, over what To was.
	Rename
	// Remove deletes the file Path, or the directory with all it holds.
	Remove
)

func (k Kind) String() string {
	return [...]string{"create", "write", "sync", "mkdir", "syncdir", "rename", "remove"}[k]
}

// Op is one operation that succeeded.
type Op struct {
	Kind     Kind
	Path, To string
	Data     []byte
}

var recorder atomic.Pointer[func(Op)]

// Set installs f as the recorder; nil removes it. f is called from the
// goroutine that made the change, right after it.
func Set(f func(Op)) {
	if f == nil {
		recorder.Store(nil)
		return
	}
	recorder.Store(&f)
}

// Did reports one operation.
func Did(o Op) {
	if f := recorder.Load(); f != nil {
		(*f)(o)
	}
}

// DidWrite reports an append; the bytes are copied only when a recorder is
// installed.
func DidWrite(path string, p []byte) {
	if recorder.Load() != nil {
		Did(Op{Kind: Write, Path: path, Data: append([]byte(nil), p...)})
	}
}
