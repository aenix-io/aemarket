package store

import (
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The Strategy section's files (pkg/sales/strategy.go):
//
//	strategy/<year>/plan.yaml
//	strategy/<year>/strategy.md
//	strategy/<year>/facts/<YYYY-MM>.yaml
//
// They are read at the head when asked for, and kept until the head moves,
// the way the access policy is; the sales cache never holds them.
const strategyDir = "strategy"

// The names of a year's files.
const (
	StrategyPlanFile = "plan.yaml"
	StrategyTextFile = "strategy.md"
	strategyFactsDir = "facts"
)

// StrategyFactsFile is the name of a month's facts in a year's directory.
func StrategyFactsFile(month string) string { return strategyFactsDir + "/" + month + ".yaml" }

// StrategyPath is where a file of a year lives in the data repository.
func StrategyPath(year int, name string) string {
	return strategyDir + "/" + strconv.Itoa(year) + "/" + name
}

// StrategyYear is a year's files as stored; nil when missing.
type StrategyYear struct {
	Year int
	Plan []byte
	Text []byte
	// Facts are the months' facts by month (YYYY-MM).
	Facts map[string][]byte
	// PlanVersion is the plan file's blob hash, "" without one.
	PlanVersion string
}

// strategyCache is every year's files at one head.
type strategyCache struct {
	head  plumbing.Hash
	years map[int]StrategyYear
}

// StrategyYears lists the years that have files, oldest first.
func (s *Store) StrategyYears() ([]int, error) {
	var out []int
	err := s.strategyRead(func(c *strategyCache) {
		for y := range c.years {
			out = append(out, y)
		}
	})
	sort.Ints(out)
	return out, err
}

// Strategy is a year's files; ok is false when the year has none.
func (s *Store) Strategy(year int) (StrategyYear, bool, error) {
	var out StrategyYear
	var ok bool
	err := s.strategyRead(func(c *strategyCache) { out, ok = c.years[year] })
	return out, ok, err
}

// WriteStrategy commits a year's files as actor: names are relative to the
// year's directory (plan.yaml, strategy.md, facts/2027-03.yaml). The
// summary goes into the commit message and must hold no figures.
func (s *Store) WriteStrategy(actor, summary string, year int, files map[string][]byte) error {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	writes := make([]gitstore.FileWrite, 0, len(names))
	for _, n := range names {
		if !strategyFileName(n) {
			return fmt.Errorf("strategy: %s is not a file of a year", n)
		}
		writes = append(writes, gitstore.FileWrite{Path: StrategyPath(year, n), Data: files[n]})
	}
	if err := s.db.Commit(actor, summary, writes, nil); err != nil {
		return fmt.Errorf("could not commit the strategy: %w", err)
	}
	return nil
}

// strategyRead runs fn on the files at the head, read again when it moved.
func (s *Store) strategyRead(fn func(*strategyCache)) error {
	return s.db.Locked(func() error {
		head := s.repo.Head()
		c := s.strategy
		if c == nil || c.head != head {
			var next *strategyCache
			err := s.reindexed("read strategy", func() error {
				var err error
				next, err = s.readStrategyLocked(head)
				return err
			})
			if err != nil {
				return err
			}
			s.strategy, c = next, next
		}
		fn(c)
		return nil
	})
}

func (s *Store) readStrategyLocked(head plumbing.Hash) (*strategyCache, error) {
	c := &strategyCache{head: head, years: map[int]StrategyYear{}}
	if head.IsZero() {
		return c, nil
	}
	commit, err := s.repo.CommitObject(head)
	if err != nil {
		return nil, fmt.Errorf("cannot read the strategy: %w", err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("cannot read the strategy: %w", err)
	}
	if _, err := tree.FindEntry(strategyDir); errors.Is(err, object.ErrEntryNotFound) || errors.Is(err, object.ErrDirectoryNotFound) {
		return c, nil // no strategy yet
	} else if err != nil {
		return nil, fmt.Errorf("cannot read the strategy: %w", err)
	}
	dir, err := tree.Tree(strategyDir)
	if err != nil {
		return nil, fmt.Errorf("cannot read the strategy: %w", err)
	}
	err = gitdb.WalkFiles(dir, func(f *object.File) error {
		year, name, ok := yearFile(f.Name)
		if !ok {
			return nil // not a year's file
		}
		rd, err := f.Reader()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(rd)
		_ = rd.Close()
		if err != nil {
			return err
		}
		y := c.years[year]
		y.Year = year
		if y.Facts == nil {
			y.Facts = map[string][]byte{}
		}
		switch {
		case name == StrategyPlanFile:
			y.Plan, y.PlanVersion = raw, f.Hash.String()
		case name == StrategyTextFile:
			y.Text = raw
		case path.Dir(name) == strategyFactsDir && strings.HasSuffix(name, ".yaml"):
			y.Facts[strings.TrimSuffix(path.Base(name), ".yaml")] = raw
		default:
			return nil
		}
		c.years[year] = y
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("cannot read the strategy: %w", err)
	}
	return c, nil
}

// strategyFileName reports a name WriteStrategy takes: the plan, the text,
// or a month's facts directly in the facts directory.
func strategyFileName(n string) bool {
	if n == StrategyPlanFile || n == StrategyTextFile {
		return true
	}
	month, ok := strings.CutPrefix(n, strategyFactsDir+"/")
	return ok && strings.HasSuffix(month, ".yaml") && !strings.Contains(month, "/")
}

// yearFile splits a path under the strategy's directory into its year and
// the name inside the year's directory.
func yearFile(p string) (int, string, bool) {
	dir, name, ok := strings.Cut(p, "/")
	if !ok {
		return 0, "", false
	}
	year, err := strconv.Atoi(dir)
	return year, name, err == nil
}
