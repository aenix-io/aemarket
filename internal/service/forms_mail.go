package service

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The mail a form sends to the person who filled it in: the download of a
// lead magnet, the receipt of a talk proposal, the confirmation of a
// workshop with its date and place (sales.FormMailOf). Processing a
// submission marks its mail pending in the same commit, and the reminders
// loop, woken at once, sends it: through the transactional relay from the
// first sender identity when the server has both, else from the service
// mailbox. A held or spam submission sends nothing; a held one's mail goes
// when someone releases it.
//
// Each mail is recorded as being sent before it is handed over and as sent
// or failed after, on the submission, so a restart sends none twice. A
// temporary failure is tried again, a few times and less and less often.

// formMailDelays are the waits after each temporary failure; after the last
// one the mail is given up, and an admin can send it again (SendReceipts).
var formMailDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// maxFormMails bounds one round, so the reminders are never held up long.
const maxFormMails = 50

// mailFailure is why a form mail did not go; Temporary when trying again may
// help.
type mailFailure struct {
	err       error
	temporary bool
}

// FormMailTick sends the form mails that are due. It returns how many went
// and how many failed.
func (s *Service) FormMailTick(ctx context.Context) (sent, failed int, err error) {
	s.crm.formMailMu.Lock()
	defer s.crm.formMailMu.Unlock()
	d := s.store.Data()
	now := s.Now()
	for _, x := range d.CRM.Submissions {
		if !x.MailPending || !isTalk(x) || sent+failed >= maxFormMails || ctx.Err() != nil {
			continue
		}
		if at, err := time.Parse(time.RFC3339, x.MailNextAt); err == nil && at.After(now) {
			continue
		}
		f, _ := formByRef(d, x.FormID)
		if x.MailSendingAt != "" {
			// The mutex is held, so nobody is sending it now.
			failed++
			if err := s.recordFormMail(f, x.ID, &mailFailure{err: errors.New(mailInterrupted)}); err != nil {
				return sent, failed, err
			}
			continue
		}
		fail, err := s.sendFormMail(ctx, d, f, x)
		if err != nil {
			return sent, failed, err
		}
		if fail == nil {
			sent++
			continue
		}
		failed++
		if fail.temporary {
			break // the others would most likely meet the same failure
		}
	}
	return sent, failed, nil
}

func (s *Service) formMailTickQuietly(ctx context.Context) {
	if _, _, err := s.FormMailTick(ctx); err != nil {
		slog.Warn("forms: the mails to the senders were not all recorded; will retry", "err", err)
	}
}

// sendFormMail sends one submission's mail and records what came of it; err
// is a failed write.
func (s *Service) sendFormMail(ctx context.Context, d model.Dataset, f model.Form, x model.Submission) (*mailFailure, error) {
	name, email := submissionSender(d, f, x)
	token, link := "", ""
	if model.UsesEditLink(f) && model.FormEditable(f, s.Now()) && s.PublicURL != "" {
		// A link of the mail's own: the token shown after sending is not
		// kept, only its hash.
		token = newToken()
		link = strings.TrimRight(s.PublicURL, "/") + "/f/" + f.Slug + "/edit/" + token
	}
	m, ok := model.FormMailOf(f, x.Answers, name, link)
	send, fail := s.formMailer(d, f, name, email)
	if !ok {
		fail = &mailFailure{err: errors.New("the form sends no mail any more")}
	}
	if fail != nil {
		return fail, s.recordFormMail(f, x.ID, fail)
	}
	mine := false
	err := s.editSubmission("form "+f.Slug+": mailing the sender", x.ID, func(cur *model.Submission) bool {
		if mine = cur.MailPending && cur.MailedAt == "" && isTalk(*cur); !mine {
			return false // marked as spam in the meantime
		}
		cur.MailSendingAt = s.Now().UTC().Format(time.RFC3339)
		if token != "" {
			cur.MailEditKey = model.EditKey(token)
		}
		return true
	})
	if err != nil || !mine {
		return nil, err
	}
	sctx, cancel := context.WithTimeout(ctx, mailTimeout)
	fail = send(sctx, m)
	cancel()
	return fail, s.recordFormMail(f, x.ID, fail)
}

// submissionSender is the name and address of who sent a submission: the
// address they gave, which the person on record may not have (one found by
// name keeps their own), else the record's.
func submissionSender(d model.Dataset, f model.Form, x model.Submission) (name, email string) {
	for _, p := range d.People {
		if p.ID == x.PersonID {
			name, email = p.Name, p.Email
		}
	}
	for _, ff := range f.Fields {
		if a, ok := x.Answers[ff.Key].(string); ok && ff.MapsTo == "person.email" && a != "" {
			email = a
		}
	}
	if name == email {
		name = ""
	}
	return name, email
}

// formMailer is how a form's mail to an address goes: through the relay
// from the first sender identity, else from the service mailbox; or why it
// cannot. An address suppressed for a reason other than an unsubscribe (a
// hard bounce, a complaint, an erasure) gets none.
func (s *Service) formMailer(d model.Dataset, f model.Form, name, email string) (func(context.Context, model.MailText) *mailFailure, *mailFailure) {
	email, ok := model.NormalizeEmail(email)
	if !ok {
		return nil, &mailFailure{err: errors.New("the submission has no email address to mail")}
	}
	for _, x := range d.CRM.Suppressions {
		if x.Active() && x.Reason != model.SuppressUnsubscribed && x.Matches(email) {
			return nil, &mailFailure{err: errors.New("the address is suppressed (" + string(x.Reason) + ")")}
		}
	}
	if s.Campaigns.Mailer != nil && len(d.CRM.Senders) > 0 {
		return func(ctx context.Context, m model.MailText) *mailFailure {
			return asMailFailure(s.relayFormMail(ctx, d, f, m, name, email))
		}, nil
	}
	box, token, why, retry := s.serviceBox(d)
	if box == nil {
		if s.Campaigns.Mailer != nil {
			why = "no sender identity to mail from, and " + why
		}
		return nil, &mailFailure{err: errors.New(why), temporary: retry}
	}
	return func(ctx context.Context, m model.MailText) *mailFailure {
		_, err := box.Send(ctx, connectors.Message{FromName: f.Title, To: email, Subject: m.Subject, Body: m.Body, Headers: replyHeaders(f)})
		fail := asMailFailure(err)
		if fail != nil {
			fail.err = errors.New(connectors.Redact(err.Error(), token))
		}
		return fail
	}, nil
}

// replyHeaders send the answers to a form's mail to its reply address.
func replyHeaders(f model.Form) map[string]string {
	if f.ReplyTo == "" {
		return nil
	}
	return map[string]string{"Reply-To": f.ReplyTo}
}

// asMailFailure tells a refusal that trying again will not change (a
// relay's 5xx, a provider's 4xx about the message) from the rest.
func asMailFailure(err error) *mailFailure {
	if err == nil {
		return nil
	}
	var ce *connectors.Error
	if errors.As(err, &ce) {
		switch ce.Status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity:
			return &mailFailure{err: err}
		}
	}
	return &mailFailure{err: err, temporary: !mailsend.Permanent(err)}
}

// relayFormMail sends one form mail through the transactional relay.
func (s *Service) relayFormMail(ctx context.Context, d model.Dataset, f model.Form, m model.MailText, name, email string) error {
	snd := d.CRM.Senders[0]
	co := s.companyName(d)
	addr := strings.TrimSpace(snd.PostalAddress)
	text := m.Body
	if co != "" || addr != "" {
		text += "\n\n--\n" + strings.TrimSpace(co+"\n"+addr) + "\n"
	}
	replyTo := snd.ReplyTo
	if f.ReplyTo != "" {
		replyTo = f.ReplyTo
	}
	msg := mailsend.Message{From: mail.Address{Name: snd.FromName, Address: snd.FromEmail}, To: mail.Address{Name: name, Address: email},
		ReplyTo: replyTo, Subject: m.Subject, HTML: formMailHTML(m.Body, co, addr), Text: text,
		MessageIDDomain: campaignSettings(d).SendingDomain, Date: s.Now(), Headers: map[string]string{"X-Form-Mail": f.Slug},
		Transactional: true}
	res := s.Campaigns.Mailer.SendBatch(ctx, []mailsend.Message{msg})
	if len(res) > 0 && res[0].Err != nil {
		return res[0].Err
	}
	return nil
}

var mailLinkRe = regexp.MustCompile(`https?://[^\s<>"]+`)

// formMailHTML is the HTML part of a form mail: the text in paragraphs,
// its addresses as links, and the company in the footer.
func formMailHTML(body, co, addr string) string {
	var b strings.Builder
	for _, para := range strings.Split(strings.TrimSpace(body), "\n\n") {
		lines := strings.Split(para, "\n")
		for i, l := range lines {
			lines[i] = linkify(l)
		}
		b.WriteString("<p>" + strings.Join(lines, "<br>") + "</p>")
	}
	if co != "" || addr != "" {
		b.WriteString(`<p style="color:#6b7280">` + html.EscapeString(co))
		if addr != "" {
			b.WriteString("<br>" + strings.ReplaceAll(html.EscapeString(addr), "\n", "<br>"))
		}
		b.WriteString("</p>")
	}
	return b.String()
}

// linkify escapes a line and turns its web addresses into links.
func linkify(line string) string {
	var b strings.Builder
	last := 0
	for _, ix := range mailLinkRe.FindAllStringIndex(line, -1) {
		b.WriteString(html.EscapeString(line[last:ix[0]]))
		u := strings.TrimRight(line[ix[0]:ix[1]], ".,;:)")
		b.WriteString(`<a href="` + html.EscapeString(u) + `">` + html.EscapeString(u) + `</a>`)
		last = ix[0] + len(u)
	}
	b.WriteString(html.EscapeString(line[last:]))
	return b.String()
}

// editSubmission changes one submission as it is when the write happens;
// fn answers false to leave it.
func (s *Service) editSubmission(what, id string, fn func(*model.Submission) bool) error {
	return s.store.UpdateTx(model.FormBy, what, func(tx *store.Tx) (store.Change, error) {
		x, err := s.submission(*tx.Data, id)
		if err != nil || !fn(&x) {
			return store.Change{}, nil //nolint:nilerr // deleted in the meantime: nothing to change
		}
		return store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}, nil
	})
}

// recordFormMail notes on the submission what came of its mail; a temporary
// failure sets the time of the next try, while there is one.
func (s *Service) recordFormMail(f model.Form, id string, fail *mailFailure) error {
	what := "form " + f.Slug + ": mailed the sender"
	if fail != nil {
		what = "form " + f.Slug + ": the mail to the sender failed"
		slog.Warn("forms: the mail to the sender was not sent", "form", f.Slug, "submission", id, "err", fail.err)
	}
	return s.editSubmission(what, id, func(x *model.Submission) bool {
		x.MailPending, x.MailSendingAt, x.MailNextAt = false, "", ""
		if fail == nil {
			x.MailedAt, x.MailError, x.MailAttempts = s.Now().UTC().Format(time.RFC3339), "", 0
			return true
		}
		x.MailError = fail.err.Error()
		if fail.temporary && x.MailAttempts < len(formMailDelays) {
			x.MailPending, x.MailNextAt = true, s.Now().Add(formMailDelays[x.MailAttempts]).UTC().Format(time.RFC3339)
			x.MailAttempts++
		}
		return true
	})
}

// ---- receipts on request ----

// ReceiptView is the mail a submission that has had none would get.
type ReceiptView struct {
	SubmissionID string `json:"submission_id"`
	Talk         string `json:"talk"`
	// To is empty, and the speaker's answers in the text are named instead
	// of shown, while a review hides the speakers from the caller.
	To             string `json:"to,omitempty"`
	SpeakersHidden bool   `json:"speakers_hidden,omitempty"`
	Subject        string `json:"subject"`
	Body           string `json:"body"`
	// Problem says why the mail cannot go; LastError why it did not before.
	Problem   string `json:"problem,omitempty"`
	LastError string `json:"last_error,omitempty"`
	// AlreadySentAt is when a mail with this subject went to this address, on
	// the talk's deal, according to the CRM's mail: the speaker most likely
	// has the receipt.
	AlreadySentAt string `json:"already_sent_at,omitempty"`
}

// receiptDue reports a submission an admin may send the form's mail to: not
// spam, not held (a test, a duplicate), without one sent or on its way.
func receiptDue(x model.Submission) bool {
	return isTalk(x) && x.MailedAt == "" && !x.MailPending
}

// Receipts previews the form's mail for the submissions that have had none:
// those brought in from deals, those whose mail failed. ids limits it to
// some of them.
func (s *Service) Receipts(v Visitor, ref string, ids []string) ([]ReceiptView, error) {
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	if !ok {
		return nil, NotFound("form", ref)
	}
	if !model.SendsMail(f) {
		return nil, noFormMail(f)
	}
	hidden := speakersHidden(f, v)
	link := ""
	if model.UsesEditLink(f) && model.FormEditable(f, s.Now()) && s.PublicURL != "" {
		link = "(the private edit link)"
	}
	sc := s.scope(d, v)
	out := []ReceiptView{}
	for _, x := range d.CRM.Submissions {
		if x.FormID != f.ID || !receiptDue(x) || (len(ids) > 0 && !slices.Contains(ids, x.ID)) || sc.hiddenFor(f, x) {
			continue
		}
		name, email := submissionSender(d, f, x)
		r := ReceiptView{SubmissionID: x.ID, Talk: model.TalkTitle(f, x.Answers), To: email, SpeakersHidden: hidden, LastError: x.MailError}
		if _, fail := s.formMailer(d, f, name, email); fail != nil {
			r.Problem = fail.err.Error()
		}
		answers := x.Answers
		if hidden {
			answers = blindAnswers(f, x)
			for _, ff := range f.Fields {
				if _, shown := answers[ff.Key]; !shown && x.Answers[ff.Key] != nil {
					answers[ff.Key] = "(" + ff.Label + ")"
				}
			}
			name, r.To, r.LastError = "(name)", "", ""
			if x.MailError != "" {
				r.LastError = "the last try failed"
			}
			r.Talk = model.TalkTitle(f, blindAnswers(f, x))
		}
		m, _ := model.FormMailOf(f, answers, name, link)
		r.Subject, r.Body, r.AlreadySentAt = m.Subject, m.Body, receiptInMail(d, f, x)
		out = append(out, r)
	}
	return out, nil
}

func noFormMail(f model.Form) error {
	return errf(http.StatusConflict, "noConfirmationMail", "The form “%s” sends no mail. Write one in its Settings under Mail to the sender.", f.Title)
}

// ReceiptResult says how many mails SendReceipts put on their way.
type ReceiptResult struct {
	Queued int `json:"queued"`
	// Skipped counts the submissions that have had the mail, wait for it, or
	// are spam or held.
	Skipped int `json:"skipped"`
}

// SendReceipts sends the form's mail to chosen submissions that have had
// none. The mails go in the background like any other form mail, each once.
func (s *Service) SendReceipts(actor, ref string, ids []string) (ReceiptResult, error) {
	res := ReceiptResult{}
	d := s.store.Data()
	f, ok := formByRef(d, ref)
	switch {
	case !ok:
		return res, NotFound("form", ref)
	case !model.SendsMail(f):
		return res, noFormMail(f)
	case len(ids) == 0:
		return res, invalid("Choose the submissions the mail goes to.")
	}
	if s.Campaigns.Mailer == nil || len(d.CRM.Senders) == 0 {
		if box, _, why, _ := s.serviceBox(d); box == nil {
			return res, errf(http.StatusConflict, "noServiceMailbox", "%s. Choose one in Settings → Mail.", why)
		}
	}
	err := s.store.UpdateTx(actor, "form "+f.Slug+": send the receipts", func(tx *store.Tx) (store.Change, error) {
		res = ReceiptResult{}
		ch := store.Change{}
		for _, x := range tx.Data.CRM.Submissions {
			if x.FormID != f.ID || !slices.Contains(ids, x.ID) {
				continue
			}
			if !receiptDue(x) {
				res.Skipped++
				continue
			}
			x.MailPending, x.MailAttempts, x.MailNextAt, x.MailSendingAt = true, 0, "", ""
			ch.CRM.Submissions = append(ch.CRM.Submissions, x)
			res.Queued++
		}
		return ch, nil
	})
	if err == nil && res.Queued > 0 {
		s.kickNotifier()
	}
	return res, err
}

// receiptInMail is when the form's mail to a submission's sender appears in
// the CRM's mail: a message to their address, on the submission's deal, with
// the subject the form gives it; the latest, "" without one.
func receiptInMail(d model.Dataset, f model.Form, x model.Submission) string {
	name, email := submissionSender(d, f, x)
	m, ok := model.FormMailOf(f, x.Answers, name, "")
	if !ok || email == "" || x.DealID == "" {
		return ""
	}
	want, at := model.Fold(m.Subject), ""
	for _, t := range d.CRM.Mail {
		if t.DealID != x.DealID {
			continue
		}
		for _, msg := range t.Messages {
			subject := msg.Subject
			if subject == "" {
				subject = t.Subject
			}
			to := slices.ContainsFunc(msg.To, func(a string) bool { return sameAddress(a, email) })
			if to && model.Fold(strings.Join(strings.Fields(subject), " ")) == want && msg.At > at {
				at = msg.At
			}
		}
	}
	return at
}

// sameAddress compares a recipient, "Name <address>" or bare, with an address.
func sameAddress(recipient, email string) bool {
	if a, err := mail.ParseAddress(recipient); err == nil {
		recipient = a.Address
	}
	return strings.EqualFold(strings.TrimSpace(recipient), strings.TrimSpace(email))
}

// ReceiptMarkInput records that submissions had their receipt some other way.
type ReceiptMarkInput struct {
	IDs  []string `json:"ids" jsonschema:"the submissions"`
	Date string   `json:"date,omitempty" jsonschema:"the day it was sent, YYYY-MM-DD; without it the date of the mail found in the CRM, else now"`
	Undo bool     `json:"undo,omitempty" jsonschema:"take the record back: the submissions count as without a receipt again"`
}

// ReceiptMarkResult says how many submissions MarkReceipts changed.
type ReceiptMarkResult struct {
	Marked int `json:"marked"`
	// Skipped counts those that have had the mail, wait for it, are spam or
	// held; with undo, those nobody recorded by hand.
	Skipped int `json:"skipped"`
}

// MarkReceipts records by hand that the senders of chosen submissions have
// had the form's mail, with the date and who says so, and sends nothing.
// Undo takes such a record back; a mail aemarket sent itself stays recorded.
func (s *Service) MarkReceipts(actor, ref string, in ReceiptMarkInput) (ReceiptMarkResult, error) {
	res := ReceiptMarkResult{}
	f, ok := formByRef(s.store.Data(), ref)
	in.Date = strings.TrimSpace(in.Date)
	switch {
	case !ok:
		return res, NotFound("form", ref)
	case !in.Undo && !model.SendsMail(f):
		return res, noFormMail(f)
	case len(in.IDs) == 0:
		return res, invalid("Choose the submissions that have had the mail.")
	case in.Date != "" && !isDay(in.Date):
		return res, invalid("The day the mail was sent is not a date. Write it as YYYY-MM-DD.")
	case in.Date > s.Today():
		return res, invalid("The day the mail was sent is in the future.")
	}
	what := "form " + f.Slug + ": receipts sent by hand"
	if in.Undo {
		what = "form " + f.Slug + ": receipts were not sent by hand"
	}
	err := s.store.UpdateTx(actor, what, func(tx *store.Tx) (store.Change, error) {
		res = ReceiptMarkResult{}
		ch := store.Change{}
		for _, x := range tx.Data.CRM.Submissions {
			if x.FormID != f.ID || !slices.Contains(in.IDs, x.ID) {
				continue
			}
			switch {
			case in.Undo && x.MailMarkedBy != "":
				x.MailedAt, x.MailMarkedBy = "", ""
			case !in.Undo && receiptDue(x):
				x.MailedAt, x.MailMarkedBy = in.Date, actor
				if x.MailedAt == "" {
					x.MailedAt = receiptInMail(*tx.Data, f, x)
				}
				if x.MailedAt == "" {
					x.MailedAt = s.stamp()
				}
			default:
				res.Skipped++
				continue
			}
			ch.CRM.Submissions = append(ch.CRM.Submissions, x)
			res.Marked++
		}
		return ch, nil
	})
	return res, err
}
