package service

import (
	"sort"
	"strings"
	"unicode"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The Mail screen's thread list (docs/design/crm-ux.md, section 7.3): the
// synced and imported threads without their bodies, newest first, with the
// names of the records each is linked to.

// MailThreadFilter selects threads for the Mail screen.
type MailThreadFilter struct {
	// Query is a substring of the subject, the participants or the
	// latest message's text.
	Query string `json:"q,omitempty"`
	// DealID, CompanyID and PersonID keep the threads linked to a record.
	DealID    string `json:"deal_id,omitempty"`
	CompanyID string `json:"company_id,omitempty"`
	PersonID  string `json:"person_id,omitempty"`
	// MailboxID keeps one mailbox's threads; Mine the caller's mailboxes'.
	MailboxID string `json:"mailbox_id,omitempty"`
	Mine      bool   `json:"mine,omitempty"`
	// Link is "unlinked" (no deal), "linked" (a deal) or empty (both).
	Link   string `json:"link,omitempty"`
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

// MailThreadBrief is one thread in the list.
type MailThreadBrief struct {
	ID           string   `json:"id"`
	Subject      string   `json:"subject"`
	Participants []string `json:"participants"`
	At           string   `json:"at"`
	Messages     int      `json:"messages"`
	// From and Excerpt are the latest message's sender and first words;
	// Sent is true when we wrote it.
	From        string   `json:"from,omitempty"`
	Excerpt     string   `json:"excerpt,omitempty"`
	Sent        bool     `json:"sent,omitempty"`
	Attachments int      `json:"attachments"`
	DealID      string   `json:"deal_id,omitempty"`
	Deal        string   `json:"deal,omitempty"`
	CompanyID   string   `json:"company_id,omitempty"`
	Company     string   `json:"company,omitempty"`
	PersonIDs   []string `json:"person_ids"`
	People      []string `json:"people"`
	MailboxID   string   `json:"mailbox_id,omitempty"`
	// Owner is whose thread it is; Shared whether the team reads it.
	Owner  string `json:"owner,omitempty"`
	Shared bool   `json:"shared"`
}

// MailThreadPage is a page of the thread list and the count of all matches.
type MailThreadPage struct {
	Total   int               `json:"total"`
	Threads []MailThreadBrief `json:"threads"`
}

// excerptLen is how many characters of the latest message a brief carries.
const excerptLen = 160

// MailThreads lists the threads a filter selects, newest first, of those
// the visitor may read: their own, the shared ones, every one for an
// admin. Someone else's private thread is not listed at all.
func (s *Service) MailThreads(v Visitor, q MailThreadFilter) (MailThreadPage, error) {
	login := v.Login
	switch q.Link {
	case "", "linked", "unlinked":
	default:
		return MailThreadPage{}, invalid("Show either linked or unlinked conversations.")
	}
	d := s.store.Data()
	mine := map[string]bool{}
	for _, m := range d.Mailboxes {
		if model.MailboxOwner(m) == login {
			mine[m.ID] = true
		}
	}
	people := map[string]string{}
	for _, p := range d.People {
		people[p.ID] = p.Name
	}
	companies := map[string]string{}
	for _, c := range d.Companies {
		companies[c.ID] = c.Name
	}
	deals := map[string]string{}
	for _, x := range d.CRM.Deals {
		deals[x.ID] = x.Title
	}
	needle := model.Fold(strings.TrimSpace(q.Query))
	var hits []model.MailThread
	for _, t := range d.CRM.Mail {
		switch {
		case q.DealID != "" && t.DealID != q.DealID:
			continue
		case q.CompanyID != "" && t.CompanyID != q.CompanyID:
			continue
		case q.PersonID != "" && !hasString(t.PersonIDs, q.PersonID):
			continue
		case q.MailboxID != "" && t.MailboxID != q.MailboxID:
			continue
		case q.Mine && !mine[t.MailboxID]:
			continue
		case q.Link == "unlinked" && t.DealID != "":
			continue
		case q.Link == "linked" && t.DealID == "":
			continue
		}
		if !model.ThreadVisible(t, model.ThreadOwner(t, d.Mailboxes), login, v.CanAdmin) {
			continue
		}
		if needle != "" && !threadMatches(t, needle) {
			continue
		}
		hits = append(hits, t)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		return hits[i].At > hits[j].At || (hits[i].At == hits[j].At && hits[i].ID > hits[j].ID)
	})
	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := max(q.Offset, 0)
	page := MailThreadPage{Total: len(hits), Threads: []MailThreadBrief{}}
	for i := offset; i < len(hits) && len(page.Threads) < limit; i++ {
		b := threadBrief(hits[i], people, companies, deals)
		b.Owner, b.Shared = model.ThreadOwner(hits[i], d.Mailboxes), hits[i].Shared
		page.Threads = append(page.Threads, b)
	}
	return page, nil
}

func hasString(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func threadMatches(t model.MailThread, needle string) bool {
	if strings.Contains(model.Fold(t.Subject), needle) {
		return true
	}
	for _, p := range t.Participants {
		if strings.Contains(model.Fold(p), needle) {
			return true
		}
	}
	if n := len(t.Messages); n > 0 {
		return strings.Contains(model.Fold(t.Messages[n-1].BodyText), needle)
	}
	return false
}

func threadBrief(t model.MailThread, people, companies, deals map[string]string) MailThreadBrief {
	b := MailThreadBrief{ID: t.ID, Subject: t.Subject, Participants: t.Participants, At: t.At, Messages: len(t.Messages),
		DealID: t.DealID, Deal: deals[t.DealID], CompanyID: t.CompanyID, Company: companies[t.CompanyID],
		PersonIDs: t.PersonIDs, People: []string{}, MailboxID: t.MailboxID}
	if b.Participants == nil {
		b.Participants = []string{}
	}
	if b.PersonIDs == nil {
		b.PersonIDs = []string{}
	}
	for _, id := range t.PersonIDs {
		if n := people[id]; n != "" {
			b.People = append(b.People, n)
		}
	}
	for _, m := range t.Messages {
		b.Attachments += len(m.FileIDs)
	}
	if n := len(t.Messages); n > 0 {
		last := t.Messages[n-1]
		b.From, b.Sent = last.From, last.Sent
		b.Excerpt = excerpt(last.BodyText, excerptLen)
	}
	return b
}

// excerpt is the text's first n characters on one line, cut at a word.
// The invisible characters newsletters pad their preview text with (zero
// widths, joiners, soft hyphens) are dropped first.
func excerpt(text string, n int) string {
	text = strings.Map(func(r rune) rune {
		if r == '\u034f' || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
	s := strings.Join(strings.Fields(text), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return cut + "…"
}

// MailThreadView is a thread with the metadata of its attachments, so the
// reading pane can name them.
type MailThreadView struct {
	model.MailThread
	Files []model.File `json:"files"`
	// Deal, Company and People name the records the thread is linked to,
	// so the reading pane shows names, not ids.
	Deal    string   `json:"deal,omitempty"`
	Company string   `json:"company,omitempty"`
	People  []string `json:"people"`
}

// MailThreadWithFiles is one thread the visitor may read and the files
// synced or imported with it.
func (s *Service) MailThreadWithFiles(who Visitor, id string) (MailThreadView, error) {
	t, err := s.ReadableThread(who, id)
	if err != nil {
		return MailThreadView{}, err
	}
	d := s.store.Data()
	t.Owner = model.ThreadOwner(t, d.Mailboxes)
	v := MailThreadView{MailThread: t, Files: []model.File{}, People: []string{}}
	for _, x := range d.CRM.Deals {
		if t.DealID != "" && x.ID == t.DealID {
			v.Deal = x.Title
		}
	}
	for _, c := range d.Companies {
		if t.CompanyID != "" && c.ID == t.CompanyID {
			v.Company = c.Name
		}
	}
	names := map[string]string{}
	for _, p := range d.People {
		names[p.ID] = p.Name
	}
	// People keeps the order of PersonIDs; an unknown id gets an empty name.
	for _, id := range t.PersonIDs {
		v.People = append(v.People, names[id])
	}
	ids := map[string]bool{}
	for _, m := range t.Messages {
		for _, fid := range m.FileIDs {
			ids[fid] = true
		}
	}
	for _, f := range d.CRM.Files {
		if f.ThreadID == t.ID || ids[f.ID] {
			v.Files = append(v.Files, f)
		}
	}
	return v, nil
}
