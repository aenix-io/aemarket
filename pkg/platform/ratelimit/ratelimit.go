// Package ratelimit limits how often a key (a visitor's address, a form, a
// mailbox) may do something, with token buckets in memory.
package ratelimit

import (
	"math"
	"net/netip"
	"sync"
	"time"
)

// Rate is one limit: at most Limit requests per Per, refilled evenly.
type Rate struct {
	Limit int
	Per   time.Duration
}

type bucket struct {
	tokens []float64
	last   time.Time
}

// Limiter is a token bucket per key (a visitor's address) for each rate, in
// memory: a request passes when every bucket has a token. Idle keys whose
// buckets are full again are swept away as the limiter is used.
type Limiter struct {
	mu      sync.Mutex
	opts    Options
	rates   []Rate
	buckets map[string]*bucket
	calls   int
}

// Options are what a limiter does beyond counting; the zero value does
// nothing more.
type Options struct {
	// GroupIPv6 counts the IPv6 addresses of one /64 network as one key: a
	// visitor owns the whole network and can change the address within it at
	// will. Keys that are not IPv6 addresses stay as they are.
	GroupIPv6 bool
	// MaxKeys caps the keys kept in memory; 0 is no cap. A new key above
	// the cap takes the place of one of the least used.
	MaxKeys int
}

// New makes a limiter with the rates. A limiter without rates would let
// everything through, so it panics: that is a mistake in the program.
func New(rates ...Rate) *Limiter { return NewWith(Options{}, rates...) }

// NewWith is New with options.
func NewWith(opts Options, rates ...Rate) *Limiter {
	if len(rates) == 0 {
		panic("ratelimit: a limiter needs at least one rate")
	}
	return &Limiter{opts: opts, rates: rates, buckets: map[string]*bucket{}}
}

// group is the key a request is counted under.
func (l *Limiter) group(key string) string {
	if !l.opts.GroupIPv6 {
		return key
	}
	a, err := netip.ParseAddr(key)
	if err != nil {
		return key
	}
	if a = a.Unmap(); a.Is4() {
		return a.String()
	}
	return netip.PrefixFrom(a.WithZone(""), 64).Masked().String()
}

// evictSample is how many keys are compared to make room for a new one.
const evictSample = 16

// makeRoom drops the key with the most tokens left among a few taken at
// random. Forgetting that one gives a visitor the least back, and comparing
// a few keeps the cost of a request the same however many keys there are.
func (l *Limiter) makeRoom(now time.Time) {
	if l.opts.MaxKeys <= 0 || len(l.buckets) < l.opts.MaxKeys {
		return
	}
	victim, best, n := "", -1.0, 0
	for k, b := range l.buckets {
		l.refill(b, now)
		left := 1.0
		for i, r := range l.rates {
			left = math.Min(left, b.tokens[i]/float64(r.Limit))
		}
		if left > best {
			victim, best = k, left
		}
		if n++; n == evictSample {
			break
		}
	}
	delete(l.buckets, victim)
}

// sweepEvery is how many calls pass between sweeps of idle keys.
const sweepEvery = 1024

// Allow takes a token from each of the key's buckets at now; when one is
// empty it takes nothing and returns false with the wait until a token is
// back.
func (l *Limiter) Allow(key string, now time.Time) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls++
	if l.calls%sweepEvery == 0 {
		l.sweep(now)
	}
	key = l.group(key)
	b, ok := l.buckets[key]
	if !ok {
		l.makeRoom(now)
		b = &bucket{tokens: make([]float64, len(l.rates)), last: now}
		for i, r := range l.rates {
			b.tokens[i] = float64(r.Limit)
		}
		l.buckets[key] = b
	}
	l.refill(b, now)
	var wait time.Duration
	for i, r := range l.rates {
		if b.tokens[i] < 1 {
			per := r.Per / time.Duration(r.Limit)
			w := time.Duration(math.Ceil((1 - b.tokens[i]) * float64(per)))
			if w > wait {
				wait = w
			}
		}
	}
	if wait > 0 {
		return false, wait
	}
	for i := range l.rates {
		b.tokens[i]--
	}
	return true, 0
}

func (l *Limiter) refill(b *bucket, now time.Time) {
	elapsed := now.Sub(b.last)
	if elapsed <= 0 {
		return
	}
	for i, r := range l.rates {
		b.tokens[i] = math.Min(float64(r.Limit), b.tokens[i]+elapsed.Seconds()*float64(r.Limit)/r.Per.Seconds())
	}
	b.last = now
}

// sweep drops the keys whose buckets are full again: they hold nothing a
// fresh bucket would not.
func (l *Limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		l.refill(b, now)
		full := true
		for i, r := range l.rates {
			if b.tokens[i] < float64(r.Limit) {
				full = false
				break
			}
		}
		if full {
			delete(l.buckets, k)
		}
	}
}

// Len is the number of keys the limiter tracks.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}
