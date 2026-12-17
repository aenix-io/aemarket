package store

import "time"

// Test hooks: the sync's timing and packing thresholds, and its counters.

func (s *Store) SetBackoff(base, ceiling time.Duration) { s.backoffBase, s.backoffMax = base, ceiling }
func (s *Store) SetPackThresholds(loose, packs int)     { s.looseThreshold, s.packThreshold = loose, packs }
func (s *Store) Pushes() int64                          { return s.pushes.Load() }
func (s *Store) Repacks() int64                         { return s.repacks.Load() }

// LooseObjects counts the loose objects of a clone directory.
func LooseObjects(dir string) int {
	h, _ := looseObjects(dir)
	return len(h)
}
