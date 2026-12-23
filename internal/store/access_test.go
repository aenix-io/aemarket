package store_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

func TestAccessPolicyCommitAndReload(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"alice": {GitHub: "octocat"}}, Admins: []string{"alice"}}
	before := f.Store.Head()
	if err := f.Store.SetPolicy("alice", p); err != nil {
		t.Fatal(err)
	}
	if before == f.Store.Head() {
		t.Fatal("policy did not create a commit")
	}
	read, err := f.Store.Policy()
	if err != nil {
		t.Fatal(err)
	}
	delete(read.Users, "alice")
	again, err := f.Store.Policy()
	if err != nil || again.Users["alice"].GitHub != "octocat" {
		t.Fatal("caller mutated policy cache")
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	reopened, err := salestest.OpenAt(t, f.Remote).Policy()
	if err != nil || reopened.Users["alice"].GitHub != "octocat" {
		t.Fatalf("%+v %v", reopened, err)
	}
}

// A policy whose object is missing from the clone is an error: it must not
// be taken for a repository without a policy.
func TestAnUnreadablePolicyIsNotAnAbsentOne(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Admins: []string{"alice"}}
	if err := f.Store.SetPolicy("alice", p); err != nil {
		t.Fatal(err)
	}
	raw, err := yaml.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	h := plumbing.ComputeHash(plumbing.BlobObject, raw).String()
	if err := os.Remove(filepath.Join(f.Store.DB().Repo().Dir(), "objects", h[:2], h[2:])); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Store.Policy(); err == nil {
		t.Fatalf("the missing policy reads as %+v", got)
	}
}
