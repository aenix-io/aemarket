package gitdb

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"
	"github.com/go-git/go-git/v5/storage"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Starting over an existing clone. The clone holds every write the server
// acknowledged, pushed or not, so it is never deleted while it holds a
// commit. Refs are written atomically (refs.go), but a clone written by an
// earlier version, which let go-git rewrite the ref file in place, can
// still hold an empty branch ref: a crash or a full volume between the
// truncation and the write left it with no hash. Open then finds the head
// again from the clone's own objects.

// ErrUnrecoverable is returned by Open when the clone holds commits but its
// branch could not be found again; nothing is deleted.
var ErrUnrecoverable = errors.New("gitdb: the clone's branch could not be recovered")

// hasObjects reports whether a clone directory holds any object: a loose
// file or a pack.
func hasObjects(dir string) bool {
	loose, err := looseObjects(dir)
	if err == nil && len(loose) > 0 {
		return true
	}
	packs, _ := filepath.Glob(filepath.Join(dir, "objects", "pack", "pack-*.pack"))
	return len(packs) > 0
}

// recoverHead finds the branch head of a clone whose branch ref is empty
// or unreadable. It reports the zero hash, and no error, when the clone
// holds no commit at all: a clone that failed before it received one,
// which is safe to start again.
//
// The head is the newest commit (by committer time) that no other commit
// names as a parent and that descends from the remote-tracking ref (the
// last commit known to be on the remote) or from the push ref (the head
// the last sync round saw). A replay writes its commits anew, so they are
// newer than the ones it left behind. Without either ref, the newest head.
// A head recorded by git itself (the branch's reflog or ORIG_HEAD, after
// an outside git command) is taken when it is one of those heads.
//
// each passes every commit of the clone to its argument.
func recoverHead(st storage.Storer, dir string, branch plumbing.ReferenceName, each func(func(*object.Commit) error) error) (plumbing.Hash, string, error) {
	parents := map[plumbing.Hash][]plumbing.Hash{}
	when := map[plumbing.Hash]int64{}
	err := each(func(c *object.Commit) error {
		parents[c.Hash] = c.ParentHashes
		when[c.Hash] = c.Committer.When.UnixNano()
		return nil
	})
	if err != nil {
		return plumbing.ZeroHash, "", err
	}
	if len(parents) == 0 {
		return plumbing.ZeroHash, "", nil
	}
	isParent := map[plumbing.Hash]bool{}
	for _, ps := range parents {
		for _, p := range ps {
			isParent[p] = true
		}
	}
	var heads []plumbing.Hash
	for h := range parents {
		if !isParent[h] {
			heads = append(heads, h)
		}
	}
	var bases []plumbing.Hash
	var baseNames []string
	for _, name := range []plumbing.ReferenceName{plumbing.NewRemoteReferenceName("origin", branch.Short()), pushRef} {
		if ref, err := st.Reference(name); err == nil && parents[ref.Hash()] != nil {
			bases = append(bases, ref.Hash())
			baseNames = append(baseNames, name.String())
		}
	}
	isBase := map[plumbing.Hash]bool{}
	for _, b := range bases {
		isBase[b] = true
	}
	descends := func(h plumbing.Hash) bool {
		if len(bases) == 0 {
			return true
		}
		seen := map[plumbing.Hash]bool{}
		stack := []plumbing.Hash{h}
		for len(stack) > 0 {
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if isBase[x] {
				return true
			}
			if seen[x] {
				continue
			}
			seen[x] = true
			stack = append(stack, parents[x]...)
		}
		return false
	}
	var cands []plumbing.Hash
	for _, h := range heads {
		if descends(h) {
			cands = append(cands, h)
		}
	}
	if len(cands) == 0 {
		return plumbing.ZeroHash, "", fmt.Errorf("no commit descends from %s", strings.Join(baseNames, " or "))
	}
	for _, h := range gitRecorded(dir, branch) {
		for _, c := range cands {
			if c == h {
				return h, "the branch's reflog or ORIG_HEAD", nil
			}
		}
	}
	best := cands[0]
	for _, h := range cands[1:] {
		if when[h] > when[best] || when[h] == when[best] && h.String() > best.String() {
			best = h
		}
	}
	how := "the newest commit"
	if len(baseNames) > 0 {
		how += " on top of " + strings.Join(baseNames, " or ")
	}
	return best, how, nil
}

// gitRecorded is what git itself wrote about the branch: the newest entry
// of its reflog and ORIG_HEAD. go-git writes neither; an outside git
// command (the deployment's repack, a hand repair) may have.
func gitRecorded(dir string, branch plumbing.ReferenceName) []plumbing.Hash {
	var out []plumbing.Hash
	if f, err := os.Open(filepath.Join(dir, "logs", filepath.FromSlash(branch.String()))); err == nil {
		var last string
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			last = sc.Text()
		}
		_ = f.Close()
		if fields := strings.Fields(last); len(fields) >= 2 && plumbing.IsHash(fields[1]) {
			out = append(out, plumbing.NewHash(fields[1]))
		}
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "ORIG_HEAD")); err == nil {
		if s := strings.TrimSpace(string(raw)); plumbing.IsHash(s) {
			out = append(out, plumbing.NewHash(s))
		}
	}
	return out
}

// repairHead sets the branch of a clone whose ref came up empty. It
// reports false when the clone holds no commit and may be cloned again.
func repairHead(st storage.Storer, dir string, branch plumbing.ReferenceName, name string, log *slog.Logger) (bool, error) {
	if !hasObjects(dir) {
		return false, nil
	}
	h, how, err := recoverHead(st, dir, branch, func(fn func(*object.Commit) error) error {
		iter, err := st.IterEncodedObjects(plumbing.CommitObject)
		if err != nil {
			return err
		}
		return iter.ForEach(func(o plumbing.EncodedObject) error {
			c, err := object.DecodeCommit(st, o)
			if err != nil {
				return fmt.Errorf("commit %s: %w", o.Hash(), err)
			}
			return fn(c)
		})
	})
	if err != nil {
		return false, fmt.Errorf("%w: %s holds commits but its branch %s is empty or unreadable, and %v. Nothing was deleted. "+
			"Repair the branch with git (git -C %s update-ref %s <commit>) or move the directory aside to clone the data repository again; "+
			"moving it aside loses the writes that were not pushed",
			ErrUnrecoverable, dir, branch, err, dir, branch)
	}
	if h.IsZero() || neverStarted(st, dir, branch, h) {
		return false, nil
	}
	if err := st.SetReference(plumbing.NewHashReference(branch, h)); err != nil {
		return false, fmt.Errorf("%w: set %s in %s to %s: %w", ErrUnrecoverable, branch, dir, h, err)
	}
	log.Warn(name+": the clone's branch ref was empty or unreadable (a crash or a full volume while it was written); recovered it from the clone's own commits",
		"dir", dir, "branch", branch.String(), "head", h.String(), "from", how)
	return true, nil
}

// neverStarted reports a clone whose very first commit was being written
// when the power went: that commit has no parent, no ref was ever written,
// so nothing was acknowledged, and not all its files are there.
func neverStarted(st storage.Storer, dir string, branch plumbing.ReferenceName, h plumbing.Hash) bool {
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(branch.String()))); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	for _, ref := range []plumbing.ReferenceName{plumbing.NewRemoteReferenceName("origin", branch.Short()), pushRef} {
		if _, err := st.Reference(ref); !errors.Is(err, plumbing.ErrReferenceNotFound) {
			return false
		}
	}
	c, err := object.GetCommit(st, h)
	return err == nil && len(c.ParentHashes) == 0 && wholeDownTo(context.Background(), st, h, h) != nil
}

// dropTornRefs removes the clone's ref files that a crash left empty or
// half-written, other than the branch (repairHead sets that one). They are
// the remote-tracking ref and the push ref, which only say how far the
// remote was known to be: without them the next fetch asks for the whole
// branch and the replay finds the shared history itself, so nothing is
// lost. Left in place, they fail every fetch.
func dropTornRefs(dir string, branch plumbing.ReferenceName, product string, log *slog.Logger) error {
	root := filepath.Join(dir, "refs")
	// The files are read and removed through the clone's root, so a ref
	// that is a symlink cannot lead outside the clone.
	clone, err := os.OpenRoot(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = clone.Close() }()
	return filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if name == branch.String() {
			return nil
		}
		raw, err := clone.ReadFile(rel)
		if err != nil {
			return err
		}
		line := strings.TrimSpace(string(raw))
		if plumbing.IsHash(line) || strings.HasPrefix(line, "ref: ") {
			return nil
		}
		log.Warn(product+": removing a ref a crash left empty or torn; the next fetch reads the remote's branch whole", "ref", name, "dir", dir)
		return clone.Remove(rel)
	})
}

// clone clones the data repository and turns a panic inside go-git into
// an error. A remote on the local disk with many packs gets a hint: go-git
// has been seen to overflow its stack reading such a repository, which
// git repack -a -d in it avoids.
func clone(ctx context.Context, st storage.Storer, remote gitstore.Remote, opts gitstore.Options, name string, log *slog.Logger) (repo *gitstore.Repo, err error) {
	hint := ""
	if n := localPacks(remote.URL); n > 20 {
		hint = fmt.Sprintf("; the data repository at %s has %d packs: run git -C %s repack -a -d, then start again", remote.URL, n, localPath(remote.URL))
		log.Warn(name+": the data repository has many packs; cloning it may be slow or fail. Run git repack -a -d in it",
			"repo", remote.URL, "packs", n)
	}
	defer func() {
		if p := recover(); p != nil {
			repo, err = nil, fmt.Errorf("%s: cloning %s failed inside go-git: %v%s", name, remote.URL, p, hint)
		}
	}()
	repo, err = gitstore.Clone(ctx, st, remote, opts, 0)
	if err != nil && hint != "" && !errors.Is(err, gitstore.ErrEmptyRepository) {
		err = fmt.Errorf("%w%s", err, hint)
	}
	return repo, err
}

// localPath is the directory of a remote given as a path or a file URL,
// or "" for a network remote.
func localPath(url string) string {
	if p, ok := strings.CutPrefix(url, "file://"); ok {
		return p
	}
	if strings.Contains(url, "://") || strings.Contains(url, "@") {
		return ""
	}
	return url
}

// localPacks counts the packs of a remote on the local disk; 0 for a
// network remote.
func localPacks(url string) int {
	p := localPath(url)
	if p == "" {
		return 0
	}
	for _, d := range []string{filepath.Join(p, "objects", "pack"), filepath.Join(p, ".git", "objects", "pack")} {
		if packs, err := filepath.Glob(filepath.Join(d, "pack-*.pack")); err == nil && len(packs) > 0 {
			return len(packs)
		}
	}
	return 0
}

var (
	_ storer.EncodedObjectStorer = (*lockedStorer)(nil)
	_ io.Closer                  = (*lockedPackWriter)(nil)
)
