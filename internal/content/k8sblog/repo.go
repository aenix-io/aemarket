// Package k8sblog is the Git side and the connector of the Kubernetes blog
// destination (docs/design/content.md, "Kubernetes blog"): it keeps a
// shallow copy of the owner's fork of kubernetes/website in a cache folder,
// writes the post's files on a branch with the owner's own commit message,
// and pushes the branch and opens the PR only for an approved variant.
// The rules live in pkg/content/k8sblog.
package k8sblog

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/plumbing/transport"

	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
)

// remoteName is the name of the fork's remote in the cache repository.
const remoteName = "fork"

// Config is where the fork is and how to reach it.
type Config struct {
	// CacheDir holds the bare cache repositories, one per fork URL.
	CacheDir string
	// ForkURL is the owner's fork of kubernetes/website (or of
	// kubernetes/contributor-site), e.g. https://github.com/tym83/website.git.
	ForkURL string
	// BaseBranch is the branch the post branches from; "main" by default.
	BaseBranch string
	// Depth is the fetch depth; 1 by default (a shallow copy).
	Depth int
	// Auth is the credential for fetch and push (a GitHub token as basic
	// auth); nil for public reads.
	Auth transport.AuthMethod
}

// Repo is the cache copy of the fork. Its methods are safe for concurrent
// use; they take turns on the one cache folder.
type Repo struct {
	cfg Config
	mu  sync.Mutex
}

// NewRepo returns the cache of the fork; nothing is fetched yet.
func NewRepo(cfg Config) (*Repo, error) {
	if cfg.CacheDir == "" || cfg.ForkURL == "" {
		return nil, errors.New("k8sblog: the cache folder and the fork URL are required")
	}
	if cfg.BaseBranch == "" {
		cfg.BaseBranch = "main"
	}
	if cfg.Depth <= 0 {
		cfg.Depth = 1
	}
	return &Repo{cfg: cfg}, nil
}

// dir is the cache repository of the fork URL.
func (r *Repo) dir() string {
	sum := sha256.Sum256([]byte(r.cfg.ForkURL))
	return filepath.Join(r.cfg.CacheDir, "fork-"+hex.EncodeToString(sum[:8])+".git")
}

func (r *Repo) baseRef() plumbing.ReferenceName {
	return plumbing.NewRemoteReferenceName(remoteName, r.cfg.BaseBranch)
}

// open opens the bare cache repository, creating it and its remote first.
func (r *Repo) open() (*git.Repository, error) {
	dir := r.dir()
	repo, err := git.PlainOpen(dir)
	if errors.Is(err, git.ErrRepositoryNotExists) {
		if err := os.MkdirAll(r.cfg.CacheDir, 0o755); err != nil {
			return nil, err
		}
		repo, err = git.PlainInit(dir, true)
	}
	if err != nil {
		return nil, fmt.Errorf("k8sblog: open the cache: %w", err)
	}
	if _, err := repo.Remote(remoteName); errors.Is(err, git.ErrRemoteNotFound) {
		if _, err := repo.CreateRemote(&gitconfig.RemoteConfig{Name: remoteName, URLs: []string{r.cfg.ForkURL}}); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return repo, nil
}

// fetchBase fetches the base branch shallowly and returns its commit.
func (r *Repo) fetchBase(ctx context.Context, repo *git.Repository) (*object.Commit, error) {
	spec := gitconfig.RefSpec(fmt.Sprintf("+refs/heads/%s:%s", r.cfg.BaseBranch, r.baseRef()))
	err := repo.FetchContext(ctx, &git.FetchOptions{RemoteName: remoteName, RefSpecs: []gitconfig.RefSpec{spec},
		Depth: r.cfg.Depth, Auth: r.cfg.Auth, Tags: git.NoTags, Force: true})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return nil, fmt.Errorf("k8sblog: fetch %s of the fork: %w", r.cfg.BaseBranch, err)
	}
	ref, err := repo.Reference(r.baseRef(), true)
	if err != nil {
		return nil, fmt.Errorf("k8sblog: the fork has no %s branch: %w", r.cfg.BaseBranch, err)
	}
	return repo.CommitObject(ref.Hash())
}

// FileContent is a file to write on the branch.
type FileContent struct {
	Path string
	Data []byte
}

// Change is one commit on a branch made from the fresh base: remove these
// paths (files or folders), then write these files.
type Change struct {
	Branch  string
	Remove  []string
	Files   []FileContent
	Message string
	Author  blog.Identity
	// When is the commit time; the connector passes the approval time, so
	// that the same approved variant always gives the same commit.
	When time.Time
}

// Prepared is the commit made for a change.
type Prepared struct {
	Branch string `json:"branch"`
	Commit string `json:"commit"`
	Base   string `json:"base"`
}

// Prepare fetches the base branch and commits the change on a branch made
// from it. The message is used exactly as given: it is the owner's own.
// Nothing is pushed.
func (r *Repo) Prepare(ctx context.Context, ch Change) (Prepared, error) {
	if strings.TrimSpace(ch.Message) == "" {
		return Prepared{}, errors.New("k8sblog: the commit message is the owner's and may not be empty")
	}
	if ch.Branch == "" || plumbing.NewBranchReferenceName(ch.Branch).Validate() != nil {
		return Prepared{}, fmt.Errorf("k8sblog: invalid branch name %q", ch.Branch)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	repo, err := r.open()
	if err != nil {
		return Prepared{}, err
	}
	base, err := r.fetchBase(ctx, repo)
	if err != nil {
		return Prepared{}, err
	}
	st := repo.Storer
	root := base.TreeHash
	for _, p := range ch.Remove {
		if root, err = editTree(st, root, splitPath(p), nil); err != nil {
			return Prepared{}, err
		}
	}
	for _, f := range ch.Files {
		blob := st.NewEncodedObject()
		blob.SetType(plumbing.BlobObject)
		w, err := blob.Writer()
		if err != nil {
			return Prepared{}, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return Prepared{}, err
		}
		if err := w.Close(); err != nil {
			return Prepared{}, err
		}
		h, err := st.SetEncodedObject(blob)
		if err != nil {
			return Prepared{}, err
		}
		if root, err = editTree(st, root, splitPath(f.Path), &object.TreeEntry{Mode: filemode.Regular, Hash: h}); err != nil {
			return Prepared{}, err
		}
	}
	when := ch.When
	if when.IsZero() {
		when = time.Now()
	}
	sig := object.Signature{Name: ch.Author.Name, Email: ch.Author.Email, When: when}
	c := &object.Commit{Author: sig, Committer: sig, Message: ensureNewline(ch.Message), TreeHash: root, ParentHashes: []plumbing.Hash{base.Hash}}
	obj := st.NewEncodedObject()
	if err := c.Encode(obj); err != nil {
		return Prepared{}, err
	}
	h, err := st.SetEncodedObject(obj)
	if err != nil {
		return Prepared{}, err
	}
	if err := st.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(ch.Branch), h)); err != nil {
		return Prepared{}, err
	}
	return Prepared{Branch: ch.Branch, Commit: h.String(), Base: base.Hash.String()}, nil
}

func ensureNewline(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	return s
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(strings.Trim(filepath.ToSlash(p), "/"), "/") {
		if s != "" && s != "." {
			out = append(out, s)
		}
	}
	return out
}

// editTree returns the tree root with the entry at parts set to leaf, or
// removed when leaf is nil; folders on the way are created or, when they
// become empty, removed. The zero hash stands for an empty tree.
func editTree(st storer.EncodedObjectStorer, root plumbing.Hash, parts []string, leaf *object.TreeEntry) (plumbing.Hash, error) {
	if len(parts) == 0 {
		return root, errors.New("k8sblog: empty path")
	}
	var entries []object.TreeEntry
	if !root.IsZero() {
		t, err := object.GetTree(st, root)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, t.Entries...)
	}
	idx := -1
	for i, e := range entries {
		if e.Name == parts[0] {
			idx = i
		}
	}
	var next *object.TreeEntry
	if len(parts) == 1 {
		if leaf != nil {
			e := *leaf
			e.Name = parts[0]
			next = &e
		}
	} else {
		var sub plumbing.Hash
		if idx >= 0 && entries[idx].Mode == filemode.Dir {
			sub = entries[idx].Hash
		}
		h, err := editTree(st, sub, parts[1:], leaf)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		if !h.IsZero() {
			next = &object.TreeEntry{Name: parts[0], Mode: filemode.Dir, Hash: h}
		}
	}
	switch {
	case next != nil && idx >= 0:
		entries[idx] = *next
	case next != nil:
		entries = append(entries, *next)
	case idx >= 0:
		entries = append(entries[:idx], entries[idx+1:]...)
	}
	if len(entries) == 0 {
		return plumbing.ZeroHash, nil
	}
	// Git orders entries by name, a folder's name compared as "name/".
	key := func(e object.TreeEntry) string {
		if e.Mode == filemode.Dir {
			return e.Name + "/"
		}
		return e.Name
	}
	sort.Slice(entries, func(i, j int) bool { return key(entries[i]) < key(entries[j]) })
	obj := st.NewEncodedObject()
	if err := (&object.Tree{Entries: entries}).Encode(obj); err != nil {
		return plumbing.ZeroHash, err
	}
	return st.SetEncodedObject(obj)
}

// ErrNotFound is returned for a path the base branch does not have.
var ErrNotFound = errors.New("k8sblog: not found on the base branch")

// ReadBase fetches the base branch and returns the files under the given
// paths: a file path gives that file, a folder path every file below it.
// A missing path is left out; when no path exists, ErrNotFound.
func (r *Repo) ReadBase(ctx context.Context, paths ...string) (map[string][]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	repo, err := r.open()
	if err != nil {
		return nil, err
	}
	base, err := r.fetchBase(ctx, repo)
	if err != nil {
		return nil, err
	}
	tree, err := base.Tree()
	if err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	for _, p := range paths {
		p = strings.Join(splitPath(p), "/")
		if f, err := tree.File(p); err == nil {
			if out[p], err = readFile(f); err != nil {
				return nil, err
			}
			continue
		}
		sub, err := tree.Tree(p)
		if err != nil {
			continue
		}
		err = sub.Files().ForEach(func(f *object.File) error {
			data, err := readFile(f)
			out[p+"/"+f.Name] = data
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, ErrNotFound
	}
	return out, nil
}

func readFile(f *object.File) ([]byte, error) {
	rd, err := f.Reader()
	if err != nil {
		return nil, err
	}
	defer rd.Close()
	return io.ReadAll(rd)
}

// Push pushes the prepared branch to the fork, replacing the fork's branch
// of the same name: the branch is the tool's own and is rebuilt from the
// fresh base on every change. Pushing the same commit again does nothing.
// Call it only for an approved variant.
func (r *Repo) Push(ctx context.Context, branch string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	repo, err := r.open()
	if err != nil {
		return err
	}
	ref := plumbing.NewBranchReferenceName(branch)
	if _, err := repo.Reference(ref, false); err != nil {
		return fmt.Errorf("k8sblog: branch %s is not prepared: %w", branch, err)
	}
	spec := gitconfig.RefSpec(fmt.Sprintf("+%s:%s", ref, ref))
	err = repo.PushContext(ctx, &git.PushOptions{RemoteName: remoteName, RefSpecs: []gitconfig.RefSpec{spec}, Auth: r.cfg.Auth})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return fmt.Errorf("k8sblog: push %s to the fork: %w", branch, err)
	}
	return nil
}
