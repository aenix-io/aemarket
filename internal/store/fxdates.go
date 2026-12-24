package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The day of an fx rate. A table saved before the days were kept has none,
// and neither has the one a new repository starts with; such a rate takes
// the day the settings file got its current content, which only the history
// tells. The walk there reads every commit since that day, so what it found
// is kept next to the clone's own files (settingsRunFile) and the next walk
// ends at a commit an earlier one began at.

// missingFXDates reports a rate of the fx table without the day it was set.
func missingFXDates(st model.Settings) bool {
	for code := range st.FX {
		if st.FXDates[code] == "" {
			return true
		}
	}
	return false
}

// datesFX gives every rate without a day the given one. The next save of
// the settings writes them.
func datesFX(st *model.Settings, day string) {
	if day == "" {
		return
	}
	dates := make(map[string]string, len(st.FX))
	for code := range st.FX {
		dates[code] = st.FXDates[code]
		if dates[code] == "" {
			dates[code] = day
		}
	}
	st.FXDates = dates
}

// settingsRun is a finished walk: every commit of Heads holds the settings
// file with the content Blob, and so does every commit on its first-parent
// line back to the one made on Day. That stays true whatever is committed
// later, so it needs no invalidation: a walk uses it only when it meets one
// of the Heads without having left the blob.
type settingsRun struct {
	Blob string `json:"blob"`
	Day  string `json:"day"`
	// Heads are the commits walks began at, newest first. Several are kept
	// because a replay onto a moved remote rewrites the newest ones.
	Heads []string `json:"heads"`
}

const (
	// settingsDayWalk bounds the walk through the history.
	settingsDayWalk = 50000
	// settingsRunHeads is how many commits a run remembers.
	settingsRunHeads = 8
	// settingsRunWrites is after how many writes the run is brought up to
	// the head: the next start walks about that many commits at most.
	settingsRunWrites = 256
	// settingsRunFile holds the run in the clone's directory. It is a cache
	// of this clone and no part of the data repository; without it, or with
	// one that does not read, the history is walked again.
	settingsRunFile = "aemarket-settings-day.json"
)

// settingsDay is the day (UTC) the settings file took its current content:
// the oldest commit of the head's first-parent line that still holds the
// blob without a break. known is an earlier walk's run, or nil. The run
// returned is nil when an object did not read: the day is then only the
// best that could be told, and must not be kept.
func settingsDay(head *object.Commit, blob plumbing.Hash, known *settingsRun) (string, *settingsRun) {
	run := &settingsRun{Blob: blob.String(), Heads: []string{head.Hash.String()}}
	if known != nil && known.Blob != run.Blob {
		known = nil
	}
	c := head
	for range settingsDayWalk {
		if known != nil && slices.Contains(known.Heads, c.Hash.String()) {
			run.Day = known.Day
			for _, h := range known.Heads {
				if len(run.Heads) < settingsRunHeads && h != run.Heads[0] {
					run.Heads = append(run.Heads, h)
				}
			}
			return run.Day, run
		}
		if c.NumParents() == 0 {
			break
		}
		p, err := c.Parent(0)
		if err != nil {
			return commitDay(c), nil
		}
		was, err := blobAt(p, settingsPath)
		if err != nil {
			return commitDay(c), nil
		}
		if was != blob {
			break
		}
		c = p
	}
	run.Day = commitDay(c)
	return run.Day, run
}

func commitDay(c *object.Commit) string { return c.Committer.When.UTC().Format(time.DateOnly) }

// readSettingsRun reads the run kept in a clone's directory; nil when there
// is none that reads.
func readSettingsRun(dir string) *settingsRun {
	raw, err := os.ReadFile(filepath.Join(dir, settingsRunFile)) // #nosec G304 -- a fixed name in the clone's directory
	if err != nil {
		return nil
	}
	var r settingsRun
	if json.Unmarshal(raw, &r) != nil {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, r.Day); err != nil {
		return nil
	}
	return &r
}

// save keeps the run in a clone's directory. The file is replaced whole; a
// torn one after a power loss does not read and is ignored.
func (r *settingsRun) save(dir string) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	p := filepath.Join(dir, settingsRunFile)
	if err := os.WriteFile(p+".tmp", raw, 0o600); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// keepSettingsRun takes over the run a load ended with. The caller holds
// the engine's write lock.
func (s *Store) keepSettingsRun(r *settingsRun, dir string) {
	s.fxRun, s.fxWrites = r, 0
	if r == nil {
		return
	}
	if err := r.save(dir); err != nil {
		s.log.Warn("sales: the day of the settings is not kept; the next start reads the history for it", "err", err)
	}
}

// advanceSettingsRun counts a write and, once in settingsRunWrites, brings
// the run up to the head. The caller holds the engine's write lock.
func (s *Store) advanceSettingsRun(settingsWritten bool) {
	if settingsWritten {
		s.fxRun = nil // the next load finds the new content's day
	}
	if s.fxRun == nil {
		return
	}
	if s.fxWrites++; s.fxWrites < settingsRunWrites {
		return
	}
	s.fxWrites = 0
	c, err := s.repo.CommitObject(s.repo.Head())
	if err != nil {
		return // tried again after as many writes
	}
	blob, err := blobAt(c, settingsPath)
	if err != nil || blob.String() != s.fxRun.Blob {
		return
	}
	if _, r := settingsDay(c, blob, s.fxRun); r != nil {
		s.keepSettingsRun(r, s.repo.Dir())
	}
}
