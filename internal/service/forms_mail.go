package service

import (
	"context"
	"errors"
	"html"
	"log/slog"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The mail a form sends to the person who filled it in: the download of a
// lead magnet, the confirmation of a workshop with its date and place
// (sales.FormMailOf). It goes through the transactional relay from the
// first sender identity, as the double opt-in confirmation does, after the
// submission's commit, on every path that processes a submission (at once,
// from the queue, on release from the held queue); a held or spam
// submission sends nothing. The result is recorded on the submission
// (MailedAt or MailError) in a commit of its own.

// mailSender mails the processed submission of ch its form's mail, when
// the form has one.
func (s *Service) mailSender(f model.Form, ch store.Change) {
	if len(ch.CRM.Submissions) == 0 {
		return
	}
	sub := ch.CRM.Submissions[0]
	if sub.Status == model.SubmissionSpam || sub.Status == model.SubmissionHeld || sub.AppliedAt == "" {
		return
	}
	name, email := "", ""
	for _, p := range ch.People {
		if p.ID == sub.PersonID {
			name, email = p.Name, p.Email
		}
	}
	if email == "" {
		for _, p := range s.store.Data().People {
			if p.ID == sub.PersonID {
				name, email = p.Name, p.Email
			}
		}
	}
	if name == email {
		name = ""
	}
	m, ok := model.FormMailOf(f, sub.Answers, name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	err := s.sendFormMail(ctx, f, m, name, email)
	cancel()
	s.recordFormMail(f, sub.ID, err)
}

// sendFormMail sends one form mail to the address; an address suppressed
// for a reason other than an unsubscribe (a hard bounce, a complaint, an
// erasure) gets none.
func (s *Service) sendFormMail(ctx context.Context, f model.Form, m model.MailText, name, email string) error {
	email, ok := model.NormalizeEmail(email)
	if !ok {
		return errors.New("the submission has no email address to mail")
	}
	d := s.store.Data()
	for _, x := range d.CRM.Suppressions {
		if x.Active() && x.Reason != model.SuppressUnsubscribed && x.Matches(email) {
			return errors.New("the address is suppressed (" + string(x.Reason) + ")")
		}
	}
	if s.Campaigns.Mailer == nil {
		return errNoRelay
	}
	if len(d.CRM.Senders) == 0 {
		return errors.New("no sender identity to mail from")
	}
	snd := d.CRM.Senders[0]
	co := s.companyName(d)
	addr := strings.TrimSpace(snd.PostalAddress)
	text := m.Body
	if co != "" || addr != "" {
		text += "\n\n--\n" + strings.TrimSpace(co+"\n"+addr) + "\n"
	}
	msg := mailsend.Message{From: mail.Address{Name: snd.FromName, Address: snd.FromEmail}, To: mail.Address{Name: name, Address: email},
		ReplyTo: snd.ReplyTo, Subject: m.Subject, HTML: formMailHTML(m.Body, co, addr), Text: text,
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

// recordFormMail notes on the submission whether its mail went.
func (s *Service) recordFormMail(f model.Form, id string, sendErr error) {
	x, err := s.submission(s.store.Data(), id)
	if err != nil {
		return
	}
	if sendErr != nil {
		x.MailError = sendErr.Error()
		slog.Warn("forms: the mail to the sender was not sent", "form", f.Slug, "submission", id, "err", sendErr)
	} else {
		x.MailedAt, x.MailError = s.Now().UTC().Format(time.RFC3339), ""
	}
	what := "form " + f.Slug + ": mailed the sender"
	if sendErr != nil {
		what = "form " + f.Slug + ": the mail to the sender failed"
	}
	if err := s.store.Apply(model.FormBy, what, store.Change{CRM: store.CRMChange{Submissions: []model.Submission{x}}}); err != nil {
		slog.Warn("forms: recording the sender's mail failed", "form", f.Slug, "submission", id, "err", err)
	}
}
