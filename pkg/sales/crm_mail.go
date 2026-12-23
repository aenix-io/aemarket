package sales

import (
	"net/mail"
	"strings"
)

// Mail inside the CRM (docs/design/crm.md, "Mail inside the CRM"): every
// user's Google Workspace mailbox is synced, and the threads with people on
// record or with tracked companies are kept and linked. This file holds the
// pure rules; internal/service/mail*.go applies them.

// MailboxSync is where the CRM's sync of one mailbox stands. The data
// repository (crm/mailsync.yaml) has it as of the last commit with threads;
// between commits the server keeps it in its state directory. Cursor is the Gmail
// history id read up to; BackfilledAt is when the first 90 days were read.
type MailboxSync struct {
	MailboxID    string `yaml:"mailbox_id" json:"mailbox_id"`
	Cursor       string `yaml:"cursor,omitempty" json:"-"`
	SyncedAt     string `yaml:"synced_at,omitempty" json:"synced_at,omitempty"`
	BackfilledAt string `yaml:"backfilled_at,omitempty" json:"backfilled_at,omitempty"`
	Error        string `yaml:"error,omitempty" json:"error,omitempty"`
	Threads      int    `yaml:"threads,omitempty" json:"threads,omitempty"`
}

// MailAddress is the plain lower-case address of a header value such as
// "Anna Berg <Anna@Acme.com>"; "" when there is none.
func MailAddress(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if a, err := mail.ParseAddress(s); err == nil {
		s = a.Address
	}
	e, ok := NormalizeEmail(s)
	if !ok {
		return ""
	}
	return e
}

// MailAddresses splits an address list header ("a@x.com, B <b@y.com>")
// into plain addresses, dropping what does not parse.
func MailAddresses(header string) []string {
	header = strings.TrimSpace(header)
	if header == "" {
		return nil
	}
	var out []string
	if list, err := mail.ParseAddressList(header); err == nil {
		for _, a := range list {
			if e := MailAddress(a.Address); e != "" {
				out = append(out, e)
			}
		}
		return out
	}
	for _, part := range splitAddressList(header) {
		if e := MailAddress(part); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// splitAddressList splits at the commas outside quotes and angle brackets.
func splitAddressList(s string) []string {
	var parts []string
	quoted, angle, start := false, false, 0
	for i, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == '<' && !quoted:
			angle = true
		case r == '>' && !quoted:
			angle = false
		case r == ',' && !quoted && !angle:
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// MailLinks are the records a mail thread is about.
type MailLinks struct {
	PersonIDs []string `json:"person_ids,omitempty"`
	CompanyID string   `json:"company_id,omitempty"`
	DealID    string   `json:"deal_id,omitempty"`
}

// Empty reports links to nothing: the thread is not kept.
func (l MailLinks) Empty() bool { return len(l.PersonIDs) == 0 && l.CompanyID == "" }

// companyByDomain finds the tracked company whose domain is the address's
// domain or a parent of it (mail.acme.com belongs to acme.com).
func companyByDomain(companies []Company, domain string) (Company, bool) {
	if domain == "" || IsFreeMailDomain(domain) {
		return Company{}, false
	}
	var best Company
	found := false
	for _, c := range companies {
		cd := NormalizeDomain(c.Domain)
		if cd == "" {
			continue
		}
		if domain == cd || strings.HasSuffix(domain, "."+cd) {
			// The longest match wins: eu.acme.com over acme.com.
			if !found || len(cd) > len(NormalizeDomain(best.Domain)) {
				best, found = c, true
			}
		}
	}
	return best, found
}

// MatchMail links the participants of a thread to the records: the people
// whose address, main or other, is on record, and the company of the first of them that
// has one, else the tracked company whose domain an address is at. The
// addresses of the mailbox's own side (own: the mailbox and the colleagues'
// domain, ownDomains) are never matched, so our own people do not link
// every thread to themselves. The deal is the company's single open deal,
// none when it has several or none.
func MatchMail(addresses []string, own map[string]bool, ownDomains []string, d Dataset) MailLinks {
	ours := map[string]bool{}
	for _, dm := range ownDomains {
		if dm = NormalizeDomain(dm); dm != "" {
			ours[dm] = true
		}
	}
	byEmail := map[string]Person{}
	for _, p := range d.People {
		for _, a := range append([]string{p.Email}, p.Emails...) {
			if e, ok := NormalizeEmail(a); ok {
				if _, seen := byEmail[e]; !seen {
					byEmail[e] = p
				}
			}
		}
	}
	var links MailLinks
	seenPerson := map[string]bool{}
	domainCompany := ""
	for _, a := range addresses {
		e := MailAddress(a)
		if e == "" || own[e] || ours[EmailDomain(e)] {
			continue
		}
		if p, ok := byEmail[e]; ok {
			if !seenPerson[p.ID] {
				seenPerson[p.ID] = true
				links.PersonIDs = append(links.PersonIDs, p.ID)
			}
			if links.CompanyID == "" && p.CompanyID != "" {
				links.CompanyID = p.CompanyID
			}
			continue
		}
		if domainCompany == "" {
			if c, ok := companyByDomain(d.Companies, EmailDomain(e)); ok {
				domainCompany = c.ID
			}
		}
	}
	if links.CompanyID == "" {
		links.CompanyID = domainCompany
	}
	if links.CompanyID != "" {
		links.DealID, _ = OpenDealOf(links.CompanyID, d.CRM.Deals)
	}
	return links
}

// OpenDealOf is the company's open deal when it has exactly one.
func OpenDealOf(companyID string, deals []Deal) (string, bool) {
	id, n := "", 0
	for _, x := range deals {
		if x.CompanyID == companyID && x.Status == DealOpen {
			id, n = x.ID, n+1
		}
	}
	if n != 1 {
		return "", false
	}
	return id, true
}

// MergeLinks adds the links found for a new message to a thread's: the
// people are united, a company and a deal already set (the user may have
// picked them) stay.
func MergeLinks(t *MailThread, l MailLinks) {
	for _, id := range l.PersonIDs {
		if !hasString(t.PersonIDs, id) {
			t.PersonIDs = append(t.PersonIDs, id)
		}
	}
	if t.CompanyID == "" {
		t.CompanyID = l.CompanyID
	}
	if t.DealID == "" {
		t.DealID = l.DealID
	}
}

// AddParticipants adds addresses to a thread's participants once each.
func AddParticipants(t *MailThread, addrs ...string) {
	for _, a := range addrs {
		if e := MailAddress(a); e != "" && !hasString(t.Participants, e) {
			t.Participants = append(t.Participants, e)
		}
	}
}

// The Gmail scopes the CRM asks a mailbox for. A mailbox connected for
// the sequences alone granted gmail.send and gmail.readonly, which still
// read and send; the CRM asks it to consent again for the wider ones.
const (
	ScopeGmailModify   = "https://www.googleapis.com/auth/gmail.modify"
	ScopeGmailCompose  = "https://www.googleapis.com/auth/gmail.compose"
	ScopeGmailSend     = "https://www.googleapis.com/auth/gmail.send"
	ScopeGmailReadonly = "https://www.googleapis.com/auth/gmail.readonly"
)

// MailboxCanRead reports a mailbox whose grant reads messages; a mailbox
// without recorded scopes predates the record and was connected with
// gmail.readonly.
func MailboxCanRead(m Mailbox) bool {
	return len(m.Scopes) == 0 || hasString(m.Scopes, ScopeGmailModify) || hasString(m.Scopes, ScopeGmailReadonly)
}

// MailboxCanSend reports a mailbox whose grant sends.
func MailboxCanSend(m Mailbox) bool {
	return len(m.Scopes) == 0 || hasString(m.Scopes, ScopeGmailCompose) || hasString(m.Scopes, ScopeGmailSend) ||
		hasString(m.Scopes, ScopeGmailModify)
}

// MailboxNeedsReconsent reports a mailbox that has not granted the CRM's
// scopes (gmail.modify and gmail.compose): it keeps working for reading
// and sending, and the UI offers to sign in again for the rest.
func MailboxNeedsReconsent(m Mailbox) bool {
	return !hasString(m.Scopes, ScopeGmailModify) || !hasString(m.Scopes, ScopeGmailCompose)
}

// MailboxOwner is who the mailbox belongs to: its owner, else whoever
// connected it.
func MailboxOwner(m Mailbox) string {
	if m.Owner != "" {
		return m.Owner
	}
	return m.ConnectedBy
}
