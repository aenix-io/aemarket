package pdimport

import (
	"errors"
	"fmt"
)

// Writer applies a plan to the data repository: ApplyImport writes the
// records, one commit per object kind, as actor; PutBlob stores a file's
// bytes in the blob store and returns their SHA-256.
type Writer interface {
	ApplyImport(actor string, r Result) error
	PutBlob(path string) (sha string, err error)
}

// ErrChecksFailed refuses to write a plan whose totals do not match the
// dump's.
var ErrChecksFailed = errors.New("the plan's totals do not match the dump's; nothing written")

// Apply writes a plan: the blobs first, each checked against the hash
// the plan was made with, then the records, so no record ever points at
// bytes that are not stored.
func Apply(w Writer, actor string, r Result) error {
	if !r.OK() {
		return ErrChecksFailed
	}
	for _, b := range r.Blobs {
		sha, err := w.PutBlob(b.Path)
		if err != nil {
			return fmt.Errorf("file %d: %w", b.PipedriveID, err)
		}
		if sha != b.SHA256 {
			return fmt.Errorf("file %d changed since the plan: sha256 %s, planned %s", b.PipedriveID, sha, b.SHA256)
		}
	}
	if r.Writes() == 0 {
		return nil
	}
	return w.ApplyImport(actor, r)
}
