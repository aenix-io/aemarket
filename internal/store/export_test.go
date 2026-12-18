package store

// Test hooks: the sync's counters.

func (s *Store) Pushes() int64  { return s.db.Pushes() }
func (s *Store) Repacks() int64 { return s.db.Repacks() }
