package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/mailhtml"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Mail inside the CRM (docs/design/crm.md, "Mail inside the CRM"): every
// user connects their own Google Workspace mailbox, the server keeps a copy
// of the threads with people on record or with tracked companies, linked
// to the people, the company and its open deal, and mail written in the
// CRM goes out through the user's own mailbox (mail_send.go).

// MailDeps are the settings of the mail inside the CRM.
type MailDeps struct {
	// UndoDelay is how long a sent message is held so that it can be
	// taken back; 0 is 10 seconds.
	UndoDelay time.Duration
	// BackfillQuery is the search the first sync reads; empty is the last
	// 90 days.
	BackfillQuery string
	Log           *slog.Logger
	// JournalDir keeps the held messages on disk (mail_journal.go), so a
	// restart sends them after their undo window instead of losing them;
	// empty keeps them in memory only (tests).
	JournalDir string
}

// mailState is the sync's and the undo queue's memory.
type mailState struct {
	syncMu  sync.Mutex
	mu      sync.Mutex
	pending map[string]*pendingMail
	// inflight counts the messages being handed to Gmail; stopped is set
	// on shutdown, after which no held message starts going.
	inflight sync.WaitGroup
	stopped  bool
}

// The sync's limits.
const (
	// MailSyncInterval is how often each mailbox is read.
	MailSyncInterval = 2 * time.Minute
	// mailCommitEvery commits the threads read so far after this many
	// messages, so a long first read keeps its progress.
	mailCommitEvery = 200
	// mailBackfillMax bounds the messages the first read takes.
	mailBackfillMax = 5000
	defaultBackfill = "newer_than:90d"
)

func (s *Service) mailLog() *slog.Logger {
	if s.CRMMail.Log != nil {
		return s.CRMMail.Log
	}
	return slog.Default()
}

var errNoReader = &Error{Status: http.StatusPreconditionFailed, Code: "mailNotSyncable",
	Detail: "This mailbox cannot show whole conversations on this server."}

// reader opens a mailbox for the CRM.
func (s *Service) reader(m model.Mailbox) (connectors.MailReader, error) {
	if s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil {
		return nil, errNoMail
	}
	if m.Token == "" {
		return nil, errf(http.StatusConflict, "mailboxSignedOut", "The mailbox %s is disconnected. Connect it again.", m.Email)
	}
	tok, err := s.V3.Box.Open(m.Token)
	if err != nil {
		return nil, err
	}
	r, ok := s.V3.Reg.Mail.Open(m.Email, tok).(connectors.MailReader)
	if !ok {
		return nil, errNoReader
	}
	return r, nil
}

// MailboxView is a mailbox as the CRM shows it to a user.
type MailboxView struct {
	ID             string            `json:"id"`
	Email          string            `json:"email"`
	Name           string            `json:"name,omitempty"`
	Owner          string            `json:"owner"`
	Mine           bool              `json:"mine"`
	Scopes         []string          `json:"scopes"`
	CanRead        bool              `json:"can_read"`
	CanSend        bool              `json:"can_send"`
	NeedsReconsent bool              `json:"needs_reconsent"`
	Sync           model.MailboxSync `json:"sync"`
	// ShareThreads is the mailbox's default for new threads.
	ShareThreads bool `json:"share_threads"`
}

func syncOf(d model.Dataset, id string) model.MailboxSync {
	for _, x := range d.CRM.MailSync {
		if x.MailboxID == id {
			return x
		}
	}
	return model.MailboxSync{MailboxID: id}
}

// CRMMailboxes lists the mailboxes with their owners, what each grant
// allows and where its sync stands; the caller's own first.
func (s *Service) CRMMailboxes(login string) []MailboxView {
	d := s.store.Data()
	out := []MailboxView{}
	for _, m := range d.Mailboxes {
		owner := model.MailboxOwner(m)
		scopes := m.Scopes
		if scopes == nil {
			scopes = []string{}
		}
		out = append(out, MailboxView{ID: m.ID, Email: m.Email, Name: m.Name, Owner: owner, Mine: owner == login, Scopes: scopes,
			CanRead: model.MailboxCanRead(m), CanSend: model.MailboxCanSend(m), NeedsReconsent: model.MailboxNeedsReconsent(m), Sync: syncOf(d, m.ID), ShareThreads: m.ShareThreads})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Mine && !out[j].Mine })
	return out
}

// ReconsentMailbox starts a sign-in again for the caller's own mailbox, so
// that it grants the CRM's scopes; the address is the consent page's.
func (s *Service) ReconsentMailbox(actor, id, redirectURI string) (string, error) {
	m, err := s.mailbox(s.store.Data(), id)
	if err != nil {
		return "", err
	}
	if model.MailboxOwner(m) != actor {
		return "", errf(http.StatusForbidden, "notYourMailbox", "The mailbox %s belongs to %s; only they can connect it.", m.Email, model.MailboxOwner(m))
	}
	return s.ConnectMailbox(actor, m.Email, redirectURI)
}

// RunMailSync reads every connected mailbox every interval (two minutes by
// default) until ctx ends.
func (s *Service) RunMailSync(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = MailSyncInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if err := s.SyncMail(ctx, ""); err != nil && ctx.Err() == nil && !errors.Is(err, errNoMail) {
			s.mailLog().Warn("mail: a sync round failed", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SyncMail reads the mailboxes now: all of them, or the login's own. A
// mailbox that fails records its error and the others go on.
func (s *Service) SyncMail(ctx context.Context, login string) error {
	if s.V3.Reg == nil || s.V3.Reg.Mail == nil || s.V3.Box == nil {
		return errNoMail
	}
	s.mail.syncMu.Lock()
	defer s.mail.syncMu.Unlock()
	var firstErr error
	for _, m := range s.store.Data().Mailboxes {
		if m.Token == "" || !model.MailboxCanRead(m) || (login != "" && model.MailboxOwner(m) != login) {
			continue
		}
		if err := s.syncMailbox(ctx, m); err != nil {
			s.mailLog().Warn("mail: a mailbox did not sync", "mailbox", m.Email, "err", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// syncRun is one mailbox's sync in progress: the threads and files it
// changed since the last commit.
type syncRun struct {
	s       *Service
	m       model.Mailbox
	r       connectors.MailReader
	threads map[string]*model.MailThread // by our id
	byGmail map[string]string            // Gmail thread id → our id
	have    map[string]bool              // Gmail message ids on record
	files   []model.File
	dirty   map[string]bool
	n       int
}

func (s *Service) newSyncRun(m model.Mailbox, r connectors.MailReader) *syncRun {
	run := &syncRun{s: s, m: m, r: r, threads: map[string]*model.MailThread{}, byGmail: map[string]string{}, have: map[string]bool{}, dirty: map[string]bool{}}
	for _, t := range s.store.Data().CRM.Mail {
		if t.MailboxID != m.ID {
			continue
		}
		t := t
		t.Messages = append([]model.MailMessage(nil), t.Messages...)
		run.threads[t.ID] = &t
		if t.GmailThreadID != "" {
			run.byGmail[t.GmailThreadID] = t.ID
		}
		for _, msg := range t.Messages {
			if msg.GmailID != "" {
				run.have[msg.GmailID] = true
			}
		}
	}
	return run
}

// commit writes what the run changed, with the mailbox's sync state when
// given.
func (run *syncRun) commit(state *model.MailboxSync) error {
	files := run.files
	dirty := make([]model.MailThread, 0, len(run.dirty))
	for id := range run.dirty {
		dirty = append(dirty, *run.threads[id])
	}
	sort.Slice(dirty, func(i, j int) bool { return dirty[i].ID < dirty[j].ID })
	run.files, run.dirty, run.n = nil, map[string]bool{}, 0
	if len(dirty) == 0 && len(files) == 0 && state == nil {
		return nil
	}
	// One read-modify-write: a thread the user linked to a deal or to
	// people while the mailbox was read keeps those links (R10-2).
	return run.s.store.UpdateTx(model.MailboxOwner(run.m), fmt.Sprintf("mail of %s: %d threads", run.m.Email, len(dirty)), func(tx *store.Tx) (store.Change, error) {
		cur := map[string]model.MailThread{}
		for _, t := range tx.Data.CRM.Mail {
			cur[t.ID] = t
		}
		ch := store.CRMChange{Files: files}
		for _, t := range dirty {
			if c, ok := cur[t.ID]; ok {
				if c.DealID != "" {
					t.DealID = c.DealID
				}
				t.PersonIDs = slices.Clone(t.PersonIDs)
				model.MergeLinks(&t, model.MailLinks{PersonIDs: c.PersonIDs, CompanyID: c.CompanyID})
				run.threads[t.ID].DealID, run.threads[t.ID].PersonIDs, run.threads[t.ID].CompanyID = t.DealID, t.PersonIDs, t.CompanyID
			}
			ch.Mail = append(ch.Mail, t)
		}
		if state != nil {
			list := []model.MailboxSync{}
			for _, x := range tx.Data.CRM.MailSync {
				if x.MailboxID != state.MailboxID {
					list = append(list, x)
				}
			}
			list = append(list, *state)
			ch.MailSync = &list
		}
		return store.Change{CRM: ch}, nil
	})
}

// syncMailbox reads what is new in a mailbox: the last 90 days on the first
// read (or when Gmail no longer keeps the cursor), the history since the
// cursor after.
func (s *Service) syncMailbox(ctx context.Context, m model.Mailbox) error {
	r, err := s.reader(m)
	if err != nil {
		return err
	}
	state := syncOf(s.store.Data(), m.ID)
	run := s.newSyncRun(m, r)
	fail := func(err error) error {
		state.Error = err.Error()
		state.SyncedAt = s.stamp()
		_ = run.commit(&state)
		return err
	}
	var ids []string
	cursor := state.Cursor
	if cursor != "" {
		var next string
		ids, next, err = r.History(ctx, cursor)
		switch {
		case errors.Is(err, connectors.ErrHistoryExpired):
			cursor = ""
		case err != nil:
			return fail(err)
		default:
			cursor = next
		}
	}
	backfill := cursor == ""
	if backfill {
		if cursor, err = r.HistoryID(ctx); err != nil {
			return fail(err)
		}
		q := s.CRMMail.BackfillQuery
		if q == "" {
			q = defaultBackfill
		}
		ids = nil
		page := ""
		for {
			got, next, err := r.ListMessages(ctx, q, page)
			if err != nil {
				return fail(err)
			}
			ids = append(ids, got...)
			if next == "" || len(ids) >= mailBackfillMax {
				break
			}
			page = next
		}
		if len(ids) > mailBackfillMax {
			ids = ids[:mailBackfillMax]
		}
	}
	for _, id := range ids {
		if run.have[id] {
			continue
		}
		if err := run.take(ctx, id); err != nil {
			return fail(err)
		}
		if run.n >= mailCommitEvery {
			if err := run.commit(nil); err != nil {
				return err
			}
		}
	}
	state.Cursor, state.Error, state.SyncedAt = cursor, "", s.stamp()
	if backfill {
		state.BackfilledAt = s.stamp()
	}
	n := 0
	for range run.threads {
		n++
	}
	state.Threads = n
	return run.commit(&state)
}

// take reads one message and files it: into its thread when the thread is
// kept, into a new thread when its people or companies are on record.
func (run *syncRun) take(ctx context.Context, gmailID string) error {
	s := run.s
	msg, err := run.r.Message(ctx, gmailID)
	if err != nil {
		return err
	}
	run.have[gmailID] = true
	d := s.store.Data()
	from := model.MailAddress(msg.From)
	to, cc := model.MailAddresses(msg.To), model.MailAddresses(msg.Cc)
	addrs := append(append([]string{from}, to...), cc...)
	links := model.MatchMail(addrs, map[string]bool{strings.ToLower(run.m.Email): true}, run.ownDomains(d), d)
	t := run.thread(msg.ThreadID)
	if t == nil {
		if links.Empty() {
			return nil
		}
		// A synced thread is the mailbox owner's, private unless the
		// mailbox shares its threads by default.
		t = &model.MailThread{ID: newID(s.Now()), Subject: msg.Subject, MailboxID: run.m.ID, GmailThreadID: msg.ThreadID, At: msg.At, Messages: []model.MailMessage{},
			Owner: model.MailboxOwner(run.m), Shared: run.m.ShareThreads}
		run.threads[t.ID] = t
		run.byGmail[msg.ThreadID] = t.ID
	}
	model.MergeLinks(t, links)
	model.AddParticipants(t, addrs...)
	// A message we sent from the CRM is on record by its Message-ID: it
	// only learns its Gmail id.
	for i, x := range t.Messages {
		if x.GmailID == "" && x.MessageID != "" && strings.EqualFold(x.MessageID, msg.MessageID) {
			t.Messages[i].GmailID = msg.ID
			run.dirty[t.ID] = true
			return nil
		}
	}
	mm := model.MailMessage{From: msg.From, To: to, Cc: cc, At: msg.At, Subject: msg.Subject, GmailID: msg.ID, MessageID: msg.MessageID,
		Sent: strings.EqualFold(from, run.m.Email)}
	inline := map[string]string{}
	for _, a := range msg.Attachments {
		f, err := run.file(ctx, msg, a, t)
		if err != nil {
			return err
		}
		if f == nil {
			continue
		}
		if a.Inline && a.ContentID != "" {
			inline[a.ContentID] = "/api/files/" + f.ID
		} else {
			mm.FileIDs = append(mm.FileIDs, f.ID)
		}
	}
	if msg.HTML != "" {
		mm.BodyHTML = mailhtml.Sanitize(msg.HTML, func(cid string) string { return inline[cid] })
	}
	mm.BodyText = msg.Text
	if mm.BodyText == "" && msg.HTML != "" {
		mm.BodyText = mailhtml.Text(msg.HTML)
	}
	t.Messages = append(t.Messages, mm)
	sort.SliceStable(t.Messages, func(i, j int) bool { return t.Messages[i].At < t.Messages[j].At })
	if mm.At > t.At {
		t.At = mm.At
	}
	if t.Subject == "" {
		t.Subject = msg.Subject
	}
	run.dirty[t.ID] = true
	run.n++
	return nil
}

func (run *syncRun) thread(gmailThreadID string) *model.MailThread {
	if id, ok := run.byGmail[gmailThreadID]; ok {
		return run.threads[id]
	}
	return nil
}

// ownDomains are the domains of our own side: the mailbox's, the main
// domain and the campaigns' sending domain.
func (run *syncRun) ownDomains(d model.Dataset) []string {
	st := campaignSettings(d)
	return []string{model.EmailDomain(run.m.Email), st.MainDomain, st.SendingDomain}
}

// file stores an attachment's bytes in the blob store and records it on
// the thread's records; nil when there is no blob store or the file is
// too large.
func (run *syncRun) file(ctx context.Context, msg connectors.FullMessage, a connectors.Attachment, t *model.MailThread) (*model.File, error) {
	s := run.s
	if s.Files == nil || a.Size > MaxFileSize {
		return nil, nil
	}
	data := a.Data
	if data == nil && a.ID != "" {
		b, err := run.r.Attachment(ctx, msg.ID, a.ID)
		if err != nil {
			return nil, err
		}
		data = b
	}
	if len(data) == 0 {
		return nil, nil
	}
	sha, size, err := s.Files.Put(bytes.NewReader(data), MaxFileSize)
	switch {
	case errors.Is(err, blobstore.ErrTooLarge):
		return nil, nil
	case err != nil:
		return nil, err
	}
	name := cleanFileName(a.Name)
	typ := a.Type
	if typ == "" || typ == "application/octet-stream" {
		head := data
		if len(head) > 512 {
			head = head[:512]
		}
		typ = fileType(name, head)
	}
	f := model.File{ID: newID(s.Now()), Name: name, Size: size, Type: typ, SHA256: sha, Inline: a.Inline, By: model.MailboxOwner(run.m),
		At: msg.At, DealID: t.DealID, CompanyID: t.CompanyID, PersonIDs: append([]string(nil), t.PersonIDs...), ThreadID: t.ID}
	if f.At == "" {
		f.At = s.stamp()
	}
	run.files = append(run.files, f)
	return &f, nil
}

// MailThread is one thread with its messages.
func (s *Service) MailThread(id string) (model.MailThread, error) {
	for _, t := range s.store.Data().CRM.Mail {
		if t.ID == id {
			return t, nil
		}
	}
	return model.MailThread{}, NotFound("thread", id)
}

// ThreadLinkInput moves a thread to another deal (the user picks it when
// the company has several) or adds people; Shared opens the thread to the
// team or makes it private again (its owner or an admin only).
type ThreadLinkInput struct {
	DealID    *string  `json:"deal_id,omitempty"`
	PersonIDs []string `json:"person_ids,omitempty"`
	Shared    *bool    `json:"shared,omitempty"`
}

// errPrivateThread refuses a thread its reader may not open.
func errPrivateThread(owner string) error {
	if owner == "" {
		return errf(http.StatusForbidden, "privateThread", "this email thread is private: only admins read it")
	}
	return errf(http.StatusForbidden, "privateThread", "this email thread is private to %s", owner)
}

// ReadableThread is a thread the visitor may read in full: theirs, a
// shared one, or any for an admin. Every surface (REST, MCP, the
// timeline, drafting and sending) reads threads through it.
func (s *Service) ReadableThread(v Visitor, id string) (model.MailThread, error) {
	t, err := s.MailThread(id)
	if err != nil {
		return t, err
	}
	owner := model.ThreadOwner(t, s.store.Data().Mailboxes)
	if !model.ThreadVisible(t, owner, v.Login, v.CanAdmin) {
		return model.MailThread{}, errPrivateThread(owner)
	}
	return t, nil
}

// LinkThread links a thread to the deal the user picked, and to people,
// or shares it; the visitor must read the thread, and only its owner or
// an admin changes whether it is shared. The thread is read again under
// the write lock, so a mail sync that added a message meanwhile is kept.
func (s *Service) LinkThread(v Visitor, id string, in ThreadLinkInput) (model.MailThread, error) {
	if _, err := s.ReadableThread(v, id); err != nil {
		return model.MailThread{}, err
	}
	var out model.MailThread
	err := s.store.UpdateTx(v.Login, "link thread", func(tx *store.Tx) (store.Change, error) {
		d := *tx.Data
		var t model.MailThread
		found := false
		for _, x := range d.CRM.Mail {
			if x.ID == id {
				t, found = x, true
			}
		}
		if !found {
			return store.Change{}, NotFound("thread", id)
		}
		if in.Shared != nil {
			owner := model.ThreadOwner(t, d.Mailboxes)
			if !v.CanAdmin && (owner == "" || owner != v.Login) {
				return store.Change{}, errf(http.StatusForbidden, "notYourThread", "only %s or an admin shares this thread", ownerName(owner))
			}
			t.Shared = *in.Shared
			if t.Owner == "" {
				t.Owner = owner
			}
		}
		if in.DealID != nil {
			t.DealID = strings.TrimSpace(*in.DealID)
			if t.DealID != "" {
				x, err := s.deal(d, t.DealID)
				if err != nil {
					return store.Change{}, err
				}
				if t.CompanyID == "" {
					t.CompanyID = x.CompanyID
				}
			}
		}
		t.PersonIDs = slices.Clone(t.PersonIDs)
		for _, pid := range cleanStrings(in.PersonIDs) {
			if _, err := s.person(d, pid); err != nil {
				return store.Change{}, err
			}
			model.MergeLinks(&t, model.MailLinks{PersonIDs: []string{pid}})
		}
		tx.Summary = "link thread " + t.Subject
		out = t
		return store.Change{CRM: store.CRMChange{Mail: []model.MailThread{t}}}, nil
	})
	return out, err
}

func ownerName(owner string) string {
	if owner == "" {
		return "its owner"
	}
	return owner
}
