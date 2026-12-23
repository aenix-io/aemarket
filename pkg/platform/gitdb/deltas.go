package gitdb

import (
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
)

// Delta cycles. An encoder (a push, a clone served from the local disk, the
// packing of loose objects) takes over the deltas the packs hold: it asks
// the storer for each object as a delta and follows the bases. In one pack
// that ends at a whole object. A repository has several packs, though, and
// the same object may be in more than one: with A stored as a delta on B in
// one pack and B as a delta on A in another, the storer may answer with
// both, and go-git's deltaSelector.fixAndBreakChainsOne then follows A, B,
// A and so on until the stack overflows, which ends the process and cannot
// be recovered from. Fetches and pushes add packs all the time, so such a
// pair is a matter of time.
//
// deltaGraph is what a storer keeps to break the cycle: every delta it gave
// out. One whose base leads back to the object is not given out; the caller
// gets the whole object, as when it is stored so. The deltas given out are
// never forgotten, so two encoders at a time cannot make up a cycle either.
type deltaGraph struct {
	mu    sync.Mutex
	bases map[plumbing.Hash][]plumbing.Hash
}

// add records h as a delta on base; it is false, and nothing is recorded,
// when that would close a cycle.
func (g *deltaGraph) add(h, base plumbing.Hash) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, b := range g.bases[h] {
		if b == base {
			return true
		}
	}
	seen := map[plumbing.Hash]bool{}
	next := []plumbing.Hash{base}
	for len(next) > 0 {
		x := next[len(next)-1]
		next = next[:len(next)-1]
		if x == h {
			return false
		}
		if !seen[x] {
			seen[x] = true
			next = append(next, g.bases[x]...)
		}
	}
	if g.bases == nil {
		g.bases = map[plumbing.Hash][]plumbing.Hash{}
	}
	g.bases[h] = append(g.bases[h], base)
	return true
}
