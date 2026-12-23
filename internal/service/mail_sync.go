package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/statefile"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The mail sync's rounds. Each mailbox is read by a job of its own, so a
// long first read holds up neither the other mailboxes nor the user who
// asked for a sync. The first read lists its messages once and keeps the
// ids still to read, with the history cursor from before the listing, in a
// checkpoint: a file on the data volume, outside the data repository, which
// holds Gmail message ids and nothing of the messages. After an error or a
// restart the read goes on from the checkpoint, and when it is finished the
// history since that cursor brings what arrived meanwhile.
//
// Where a sync stands (the cursor, the time, the error) changes every round
// and is kept in a file next to the checkpoint. The data repository gets it
// only together with threads, or when a first read is finished: a server
// restored without the files goes on from that cursor, and when Gmail no
// longer keeps it, a first read finds the messages on record and adds none
// of them twice.

const (
	defaultSyncWait = 10 * time.Second
	// firstReadKeep is how old a checkpoint may be to go on from: Gmail
	// keeps the history for a week at least.
	firstReadKeep = 5 * 24 * time.Hour
	firstReadsDir = "mailsync"
)

// syncJob is a mailbox being read; err is set when done closes.
type syncJob struct {
	done chan struct{}
	err  error
	// first: it is on the mailbox's first read (guarded by mailState.mu).
	first bool
}

// firstRead is a first read's checkpoint.
type firstRead struct {
	Cursor    string    `json:"cursor"` // the history id before the listing
	Query     string    `json:"query"`
	StartedAt time.Time `json:"started_at"`
	Total     int       `json:"total"`
	Pending   []string  `json:"pending"` // the message ids still to read

	done int // the messages read, for the progress (guarded by mailState.mu)
}

// RunMailSync reads every connected mailbox every interval (two minutes by
// default) until ctx ends, and returns when the reads have stopped.
func (s *Service) RunMailSync(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = MailSyncInterval
	}
	st := &s.mail
	st.mu.Lock()
	st.syncCtx = ctx
	st.mu.Unlock()
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.SyncMail(ctx, ""); err != nil && ctx.Err() == nil && !errors.Is(err, errNoMail) {
			s.mailLog().Warn("mail: a sync round failed", "err", err)
		}
		select {
		case <-ctx.Done():
			// No job starts once ctx is done: startSync checks it under mu.
			st.mu.Lock()
			st.mu.Unlock() //nolint:staticcheck // waits for a start in progress
			st.jobsWG.Wait()
			return
		case <-t.C:
		}
	}
}

// SyncMail reads the mailboxes now: all of them, or the login's own. A
// mailbox that fails records its error and the others go on. It waits for
// them up to SyncWait, and not at all for one already on its first read;
// what is not finished by then goes on in the background.
func (s *Service) SyncMail(ctx context.Context, login string) error {
	if s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil {
		return errNoMail
	}
	var jobs []*syncJob
	for _, m := range s.store.Data().Mailboxes {
		if m.Token == "" || !model.MailboxCanRead(m) || (login != "" && model.MailboxOwner(m) != login) {
			continue
		}
		if j := s.startSync(ctx, m); j != nil {
			jobs = append(jobs, j)
		}
	}
	wait := s.CRMMail.SyncWait
	if wait <= 0 {
		wait = defaultSyncWait
	}
	wctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	var firstErr error
	for _, j := range jobs {
		select {
		case <-j.done:
		case <-wctx.Done():
		}
		select {
		case <-j.done:
			if firstErr == nil && j.err != nil {
				firstErr = mailSyncError(j.err)
			}
		default:
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return firstErr
}

// startSync starts reading a mailbox, or joins the read in progress. It is
// nil when there is nothing to wait for: the mailbox is on a first read
// started before, or the server is stopping.
func (s *Service) startSync(ctx context.Context, m model.Mailbox) *syncJob {
	st := &s.mail
	st.mu.Lock()
	defer st.mu.Unlock()
	if j := st.jobs[m.ID]; j != nil {
		if j.first {
			return nil
		}
		return j
	}
	if st.syncCtx != nil {
		ctx = st.syncCtx
	}
	if ctx.Err() != nil {
		return nil
	}
	j := &syncJob{done: make(chan struct{})}
	if st.jobs == nil {
		st.jobs = map[string]*syncJob{}
	}
	st.jobs[m.ID] = j
	st.jobsWG.Add(1)
	go func() {
		defer st.jobsWG.Done()
		err := s.syncMailbox(ctx, m, j)
		if err != nil && ctx.Err() == nil {
			s.mailLog().Warn("mail: a mailbox did not sync", "mailbox", m.Email, "err", err)
		}
		st.mu.Lock()
		j.err = err
		delete(st.jobs, m.ID)
		st.mu.Unlock()
		close(j.done)
	}()
	return j
}

// syncMailbox reads what is new in a mailbox and records where it stands.
func (s *Service) syncMailbox(ctx context.Context, m model.Mailbox, j *syncJob) error {
	r, err := s.reader(m)
	if err != nil {
		return err
	}
	state := s.syncState(s.store.Data(), m.ID)
	err = s.readMailbox(ctx, m, r, state, j)
	if _, ok := s.connected(m.ID); !ok {
		// Disconnected while it was read: nothing to go on with.
		s.forgetSync(m.ID)
		return nil
	}
	if err == nil || ctx.Err() != nil {
		return err
	}
	state = s.syncState(s.store.Data(), m.ID)
	state.Error = mailSyncError(err).Error()
	s.saveSync(state)
	return err
}

// connected is the mailbox as the store has it now, when it may be read.
func (s *Service) connected(id string) (model.Mailbox, bool) {
	m, err := s.mailbox(s.store.Data(), id)
	return m, err == nil && m.Token != ""
}

// readMailbox reads the history since the cursor; on the first read, or
// when Gmail no longer keeps the cursor, the last 90 days and then what
// arrived while they were read.
func (s *Service) readMailbox(ctx context.Context, m model.Mailbox, r connectors.MailReader, state model.MailboxSync, j *syncJob) error {
	if state.Cursor != "" {
		ids, next, err := r.History(ctx, state.Cursor)
		if err == nil {
			state.Cursor = next
			return s.readMessages(ctx, m, r, ids, state, func(int) {}, nil)
		}
		if !errors.Is(err, connectors.ErrHistoryExpired) {
			return err
		}
	}
	s.mail.mu.Lock()
	j.first = true
	s.mail.mu.Unlock()
	fr, err := s.firstRead(ctx, m, r)
	if err != nil {
		return err
	}
	state.Cursor = fr.Cursor
	progress := func(n int) {
		s.mail.mu.Lock()
		fr.done = fr.Total - len(fr.Pending) + n
		s.mail.mu.Unlock()
	}
	saved := func(n int) {
		fr.Pending = fr.Pending[n:]
		s.saveFirstRead(m.ID, fr)
	}
	if err := s.readMessages(ctx, m, r, fr.Pending, state, progress, saved); err != nil {
		return err
	}
	s.forgetFirstRead(m.ID)
	state = s.syncState(s.store.Data(), m.ID)
	ids, next, err := r.History(ctx, state.Cursor)
	if errors.Is(err, connectors.ErrHistoryExpired) {
		return nil // the next round starts over
	}
	if err != nil || len(ids) == 0 {
		return err
	}
	state.Cursor = next
	return s.readMessages(ctx, m, r, ids, state, func(int) {}, nil)
}

// readMessages reads messages by their ids and commits their threads every
// mailCommitEvery messages, each time from the store as it is then; state
// is where the sync stands after the last of them. progress gets the messages read since the
// last commit; saved, given on a first read, those a commit has just
// covered.
func (s *Service) readMessages(ctx context.Context, m model.Mailbox, r connectors.MailReader, ids []string, state model.MailboxSync, progress, saved func(n int)) error {
	for {
		run := s.newSyncRun(m, r)
		n := min(len(ids), mailCommitEvery)
		read, err := run.read(ctx, ids[:n], progress)
		last := err == nil && n == len(ids)
		if last {
			state.Error, state.SyncedAt = "", s.stamp()
			if saved != nil {
				state.BackfilledAt = state.SyncedAt
			}
			if err := run.commit(&state, saved != nil); err != nil {
				return err
			}
			s.saveSync(state)
			return nil
		}
		if cerr := run.commit(nil, false); cerr != nil {
			return errors.Join(err, cerr)
		}
		if saved != nil {
			saved(read)
		}
		if err != nil {
			return err
		}
		ids = ids[n:]
		var ok bool
		if m, ok = s.connected(m.ID); !ok {
			return NotFound("mailbox", run.m.ID)
		}
	}
}

// read takes messages in order and says how many it took. One that cannot
// be read (deleted since it was listed, say) is left out: it would stop
// every sync after.
func (run *syncRun) read(ctx context.Context, ids []string, progress func(n int)) (int, error) {
	for i, id := range ids {
		if !run.have[id] {
			files := len(run.files)
			if err := run.take(ctx, id); errors.Is(err, connectors.ErrUnreadable) {
				run.s.mailLog().Warn("mail: a message was left out", "mailbox", run.m.Email, "message", id, "err", err)
				run.files = run.files[:files]
			} else if err != nil {
				run.files = run.files[:files]
				return i, err
			}
		}
		progress(i + 1)
	}
	return len(ids), nil
}

// ---- where a sync stands ----

// runningSync is a mailbox's sync state between commits.
type runningSync struct {
	model.MailboxSync
	Cursor string `json:"cursor"` // the embedded one is not in its JSON
	// Base is the committed cursor this state follows. With another one in
	// the store (a commit made just before a crash, a restored repository)
	// the state is out of date and the committed one counts.
	Base string `json:"base"`
}

func (s *Service) syncPath(mailboxID string) string {
	return statefile.Path(s.StateDir, firstReadsDir, mailboxID, ".sync.json")
}

// syncState is where a mailbox's sync stands now.
func (s *Service) syncState(d model.Dataset, mailboxID string) model.MailboxSync {
	committed := syncOf(d, mailboxID)
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	x, ok := s.mail.syncs[mailboxID]
	if !ok {
		var err error
		if ok, err = statefile.Load(s.syncPath(mailboxID), &x); err != nil {
			s.mailLog().Warn("mail: the state of a sync does not read; the committed one is used", "mailbox_id", mailboxID, "err", err)
		}
		if ok {
			s.keepSync(mailboxID, x)
		}
	}
	if !ok || x.Base != committed.Cursor {
		return committed
	}
	x.MailboxID, x.MailboxSync.Cursor = mailboxID, x.Cursor
	return x.MailboxSync
}

// keepSync keeps a state in memory; the caller holds mail.mu.
func (s *Service) keepSync(mailboxID string, x runningSync) {
	if s.mail.syncs == nil {
		s.mail.syncs = map[string]runningSync{}
	}
	s.mail.syncs[mailboxID] = x
}

// saveSync records where a sync stands, in memory and on disk. Without the
// file a restart reads again from the committed cursor.
func (s *Service) saveSync(state model.MailboxSync) {
	x := runningSync{MailboxSync: state, Cursor: state.Cursor, Base: syncOf(s.store.Data(), state.MailboxID).Cursor}
	s.mail.mu.Lock()
	s.keepSync(state.MailboxID, x)
	s.mail.mu.Unlock()
	if err := statefile.Save(s.syncPath(state.MailboxID), x); err != nil {
		s.mailLog().Warn("mail: the state of a sync could not be written", "mailbox_id", state.MailboxID, "err", err)
	}
}

// forgetSync drops everything kept of a mailbox that is gone.
func (s *Service) forgetSync(mailboxID string) {
	s.forgetFirstRead(mailboxID)
	s.mail.mu.Lock()
	delete(s.mail.syncs, mailboxID)
	s.mail.mu.Unlock()
	statefile.Remove(s.syncPath(mailboxID))
	statefile.Remove(sequences.RepliesPath(s.StateDir, mailboxID))
}

// ---- the first read's checkpoint ----

// firstRead is the first read to go on with, or a new one: the history
// cursor, then the ids the search finds, the newest mailBackfillMax.
func (s *Service) firstRead(ctx context.Context, m model.Mailbox, r connectors.MailReader) (*firstRead, error) {
	q := s.CRMMail.BackfillQuery
	if q == "" {
		q = defaultBackfill
	}
	st := &s.mail
	st.mu.Lock()
	fr := st.firstReads[m.ID]
	st.mu.Unlock()
	if fr == nil {
		fr = s.loadFirstRead(m.ID)
	}
	if fr == nil || fr.Query != q || s.Now().Sub(fr.StartedAt) > firstReadKeep {
		fr = &firstRead{Query: q, StartedAt: s.Now().UTC()}
		var err error
		if fr.Cursor, err = r.HistoryID(ctx); err != nil {
			return nil, err
		}
		for page, more := "", true; more && len(fr.Pending) < mailBackfillMax; more = page != "" {
			var got []string
			if got, page, err = r.ListMessages(ctx, q, page); err != nil {
				return nil, err
			}
			fr.Pending = append(fr.Pending, got...)
		}
		fr.Pending = fr.Pending[:min(len(fr.Pending), mailBackfillMax)]
		fr.Total = len(fr.Pending)
	}
	s.saveFirstRead(m.ID, fr)
	return fr, nil
}

func (s *Service) firstReadPath(mailboxID string) string {
	return statefile.Path(s.StateDir, firstReadsDir, mailboxID, ".json")
}

// saveFirstRead keeps the checkpoint in memory and on disk. Without the
// file a restart begins the read again, which is no reason to stop it.
func (s *Service) saveFirstRead(mailboxID string, fr *firstRead) {
	st := &s.mail
	st.mu.Lock()
	if st.firstReads == nil {
		st.firstReads = map[string]*firstRead{}
	}
	fr.done = fr.Total - len(fr.Pending)
	st.firstReads[mailboxID] = fr
	st.mu.Unlock()
	if err := statefile.Save(s.firstReadPath(mailboxID), fr); err != nil {
		s.mailLog().Warn("mail: the progress of a first read could not be written", "mailbox_id", mailboxID, "err", err)
	}
}

func (s *Service) loadFirstRead(mailboxID string) *firstRead {
	fr := &firstRead{}
	ok, err := statefile.Load(s.firstReadPath(mailboxID), fr)
	if !ok && err == nil {
		return nil
	}
	if err != nil || fr.Cursor == "" {
		s.mailLog().Warn("mail: the progress of a first read does not read; it starts again", "mailbox_id", mailboxID, "err", err)
		return nil
	}
	return fr
}

func (s *Service) forgetFirstRead(mailboxID string) {
	s.mail.mu.Lock()
	delete(s.mail.firstReads, mailboxID)
	s.mail.mu.Unlock()
	statefile.Remove(s.firstReadPath(mailboxID))
}

func (s *Service) backfillProgress(mailboxID string) *BackfillProgress {
	s.mail.mu.Lock()
	defer s.mail.mu.Unlock()
	fr := s.mail.firstReads[mailboxID]
	if fr == nil {
		return nil
	}
	return &BackfillProgress{Done: fr.done, Total: fr.Total, StartedAt: fr.StartedAt.Format(time.RFC3339)}
}

// mailSyncError says why a mailbox was not read, for its owner: one
// sentence or two, with the service's own words kept for the log.
func mailSyncError(err error) error {
	if e, ok := AsError(err); ok {
		return e
	}
	detail := "The mailbox could not be read. The sync tries again in a few minutes."
	var ce *connectors.Error
	if errors.As(err, &ce) {
		switch {
		case ce.RateLimited():
			detail = "Gmail limits how fast the mailbox is read. The sync goes on by itself in a few minutes."
		case ce.Status == http.StatusUnauthorized, ce.Reason == "invalid_grant":
			detail = "Google no longer accepts the mailbox's sign-in. Connect the mailbox again."
		case ce.Status == http.StatusForbidden:
			detail = "Google refused access to the mailbox. Connect the mailbox again, or ask your Google Workspace administrator."
		case ce.Status == 0 || ce.Status >= 500:
			detail = "Gmail did not answer. The sync tries again in a few minutes."
		}
	}
	return &Error{Status: http.StatusBadGateway, Code: "mailNotSynced", Detail: detail, Debug: err.Error()}
}
