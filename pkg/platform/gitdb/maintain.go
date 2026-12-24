package gitdb

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/objfile"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/storer"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
)

// Packing the clone. go-git never packs on its own: every commit leaves
// about six loose objects behind, and the push slows down as they grow
// (about 65 ms per thousand on the real data). After a successful push the
// sync packs them once they pass looseThreshold, without writeMu, so
// writes go on meanwhile.
//
// The packing is done in process and touches only loose objects: they are
// written into one new pack, the pack is indexed, and only then are those
// loose files removed. An object is therefore always readable, from its
// loose file or from the new pack, and a commit running at the same time
// adds loose objects the packing did not list and leaves them alone. Packs
// are not rewritten: go-git's RepackObjects walks the whole history and
// overflows the stack on a real one (aeman's gitstore.Repo.Maintain says
// so). When the packs themselves pile up past packThreshold and the git
// program is present, git repack merges them; the old packs, which go-git
// has indexed, are then deleted, so it runs under writeMu and the index is
// rebuilt before the lock is let go.
//
// Nothing is deleted before what replaces it is on disk: the new pack, its
// index and the directory that names them are synced first.

const (
	defaultLooseThreshold = 2000
	defaultPackThreshold  = 50
)

// maintain packs the loose objects when there are enough of them, and
// merges the packs when there are too many and git is at hand.
func (s *DB) maintain(ctx context.Context) error {
	dir := s.repo.Dir()
	if dir == "" {
		return nil
	}
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	loose, err := looseObjects(dir)
	if err != nil {
		return err
	}
	if len(loose) >= s.looseLimit() {
		if err := s.packLoose(loose); err != nil {
			return err
		}
		s.repacks.Add(1)
	}
	packs, err := s.repo.Storer().(*lockedStorer).ObjectPacks()
	if err != nil || len(packs) < s.packLimit() {
		return err
	}
	if _, err := exec.LookPath("git"); err != nil {
		if !s.packsNoted {
			s.packsNoted = true
			s.log.Info(s.name+": the clone holds many packs and the git program is not here to merge them; the deployment's repack keeps them in check", "packs", len(packs))
		}
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.mergePacks(ctx, dir)
}

// mergePacks is git repack -a -d in steps, since git syncs the new pack but
// not the directory that names it before it deletes the old ones: the new
// pack is written, the directory synced, and only then do the packs and
// loose objects it replaces go. The caller holds syncMu and writeMu, so
// nothing else writes to the clone.
func (s *DB) mergePacks(ctx context.Context, dir string) error {
	st := s.repo.Storer().(*lockedStorer)
	defer st.Reindex()
	packs := filepath.Join(dir, "objects", "pack")
	old, err := filepath.Glob(filepath.Join(packs, "pack-*.pack"))
	if err != nil {
		return err
	}
	git := func(args ...string) error {
		//nolint:gosec // git is a fixed binary and dir is the server's own data path
		out, err := exec.CommandContext(ctx, "git", append([]string{"-c", "safe.directory=*", "-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err := git("repack", "-a", "-q"); err != nil {
		return err
	}
	if err := durable.SyncDir(packs); err != nil {
		return err
	}
	now, err := filepath.Glob(filepath.Join(packs, "pack-*.pack"))
	if err != nil {
		return err
	}
	if len(now) == len(old) {
		return nil // everything is in one of the old packs already
	}
	for _, p := range old {
		if err := removePack(strings.TrimSuffix(p, ".pack")); err != nil {
			return err
		}
	}
	return git("prune-packed", "-q")
}

// removePack deletes a pack and its companions, the index first, as git
// does; one that a .keep file protects stays.
func removePack(base string) error {
	if _, err := os.Stat(base + ".keep"); err == nil {
		return nil
	}
	for _, ext := range []string{".idx", ".pack", ".rev", ".bitmap", ".mtimes"} {
		if err := durable.Remove(base + ext); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *DB) looseLimit() int {
	if s.looseThreshold > 0 {
		return s.looseThreshold
	}
	return defaultLooseThreshold
}

func (s *DB) packLimit() int {
	if s.packThreshold > 0 {
		return s.packThreshold
	}
	return defaultPackThreshold
}

// looseObjects lists the loose objects of a clone: the files under
// objects/xx/. go-git writes each one to a temporary file and renames it
// into place, so a listed file is complete.
func looseObjects(dir string) ([]plumbing.Hash, error) {
	root := filepath.Join(dir, "objects")
	subs, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	var out []plumbing.Hash
	for _, sub := range subs {
		if !sub.IsDir() || len(sub.Name()) != 2 || !isHex(sub.Name()) {
			continue
		}
		files, err := os.ReadDir(filepath.Join(root, sub.Name()))
		if errors.Is(err, os.ErrNotExist) {
			continue // an outside repack packed its objects and removed it
		}
		if err != nil {
			return nil, err
		}
		for _, f := range files {
			name := sub.Name() + f.Name()
			if len(name) != 40 || !isHex(name) {
				continue
			}
			out = append(out, plumbing.NewHash(name))
		}
	}
	return out, nil
}

func isHex(s string) bool {
	_, err := hex.DecodeString(strings.ToLower(s))
	return err == nil
}

// packLoose writes the listed loose objects into one new pack, lets the
// storer index it, and removes the loose files.
func (s *DB) packLoose(hashes []plumbing.Hash) (err error) {
	st, ok := s.repo.Storer().(*lockedStorer)
	if !ok {
		return errors.New("the clone's storer cannot write packs")
	}
	if err := writePack(st, st, hashes); err != nil {
		// One damaged file must not keep the others from being packed.
		var damaged []Damage
		hashes, damaged = wholeLoose(s.repo.Dir(), hashes)
		if len(damaged) == 0 {
			return err
		}
		s.noteDamage(damaged)
		s.log.Error(s.name+": loose objects of the clone are damaged; the others are packed without them", "objects", len(damaged), "first", damaged[0].Object, "err", err)
		if len(hashes) == 0 {
			return err
		}
		if err := writePack(st, st, hashes); err != nil {
			return err
		}
	}
	// The new pack is in the index now; a reader that misses a loose file
	// from here on finds the object in it.
	for _, h := range hashes {
		if err := st.DeleteLooseObject(h); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove the packed loose object %s: %w", h, err)
		}
	}
	s.log.Info(s.name+": packed the clone's loose objects", "objects", len(hashes))
	return nil
}

// writePack writes the objects, read from one storer, as one new pack of
// another; the pack is durable when it returns.
func writePack(to *lockedStorer, from storer.EncodedObjectStorer, hashes []plumbing.Hash) error {
	w, err := to.PackfileWriter()
	if err != nil {
		return err
	}
	if _, err := packfile.NewEncoder(w, from, false).Encode(hashes, 10); err != nil {
		_ = w.Close() // the pack does not parse, so it gets no name
		return fmt.Errorf("pack %d objects: %w", len(hashes), err)
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("index the new pack: %w", err)
	}
	return nil
}

// wholeLoose tells the loose objects whose files read, with the content
// their names promise, from the damaged ones.
func wholeLoose(dir string, hashes []plumbing.Hash) (whole []plumbing.Hash, damaged []Damage) {
	for _, h := range hashes {
		err := checkLoose(dir, h)
		switch {
		case err == nil:
			whole = append(whole, h)
		case !errors.Is(err, os.ErrNotExist): // else an outside repack packed it
			damaged = append(damaged, Damage{Where: InClone, Object: h.String(), Err: err.Error()})
		}
	}
	return whole, damaged
}

func checkLoose(dir string, h plumbing.Hash) error {
	return readLoose(dir, h, func(r *objfile.Reader, _ plumbing.ObjectType) error {
		if _, err := io.Copy(io.Discard, r); err != nil {
			return err
		}
		if got := r.Hash(); got != h {
			return fmt.Errorf("the content is that of %s", got)
		}
		return nil
	})
}

func looseType(dir string, h plumbing.Hash) (t plumbing.ObjectType, err error) {
	err = readLoose(dir, h, func(_ *objfile.Reader, is plumbing.ObjectType) error {
		t = is
		return nil
	})
	return t, err
}

func readLoose(dir string, h plumbing.Hash, fn func(*objfile.Reader, plumbing.ObjectType) error) error {
	s := h.String()
	f, err := os.Open(filepath.Join(dir, "objects", s[:2], s[2:])) //nolint:gosec // a name made of the hash
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r, err := objfile.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	t, _, err := r.Header()
	if err != nil {
		return err
	}
	return fn(r, t)
}
