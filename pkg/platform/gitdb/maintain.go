package gitdb

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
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
// program is present, git repack -a -d merges them; that one deletes packs
// go-git has indexed, so it runs under writeMu and the index is rebuilt
// before the lock is let go.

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
	return s.repo.Maintain(ctx)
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
	w, err := st.PackfileWriter()
	if err != nil {
		return err
	}
	closed := false
	defer func() {
		if !closed {
			_ = w.Close()
		}
	}()
	if _, err := packfile.NewEncoder(w, st, false).Encode(hashes, 10); err != nil {
		return fmt.Errorf("pack %d loose objects: %w", len(hashes), err)
	}
	closed = true
	if err := w.Close(); err != nil {
		return fmt.Errorf("index the new pack: %w", err)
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
