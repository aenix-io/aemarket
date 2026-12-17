package service_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// chmodTree sets the mode of every directory under root.
func chmodTree(t *testing.T, root string, mode os.FileMode) {
	t.Helper()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.Chmod(p, mode)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A submission that arrives while the store cannot write (a full volume
// stands in as an object directory nobody may write) is thanked as usual,
// waits in the queue on the data volume, and becomes the usual person,
// deal and submission once writing works again.
func TestFormSubmissionQueuedWhileTheStoreCannotWrite(t *testing.T) {
	ctx := context.Background()
	f := salestest.New(t)
	p := pipeline(t, f)
	form := salestest.Must[service.FormView](t)(f.Svc.CreateForm("tim", cfpForm(p))).Form
	if err := f.Store.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "clone")
	st, err := store.Open(ctx, clone, f.Remote, gitstore.Options{Committer: gitstore.Identity{Name: "aeman", Email: "aeman@test"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	svc := salestest.NewService(st, nil)
	svc.StateDir = filepath.Join(t.TempDir(), "state")

	objects := filepath.Join(clone, "objects")
	chmodTree(t, objects, 0o500)
	t.Cleanup(func() { chmodTree(t, objects, 0o750) })
	sub, err := svc.Submit(ctx, form, map[string]any{"name": "Ann Berg", "email": "ann@gmail.com", "talk": "Etcd at scale"}, forms.SubmissionMeta{})
	if err != nil || sub.ID == "" {
		t.Fatalf("the visitor is thanked: %+v %v", sub, err)
	}
	if n := svc.QueuedSubmissions(); n != 1 || len(st.Data().CRM.Submissions) != 0 {
		t.Fatalf("queued %d, stored %d", n, len(st.Data().CRM.Submissions))
	}
	if n, err := svc.DrainFormQueue(); n != 0 || err == nil {
		t.Fatalf("still broken: %d %v", n, err)
	}

	chmodTree(t, objects, 0o750)
	if n, err := svc.DrainFormQueue(); n != 1 || err != nil {
		t.Fatalf("drain: %d %v", n, err)
	}
	d := st.Data()
	if svc.QueuedSubmissions() != 0 || len(d.CRM.Submissions) != 1 || d.CRM.Submissions[0].ID != sub.ID || d.CRM.Submissions[0].DealID == "" {
		t.Fatalf("applied: %+v", d.CRM.Submissions)
	}
	var ann bool
	for _, x := range d.People {
		ann = ann || x.Email == "ann@gmail.com"
	}
	if !ann {
		t.Fatal("the person was created")
	}

}
