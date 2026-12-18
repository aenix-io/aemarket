package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// R10-4: a file that does not decode is named by BrokenFiles, and a write
// that would replace it is refused with an error naming it; other records
// are written as usual.
func TestABrokenFileIsReportedAndNeverOverwritten(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.Apply("t", "add", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme"}}}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Someone breaks the company's file and the settings in the repository.
	repo := handClone(t, f.Remote.URL, filepath.Join(t.TempDir(), "hand"))
	if _, err := repo.Commit(gitstore.Action{Name: "hand", Summary: "break"}, []gitstore.FileWrite{
		{Path: "companies/01KBROKEN0000000000000000A.yaml", Data: []byte("name: [unclosed\n")},
		{Path: "sales.yaml", Data: []byte("stale_days: {\n")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(context.Background(), f.Remote); err != nil {
		t.Fatal(err)
	}
	st := salestest.OpenAt(t, f.Remote)
	got := st.BrokenFiles()
	if len(got) != 2 {
		t.Fatalf("broken files: %+v", got)
	}
	var be *store.BrokenFileError
	err := st.Apply("t", "rename", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme 2"}}})
	if !errors.As(err, &be) || be.Path != "companies/01KBROKEN0000000000000000A.yaml" || !strings.Contains(err.Error(), be.Path) {
		t.Fatalf("write to the broken company: %v", err)
	}
	settings := model.DefaultSettings()
	if err := st.Apply("t", "settings", store.Change{Settings: &settings}); !errors.As(err, &be) || be.Path != "sales.yaml" {
		t.Fatalf("write to the broken settings: %v", err)
	}
	if err := st.Apply("t", "other", store.Change{Companies: []model.Company{{ID: "01KOTHER00000000000000000B", Name: "Other"}}}); err != nil {
		t.Fatalf("a write to another record: %v", err)
	}
	// Once the file is fixed in the repository and read again, writes pass.
	if _, err := repo.Commit(gitstore.Action{Name: "hand", Summary: "fix"}, []gitstore.FileWrite{
		{Path: "companies/01KBROKEN0000000000000000A.yaml", Data: []byte("name: Acme\n")},
		{Path: "sales.yaml", Data: []byte("stale_days: 14\n")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.Push(context.Background(), f.Remote); err != nil {
		t.Fatal(err)
	}
	if err := st.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(st.BrokenFiles()) != 0 {
		t.Fatalf("still broken after the fix: %+v", st.BrokenFiles())
	}
	if err := st.Apply("t", "rename", store.Change{Companies: []model.Company{{ID: "01KBROKEN0000000000000000A", Name: "Acme 2"}}}); err != nil {
		t.Fatalf("write after the fix: %v", err)
	}
}

// handClone is a plain gitstore clone of the remote, to write to it as a
// person editing the repository would.
func handClone(t *testing.T, url, dir string) *gitstore.Repo {
	t.Helper()
	if _, err := git.PlainClone(dir, true, &git.CloneOptions{URL: url, ReferenceName: plumbing.NewBranchReferenceName("main"), SingleBranch: true}); err != nil {
		t.Fatal(err)
	}
	r, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	repo := gitstore.Open(r.Storer, gitstore.Options{Dir: dir, Committer: gitstore.Identity{Name: "hand", Email: "hand@test"}})
	// The tracking ref gitstore pushes against.
	head, err := r.Reference(plumbing.NewBranchReferenceName("main"), true)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Storer.SetReference(plumbing.NewHashReference(plumbing.NewRemoteReferenceName("origin", "main"), head.Hash())); err != nil {
		t.Fatal(err)
	}
	return repo
}
