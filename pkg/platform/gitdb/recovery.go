package gitdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/cache"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
)

// Recovery of a damaged clone. The engine syncs what it writes, but a clone
// written by an earlier version, a disk that lies about its syncs or a bad
// block can leave a head whose commit, trees or files do not read. The
// product cannot load such a head, and without help it would refuse to
// start until someone repaired the repository by hand.
//
// Open then makes a repaired copy next to the clone, from every object that
// reads and from the data repository, finds the newest state in it that is
// whole, and swaps the two: the damaged clone is renamed, never deleted,
// and never written to. When no whole state can be found, nothing changes
// and Open refuses with ErrUnrecoverable.

// Recovery says what a start did about a damaged clone.
type Recovery struct {
	// At is when, in RFC 3339.
	At string `json:"at"`
	// Damaged is the head that did not read, and Reason why.
	Damaged string `json:"damaged"`
	Reason  string `json:"reason"`
	// Head is the commit the clone went back to, and HeadAt its time. It is
	// Damaged itself when the data repository had what was missing.
	Head   string `json:"head"`
	HeadAt string `json:"head_at"`
	// From says where Head was found.
	From string `json:"from"`
	// Aside is the directory the damaged clone is kept in.
	Aside string `json:"aside"`
}

func (r Recovery) String() string {
	at := r.At
	if t, err := time.Parse(time.RFC3339, r.At); err == nil {
		at = t.UTC().Format("2006-01-02 15:04 UTC")
	}
	s := fmt.Sprintf("The working copy of the data was damaged and was repaired on %s: %s. ", at, r.Reason)
	if r.Head == r.Damaged {
		s += "The data repository had what was missing, so nothing was lost. "
	} else {
		s += fmt.Sprintf("The data now is that of %s (%s); changes made after it may be missing. ", r.HeadAt, r.From)
	}
	return s + fmt.Sprintf("The damaged copy is kept in %s; remove it when it is no longer needed, and this message goes.", r.Aside)
}

const (
	// stagingSuffix names the directory the repaired copy is made in.
	stagingSuffix = ".recovering"
	// recoveryFile is the Recovery, in the directory of the repaired clone.
	// A staging directory without it is not finished.
	recoveryFile = "gitdb-recovery.json"
)

// finishSwap completes a recovery that a crash stopped between its two
// renames, and removes a staging directory that was not finished, which
// holds only copies.
func finishSwap(dir string) error {
	staging := dir + stagingSuffix
	if _, err := os.Stat(staging); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	_, unfinished := os.Stat(filepath.Join(staging, recoveryFile))
	if unfinished != nil || hasObjects(dir) {
		return durable.RemoveAll(staging)
	}
	if err := durable.RemoveAll(dir); err != nil { // holds no object
		return err
	}
	return durable.Rename(staging, dir)
}

// readRecovery is the clone's last recovery, nil when there was none or the
// damaged copy is gone.
func readRecovery(dir string) *Recovery {
	path := filepath.Join(dir, recoveryFile)
	raw, err := os.ReadFile(path) //nolint:gosec // a fixed name in the clone's directory
	if err != nil {
		return nil
	}
	var r Recovery
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	if _, err := os.Stat(r.Aside); errors.Is(err, fs.ErrNotExist) {
		_ = durable.Remove(path)
		return nil
	}
	return &r
}

// checkHead reads the head's commit and all its files, and the same of the
// commits under it that the remote is not known to have: a push sends every
// one of those, so a hole in them would stop the sync for good. A file many
// commits share is read once.
func checkHead(ctx context.Context, st *lockedStorer, branch plumbing.ReferenceName, head plumbing.Hash) error {
	pushed := plumbing.ZeroHash
	if ref, err := st.Reference(plumbing.NewRemoteReferenceName("origin", branch.Short())); err == nil {
		pushed = ref.Hash()
	}
	return wholeDownTo(ctx, st, head, pushed)
}

// wholeDownTo reads the commits from head down to base, without base, and
// the head in any case. A zero base is the whole history.
func wholeDownTo(ctx context.Context, st storer.EncodedObjectStorer, head, base plumbing.Hash) error {
	c := newChecker(ctx, st, InClone)
	c.first = true
	for h := head; !h.IsZero(); {
		commit, err := c.commit(h)
		if err != nil {
			return err
		}
		if len(c.damage) > 0 {
			return c.damage[0]
		}
		if h == base || len(commit.ParentHashes) == 0 || commit.ParentHashes[0] == base {
			return nil
		}
		h = commit.ParentHashes[0]
	}
	return nil
}

// recovering is one recovery on its way.
type recovering struct {
	ctx    context.Context
	remote gitstore.Remote
	opts   gitstore.Options
	branch plumbing.ReferenceName
	name   string
	log    *slog.Logger

	st *lockedStorer
	// pushed is the remote's branch as the clone last knew it, tip as the
	// remote says now; zero when unknown, unreachable or not whole.
	pushed, tip plumbing.Hash
	// local is the newest commit of the clone's own, for a head whose commit
	// object is gone: its parent, as a rule.
	local   plumbing.Hash
	commits map[plumbing.Hash]*object.Commit
}

// recoverDamaged repairs the clone in dir, whose head does not read because
// of cause.
func recoverDamaged(ctx context.Context, dir string, remote gitstore.Remote, opts gitstore.Options, branch plumbing.ReferenceName, head plumbing.Hash, name string, log *slog.Logger, cause error) error {
	log.Error(name+": the clone is damaged; looking for the newest whole state", "dir", dir, "head", head.String(), "err", cause)
	refuse := func(err error) error {
		return fmt.Errorf("%w: the clone %s is damaged at %s (%w), and no whole state was found to go back to: %w. Nothing was changed. "+
			"Restore it from a backup, or make the data repository available and start again", ErrUnrecoverable, dir, head, cause, err)
	}
	staging := dir + stagingSuffix
	if err := durable.RemoveAll(staging); err != nil {
		return refuse(err)
	}
	if err := linkTree(dir, staging); err != nil {
		return refuse(fmt.Errorf("copy the clone: %w", err))
	}
	opts.Dir = staging
	r := &recovering{ctx: ctx, remote: remote, opts: opts, branch: branch, name: name, log: log, st: newCloneStorer(staging)}
	newHead, from, err := r.repair(head)
	if err != nil {
		r.st.closePacks()
		_ = durable.RemoveAll(staging)
		return refuse(err)
	}
	commit, err := object.GetCommit(r.st, newHead)
	r.st.closePacks()
	if err != nil {
		return refuse(err)
	}
	now := time.Now().UTC()
	rec := Recovery{At: now.Format(time.RFC3339), Damaged: head.String(), Reason: cause.Error(), Head: newHead.String(),
		HeadAt: commit.Committer.When.UTC().Format("2006-01-02 15:04:05 UTC"), From: from, Aside: asideName(dir, now)}
	raw, err := json.MarshalIndent(rec, "", " ")
	if err != nil {
		return err
	}
	if err := durable.SyncAll(staging); err != nil {
		return refuse(err)
	}
	if err := durable.WriteFile(filepath.Join(staging, recoveryFile), append(raw, '\n'), 0o644); err != nil {
		return refuse(err)
	}
	if err := durable.Rename(dir, rec.Aside); err != nil {
		return refuse(fmt.Errorf("set the damaged clone aside: %w", err))
	}
	// From here finishSwap completes the swap after a crash.
	if err := durable.Rename(staging, dir); err != nil {
		return fmt.Errorf("%s: put the repaired clone in %s: %w", name, dir, err)
	}
	log.Error(name+": the damaged clone was set aside and the product goes on from a whole state",
		"aside", rec.Aside, "damaged", rec.Damaged, "head", rec.Head, "head_at", rec.HeadAt, "from", rec.From)
	return nil
}

func asideName(dir string, now time.Time) string {
	base := dir + ".damaged-" + now.Format("20060102T150405Z")
	name := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(name); errors.Is(err, fs.ErrNotExist) {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
}

// linkTree makes a copy of a repository in which the object files, which
// are never written to again, are hard links and the rest are copies.
func linkTree(from, to string) error {
	return filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, p)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, 0o750)
		case !d.Type().IsRegular() || strings.HasSuffix(rel, ".lock"):
			return nil
		case strings.HasPrefix(filepath.ToSlash(rel), "objects/") && os.Link(p, dst) == nil: //nolint:gosec // both directories are the server's own
			return nil
		}
		return copyFile(p, dst)
	})
}

func copyFile(from, to string) error {
	in, err := os.Open(from) //nolint:gosec // a file of the clone
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // as git makes its files
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	return err
}

// repair makes the staging copy whole and points its branch at the state it
// found, which it returns with where it came from.
func (r *recovering) repair(head plumbing.Hash) (plumbing.Hash, string, error) {
	if err := r.dropDamaged(); err != nil {
		return plumbing.ZeroHash, "", err
	}
	tracking := plumbing.NewRemoteReferenceName("origin", r.branch.Short())
	if ref, err := r.st.Reference(tracking); err == nil {
		r.pushed = ref.Hash()
	}
	if h, _, err := recoverHead(r.st, r.st.dir, r.branch); err == nil {
		r.local = h
	}
	if err := r.st.RemoveReference(tracking); err != nil {
		return plumbing.ZeroHash, "", err
	}
	if err := r.fill(); err != nil {
		r.log.Warn(r.name+": the data repository cannot help with the damaged clone", "repo", r.remote.URL, "err", err)
	}
	if err := r.readCommits(); err != nil {
		return plumbing.ZeroHash, "", err
	}
	newHead, from, err := r.choose(head)
	if err != nil {
		return plumbing.ZeroHash, "", err
	}
	if err := r.st.SetReference(plumbing.NewHashReference(r.branch, newHead)); err != nil {
		return plumbing.ZeroHash, "", err
	}
	// The tracking ref says what the next push may leave out and whether
	// the remote moved, so it stays only where the new head stands on it;
	// without it the next fetch replays the head onto the remote's branch.
	for _, base := range []plumbing.Hash{r.tip, r.pushed} {
		if !base.IsZero() && r.descends(newHead, base) {
			if err := r.st.SetReference(plumbing.NewHashReference(tracking, base)); err != nil {
				return plumbing.ZeroHash, "", err
			}
			break
		}
	}
	return newHead, from, r.st.SetReference(plumbing.NewHashReference(pushRef, newHead))
}

// dropDamaged removes from the copy every object that does not read. A pack
// with damaged objects is replaced by one of those that do.
func (r *recovering) dropDamaged() error {
	dir := r.st.dir
	loose, err := looseObjects(dir)
	if err != nil {
		return err
	}
	for _, h := range loose {
		if checkLoose(dir, h) != nil {
			s := h.String()
			if err := durable.Remove(filepath.Join(dir, "objects", s[:2], s[2:])); err != nil {
				return err
			}
		}
	}
	packs := filepath.Join(dir, "objects", "pack")
	bases := map[string]bool{}
	entries, err := os.ReadDir(packs)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); strings.HasPrefix(e.Name(), "pack-") && (ext == ".pack" || ext == ".idx") {
			bases[strings.TrimSuffix(e.Name(), ext)] = true
		}
	}
	for base := range bases {
		if err := r.repairPack(filepath.Join(packs, base)); err != nil {
			return err
		}
	}
	r.st.Reindex()
	return nil
}

// repairPack replaces a damaged pack of the copy.
func (r *recovering) repairPack(base string) error {
	whole, damaged, err := readPack(base)
	if err == nil && damaged == 0 {
		return nil
	}
	// Out of the way first: go-git reads every index it finds, and does not
	// write a pack or an index whose name is taken.
	away := filepath.Join(r.st.dir, "damaged-"+filepath.Base(base))
	for _, ext := range []string{".idx", ".pack", ".rev", ".bitmap", ".mtimes", ".keep"} {
		if err := os.Rename(base+ext, away+ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	r.st.Reindex()
	switch {
	case err != nil:
		// No index: go-git builds it anew if the pack is whole.
		if in, oerr := os.Open(away + ".pack"); oerr == nil {
			err := packfile.UpdateObjectStorage(r.st, in)
			_ = in.Close()
			r.log.Warn(r.name+": a pack without a readable index", "pack", filepath.Base(base), "read_again", err == nil, "err", err)
		}
	case len(whole) > 0:
		p, closePack, err := openPack(away)
		if err != nil {
			return err
		}
		err = writePack(r.st, onePack{EncodedObjectStorer: r.st, p: p}, whole)
		closePack()
		if err != nil {
			return fmt.Errorf("save the readable objects of %s: %w", filepath.Base(base), err)
		}
		r.log.Warn(r.name+": a damaged pack", "pack", filepath.Base(base), "objects", len(whole), "damaged", damaged)
	}
	r.st.Reindex()
	left, _ := filepath.Glob(away + ".*")
	for _, p := range left {
		if err := durable.Remove(p); err != nil {
			return err
		}
	}
	return nil
}

// onePack reads objects whole from one pack.
type onePack struct {
	storer.EncodedObjectStorer
	p *packfile.Packfile
}

func (o onePack) EncodedObject(_ plumbing.ObjectType, h plumbing.Hash) (plumbing.EncodedObject, error) {
	return o.p.Get(h)
}

// openPack opens base.pack with base.idx.
func openPack(base string) (*packfile.Packfile, func(), error) {
	dir, name := newDirFS(filepath.Dir(base)), filepath.Base(base)
	f, err := dir.Open(name + ".idx")
	if err != nil {
		return nil, nil, err
	}
	idx := idxfile.NewMemoryIndex()
	err = idxfile.NewDecoder(f).Decode(idx)
	_ = f.Close()
	if err != nil {
		return nil, nil, err
	}
	pf, err := dir.Open(name + ".pack")
	if err != nil {
		return nil, nil, err
	}
	p := packfile.NewPackfileWithCache(idx, dir, pf, cache.NewObjectLRU(16*cache.MiByte), 0)
	return p, func() { _ = p.Close() }, nil
}

// readPack reads every object of a pack; the error says that its index does
// not read or the pack is not there.
func readPack(base string) (whole []plumbing.Hash, damaged int, err error) {
	p, closePack, err := openPack(base)
	if err != nil {
		return nil, 0, err
	}
	defer closePack()
	entries, err := p.Entries()
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = entries.Close() }()
	for {
		e, err := entries.Next()
		if errors.Is(err, io.EOF) {
			return whole, damaged, nil
		}
		if err != nil {
			return nil, 0, err
		}
		if _, err := readWhole(onePack{p: p}, e.Hash, plumbing.AnyObject); err != nil {
			damaged++
			continue
		}
		whole = append(whole, e.Hash)
	}
}

// fill brings the objects of the data repository into the copy, and its
// branch as r.tip when that is whole.
func (r *recovering) fill() error {
	var tip plumbing.Hash
	if dir := localRepo(r.remote.URL); dir != "" {
		// Object by object: the repository is on the same disk and may be
		// damaged as well, and then it cannot serve a fetch.
		from := newStorer(dir)
		ref, err := from.Reference(r.branch)
		if err != nil {
			return err
		}
		tip = ref.Hash()
		hashes, err := from.HashesWithPrefix(nil)
		if err != nil {
			return err
		}
		for _, h := range hashes {
			if r.st.HasEncodedObject(h) == nil {
				continue
			}
			o, err := readWhole(from, h, plumbing.AnyObject)
			if err != nil {
				continue
			}
			if _, err := r.st.SetEncodedObject(o); err != nil {
				return err
			}
		}
	} else {
		// Without the tracking ref the fetch asks for the whole history.
		var err error
		if tip, _, err = gitstore.Open(r.st, r.opts).Fetch(r.ctx, r.remote); err != nil {
			return err
		}
		if err := r.st.RemoveReference(plumbing.NewRemoteReferenceName("origin", r.branch.Short())); err != nil {
			return err
		}
	}
	if err := wholeDownTo(r.ctx, r.st, tip, tip); err != nil {
		return fmt.Errorf("its branch is damaged: %w", err)
	}
	r.tip = tip
	return nil
}

func (r *recovering) readCommits() error {
	r.commits = map[plumbing.Hash]*object.Commit{}
	iter, err := r.st.IterEncodedObjects(plumbing.CommitObject)
	if err != nil {
		return err
	}
	return iter.ForEach(func(o plumbing.EncodedObject) error {
		c, err := object.DecodeCommit(r.st, o)
		if err == nil {
			r.commits[c.Hash] = c
		}
		return nil
	})
}

// chain lists the commits from h back along first parents as far as they
// are there; whole says that it ends at a first commit.
func (r *recovering) chain(h plumbing.Hash) (list []*object.Commit, whole bool) {
	for {
		c := r.commits[h]
		if c == nil {
			return list, false
		}
		list = append(list, c)
		if len(c.ParentHashes) == 0 {
			return list, true
		}
		h = c.ParentHashes[0]
	}
}

func (r *recovering) descends(h, from plumbing.Hash) bool {
	list, _ := r.chain(h)
	return slices.ContainsFunc(list, func(c *object.Commit) bool { return c.Hash == from })
}

// wholeTree reports that all files of the commit read.
func (r *recovering) wholeTree(h plumbing.Hash) bool { return wholeDownTo(r.ctx, r.st, h, h) == nil }

// choose finds the state to go on from: the damaged head itself when the
// data repository had what was missing; else the newest commit under it
// whose files all read, or the data repository's branch when that has more.
func (r *recovering) choose(head plumbing.Hash) (plumbing.Hash, string, error) {
	best := r.newestWhole(head)
	if best == nil {
		best = r.newestWhole(r.local)
	}
	const fromRemote = "from the data repository"
	switch {
	case best == nil && r.tip.IsZero():
		return plumbing.ZeroHash, "", errors.New("no commit of the clone has all its files, and the data repository gives none")
	case best == nil:
		return r.tip, fromRemote, nil
	case best.Hash != head && r.descends(r.tip, best.Hash):
		return r.tip, fromRemote, nil
	}
	const fromClone = "the newest whole commit of the clone"
	// A push sends every commit the remote does not have, and a replay
	// walks them, so all of them must read.
	base := r.pushed
	if !r.tip.IsZero() && r.descends(best.Hash, r.tip) {
		base = r.tip
	}
	if list, whole := r.chain(best.Hash); whole && wholeDownTo(r.ctx, r.st, best.Hash, baseIn(list, base)) == nil {
		return best.Hash, fromClone, nil
	}
	// The files of best read, but the history under it has a hole the
	// remote does not have either. Its files go on as one commit on top of
	// the newest history that is whole.
	under := r.newestPushable(best, base)
	if under == nil {
		return plumbing.ZeroHash, "", errors.New("no commit of the clone has a whole history")
	}
	h, err := r.squash(best, under)
	return h, fromClone + ", without the history between " + under.Hash.String() + " and " + best.Hash.String(), err
}

// baseIn is base when the list has it, else zero: the whole history.
func baseIn(list []*object.Commit, base plumbing.Hash) plumbing.Hash {
	if slices.ContainsFunc(list, func(c *object.Commit) bool { return c.Hash == base }) {
		return base
	}
	return plumbing.ZeroHash
}

// newestWhole is the first commit from h down whose files all read.
func (r *recovering) newestWhole(h plumbing.Hash) *object.Commit {
	list, _ := r.chain(h)
	for _, c := range list {
		if r.wholeTree(c.Hash) {
			return c
		}
	}
	return nil
}

// newestPushable is the commit to put the files of best on: base, which the
// remote has, when its history is there; else the newest commit not after
// best whose whole history reads.
func (r *recovering) newestPushable(best *object.Commit, base plumbing.Hash) *object.Commit {
	if list, whole := r.chain(base); whole && r.wholeTree(base) {
		// Of the commits on top of base, those below the hole are kept.
		up, _ := r.chain(best.Hash)
		for _, c := range up {
			if l, whole := r.chain(c.Hash); whole && baseIn(l, base) == base && wholeDownTo(r.ctx, r.st, c.Hash, base) == nil {
				return c
			}
		}
		return list[0]
	}
	var all []*object.Commit
	for _, c := range r.commits {
		if !c.Committer.When.After(best.Committer.When) && c.Hash != best.Hash {
			all = append(all, c)
		}
	}
	slices.SortFunc(all, func(a, b *object.Commit) int {
		if d := b.Committer.When.Compare(a.Committer.When); d != 0 {
			return d
		}
		return strings.Compare(a.Hash.String(), b.Hash.String())
	})
	for _, c := range all {
		if _, whole := r.chain(c.Hash); whole && wholeDownTo(r.ctx, r.st, c.Hash, plumbing.ZeroHash) == nil {
			return c
		}
	}
	return nil
}

// squash commits the files of best on top of under.
func (r *recovering) squash(best, under *object.Commit) (plumbing.Hash, error) {
	who := object.Signature{Name: r.opts.Committer.Name, Email: r.opts.Committer.Email, When: time.Now()}
	c := &object.Commit{Author: who, Committer: who, TreeHash: best.TreeHash, ParentHashes: []plumbing.Hash{under.Hash},
		Message: fmt.Sprintf("%s: go on after damage\n\nThe files are those of %s. The commits between it and the\nparent of this one cannot all be read.\n", r.name, best.Hash)}
	o := r.st.NewEncodedObject()
	if err := c.Encode(o); err != nil {
		return plumbing.ZeroHash, err
	}
	h, err := r.st.SetEncodedObject(o)
	if err != nil {
		return h, err
	}
	r.commits[h], err = object.DecodeCommit(r.st, o)
	return h, err
}
