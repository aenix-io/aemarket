package sales

import (
	"regexp"
	"slices"
	"strings"
)

// Who may read what (docs/design/crm.md, "Privacy"): a mail thread is its
// owner's unless shared, and a reviewer of a call for papers sees the
// talks without the speakers.

// ThreadOwner is the login whose thread it is: its own Owner, else the
// owner of the mailbox it was synced from, else nobody ("").
func ThreadOwner(t MailThread, mailboxes []Mailbox) string {
	if t.Owner != "" {
		return t.Owner
	}
	for _, m := range mailboxes {
		if t.MailboxID != "" && m.ID == t.MailboxID {
			return MailboxOwner(m)
		}
	}
	return ""
}

// ThreadVisible reports whether login reads a thread whose owner is
// owner: a shared thread everyone, a private one its owner and admins. A
// private thread without an owner (imported before owners were kept) is
// the admins' alone. Pure.
func ThreadVisible(t MailThread, owner, login string, admin bool) bool {
	return admin || t.Shared || (owner != "" && owner == login)
}

// RedactThread is what someone who may not read a thread sees of it on a
// timeline: that it exists, whose it is, when, and the records it is on.
// The subject, the participants and the messages are gone. Pure.
func RedactThread(t MailThread, owner string) MailThread {
	return MailThread{ID: t.ID, At: t.At, Owner: owner, DealID: t.DealID, CompanyID: t.CompanyID,
		PersonIDs: slices.Clone(t.PersonIDs), MailboxID: t.MailboxID, Messages: []MailMessage{}, Private: true}
}

// identityKey matches the keys of the questions that tell who a speaker
// is; web/src/crm/formlogic.ts isIdentityField keeps the same list.
var identityKey = regexp.MustCompile(`(name|email|linkedin|company|bio|twitter|github|phone|previous|speaker|co_speaker)`)

// IdentityField reports a question that tells who the speaker is (name,
// email, company, links, phone, the co-speakers): blind review hides it.
// The key and the CRM field it maps to are both looked at. Pure.
func IdentityField(f FormField) bool {
	if strings.HasPrefix(f.MapsTo, "person.") || strings.HasPrefix(f.MapsTo, "company.") {
		return true
	}
	if f.Type == FieldEmail || f.Type == FieldPhone || f.Type == FieldSpeakers {
		return true
	}
	return identityKey.MatchString(strings.ToLower(f.Key + " " + f.MapsTo))
}

// BlindSubmission is a submission as a reviewer sees it: the answers
// without the questions that identify the speaker (and without answers to
// questions the form no longer has, which nobody can classify), and none
// of the records, addresses and traces that lead to them. Pure.
func BlindSubmission(f Form, x Submission) Submission {
	out := Submission{ID: x.ID, FormID: x.FormID, At: x.At, Status: x.Status, Reviews: slices.Clone(x.Reviews), Answers: map[string]any{}}
	for _, ff := range f.Fields {
		if v, ok := x.Answers[ff.Key]; ok && !IdentityField(ff) {
			out.Answers[ff.Key] = v
		}
	}
	return out
}

// ReviewedBy reports whether login is among a form's reviewers.
func (f Form) ReviewedBy(login string) bool {
	return f.Review && login != "" && slices.Contains(f.Reviewers, login)
}
