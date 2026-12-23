// Package sequences is the executor of the account sequences: on a tick it
// reads the replies that arrived in our mailboxes, advances every sequence
// by the pure rules of pkg/sales (sequence.go), turns due email steps into
// drafts, and sends the drafts the owner approved — and the unedited fills
// of approved templates on auto steps — within the mailbox caps. Nothing
// else is ever sent. Design: docs/design/sales.md, "v3".
package sequences

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/statefile"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Actor is who the executor's commits are by.
const Actor = "aemarket"

// healthEvery is how often the warm-up scores and the mailboxes' health
// are read.
const healthEvery = time.Hour

// cursorKeep is how old the committed reply cursor may get. A round that
// finds no reply commits nothing, but a server restored without its state
// directory reads replies from the committed cursor, and Gmail keeps the
// history for a week at least.
const cursorKeep = 5 * 24 * time.Hour

// Hooks are what the executor asks of the rest of the system when a
// sequence's decision carries an intent: the CRM service creates the deal
// when a graph playbook says create_deal on a meeting.
type Hooks interface {
	CreateDeal(ctx context.Context, in model.Intent) error
}

// ReplyHooks create the CRM task to answer a person whose reply stopped a
// sequence. The executor uses them when its Hooks implement them; the CRM
// service's do.
type ReplyHooks interface {
	CreateReplyTask(ctx context.Context, in model.Intent) error
}

// FooterHooks add the compliance part of a sequence email: the footer
// with the opt-out line and the postal address, and the List-Unsubscribe
// headers. The executor uses them when its Hooks implement them; the CRM
// service's do.
type FooterHooks interface {
	SequenceFooter(d model.Dataset, dr model.Draft, mailbox string) (footer string, headers map[string]string)
}

// NoHooks does nothing with the intents.
type NoHooks struct{}

// CreateDeal does nothing.
func (NoHooks) CreateDeal(context.Context, model.Intent) error { return nil }

// Executor runs the sequences.
type Executor struct {
	Store    *store.Store
	Reg      *connectors.Registry
	Box      *secretbox.Box
	Now      func() time.Time
	Location *time.Location
	Log      *slog.Logger
	// Hooks receive the intents of the decisions (NoHooks by default).
	Hooks Hooks
	// StateDir keeps the reply cursors between commits; empty keeps them
	// in memory.
	StateDir string

	mu         sync.Mutex
	lastHealth time.Time
	cursors    map[string]replyCursor // by mailbox id
}

// replyCursor is where reply detection stands in a mailbox. It counts while
// Base, committed at BaseAt, is the cursor on the mailbox's record: after a
// crash or a restore the record's is right.
type replyCursor struct {
	Cursor string    `json:"cursor"`
	Base   string    `json:"base"`
	BaseAt time.Time `json:"base_at"`
}

// RepliesPath is the file of a mailbox's reply cursor.
func RepliesPath(stateDir, mailboxID string) string {
	return statefile.Path(stateDir, "mailsync", mailboxID, ".replies.json")
}

// cursor is where to read a mailbox's replies from; the caller holds mu.
func (e *Executor) cursor(mb model.Mailbox) replyCursor {
	c, ok := e.cursors[mb.ID]
	if !ok {
		if _, err := statefile.Load(RepliesPath(e.StateDir, mb.ID), &c); err != nil {
			e.Log.Warn("sequences: a reply cursor does not read; the committed one is used", "mailbox", mb.Email, "err", err)
		}
	}
	if c.Base != mb.Cursor || c.Cursor == "" {
		c = replyCursor{Cursor: mb.Cursor, Base: mb.Cursor, BaseAt: e.Now()}
	}
	return c
}

// keepCursor keeps it in memory and on disk; the caller holds mu.
func (e *Executor) keepCursor(mb model.Mailbox, c replyCursor) {
	if e.cursors == nil {
		e.cursors = map[string]replyCursor{}
	}
	e.cursors[mb.ID] = c
	if err := statefile.Save(RepliesPath(e.StateDir, mb.ID), c); err != nil {
		e.Log.Warn("sequences: a reply cursor could not be written", "mailbox", mb.Email, "err", err)
	}
}

// New is an executor over a store and the connectors.
func New(st *store.Store, reg *connectors.Registry, box *secretbox.Box) *Executor {
	return &Executor{Store: st, Reg: reg, Box: box, Now: time.Now, Location: time.Local, Log: slog.Default(), Hooks: NoHooks{}}
}

// Today is the day the executor works on.
func (e *Executor) Today() string { return e.Now().In(e.Location).Format("2006-01-02") }

func (e *Executor) stamp() string { return e.Now().UTC().Format(time.RFC3339) }

// Result is what a tick or a send did.
type Result struct {
	Replies  int               `json:"replies"`
	Advanced int               `json:"advanced"`
	Drafts   int               `json:"drafts"`
	Sent     []string          `json:"sent"`
	Held     map[string]string `json:"held"` // draft id: why it did not go yet
}

// Run ticks until ctx ends.
func (e *Executor) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := e.Tick(ctx); err != nil {
			e.Log.Warn("sequences: tick failed; will retry", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick reads replies, advances the sequences, sends what is due and
// advances again so that a sent step moves on at once.
func (e *Executor) Tick(ctx context.Context) (Result, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := Result{Sent: []string{}, Held: map[string]string{}}
	if err := e.settleInterrupted(); err != nil {
		return res, err
	}
	if e.Now().Sub(e.lastHealth) >= healthEvery {
		e.lastHealth = e.Now()
		if err := e.refreshMailboxes(ctx); err != nil {
			e.Log.Warn("sequences: mailbox health", "err", err)
		}
	}
	n, err := e.readReplies(ctx)
	res.Replies = n
	if err != nil {
		e.Log.Warn("sequences: replies", "err", err)
	}
	a, d, err := e.advance("")
	if err != nil {
		return res, err
	}
	res.Advanced, res.Drafts = a, d
	sent, held, err := e.sendDue(ctx, "")
	res.Sent, res.Held = sent, held
	if err != nil {
		return res, err
	}
	if len(sent) > 0 {
		if _, _, err := e.advance(""); err != nil {
			return res, err
		}
	}
	return res, nil
}

// Advance advances one company's sequence ("" for all) now.
func (e *Executor) Advance(companyID string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, _, err := e.advance(companyID)
	return err
}

// Send sends one approved draft now when its mailbox's cap allows, and
// advances its sequence; the answer says why it waits when it does.
func (e *Executor) Send(ctx context.Context, draftID string) (bool, string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.settleInterrupted(); err != nil {
		return false, "", err
	}
	sent, held, err := e.sendDue(ctx, draftID)
	if err != nil {
		return false, "", err
	}
	if len(sent) > 0 {
		_, _, err = e.advance("")
		return true, "", err
	}
	return false, held[draftID], nil
}

func (e *Executor) advance(only string) (int, int, error) {
	d := e.Store.Data()
	today := e.Today()
	people := model.Derive(model.Dataset{Settings: d.Settings, Companies: d.Companies, People: d.People, Touches: d.Touches}, today).People
	books := map[string]model.Playbook{}
	for _, p := range d.Playbooks {
		books[p.ID] = p
	}
	states := map[string]model.Sequence{}
	for _, s := range d.Sequences {
		states[s.CompanyID] = s
	}
	tpls := map[string]model.Template{}
	for _, t := range d.Templates {
		tpls[t.ID] = t
	}
	vars := map[string]string{"sender_name": d.Settings.Mail.SenderName}
	optedOut := suppressedPeople(d)
	var ch store.Change
	var intents []model.Intent
	for _, c := range d.Companies {
		if only != "" && c.ID != only {
			continue
		}
		st, has := states[c.ID]
		marked := false
		if has {
			st, marked = markDeclined(st, optedOut[c.ID], today)
		}
		pb, ok := books[st.Playbook]
		if !has {
			pb, ok = model.PlaybookFor(d.Playbooks, c)
		}
		if !ok {
			continue
		}
		r := model.Advance(model.SeqInput{Today: today, Playbook: pb, State: st, Company: c, People: people, Touches: d.Touches,
			Signals: d.Signals, Drafts: d.Drafts, Templates: tpls, Vars: vars, Now: e.Now(), Location: e.Location})
		if !has && r.State.Status == model.SeqDone {
			continue // nobody to work through yet: enrol when someone is added
		}
		linked := map[int]bool{}
		for _, dr := range r.AllDrafts() {
			dr.ID, dr.CreatedAt = gitstore.NewID(e.Now()), e.stamp()
			if !pb.IsGraph() {
				dr.ThreadOf = threadOf(d.Drafts, c.ID, dr.PersonID)
			}
			for i := len(r.State.History) - 1; i >= 0; i-- {
				h := r.State.History[i]
				if h.Kind == "draft" && !linked[i] && h.PersonID == dr.PersonID && h.Step == dr.Step {
					r.State.History[i].DraftID = dr.ID
					linked[i] = true
					break
				}
			}
			ch.Drafts = append(ch.Drafts, dr)
		}
		intents = append(intents, r.Intents...)
		if r.Changed || marked || len(r.AllDrafts()) > 0 {
			ch.Sequences = append(ch.Sequences, r.State)
		}
	}
	if len(ch.Sequences) == 0 {
		return 0, 0, nil
	}
	if err := e.Store.Apply(Actor, fmt.Sprintf("sequences: %d advanced, %d drafts", len(ch.Sequences), len(ch.Drafts)), ch); err != nil {
		return 0, 0, err
	}
	e.hand(intents)
	return len(ch.Sequences), len(ch.Drafts), nil
}

// optOut is a person of a company whose address is suppressed.
type optOut struct {
	personID string
	reason   model.SuppressionReason
}

// suppressedPeople are, by company, the people whose address is on the
// suppression list (an unsubscribe, a complaint, a bounce, an opt-out
// reply): no sequence mails them again.
func suppressedPeople(d model.Dataset) map[string][]optOut {
	ix := model.IndexSuppressions(d.CRM.Suppressions)
	out := map[string][]optOut{}
	for _, p := range d.People {
		e, ok := model.NormalizeEmail(p.Email)
		if !ok || p.CompanyID == "" {
			continue
		}
		if r, sup := ix.Suppressed(e); sup {
			out[p.CompanyID] = append(out[p.CompanyID], optOut{personID: p.ID, reason: r})
		}
	}
	return out
}

// markDeclined adds the suppressed people to a sequence's declined list,
// with an event saying why; changed is false when all were there.
func markDeclined(st model.Sequence, people []optOut, today string) (model.Sequence, bool) {
	changed := false
	for _, o := range people {
		if has(st.Declined, o.personID) {
			continue
		}
		st.Declined = append(append([]string(nil), st.Declined...), o.personID)
		st.History = append(append([]model.SeqEvent(nil), st.History...), model.SeqEvent{At: today, Kind: "suppressed", PersonID: o.personID,
			Reason: "the address is on the suppression list (" + string(o.reason) + ")"})
		changed = true
	}
	return st, changed
}

// hand gives the intents of the decisions just stored to the hooks; a
// failure is logged, the decision stays (it is in the history).
func (e *Executor) hand(intents []model.Intent) {
	hooks := e.Hooks
	if hooks == nil {
		hooks = NoHooks{}
	}
	for _, in := range intents {
		var err error
		switch in.Kind {
		case model.IntentCreateDeal:
			err = hooks.CreateDeal(context.Background(), in)
		case model.IntentReplyTask:
			if rh, ok := hooks.(ReplyHooks); ok {
				err = rh.CreateReplyTask(context.Background(), in)
			}
		}
		if err != nil {
			e.Log.Warn("sequences: intent failed", "kind", in.Kind, "company", in.CompanyID, "err", err)
		}
	}
}

// threadOf is the thread of our latest email to the person at the company:
// a follow-up continues it.
func threadOf(drafts []model.Draft, companyID, personID string) string {
	var last model.Draft
	for _, d := range drafts {
		if d.Status == model.DraftSent && d.CompanyID == companyID && d.PersonID == personID && d.ThreadID != "" && d.SentAt > last.SentAt {
			last = d
		}
	}
	return last.ThreadID
}

// interruptedSend is the error of a draft that was being sent when the
// server stopped.
const interruptedSend = "the server stopped while this email was being sent, so it may have gone: check the Sent folder of %s before approving it again"

// settleInterrupted marks failed the drafts a stopped server left
// "sending": the mailbox may have sent them, so they are not sent again
// unless the owner approves them again. Called under e.mu, when no send
// of this process is in flight.
func (e *Executor) settleInterrupted() error {
	d := e.Store.Data()
	boxes := map[string]string{}
	for _, m := range d.Mailboxes {
		boxes[m.ID] = m.Email
	}
	var stuck []model.Draft
	for _, dr := range d.Drafts {
		if dr.Status != model.DraftSending {
			continue
		}
		box := boxes[dr.MailboxID]
		if box == "" {
			box = "the mailbox"
		}
		dr.Status, dr.Error = model.DraftFailed, fmt.Sprintf(interruptedSend, box)
		stuck = append(stuck, dr)
	}
	if len(stuck) == 0 {
		return nil
	}
	e.Log.Warn("sequences: emails were being sent when the server stopped; marked failed, not sent again", "count", len(stuck))
	return e.Store.Apply(Actor, fmt.Sprintf("%d interrupted sends marked failed", len(stuck)), store.Change{Drafts: stuck})
}

// sendDue sends the approved drafts (only: one of them) and the auto ones,
// oldest first. Each is marked sending in a commit before the mailbox
// gets it and recorded as sent in another right after, so a crash never
// sends twice (settleInterrupted).
func (e *Executor) sendDue(ctx context.Context, only string) ([]string, map[string]string, error) {
	sent, held := []string{}, map[string]string{}
	d := e.Store.Data()
	tpls := map[string]model.Template{}
	for _, t := range d.Templates {
		tpls[t.ID] = t
	}
	drafts := append([]model.Draft(nil), d.Drafts...)
	sort.Slice(drafts, func(i, j int) bool { return drafts[i].ID < drafts[j].ID })
	all := append([]model.Draft(nil), d.Drafts...)
	st := d.Settings.Normalized()
	books := map[string]model.Playbook{}
	for _, p := range d.Playbooks {
		if p.IsGraph() {
			books[p.ID] = p
		}
	}
	persons := map[string]model.Person{}
	for _, p := range d.People {
		persons[p.ID] = p
	}
	today := e.Today()
	for _, dr := range drafts {
		if only != "" && dr.ID != only {
			continue
		}
		due := dr.Status == model.DraftApproved || (dr.Status == model.DraftWaiting && model.CanAutoSend(dr, tpls[dr.Template]))
		if !due {
			continue
		}
		// The suppression list is read before every send: an unsubscribe, a
		// complaint, a hard bounce or an opt-out reply stops sales mail too.
		if why, sup := model.Suppressed(e.Store.Data().CRM.Suppressions, dr.To); sup {
			dr.Status, dr.Error = model.DraftSkipped, "not sent: "+dr.To+" is on the suppression list ("+string(why)+")"
			if err := e.Store.Apply(Actor, "skip draft to a suppressed address", store.Change{Drafts: []model.Draft{dr}}); err != nil {
				return sent, held, err
			}
			held[dr.ID] = dr.Error
			continue
		}
		if e.Reg == nil || e.Reg.Mail == nil {
			held[dr.ID] = "no mailbox provider is configured"
			continue
		}
		sched := books[dr.Playbook].Schedule
		if ok, why := model.ScheduleAllows(sched, model.PersonZone(persons[dr.PersonID], e.Location), e.Now(), today, true); !ok {
			held[dr.ID] = why
			continue
		}
		limit := 0
		if sched != nil {
			limit = sched.MailboxCap
		}
		mbID, why := model.PickMailboxCapped(d.Mailboxes, all, dr.CompanyID, today, st.Mail, limit)
		if mbID == "" {
			held[dr.ID] = why
			continue
		}
		var mb model.Mailbox
		for _, m := range d.Mailboxes {
			if m.ID == mbID {
				mb = m
			}
		}
		out, err := e.sendOne(ctx, dr, mb, st)
		if err != nil {
			return sent, held, err
		}
		all = append(all, out)
		if out.Status == model.DraftSent {
			sent = append(sent, out.ID)
		} else {
			held[dr.ID] = out.Error
		}
	}
	return sent, held, nil
}

func (e *Executor) sendOne(ctx context.Context, dr model.Draft, mb model.Mailbox, st model.Settings) (model.Draft, error) {
	token, err := e.Box.Open(mb.Token)
	if err != nil {
		dr.Status, dr.Error = model.DraftFailed, "the mailbox "+mb.Email+" must be signed in again: "+err.Error()
		return dr, e.Store.Apply(Actor, "draft failed", store.Change{Drafts: []model.Draft{dr}})
	}
	box := e.Reg.Mail.Open(mb.Email, token)
	body := model.RenderDraft(dr)
	var headers map[string]string
	if fh, ok := e.Hooks.(FooterHooks); ok {
		footer, h := fh.SequenceFooter(e.Store.Data(), dr, mb.Email)
		if footer != "" {
			body = strings.TrimRight(body, "\n") + "\n\n" + footer + "\n"
		}
		headers = h
	}
	dr.Status, dr.MailboxID = model.DraftSending, mb.ID
	if err := e.Store.Apply(Actor, "sending "+dr.Subject+" to "+dr.To, store.Change{Drafts: []model.Draft{dr}}); err != nil {
		return dr, err
	}
	s, err := box.Send(ctx, connectors.Message{FromName: st.Mail.SenderName, To: dr.To, Subject: dr.Subject, Body: body, ThreadOf: dr.ThreadOf, Headers: headers})
	if err != nil {
		dr.Status, dr.Error = model.DraftFailed, connectors.Redact(err.Error(), token)
		e.Log.Warn("sequences: send failed", "draft", dr.ID, "mailbox", mb.Email, "err", dr.Error)
		return dr, e.Store.Apply(Actor, "draft failed", store.Change{Drafts: []model.Draft{dr}})
	}
	dr.Status, dr.SentAt, dr.MessageID, dr.ThreadID, dr.Error = model.DraftSent, e.stamp(), s.MessageID, s.ThreadID, ""
	by := dr.DecidedBy
	if by == "" {
		by = Actor
	}
	t := model.Touch{ID: gitstore.NewID(e.Now()), At: e.Today(), Kind: model.TouchEmail, PersonID: dr.PersonID, CompanyID: dr.CompanyID,
		By: by, Note: "Sequence email from " + mb.Email + ": " + dr.Subject}
	return dr, e.Store.Apply(by, "send "+dr.Subject+" to "+dr.To, store.Change{Drafts: []model.Draft{dr}, Touches: []model.Touch{t}})
}

// readReplies reads every signed-in mailbox from its cursor and records
// what came: a reply (or a negative one) as a replied touch, a bounce and
// an out-of-office on the sequence. The new cursor is committed with what
// was found, and by itself only on the first read and every cursorKeep.
func (e *Executor) readReplies(ctx context.Context) (int, error) {
	if e.Reg == nil || e.Reg.Mail == nil {
		return 0, nil
	}
	d := e.Store.Data()
	n := 0
	var errs []error
	for _, mb := range d.Mailboxes {
		if mb.Token == "" {
			continue
		}
		token, err := e.Box.Open(mb.Token)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", mb.Email, err))
			continue
		}
		at := e.cursor(mb)
		in, cursor, err := e.Reg.Mail.Open(mb.Email, token).Replies(ctx, at.Cursor)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %s", mb.Email, connectors.Redact(err.Error(), token)))
			continue
		}
		ch := e.replies(d, mb, in)
		n += len(ch.Touches) + len(ch.Sequences)
		at.Cursor = cursor
		found := len(ch.Drafts)+len(ch.Touches)+len(ch.Sequences) > 0
		if found || (cursor != mb.Cursor && (mb.Cursor == "" || e.Now().Sub(at.BaseAt) >= cursorKeep)) {
			mb.Cursor, at.Base, at.BaseAt = cursor, cursor, e.Now()
			ch.Mailboxes = []model.Mailbox{mb}
			if err := e.Store.Apply(Actor, "replies in "+mb.Email, ch); err != nil {
				return n, err
			}
			d = e.Store.Data()
		}
		e.keepCursor(mb, at)
	}
	return n, errors.Join(errs...)
}

func address(s string) string {
	if a, err := mail.ParseAddress(s); err == nil {
		return strings.ToLower(a.Address)
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// replies turns incoming messages into a change.
func (e *Executor) replies(d model.Dataset, mb model.Mailbox, in []connectors.Incoming) store.Change {
	var ch store.Change
	st := &replyState{seqs: map[string]model.Sequence{}, changed: map[string]bool{}, drafts: map[string]model.Draft{},
		list: append([]model.Suppression(nil), d.CRM.Suppressions...)}
	for _, s := range d.Sequences {
		st.seqs[s.CompanyID] = s
	}
	for _, msg := range in {
		dr, ok := matchDraft(d.Drafts, mb.ID, msg)
		if !ok {
			continue
		}
		if x, seen := st.drafts[dr.ID]; seen {
			dr = x
		}
		kind := model.ClassifyReply(msg.From, msg.Subject, msg.Snippet, msg.AutoSubmitted)
		day := e.Today()
		if t, err := time.Parse(time.RFC3339, msg.At); err == nil {
			day = t.In(e.Location).Format("2006-01-02")
		}
		dr.Reply, dr.ReplyAt = kind, day
		st.drafts[dr.ID] = dr
		s, hasSeq := st.seqs[dr.CompanyID]
		event := model.SeqEvent{At: day, PersonID: dr.PersonID, DraftID: dr.ID}
		switch kind {
		case model.ReplyReply, model.ReplyNegative:
			note := "Email reply: " + msg.Subject
			if kind == model.ReplyNegative {
				note = "Email reply (negative): " + msg.Subject
				if hasSeq && !has(s.Declined, dr.PersonID) {
					s.Declined = append(s.Declined, dr.PersonID)
				}
			}
			if model.IsOptOutReply(msg.Subject, msg.Snippet) {
				// An opt-out reply is the person's word for all our mail:
				// see optOut.
				note = "Email reply (asked not to be mailed): " + msg.Subject
				e.optOut(st, d, dr, msg, day)
				if s2, ok := st.seqs[dr.CompanyID]; ok {
					s, hasSeq = s2, true
				}
			}
			ch.Touches = append(ch.Touches, model.Touch{ID: gitstore.NewID(e.Now()), At: day, Kind: model.TouchReplied, PersonID: dr.PersonID,
				CompanyID: dr.CompanyID, By: Actor, Note: note})
			event.Kind, event.Reason = kind, msg.Subject
		case model.ReplyBounce:
			if hasSeq && !has(s.Bounced, dr.PersonID) {
				s.Bounced = append(s.Bounced, dr.PersonID)
			}
			event.Kind, event.Reason = "bounce", "the address "+dr.To+" bounced"
		default:
			event.Kind, event.Reason = "out_of_office", "an automatic reply: "+msg.Subject
		}
		if hasSeq {
			s.History = append(s.History, event)
			st.seqs[dr.CompanyID] = s
			st.changed[dr.CompanyID] = true
		}
	}
	for id := range st.changed {
		ch.Sequences = append(ch.Sequences, st.seqs[id])
	}
	if st.listChanged {
		ch.CRM.EditSuppressions = model.SuppressionAdds(st.list[len(d.CRM.Suppressions):])
	}
	for _, dr := range st.drafts {
		ch.Drafts = append(ch.Drafts, dr)
	}
	sort.Slice(ch.Sequences, func(i, j int) bool { return ch.Sequences[i].CompanyID < ch.Sequences[j].CompanyID })
	sort.Slice(ch.Drafts, func(i, j int) bool { return ch.Drafts[i].ID < ch.Drafts[j].ID })
	return ch
}

// replyState is what reading a mailbox's replies changes: the sequences,
// the drafts and the suppression list.
type replyState struct {
	seqs        map[string]model.Sequence
	changed     map[string]bool
	drafts      map[string]model.Draft
	list        []model.Suppression
	listChanged bool
}

// optOut records an opt-out reply, the person's word for all our mail: the
// address (and the one they wrote from) goes on the suppression list,
// every sequence stops for them, and their open drafts are skipped.
func (e *Executor) optOut(st *replyState, d model.Dataset, dr model.Draft, msg connectors.Incoming, day string) {
	evidence := strings.TrimSpace(msg.Subject + ": " + msg.Snippet)
	if len([]rune(evidence)) > 300 {
		evidence = string([]rune(evidence)[:300])
	}
	for _, a := range []string{dr.To, address(msg.From)} {
		var added bool
		st.list, added = model.AddSuppression(st.list, model.Suppression{Email: a, Reason: model.SuppressReplyOptOut,
			At: e.stamp(), Source: "reply:" + dr.ID, Note: evidence})
		st.listChanged = st.listChanged || added
	}
	for id, sq := range st.seqs {
		if id == dr.CompanyID || involves(sq, dr.PersonID) {
			if !has(sq.Declined, dr.PersonID) {
				sq.Declined = append(sq.Declined, dr.PersonID)
				sq.History = append(sq.History, model.SeqEvent{At: day, Kind: "opt_out", PersonID: dr.PersonID, DraftID: dr.ID,
					Reason: "asked not to be mailed: " + msg.Subject})
				st.seqs[id] = sq
				st.changed[id] = true
			}
		}
	}
	for _, o := range d.Drafts {
		if o.Open() && o.ID != dr.ID && (o.PersonID == dr.PersonID || strings.EqualFold(o.To, dr.To)) {
			if x, seen := st.drafts[o.ID]; seen {
				o = x
			}
			o.Status, o.Error = model.DraftSkipped, "not sent: the person asked not to be mailed"
			st.drafts[o.ID] = o
		}
	}
}

// matchDraft is the sent draft a message answers: the same thread, else
// our latest email to its sender from this mailbox. An email sent after the
// message arrived is not answered by it: a restored server reads messages
// again that came before the email.
func matchDraft(drafts []model.Draft, mailboxID string, msg connectors.Incoming) (model.Draft, bool) {
	var best model.Draft
	from := address(msg.From)
	for _, d := range drafts {
		if d.Status != model.DraftSent || d.MailboxID != mailboxID {
			continue
		}
		if msg.ThreadID != "" && d.ThreadID == msg.ThreadID {
			if best.ThreadID != msg.ThreadID || d.SentAt > best.SentAt {
				best = d
			}
			continue
		}
		if best.ThreadID != msg.ThreadID && strings.EqualFold(d.To, from) && !sentAfter(d, msg) && d.SentAt > best.SentAt {
			best = d
		}
	}
	return best, best.ID != ""
}

// clockSkew is how far our clock and Gmail's may be apart.
const clockSkew = 5 * time.Minute

// sentAfter reports a draft sent after the message arrived.
func sentAfter(d model.Draft, msg connectors.Incoming) bool {
	sent, err := time.Parse(time.RFC3339, d.SentAt)
	if err != nil {
		return false
	}
	at, err := time.Parse(time.RFC3339, msg.At)
	return err == nil && sent.After(at.Add(clockSkew))
}

// involves reports a sequence that works or worked on the person.
func involves(sq model.Sequence, personID string) bool {
	if sq.PersonID == personID || has(sq.Tried, personID) {
		return true
	}
	for _, p := range sq.People {
		if p.PersonID == personID {
			return true
		}
	}
	return false
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// refreshMailboxes reads the warm-up scores and checks each mailbox's
// sign-in; a check that finds everything as it was commits nothing.
func (e *Executor) refreshMailboxes(ctx context.Context) error {
	d := e.Store.Data()
	var ch store.Change
	var errs []error
	for _, mb := range d.Mailboxes {
		changed := false
		if e.Reg != nil && e.Reg.Warmup != nil && mb.WarmupID != "" {
			score, state, err := e.Reg.Warmup.Score(ctx, mb.WarmupID)
			if err != nil {
				errs = append(errs, err)
			} else if mb.WarmupAt == "" || mb.WarmupScore == nil || *mb.WarmupScore != score || mb.WarmupState != state {
				mb.WarmupScore, mb.WarmupState, mb.WarmupAt = &score, state, e.stamp()
				changed = true
			}
		}
		if e.Reg != nil && e.Reg.Mail != nil && mb.Token != "" {
			health := ""
			token, err := e.Box.Open(mb.Token)
			if err == nil {
				err = e.Reg.Mail.Open(mb.Email, token).Health(ctx)
				if err != nil {
					err = errors.New(connectors.Redact(err.Error(), token))
				}
			}
			if err != nil {
				health = err.Error()
			}
			if mb.HealthAt == "" || mb.HealthError != health {
				mb.HealthAt, mb.HealthError = e.stamp(), health
				changed = true
			}
		}
		if changed {
			ch.Mailboxes = append(ch.Mailboxes, mb)
		}
	}
	if len(ch.Mailboxes) > 0 {
		if err := e.Store.Apply(Actor, "mailbox health and warm-up", ch); err != nil {
			return err
		}
	}
	return errors.Join(errs...)
}

// RefreshMailboxes reads the scores and health now.
func (e *Executor) RefreshMailboxes(ctx context.Context) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.lastHealth = e.Now()
	return e.refreshMailboxes(ctx)
}
