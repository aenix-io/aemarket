package gitdb

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The sync: a write commits to the local clone under writeMu and returns;
// the commit on the volume is the acknowledgement. Pushing to the data
// repository happens later, in the background, without writeMu: a write
// never waits for the network or for go-git's push, which walks the object
// graph and takes over a second on the real data.
//
// Only the replay of local commits onto a moved remote and the reload that
// follows it take writeMu. The push sends pushRef, a ref the sync alone
// writes: the head as the round saw it, which commits made during the push
// do not move.

// pushRef is the local ref the sync pushes: the head as it stood when the
// round began. Its name predates the package and is kept, since the
// recovery of an existing clone (recover.go) reads it.
const pushRef = plumbing.ReferenceName("refs/aemarket/push")

const (
	// defaultBackoff and maxBackoff space the rounds after a failure.
	defaultBackoff = time.Second
	maxBackoff     = time.Minute
	// flushTimeout bounds the last push when Run is told to stop.
	flushTimeout = 15 * time.Second
	// pushAttempts is how many times a round fetches, replays and pushes
	// again when the push is refused because the remote moved meanwhile.
	pushAttempts = 3
	// recheckAfter is the least time between two checks of the history that
	// failed packing asks for.
	recheckAfter = time.Hour
)

// Run pushes what was committed and fetches what others wrote, until ctx
// ends: soon after a write, and on every tick. Writes that come while a
// round runs are coalesced into the next round. After a failure the rounds
// back off exponentially, from one second up to a minute; a write during
// the backoff waits for it rather than hammering a remote that is down.
// When ctx ends, Run makes one last bounded push.
func (s *DB) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	base, ceiling := s.backoff()
	checks := s.startChecks(ctx)
	defer checks.Wait()
	checks.kick()
	var checkedAt time.Time
	wait := time.Duration(0)
	var retry <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			s.flush()
			return
		case <-s.kick:
			if retry != nil {
				continue // the retry timer runs the next round
			}
		case <-t.C:
			if retry != nil {
				continue
			}
		case <-retry:
		}
		syncCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err := s.Sync(syncCtx)
		cancel()
		s.setErr(err)
		if err != nil {
			if ctx.Err() != nil {
				continue // stopping; the flush comes next
			}
			wait = min(max(2*wait, base), ceiling)
			s.log.Warn(s.name+": sync failed; will retry", "err", err, "in", wait)
			retry = time.After(wait)
			continue
		}
		wait, retry = 0, nil
		if err := s.maintain(ctx); err != nil && ctx.Err() == nil {
			s.log.Warn(s.name+": packing the clone's loose objects failed; will try after the next push", "err", err)
			// A damaged object is a likely reason. The packing is tried after
			// every push, the check reads the whole history.
			if time.Since(checkedAt) > recheckAfter {
				checkedAt = time.Now()
				checks.kick()
			}
		}
	}
}

// historyChecks runs CheckHistory in the background, one at a time.
type historyChecks struct {
	sync.WaitGroup
	c chan struct{}
}

func (h *historyChecks) kick() {
	select {
	case h.c <- struct{}{}:
	default:
	}
}

func (s *DB) startChecks(ctx context.Context) *historyChecks {
	h := &historyChecks{c: make(chan struct{}, 1)}
	h.Go(func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-h.c:
			}
			if err := s.CheckHistory(ctx); err != nil && ctx.Err() == nil {
				s.log.Warn(s.name+": the history could not be checked for damage", "err", err)
			}
		}
	})
	return h
}

// flush is the last push before the server stops.
func (s *DB) flush() {
	ctx, cancel := context.WithTimeout(context.Background(), flushTimeout)
	defer cancel()
	if err := s.Sync(ctx); err != nil {
		s.setErr(err)
		s.log.Warn(s.name+": the last push before stopping failed; the commits stay in the clone and are pushed on the next start", "err", err)
	}
}

func (s *DB) setErr(err error) {
	s.errMu.Lock()
	s.lastErr = err
	s.errMu.Unlock()
}

// Err is the latest sync failure, nil when the clone is in step.
func (s *DB) Err() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.lastErr
}

func (s *DB) backoff() (time.Duration, time.Duration) {
	base, ceiling := s.backoffBase, s.backoffMax
	if base <= 0 {
		base = defaultBackoff
	}
	if ceiling <= 0 {
		ceiling = maxBackoff
	}
	return base, ceiling
}

// Sync fetches the remote, replays local commits onto it when it moved, and
// pushes; the cache is reloaded when the remote brought anything. Only the
// replay and the reload hold writeMu: writes go on while it fetches and
// pushes. A refused push is tried again, after a new fetch and replay, as
// long as the remote moved meanwhile; otherwise the push's error is
// returned and Run retries later.
func (s *DB) Sync(ctx context.Context) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	defer s.closePacks()
	var pushErr error
	for range pushAttempts {
		var tip plumbing.Hash
		var changed bool
		if err := s.Reindexed("fetch", func() (err error) {
			tip, changed, err = s.repo.Fetch(ctx, s.remote)
			if noBranchYet(err) && s.repo.RemoteTip().IsZero() {
				// A crash came between the first commit and its push: the
				// push below makes the branch.
				tip, changed, err = plumbing.ZeroHash, false, nil
			}
			return err
		}); err != nil {
			return err
		}
		if pushErr != nil && !changed {
			return pushErr
		}
		head, err := s.adopt(tip, changed)
		if err != nil {
			return err
		}
		if head == s.repo.RemoteTip() {
			return nil
		}
		if pushErr = s.Reindexed("push", func() error { return s.push(ctx, head) }); pushErr == nil {
			s.pushes.Add(1)
			return nil
		}
		if ctx.Err() != nil {
			return pushErr
		}
	}
	return pushErr
}

// noBranchYet reports the fetch of a remote that has no commit.
func noBranchYet(err error) bool {
	return errors.Is(err, gitstore.ErrNoRemoteTip) || errors.Is(err, transport.ErrEmptyRemoteRepository)
}

// adopt replays the local commits onto a moved remote tip and reloads the
// cache, then marks the head to push. It is the one part of a round that
// holds writeMu.
func (s *DB) adopt(tip plumbing.Hash, changed bool) (plumbing.Hash, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if changed {
		if err := s.Reindexed("replay", func() error { return replay(s.repo, tip) }); err != nil {
			return plumbing.ZeroHash, fmt.Errorf("replay onto %s: %w", tip, err)
		}
		if err := s.Reindexed("reload", s.loadHeld); err != nil {
			return plumbing.ZeroHash, err
		}
	}
	head := s.repo.Head()
	if head.IsZero() {
		return head, errors.New("the clone has no head to push")
	}
	if err := s.repo.Storer().SetReference(plumbing.NewHashReference(pushRef, head)); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("mark %s to push: %w", head, err)
	}
	return head, nil
}

// push sends pushRef to the remote's branch and, on success, moves the
// tracking ref to it. A push the remote refuses as not a fast-forward
// returns an error; Sync then fetches and replays.
func (s *DB) push(ctx context.Context, head plumbing.Hash) error {
	branch := s.repo.Branch()
	rem := git.NewRemote(s.repo.Storer(), &config.RemoteConfig{Name: "origin", URLs: []string{s.remote.URL}})
	err := rem.PushContext(ctx, &git.PushOptions{
		Auth:     s.remote.Auth,
		RefSpecs: []config.RefSpec{config.RefSpec(pushRef.String() + ":" + branch.String())},
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return fmt.Errorf("push: %w", err)
	}
	tracking := plumbing.NewRemoteReferenceName("origin", branch.Short())
	return s.repo.Storer().SetReference(plumbing.NewHashReference(tracking, head))
}

// pushOnStart pushes the commits an earlier run acknowledged but did not
// push: it stopped before the background push, or the remote was down.
// A failure is only logged: Run keeps trying.
func (s *DB) pushOnStart(ctx context.Context) {
	if s.repo.Head() == s.repo.RemoteTip() {
		return
	}
	n, _ := s.repo.Unpushed()
	s.log.Info(s.name+": pushing the commits not pushed before the last stop", "commits", n)
	if err := s.Sync(ctx); err != nil {
		s.setErr(err)
		s.log.Warn(s.name+": push on start failed; the background sync retries", "err", err)
		select {
		case s.kick <- struct{}{}:
		default:
		}
	}
}
