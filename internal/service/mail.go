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

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/mailhtml"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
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
	// SyncWait is how long a sync round, or a user who asked for one,
	// waits for the mailboxes; what takes longer goes on in the
	// background. 0 is 10 seconds.
	SyncWait time.Duration
}

// mailState is the sync's and the undo queue's memory.
type mailState struct {
	mu      sync.Mutex
	pending map[string]*pendingMail
	// inflight counts the messages being handed to Gmail; stopped is set
	// on shutdown, after which no held message starts going.
	inflight sync.WaitGroup
	stopped  bool
	// jobs are the mailboxes being read now, by id, and firstReads the
	// first reads not finished yet (mail_sync.go).
	jobs       map[string]*syncJob
	jobsWG     sync.WaitGroup
	firstReads map[string]*firstRead
	// syncs is where each mailbox's sync stands, by id (mail_sync.go).
	syncs map[string]runningSync
	// syncCtx is RunMailSync's: a read started by a request outlives the
	// request.
	syncCtx context.Context
}

// The sync's limits.
const (
	// MailSyncInterval is how often each mailbox is read.
	MailSyncInterval = 2 * time.Minute
	// mailCommitEvery is after how many messages read the threads found
	// are committed (nothing is when none was), so a long read keeps its
	// progress.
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
	ID             string          `json:"id"`
	Email          string          `json:"email"`
	Name           string          `json:"name,omitempty"`
	Owner          string          `json:"owner"`
	Mine           bool            `json:"mine"`
	Scopes         []string        `json:"scopes"`
	CanRead        bool            `json:"can_read"`
	CanSend        bool            `json:"can_send"`
	NeedsReconsent bool            `json:"needs_reconsent"`
	Sync           MailboxSyncView `json:"sync"`
	// ShareThreads is the mailbox's default for new threads.
	ShareThreads bool `json:"share_threads"`
}

// MailboxSyncView is where a mailbox's sync stands, with the first read's
// progress until it is finished.
type MailboxSyncView struct {
	model.MailboxSync
	Backfill *BackfillProgress `json:"backfill,omitempty"`
}

// BackfillProgress counts the messages of a mailbox's first read.
type BackfillProgress struct {
	Done      int    `json:"done"`
	Total     int    `json:"total"`
	StartedAt string `json:"started_at"`
}

// syncOf is the sync state last committed to the data repository.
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
			CanRead: model.MailboxCanRead(m), CanSend: model.MailboxCanSend(m), NeedsReconsent: model.MailboxNeedsReconsent(m),
			Sync: MailboxSyncView{MailboxSync: s.syncState(d, m.ID), Backfill: s.backfillProgress(m.ID)}, ShareThreads: m.ShareThreads})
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
	// stored are the threads the store held when the run started.
	stored map[string]bool
}

func (s *Service) newSyncRun(m model.Mailbox, r connectors.MailReader) *syncRun {
	run := &syncRun{s: s, m: m, r: r, threads: map[string]*model.MailThread{}, byGmail: map[string]string{}, have: map[string]bool{}, dirty: map[string]bool{}, stored: map[string]bool{}}
	for _, t := range s.store.Data().CRM.Mail {
		if t.MailboxID != m.ID {
			continue
		}
		t := t
		t.Messages = append([]model.MailMessage(nil), t.Messages...)
		run.threads[t.ID] = &t
		run.stored[t.ID] = true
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
// given. A run that changed nothing commits nothing, unless the state is
// lasting (a first read was finished).
func (run *syncRun) commit(state *model.MailboxSync, lasting bool) error {
	files := run.files
	dirty := make([]model.MailThread, 0, len(run.dirty))
	for id := range run.dirty {
		dirty = append(dirty, *run.threads[id])
	}
	sort.Slice(dirty, func(i, j int) bool { return dirty[i].ID < dirty[j].ID })
	run.files, run.dirty = nil, map[string]bool{}
	if state != nil {
		state.Threads = len(run.threads)
	}
	if len(dirty) == 0 && len(files) == 0 && !lasting {
		return nil
	}
	// One read-modify-write: a thread the user linked to a deal or to
	// people, shared or wrote in while the mailbox was read keeps that
	// (R10-2), and one erased meanwhile stays erased.
	return run.s.store.UpdateTx(model.MailboxOwner(run.m), fmt.Sprintf("mail of %s: %d threads", run.m.Email, len(dirty)), func(tx *store.Tx) (store.Change, error) {
		cur := map[string]model.MailThread{}
		for _, t := range tx.Data.CRM.Mail {
			cur[t.ID] = t
		}
		ch := store.CRMChange{}
		erased := map[string]bool{}
		for _, t := range dirty {
			c, ok := cur[t.ID]
			if !ok && run.stored[t.ID] {
				erased[t.ID] = true
				continue
			}
			if ok {
				if c.DealID != "" {
					t.DealID = c.DealID
				}
				t.PersonIDs = slices.Clone(t.PersonIDs)
				model.MergeLinks(&t, model.MailLinks{PersonIDs: c.PersonIDs, CompanyID: c.CompanyID})
				t.Shared = c.Shared
				if c.Owner != "" {
					t.Owner = c.Owner
				}
				keepMessages(&t, c.Messages)
			}
			ch.Mail = append(ch.Mail, t)
		}
		for _, f := range files {
			if !erased[f.ThreadID] {
				ch.Files = append(ch.Files, f)
			}
		}
		mergeImported(*tx.Data, &ch)
		if len(ch.Mail)+len(ch.Files) == 0 && !lasting {
			return store.Change{}, nil // all of it was erased meanwhile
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

// mergeImported makes one thread of each Gmail thread the change writes and
// the imported record of the same conversation (model.PlanMailMerge).
func mergeImported(d model.Dataset, ch *store.CRMChange) {
	if len(ch.Mail) == 0 {
		return
	}
	only := map[string]bool{}
	for _, t := range ch.Mail {
		only[t.ID] = true
	}
	d.CRM.Mail = overlay(d.CRM.Mail, ch.Mail, func(x model.MailThread) string { return x.ID })
	d.CRM.Files = overlay(d.CRM.Files, ch.Files, func(x model.File) string { return x.ID })
	m := model.PlanMailMerge(d, only)
	if m.Empty() {
		return
	}
	ch.Mail = overlay(ch.Mail, m.Threads, func(x model.MailThread) string { return x.ID })
	ch.Files = overlay(ch.Files, m.Files, func(x model.File) string { return x.ID })
	ch.DeleteMail, ch.DeleteFiles = append(ch.DeleteMail, m.DeleteThreads...), append(ch.DeleteFiles, m.DeleteFiles...)
}

// overlay is a list with the changed records in place of the old ones and
// the new ones at its end.
func overlay[T any](list, changed []T, id func(T) string) []T {
	at := map[string]int{}
	for i, x := range list {
		at[id(x)] = i
	}
	out := slices.Clone(list)
	for _, x := range changed {
		if i, ok := at[id(x)]; ok {
			out[i] = x
		} else {
			out = append(out, x)
		}
	}
	return out
}

// keepMessages adds to a thread the messages the store has and it lacks:
// those written in the CRM while the mailbox was read.
func keepMessages(t *model.MailThread, stored []model.MailMessage) {
	n := len(t.Messages)
	for _, m := range stored {
		if !slices.ContainsFunc(t.Messages[:n], func(x model.MailMessage) bool {
			return (m.GmailID != "" && m.GmailID == x.GmailID) || (m.MessageID != "" && strings.EqualFold(m.MessageID, x.MessageID)) ||
				(m.GmailID == "" && m.MessageID == "" && m.At == x.At && m.From == x.From)
		}) {
			t.Messages = append(t.Messages, m)
		}
	}
	if len(t.Messages) > n {
		sort.SliceStable(t.Messages, func(i, j int) bool { return t.Messages[i].At < t.Messages[j].At })
		t.At = max(t.At, t.Messages[len(t.Messages)-1].At)
	}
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
	// So does one an imported thread brought (model.PlanMailMerge).
	mm := model.MailMessage{From: msg.From, To: to, Cc: cc, At: msg.At, Subject: msg.Subject, GmailID: msg.ID, MessageID: msg.MessageID,
		Sent: strings.EqualFold(from, run.m.Email), BodyHTML: msg.HTML, BodyText: msg.Text}
	for i, x := range t.Messages {
		if x.GmailID == "" && (x.MessageID != "" && strings.EqualFold(x.MessageID, msg.MessageID) || x.PipedriveID != 0 && model.SameMail(x, t.Subject, mm, msg.Subject)) {
			t.Messages[i].GmailID, t.Messages[i].MessageID = msg.ID, msg.MessageID
			run.dirty[t.ID] = true
			return nil
		}
	}
	mm.BodyHTML = ""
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
		if errors.Is(err, connectors.ErrUnreadable) {
			s.mailLog().Warn("mail: an attachment was left out", "mailbox", run.m.Email, "message", msg.ID, "err", err)
			return nil, nil
		}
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
	if t, ok := findThread(s.store.Data(), id); ok {
		return t, nil
	}
	return model.MailThread{}, NotFound("thread", id)
}

// findThread finds a thread by its id or by that of a thread merged into it.
func findThread(d model.Dataset, id string) (model.MailThread, bool) {
	merged := -1
	for i, t := range d.CRM.Mail {
		if t.ID == id {
			return t, true
		}
		if slices.Contains(t.MergedIDs, id) {
			merged = i
		}
	}
	if merged < 0 {
		return model.MailThread{}, false
	}
	return d.CRM.Mail[merged], true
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
		t, found := findThread(d, id)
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
			t.DealID, t.DealPicked = strings.TrimSpace(*in.DealID), true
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
