package pdimport

import (
	"errors"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/pkg/sales"
)

type fakeWriter struct {
	blobs   []string
	applied int
	sha     map[string]string
	fail    error
}

func (f *fakeWriter) PutBlob(path string) (string, error) {
	f.blobs = append(f.blobs, path)
	if s, ok := f.sha[path]; ok {
		return s, nil
	}
	b, err := hashFile(path)
	return b.SHA256, err
}

func (f *fakeWriter) ApplyImport(actor string, r Result) error {
	if actor != "tym83" {
		return errors.New("wrong actor")
	}
	f.applied++
	return f.fail
}

func TestApply(t *testing.T) {
	r, err := Plan(loadFixture(t), sales.Dataset{}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	w := &fakeWriter{}
	if err := Apply(w, "tym83", r); err != nil {
		t.Fatal(err)
	}
	if len(w.blobs) != 3 || w.applied != 1 {
		t.Errorf("blobs %v, applied %d", w.blobs, w.applied)
	}

	w = &fakeWriter{sha: map[string]string{r.Blobs[0].Path: "0000"}}
	if err := Apply(w, "tym83", r); err == nil || !strings.Contains(err.Error(), "changed since the plan") || w.applied != 0 {
		t.Errorf("a changed blob: %v, applied %d", err, w.applied)
	}

	bad := r
	bad.Checks = append([]Check(nil), r.Checks...)
	bad.Checks[0].OK = false
	w = &fakeWriter{}
	if err := Apply(w, "tym83", bad); !errors.Is(err, ErrChecksFailed) || len(w.blobs) != 0 || w.applied != 0 {
		t.Errorf("failed checks: %v", err)
	}

	w = &fakeWriter{}
	if err := Apply(w, "tym83", Result{}); err != nil || w.applied != 0 {
		t.Errorf("an empty plan: %v, applied %d", err, w.applied)
	}
}
