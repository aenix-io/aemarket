// Package gitdb is the git-backed store engine the products share: a
// clone of a private data repository on a volume, one commit per write
// made under a write lock, and a background loop that pushes, fetches and
// replays. The caller keeps its own cache of the data and rebuilds it in
// Options.Load; the engine knows nothing about what the files hold.
//
// A write is acknowledged once it is committed to the clone and on disk: the
// objects of the commit are synced before the branch moves to it
// (objects.go, refs.go). The clone is never deleted while it holds a commit:
// an empty branch ref left by a crash is recovered from the clone's own
// objects (recover.go), and a clone whose head does not read is set aside
// for a repaired copy (recovery.go).
package gitdb

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
)

// Options configure Open.
type Options struct {
	// Dir is the clone on the volume.
	Dir string
	// Remote is the data repository.
	Remote gitstore.Remote
	// Git is passed through to gitstore; its Dir is set from Dir.
	Git gitstore.Options
	// Log is the logger; nil is slog.Default().
	Log *slog.Logger
	// Name is the short product name used as the commit action name and
	// as the prefix of log lines and errors, e.g. "sales" or "fin".
	Name string
	// Init are the files of the first commit when the remote is empty.
	// Without them an empty remote stays empty until the first Commit.
	Init []gitstore.FileWrite
	// Load rebuilds the caller's cache from the repository's head. It is
	// called once by Open and again after every replay that brought
	// commits from the remote. It runs with the write lock held, so no
	// Commit interleaves.
	Load func(repo *gitstore.Repo) error

	// Tuning; zero values are the defaults (tests set them).
	BackoffBase, BackoffMax       time.Duration
	LooseThreshold, PackThreshold int
}

// DB is an open clone of a data repository.
type DB struct {
	repo   *gitstore.Repo
	remote gitstore.Remote
	log    *slog.Logger
	name   string
	load   func(repo *gitstore.Repo) error

	kick chan struct{}
	// syncMu single-flights a sync round (push, fetch, replay).
	syncMu sync.Mutex
	// writeMu keeps a commit and a replay apart: both move the branch, and
	// a replay must see every commit made before it.
	writeMu sync.Mutex
	// lastErr is the latest sync failure, for health; nil when in step.
	errMu   sync.Mutex
	lastErr error

	// health is what is known of the repositories' objects (health.go);
	// checkMu single-flights the check of the history.
	healthMu sync.Mutex
	health   Health
	checkMu  sync.Mutex

	// Sync and packing (sync.go, maintain.go); zero values are the
	// defaults.
	backoffBase, backoffMax       time.Duration
	looseThreshold, packThreshold int
	packsNoted                    bool
	pushes, repacks               atomic.Int64
}

// Open opens the clone in o.Dir, or clones the data repository there when
// the directory holds no commit; initialises an empty remote with o.Init;
// brings the clone up to the remote; loads it; and pushes what an earlier
// run acknowledged but did not push. A clone that holds commits is never
// deleted: an empty branch ref is recovered from its commits (recover.go),
// one whose head does not read is replaced by a repaired copy and kept
// (recovery.go), and when either fails Open refuses with ErrUnrecoverable.
func Open(ctx context.Context, o Options) (*DB, error) {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	name := o.Name
	if name == "" {
		name = "gitdb"
	}
	load := o.Load
	if load == nil {
		load = func(*gitstore.Repo) error { return nil }
	}
	dir, remote, opts := o.Dir, o.Remote, o.Git
	opts.Dir = dir
	if err := prepareDir(dir, name, log); err != nil {
		return nil, err
	}
	repo, err := openClone(ctx, dir, remote, opts, name, log)
	if err != nil {
		return nil, err
	}
	if repo.Head().IsZero() {
		if repo, err = cloneOrInit(ctx, o, opts, name, log); err != nil {
			return nil, err
		}
	} else if tip, _, err := repo.Fetch(ctx, remote); err != nil {
		log.Warn(name+": fetch on start failed; serving the local clone", "err", err)
	} else if err := replay(repo, tip); err != nil {
		return nil, fmt.Errorf("%s: bring the clone up to %s: %w", name, tip, err)
	}
	for _, r := range []string{dir, localRepo(remote.URL)} {
		if r == "" {
			continue
		}
		if err := configureGit(r); err != nil {
			log.Warn(name+": the git settings of a repository could not be written; an outside git repack or push may not sync what it writes", "dir", r, "err", err)
		}
	}
	d := &DB{repo: repo, remote: remote, log: log, name: name, load: load, kick: make(chan struct{}, 1),
		backoffBase: o.BackoffBase, backoffMax: o.BackoffMax, looseThreshold: o.LooseThreshold, packThreshold: o.PackThreshold}
	d.health.Recovery = readRecovery(dir)
	d.writeMu.Lock()
	err = d.loadHeld()
	d.writeMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("%s: load the clone %s at %s: %w", name, dir, repo.Head(), err)
	}
	d.pushOnStart(ctx)
	return d, nil
}

// prepareDir clears the clone's directory of what a crash left and puts
// what is in it on disk.
func prepareDir(dir, name string, log *slog.Logger) error {
	if err := finishSwap(dir); err != nil {
		return fmt.Errorf("%s: finish the recovery of %s: %w", name, dir, err)
	}
	if err := removeRefTemps(dir); err != nil {
		return fmt.Errorf("%s: remove the temporary ref files of %s: %w", name, dir, err)
	}
	// An earlier version did not sync its objects, and this run may name
	// them again without writing them.
	if _, err := os.Stat(dir); err == nil {
		if err := durable.SyncAll(dir); err != nil {
			log.Warn(name+": what is in the clone could not be synced to the disk", "dir", dir, "err", err)
		}
	}
	return nil
}

// openClone opens what is in dir. The head of the repository it returns is
// whole, or zero when the directory holds no commit.
func openClone(ctx context.Context, dir string, remote gitstore.Remote, opts gitstore.Options, name string, log *slog.Logger) (*gitstore.Repo, error) {
	storer := newCloneStorer(dir)
	repo := gitstore.Open(storer, opts)
	if repo.Head().IsZero() {
		if _, err := repairHead(storer, dir, repo.Branch(), name, log); err != nil {
			return nil, err
		}
	}
	head := repo.Head()
	if head.IsZero() {
		return repo, nil
	}
	if err := dropTornRefs(dir, repo.Branch(), name, log); err != nil {
		return nil, fmt.Errorf("%s: check the refs of %s: %w", name, dir, err)
	}
	err := checkHead(ctx, storer, repo.Branch(), head)
	if err == nil {
		return repo, nil
	}
	storer.closePacks()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: read the head of %s: %w", name, dir, err)
	}
	if err := recoverDamaged(ctx, dir, remote, opts, repo.Branch(), head, name, log, err); err != nil {
		return nil, err
	}
	return gitstore.Open(newCloneStorer(dir), opts), nil
}

// cloneOrInit makes the clone in a directory that holds no commit. Whatever
// is there is a clone that failed before it received one, and cloning over
// it is refused: it starts from an empty directory, and nothing written is
// lost.
func cloneOrInit(ctx context.Context, o Options, opts gitstore.Options, name string, log *slog.Logger) (*gitstore.Repo, error) {
	dir, remote := opts.Dir, o.Remote
	if err := resetDir(dir); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	repo, err := clone(ctx, newCloneStorer(dir), remote, opts, name, log)
	if err == nil {
		return repo, nil
	}
	if !errors.Is(err, gitstore.ErrEmptyRepository) && !errors.Is(err, transport.ErrEmptyRemoteRepository) {
		if strings.HasPrefix(err.Error(), name+":") {
			return nil, err
		}
		return nil, fmt.Errorf("%s: clone %s: %w", name, remote.URL, err)
	}
	// A fresh repository: the first commit is o.Init. The failed clone left
	// an unborn store behind; start from nothing.
	if err := resetDir(dir); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if repo, err = gitstore.Init(newCloneStorer(dir), opts); err != nil {
		return nil, fmt.Errorf("%s: init %s: %w", name, remote.URL, err)
	}
	if len(o.Init) > 0 {
		if _, err := repo.Commit(gitstore.Action{Name: name + "-init", Summary: name + ": start the " + name + " repository"}, o.Init); err != nil {
			return nil, fmt.Errorf("%s: first commit: %w", name, err)
		}
		if err := repo.Push(ctx, remote); err != nil {
			return nil, fmt.Errorf("%s: push the first commit to %s: %w", name, remote.URL, err)
		}
	}
	return repo, nil
}

// replay moves the branch onto the remote's tip with the local commits on
// top, in one step on disk: a crash meanwhile leaves the branch as it was,
// with every commit that was acknowledged.
func replay(repo *gitstore.Repo, tip plumbing.Hash) error {
	st, ok := repo.Storer().(*lockedStorer)
	if !ok {
		return errors.New("the clone's storer cannot stage a replay")
	}
	st.stage(repo.Branch())
	if _, err := repo.Rebase(tip); err != nil {
		st.dropStaged()
		return err
	}
	return st.commitStaged()
}

// resetDir empties a clone directory that holds no commit.
func resetDir(dir string) error {
	if err := durable.RemoveAll(dir); err != nil {
		return fmt.Errorf("reset %s: %w", dir, err)
	}
	return durable.MkdirAll(dir, 0o750)
}

// Repo is the clone. Reads through it see the head as it is; a write goes
// through Commit.
func (d *DB) Repo() *gitstore.Repo { return d.repo }

// Head is the clone's head commit.
func (d *DB) Head() plumbing.Hash { return d.repo.Head() }

// Pushes counts the pushes that reached the remote.
func (d *DB) Pushes() int64 { return d.pushes.Load() }

// Repacks counts the times the loose objects were packed.
func (d *DB) Repacks() int64 { return d.repacks.Load() }

// Commit writes files as one commit by actor, with the subject
// "<Name>: <summary>", holding the write lock. after (may be nil) runs
// under the same lock once the commit succeeded, to mirror the change in
// the caller's cache; then the background sync is kicked. Writes that
// change nothing (no files, the same bytes, a delete of a missing file)
// make no commit, as gitstore does, and after still runs. A YAML file that
// does not read is an error, and nothing is committed.
func (d *DB) Commit(actor, summary string, files []gitstore.FileWrite, after func()) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	return d.CommitHeld(actor, summary, files, after)
}

// Locked runs fn with the write lock held, for a read-modify-write: no
// commit and no replay lands while it runs. Inside fn, write with
// CommitHeld.
func (d *DB) Locked(fn func() error) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	return fn()
}

// CommitHeld is Commit for a caller that holds the write lock (inside
// Locked or Options.Load's caller).
func (d *DB) CommitHeld(actor, summary string, files []gitstore.FileWrite, after func()) error {
	if len(files) > 0 {
		if err := d.commit(actor, summary, files); err != nil {
			return err
		}
	}
	if after != nil {
		after()
	}
	d.Kick()
	return nil
}

func (d *DB) commit(actor, summary string, files []gitstore.FileWrite) error {
	// The writers compare what they encode with what it reads back as; this
	// is the last look at every YAML file, whoever wrote it.
	for _, f := range files {
		if f.Data != nil && strings.HasSuffix(f.Path, ".yaml") {
			if err := yamlsafe.Valid(f.Data); err != nil {
				return fmt.Errorf("%s: %s is not written: %w", d.name, f.Path, err)
			}
		}
	}
	if err := d.Reindexed("commit", func() error {
		_, err := d.repo.Commit(gitstore.Action{Name: d.name, Actor: actor, Summary: d.name + ": " + summary}, files)
		return err
	}); err != nil {
		return fmt.Errorf("%s: commit: %w", d.name, err)
	}
	return nil
}

// Reload runs Options.Load again on the head, holding the write lock: for
// a caller that changed the clone outside Commit's cache mirroring.
func (d *DB) Reload() error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	return d.Reindexed("reload", d.loadHeld)
}

// loadHeld runs Options.Load; the caller holds the write lock.
func (d *DB) loadHeld() error {
	defer d.closePacks()
	return d.load(d.repo)
}

// closePacks closes the packs the clone's storer keeps open between reads.
func (d *DB) closePacks() {
	if st, ok := d.repo.Storer().(*lockedStorer); ok {
		st.closePacks()
	}
}

// Kick asks the background loop for a sync round soon.
func (d *DB) Kick() {
	select {
	case d.kick <- struct{}{}:
	default:
	}
}

// Reindexed runs a git operation and, when it fails on an object that
// reads as missing, rebuilds the storer's pack index and runs it once
// more. The storer itself already looks again for an object whose pack an
// outside git repack replaced (storer.go), so this is a second line: it
// covers an operation that must start over as a whole. aeman's
// gitstore.Repo.Maintain rebuilds the index after its own repack; the
// server image has no git to run that in-process.
func (d *DB) Reindexed(op string, f func() error) error {
	err := f()
	if !objectMissing(err) {
		return err
	}
	d.log.Warn(d.name+": an object reads as missing, likely after an outside repack; rebuilding the pack index and retrying", "op", op, "err", err)
	if rs, ok := d.repo.Storer().(interface{ Reindex() }); ok {
		rs.Reindex()
	}
	return f()
}

// objectMissing reports an error of an object or pack the storer could not
// find, also when a layer wrapped it without %w.
func objectMissing(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, plumbing.ErrObjectNotFound) || errors.Is(err, dotgit.ErrPackfileNotFound) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, plumbing.ErrObjectNotFound.Error()) || strings.Contains(msg, dotgit.ErrPackfileNotFound.Error())
}

// Version is a value's version: the git blob hash of its YAML. Two values
// with the same fields have the same version, and every version a product
// wrote is a blob in the clone.
func Version(v any) string {
	raw, err := yamlsafe.Encode(v)
	if err != nil {
		return ""
	}
	return plumbing.ComputeHash(plumbing.BlobObject, raw).String()
}
