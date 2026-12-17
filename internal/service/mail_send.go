package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors/gmail"
	"github.com/aenix-io/aemarket/internal/mailhtml"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Writing from the CRM: a message goes through the user's own mailbox
// (users.messages.send), appears in their Sent folder, is added to the
// thread and logged as an email touch with each person it went to. The
// server holds it for ten seconds first, so "Undo" can take it back.

// DefaultUndoDelay is how long a message waits before it goes.
const DefaultUndoDelay = 10 * time.Second

// MailSendInput is a message written in the CRM.
type MailSendInput struct {
	MailboxID string   `json:"mailbox_id" jsonschema:"one of the caller's own mailboxes"`
	To        []string `json:"to"`
	Cc        []string `json:"cc,omitempty"`
	Subject   string   `json:"subject,omitempty" jsonschema:"a reply defaults to Re: and the thread's subject"`
	BodyHTML  string   `json:"body_html,omitempty"`
	BodyText  string   `json:"body_text,omitempty"`
	// ThreadID answers a thread on record (our id), from the mailbox it
	// lives in; InReplyTo names the message answered (its Message-ID),
	// by default the thread's latest.
	ThreadID  string `json:"thread_id,omitempty"`
	InReplyTo string `json:"in_reply_to,omitempty"`
	DealID    string `json:"deal_id,omitempty" jsonschema:"the deal the message is about"`
}

// The states of a held message.
const (
	MailPending   = "pending"
	MailSent      = "sent"
	MailFailed    = "failed"
	MailCancelled = "cancelled"
)

// PendingMail is a message held before it goes, and then what became of it.
type PendingMail struct {
	ID       string        `json:"pending_id"`
	Status   string        `json:"status"`
	SendAt   string        `json:"send_at"`
	ThreadID string        `json:"thread_id,omitempty"`
	Error    string        `json:"error,omitempty"`
	Input    MailSendInput `json:"message"`
	By       string        `json:"by"`
}

type pendingMail struct {
	PendingMail
	timer *time.Timer
	done  time.Time
}

func (s *Service) undoDelay() time.Duration {
	if s.CRMMail.UndoDelay > 0 {
		return s.CRMMail.UndoDelay
	}
	return DefaultUndoDelay
}

func cleanAddresses(name string, xs []string) ([]string, error) {
	var out []string
	for _, x := range xs {
		if strings.TrimSpace(x) == "" {
			continue
		}
		e := model.MailAddress(x)
		if e == "" {
			return nil, invalid("The %s address \"%s\" is not a valid email address.", name, x)
		}
		out = append(out, e)
	}
	return out, nil
}

// checkSend admits a message: the caller's own mailbox that may send, the
// addresses, the thread in that mailbox, the deal, a subject and a body.
func (s *Service) checkSend(actor string, in *MailSendInput) (model.Mailbox, *model.MailThread, error) {
	d := s.store.Data()
	m, err := s.mailbox(d, in.MailboxID)
	if err != nil {
		return m, nil, err
	}
	if model.MailboxOwner(m) != actor {
		return m, nil, errf(http.StatusForbidden, "notYourMailbox", "The mailbox %s belongs to %s. Write from your own mailbox.", m.Email, model.MailboxOwner(m))
	}
	if !model.MailboxCanSend(m) {
		return m, nil, errf(http.StatusConflict, "mailboxCannotSend", "The mailbox %s does not allow sending yet. Connect it again and allow sending.", m.Email)
	}
	if in.To, err = cleanAddresses("a recipient", in.To); err != nil {
		return m, nil, err
	}
	if in.Cc, err = cleanAddresses("a copy", in.Cc); err != nil {
		return m, nil, err
	}
	if len(in.To) == 0 {
		return m, nil, invalid("A message needs a recipient.")
	}
	if len(in.To)+len(in.Cc) > 50 {
		return m, nil, invalid("A message from the CRM can go to at most 50 people. For a mailing, create a campaign.")
	}
	var thread *model.MailThread
	if in.ThreadID != "" {
		// A reply goes from the sender's own mailbox, so they read the
		// thread as its owner does (an admin as well, for an imported
		// thread without a mailbox).
		t, err := s.MailThread(in.ThreadID)
		if err != nil {
			return m, nil, err
		}
		if owner := model.ThreadOwner(t, d.Mailboxes); !model.ThreadVisible(t, owner, actor, false) {
			return m, nil, errPrivateThread(owner)
		}
		if t.MailboxID != "" && t.MailboxID != m.ID {
			return m, nil, invalid("This conversation is in another mailbox. Answer it from that mailbox.")
		}
		thread = &t
		if in.Subject == "" {
			in.Subject = t.Subject
			if !strings.HasPrefix(strings.ToLower(in.Subject), "re:") {
				in.Subject = "Re: " + in.Subject
			}
		}
	}
	in.Subject = strings.TrimSpace(in.Subject)
	if in.Subject == "" || strings.ContainsAny(in.Subject, "\r\n") {
		return m, nil, invalid("A message needs a subject on one line.")
	}
	if strings.TrimSpace(in.BodyHTML) == "" && strings.TrimSpace(in.BodyText) == "" {
		return m, nil, invalid("The message has no text.")
	}
	if in.DealID != "" {
		if _, err := s.deal(d, in.DealID); err != nil {
			return m, nil, err
		}
	}
	if _, err := s.reader(m); err != nil {
		return m, nil, err
	}
	return m, thread, nil
}

// SendMail holds a message for the undo delay and then sends it; the
// answer is the held message, which CancelMail takes back until it goes.
func (s *Service) SendMail(actor string, in MailSendInput) (PendingMail, error) {
	if _, _, err := s.checkSend(actor, &in); err != nil {
		return PendingMail{}, err
	}
	p := &pendingMail{PendingMail: PendingMail{ID: newID(s.Now()), Status: MailPending, Input: in, By: actor, ThreadID: in.ThreadID,
		SendAt: s.Now().Add(s.undoDelay()).UTC().Format(time.RFC3339)}}
	st := &s.mail
	st.mu.Lock()
	if st.pending == nil {
		st.pending = map[string]*pendingMail{}
	}
	s.forget(s.Now())
	// The message is on disk before the answer says it is held: a restart
	// sends it after its window instead of losing it.
	if err := s.journal(p); err != nil {
		st.mu.Unlock()
		s.mailLog().Error("mail: the held message could not be written to the journal", "by", actor, "err", err)
		return PendingMail{}, failed(http.StatusServiceUnavailable, "mailNotHeld", "The server could not keep the message for sending, so nothing was sent. Try again.", err)
	}
	st.pending[p.ID] = p
	p.timer = time.AfterFunc(s.undoDelay(), func() { s.deliverPending(p.ID) })
	view := p.PendingMail
	st.mu.Unlock()
	return view, nil
}

// CancelMail takes back a held message that has not gone yet.
func (s *Service) CancelMail(actor, id string) (PendingMail, error) {
	st := &s.mail
	st.mu.Lock()
	defer st.mu.Unlock()
	p, ok := st.pending[id]
	if !ok || p.By != actor {
		return PendingMail{}, NotFound("pending message", id)
	}
	if p.Status != MailPending || p.timer == nil || !p.timer.Stop() {
		return p.PendingMail, errf(http.StatusConflict, "alreadySent", "The message is already %s, so it can no longer be taken back.", words(p.Status))
	}
	p.Status, p.done = MailCancelled, s.Now()
	if err := s.journal(p); err != nil {
		s.mailLog().Warn("mail: a cancelled message could not be written to the journal", "pending_id", id, "err", err)
	}
	return p.PendingMail, nil
}

// PendingMailStatus says what became of a held message.
func (s *Service) PendingMailStatus(actor, id string) (PendingMail, error) {
	st := &s.mail
	st.mu.Lock()
	defer st.mu.Unlock()
	p, ok := st.pending[id]
	if !ok || p.By != actor {
		return PendingMail{}, NotFound("pending message", id)
	}
	return p.PendingMail, nil
}

// FlushMail sends every held message now (tests and shutdown).
func (s *Service) FlushMail() {
	st := &s.mail
	st.mu.Lock()
	var ids []string
	for id, p := range st.pending {
		if p.Status == MailPending && p.timer != nil && p.timer.Stop() {
			ids = append(ids, id)
		}
	}
	st.mu.Unlock()
	for _, id := range ids {
		s.deliverPending(id)
	}
}

func (s *Service) deliverPending(id string) {
	st := &s.mail
	st.mu.Lock()
	p, ok := st.pending[id]
	if !ok || p.Status != MailPending || st.stopped {
		st.mu.Unlock()
		return
	}
	p.Status = mailSending
	// Marked on disk before Gmail gets it: a crash while sending leaves
	// "sending", which the next start reports instead of sending twice.
	if err := s.journal(p); err != nil {
		p.Status, p.Error, p.done = MailFailed, "the server could not record the message before sending it: "+err.Error(), s.Now()
		st.mu.Unlock()
		s.mailLog().Error("mail: a held message was not sent: the journal is not writable", "pending_id", id, "err", err)
		return
	}
	in, by := p.Input, p.By
	st.inflight.Add(1)
	st.mu.Unlock()
	defer st.inflight.Done()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	threadID, err := s.deliver(ctx, by, in)
	st.mu.Lock()
	defer st.mu.Unlock()
	p.done = s.Now()
	if err != nil {
		p.Status, p.Error = MailFailed, err.Error()
		s.mailLog().Warn("mail: a message from the CRM was not sent", "by", by, "err", err)
	} else {
		p.Status, p.ThreadID = MailSent, threadID
	}
	if err := s.journal(p); err != nil {
		s.mailLog().Warn("mail: the outcome of a message could not be written to the journal", "pending_id", id, "err", err)
	}
}

// deliver sends a message through the mailbox and records it: on its
// thread (a new one when it starts one) and as an email touch with each
// person on record it went to.
func (s *Service) deliver(ctx context.Context, actor string, in MailSendInput) (string, error) {
	m, thread, err := s.checkSend(actor, &in)
	if err != nil {
		return "", err
	}
	r, err := s.reader(m)
	if err != nil {
		return "", err
	}
	htmlBody := strings.TrimSpace(in.BodyHTML)
	if htmlBody != "" {
		htmlBody = mailhtml.Sanitize(htmlBody, nil)
	} else {
		htmlBody = mailhtml.FromText(in.BodyText)
	}
	text := strings.TrimSpace(in.BodyText)
	if text == "" {
		text = mailhtml.Text(htmlBody)
	}
	c := gmail.Compose{From: m.Email, FromName: m.Name, To: in.To, Cc: in.Cc, Subject: in.Subject, Text: text, HTML: htmlBody, Date: s.Now()}
	gmailThread := ""
	if thread != nil {
		gmailThread = thread.GmailThreadID
		var refs []string
		for _, x := range thread.Messages {
			if x.MessageID != "" {
				refs = append(refs, x.MessageID)
			}
		}
		c.InReplyTo = strings.TrimSpace(in.InReplyTo)
		if c.InReplyTo == "" && len(refs) > 0 {
			c.InReplyTo = refs[len(refs)-1]
		}
		c.References = strings.Join(refs, " ")
	}
	raw, msgID, err := gmail.BuildRaw(c)
	if err != nil {
		return "", invalid("%v", err)
	}
	sent, err := r.SendRaw(ctx, raw, gmailThread)
	if err != nil {
		return "", connErr(err)
	}
	// Gmail may give the message its own Message-ID; read it back so a
	// reply threads on the one the recipients got.
	if full, err := r.Message(ctx, sent.MessageID); err == nil && full.MessageID != "" {
		msgID = full.MessageID
	}
	d := s.store.Data()
	at := s.stamp()
	t := model.MailThread{ID: newID(s.Now()), Subject: in.Subject, MailboxID: m.ID, GmailThreadID: sent.ThreadID, At: at, Messages: []model.MailMessage{},
		Owner: model.MailboxOwner(m), Shared: m.ShareThreads}
	if thread != nil {
		t = *thread
		t.Messages = append([]model.MailMessage(nil), thread.Messages...)
		if t.GmailThreadID == "" {
			t.GmailThreadID = sent.ThreadID
		}
		if t.MailboxID == "" {
			t.MailboxID = m.ID
		}
	} else {
		// A thread Gmail already holds (synced before) takes the message.
		for _, x := range d.CRM.Mail {
			if x.MailboxID == m.ID && x.GmailThreadID != "" && x.GmailThreadID == sent.ThreadID {
				t = x
				t.Messages = append([]model.MailMessage(nil), x.Messages...)
			}
		}
	}
	addrs := append(append([]string(nil), in.To...), in.Cc...)
	st := campaignSettings(d)
	links := model.MatchMail(addrs, map[string]bool{strings.ToLower(m.Email): true}, []string{model.EmailDomain(m.Email), st.MainDomain, st.SendingDomain}, d)
	if in.DealID != "" {
		t.DealID = in.DealID
		if x, err := s.deal(d, in.DealID); err == nil && t.CompanyID == "" {
			t.CompanyID = x.CompanyID
		}
	}
	model.MergeLinks(&t, links)
	model.AddParticipants(&t, append([]string{m.Email}, addrs...)...)
	t.Messages = append(t.Messages, model.MailMessage{From: m.Email, To: in.To, Cc: in.Cc, At: at, Subject: in.Subject, BodyHTML: htmlBody,
		BodyText: text, Sent: true, GmailID: sent.MessageID, MessageID: msgID})
	t.At = at
	ch := store.Change{CRM: store.CRMChange{Mail: []model.MailThread{t}}}
	people := map[string]model.Person{}
	for _, p := range d.People {
		people[p.ID] = p
	}
	for _, pid := range links.PersonIDs {
		p := people[pid]
		ch.Touches = append(ch.Touches, model.Touch{ID: newID(s.Now()), At: s.Today(), Kind: model.TouchEmail, PersonID: p.ID, CompanyID: p.CompanyID,
			By: actor, Note: in.Subject})
	}
	if err := s.store.Apply(actor, fmt.Sprintf("mail to %s: %s", strings.Join(in.To, ", "), in.Subject), ch); err != nil {
		return t.ID, err
	}
	return t.ID, nil
}

// MailDraftInput names what a message is about.
type MailDraftInput struct {
	PersonID  string `json:"person_id,omitempty"`
	CompanyID string `json:"company_id,omitempty"`
	DealID    string `json:"deal_id,omitempty"`
	ThreadID  string `json:"thread_id,omitempty" jsonschema:"a thread to reply in"`
	Purpose   string `json:"purpose,omitempty" jsonschema:"what the message should achieve, in the user's words"`
}

// DraftPerson is a recipient candidate.
type DraftPerson struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Title   string `json:"title,omitempty"`
	Email   string `json:"email,omitempty"`
	Company string `json:"company,omitempty"`
}

// DraftMessage is a message of the thread, shortened.
type DraftMessage struct {
	From string `json:"from"`
	At   string `json:"at"`
	Sent bool   `json:"sent"`
	Text string `json:"text"`
}

// MailDraftContext is what an agent needs to write a message for the
// user: who it goes to, what we know, the thread so far, the user's
// mailboxes and how to write.
type MailDraftContext struct {
	People    []DraftPerson   `json:"people"`
	Company   *model.Company  `json:"company,omitempty"`
	Deal      *model.Deal     `json:"deal,omitempty"`
	Thread    []DraftMessage  `json:"thread,omitempty"`
	ThreadID  string          `json:"thread_id,omitempty"`
	Subject   string          `json:"subject,omitempty"`
	Touches   []model.Touch   `json:"recent_touches"`
	Signals   []model.Signal  `json:"recent_signals"`
	Mailboxes []MailboxView   `json:"mailboxes"`
	Purpose   string          `json:"purpose,omitempty"`
	Guidance  []string        `json:"guidance"`
	Templates []TemplateBrief `json:"templates,omitempty"`
}

// TemplateBrief is a template the user may start from.
type TemplateBrief struct {
	ID      string `json:"id"`
	Subject string `json:"subject,omitempty"`
	Body    string `json:"body,omitempty"`
}

func shorten(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// MailDraft gathers the context of a message to a person, a company's
// people, a deal's people or a thread, for the agent to write the draft
// the user then sends (crm_mail_send with their confirmation).
func (s *Service) MailDraft(v Visitor, in MailDraftInput) (MailDraftContext, error) {
	login := v.Login
	d := s.store.Data()
	out := MailDraftContext{People: []DraftPerson{}, Touches: []model.Touch{}, Signals: []model.Signal{}, Purpose: strings.TrimSpace(in.Purpose)}
	personIDs := map[string]bool{}
	companyID := in.CompanyID
	if in.ThreadID != "" {
		t, err := s.ReadableThread(v, in.ThreadID)
		if err != nil {
			return out, err
		}
		out.ThreadID, out.Subject = t.ID, t.Subject
		msgs := t.Messages
		if len(msgs) > 6 {
			msgs = msgs[len(msgs)-6:]
		}
		for _, m := range msgs {
			out.Thread = append(out.Thread, DraftMessage{From: m.From, At: m.At, Sent: m.Sent, Text: shorten(m.BodyText, 2000)})
		}
		for _, id := range t.PersonIDs {
			personIDs[id] = true
		}
		if companyID == "" {
			companyID = t.CompanyID
		}
		if in.DealID == "" {
			in.DealID = t.DealID
		}
	}
	if in.DealID != "" {
		x, err := s.deal(d, in.DealID)
		if err != nil {
			return out, err
		}
		out.Deal = &x
		for _, id := range x.PersonIDs {
			personIDs[id] = true
		}
		if companyID == "" {
			companyID = x.CompanyID
		}
	}
	if in.PersonID != "" {
		p, err := s.person(d, in.PersonID)
		if err != nil {
			return out, err
		}
		personIDs[p.ID] = true
		if companyID == "" {
			companyID = p.CompanyID
		}
	}
	if companyID != "" {
		c, ok := findCompany(d, companyID)
		if !ok {
			return out, NotFound("company", companyID)
		}
		out.Company = &c
		if in.PersonID == "" && in.DealID == "" && in.ThreadID == "" {
			for _, p := range d.People {
				if p.CompanyID == companyID && p.Excluded == nil {
					personIDs[p.ID] = true
				}
			}
		}
	}
	if len(personIDs) == 0 && companyID == "" {
		return out, invalid("Choose a person, a company, a deal or a conversation.")
	}
	names := map[string]string{}
	for _, c := range d.Companies {
		names[c.ID] = c.Name
	}
	for _, p := range d.People {
		if personIDs[p.ID] {
			out.People = append(out.People, DraftPerson{ID: p.ID, Name: p.Name, Title: p.Title, Email: p.Email, Company: names[p.CompanyID]})
		}
	}
	for i := len(d.Touches) - 1; i >= 0 && len(out.Touches) < 10; i-- {
		t := d.Touches[i]
		if personIDs[t.PersonID] || (companyID != "" && t.CompanyID == companyID) {
			out.Touches = append(out.Touches, t)
		}
	}
	for i := len(d.Signals) - 1; i >= 0 && len(out.Signals) < 5; i-- {
		if x := d.Signals[i]; companyID != "" && x.CompanyID == companyID {
			out.Signals = append(out.Signals, x)
		}
	}
	for _, mb := range s.CRMMailboxes(login) {
		if mb.Mine && mb.CanSend {
			out.Mailboxes = append(out.Mailboxes, mb)
		}
	}
	if out.Mailboxes == nil {
		out.Mailboxes = []MailboxView{}
	}
	for _, t := range d.Templates {
		out.Templates = append(out.Templates, TemplateBrief{ID: t.ID, Subject: t.Subject, Body: shorten(t.Body, 1500)})
	}
	out.Guidance = []string{
		"Write as the user, in the first person, in the language of the thread (or of the person's country when there is none).",
		"Plain, short and specific: why now (a signal, the thread, the deal's next step), one question or one ask.",
		"No marketing words, no attachments promised that are not attached, no made-up facts: use only what is above.",
		"Show the draft to the user; send it with crm_mail_send only after they confirm (confirmed: true), from one of their mailboxes.",
	}
	return out, nil
}
