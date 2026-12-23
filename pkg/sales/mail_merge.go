package sales

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// One conversation, two records: Pipedrive reads the same mailboxes the
// CRM syncs, so a conversation may be on record as an imported thread and
// as a Gmail one. PlanMailMerge makes one of them. The imported messages
// carry no Message-ID, so two messages are the same when the mailbox's
// owner, the sender, the recipients and the subject without its reply marks
// are the same and they are at most mailTwinWindow apart; when only the
// sender differs (a list or a service that rewrites it), their texts must
// be the same as well.
//
// The Gmail thread stays: it has the ids a reply needs and the whole
// bodies. It takes over what the imported one has besides: its messages
// Gmail did not give (the first read goes back 90 days), its files, its
// links, its id and its Pipedrive ids. Old addresses find the thread by
// MergedIDs, and the import finds it by the Pipedrive ids.

// mailTwinWindow is how far apart the two records of a message may be:
// Pipedrive has the time it got the message.
const mailTwinWindow = 2 * time.Minute

// MailMerge is what makes one thread of the records of one conversation.
type MailMerge struct {
	Threads       []MailThread // the Gmail threads, with what they took over
	Files         []File       // the files that changed hands
	DeleteThreads []string
	DeleteFiles   []string // the second records of the same bytes
	// Merged pairs the id of each dropped thread with the kept one's.
	Merged map[string]string
	// Unmatched are the Gmail threads looked at that have, and had, no
	// second record.
	Unmatched []string
	// Messages is how many messages were on record twice, Added how many
	// only the imported threads had.
	Messages int
	Added    int
}

// Empty reports nothing to merge.
func (m MailMerge) Empty() bool { return len(m.DeleteThreads) == 0 }

var replyMark = regexp.MustCompile(`^\s*(?i:re|fwd?|fw|aw|wg|sv|vs|tr|отв|ответ|пересл)\s*(?:\[\d+\])?\s*[:：]\s*`)

// MailSubject is a subject to compare conversations by: without the reply
// and forward marks, in lower case, spaces collapsed.
func MailSubject(s string) string {
	for {
		loc := replyMark.FindStringIndex(s)
		if loc == nil {
			return strings.ToLower(strings.Join(strings.Fields(s), " "))
		}
		s = s[loc[1]:]
	}
}

func plainAddress(s string) string {
	if a := MailAddress(s); a != "" {
		return a
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func recipients(m MailMessage) string {
	var out []string
	for _, list := range [][]string{m.To, m.Cc, m.Bcc} {
		for _, a := range list {
			if a = plainAddress(a); a != "" {
				out = append(out, a)
			}
		}
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), " ")
}

var (
	styleTag = regexp.MustCompile(`(?is)<style.*?</style>`)
	htmlTag  = regexp.MustCompile(`<[^>]*>`)
)

// mailWords are the words of a message's text, or of its HTML.
func mailWords(text, html string) map[string]bool {
	if strings.TrimSpace(text) == "" {
		text = htmlTag.ReplaceAllString(styleTag.ReplaceAllString(html, " "), " ")
	}
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len([]rune(w)) >= 4 {
			out[w] = true
		}
	}
	return out
}

// common is the share of a's words that b has; 0 when a has none.
func common(a, b map[string]bool) float64 {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return float64(n) / float64(max(len(a), 1))
}

// sameText reports two messages with the same text of some length.
func sameText(a, b MailMessage) bool {
	x, y := mailWords(a.BodyText, a.BodyHTML), mailWords(b.BodyText, b.BodyHTML)
	return min(len(x), len(y)) >= 8 && common(x, y) >= 0.9 && common(y, x) >= 0.9
}

func mailTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339, s)
	return t, err == nil
}

// SameMail reports two records of one message in the same owner's mail.
// The threads' subjects stand in for a message without one.
func SameMail(a MailMessage, aSubject string, b MailMessage, bSubject string) bool {
	ta, okA := mailTime(a.At)
	tb, okB := mailTime(b.At)
	if !okA || !okB || ta.Sub(tb).Abs() > mailTwinWindow || recipients(a) != recipients(b) ||
		MailSubject(cmp.Or(a.Subject, aSubject)) != MailSubject(cmp.Or(b.Subject, bSubject)) {
		return false
	}
	return plainAddress(a.From) == plainAddress(b.From) || sameText(a, b)
}

// mailAt is a message in its thread.
type mailAt struct{ thread, msg int }

// mailPair is two records of a message: g in a Gmail thread, p in an
// imported one.
type mailPair struct {
	g, p  mailAt
	apart time.Duration
	like  int // how much of the text is common, in tenths
	same  bool
}

// PlanMailMerge finds the conversations on record twice and plans their
// merge; only limits it to the pairs one of whose threads it names (nil:
// all).
func PlanMailMerge(d Dataset, only map[string]bool) MailMerge {
	mail := d.CRM.Mail
	out := MailMerge{Merged: map[string]string{}}
	pairs := mailPairs(d, only)
	byThread := map[int]map[int]int{} // imported thread → Gmail thread → messages
	twin := map[mailAt]mailAt{}       // imported message → Gmail message
	for _, x := range pairs {
		if byThread[x.p.thread] == nil {
			byThread[x.p.thread] = map[int]int{}
		}
		byThread[x.p.thread][x.g.thread]++
		twin[x.p] = x.g
	}
	// Gmail and Pipedrive may cut a conversation differently. An imported
	// thread goes to the Gmail thread that has most of its messages.
	into := map[int][]int{}
	matched := map[int]bool{}
	for p := range mail {
		best := -1
		for g, n := range byThread[p] {
			matched[g] = true
			if best < 0 || n > byThread[p][best] || (n == byThread[p][best] && (mail[g].At > mail[best].At || (mail[g].At == mail[best].At && mail[g].ID < mail[best].ID))) {
				best = g
			}
		}
		if best >= 0 {
			into[best] = append(into[best], p)
		}
	}
	files := newMailFiles(d.CRM.Files)
	kept := map[int]*MailThread{}
	for g := range matched {
		t := mail[g]
		t.Messages = slices.Clone(t.Messages)
		kept[g] = &t
	}
	for g := range mail {
		if gmailThread(mail[g]) && mail[g].PipedriveID == 0 && (only == nil || only[mail[g].ID]) && !matched[g] {
			out.Unmatched = append(out.Unmatched, mail[g].ID)
		}
		ps := into[g]
		slices.SortStableFunc(ps, func(a, b int) int { return byThread[b][g] - byThread[a][g] })
		for _, p := range ps {
			out.Added += takeOver(kept, twin, mail, g, p, files)
			out.DeleteThreads = append(out.DeleteThreads, mail[p].ID)
			out.Merged[mail[p].ID] = mail[g].ID
		}
	}
	for g := range mail {
		if kept[g] != nil {
			out.Threads = append(out.Threads, *kept[g])
		}
	}
	files.settle(out.Merged, mail, twin, kept)
	out.Files, out.DeleteFiles = files.changed()
	out.Messages = len(pairs)
	return out
}

func gmailThread(t MailThread) bool { return t.GmailThreadID != "" }

// mailPairs pairs the messages of the Gmail threads with those of the
// imported ones, each once, the most alike first.
func mailPairs(d Dataset, only map[string]bool) []mailPair {
	mail := d.CRM.Mail
	key := func(t MailThread, m MailMessage) string {
		return ThreadOwner(t, d.Mailboxes) + "\n" + MailSubject(cmp.Or(m.Subject, t.Subject)) + "\n" + recipients(m)
	}
	imported := map[string][]mailAt{}
	for i, t := range mail {
		if gmailThread(t) || t.PipedriveID == 0 || ThreadOwner(t, d.Mailboxes) == "" {
			continue
		}
		for j, m := range t.Messages {
			k := key(t, m)
			imported[k] = append(imported[k], mailAt{i, j})
		}
	}
	var pairs []mailPair
	for i, t := range mail {
		if !gmailThread(t) {
			continue
		}
		for j, m := range t.Messages {
			at, ok := mailTime(m.At)
			if m.PipedriveID != 0 || !ok {
				continue // it has its imported record, or came with one
			}
			for _, p := range imported[key(t, m)] {
				pt := mail[p.thread]
				if only != nil && !only[t.ID] && !only[pt.ID] {
					continue
				}
				pm := pt.Messages[p.msg]
				if !SameMail(m, t.Subject, pm, pt.Subject) {
					continue
				}
				pa, _ := mailTime(pm.At)
				pairs = append(pairs, mailPair{g: mailAt{i, j}, p: p, apart: at.Sub(pa).Abs(), same: plainAddress(m.From) == plainAddress(pm.From),
					like: int(10 * common(mailWords(m.BodyText, m.BodyHTML), mailWords(pm.BodyText, pm.BodyHTML)))})
			}
		}
	}
	slices.SortStableFunc(pairs, func(a, b mailPair) int {
		if a.same != b.same {
			if a.same {
				return -1
			}
			return 1
		}
		return cmp.Or(b.like-a.like, cmp.Compare(a.apart, b.apart))
	})
	usedG, usedP := map[mailAt]bool{}, map[mailAt]bool{}
	return slices.DeleteFunc(pairs, func(x mailPair) bool {
		if usedG[x.g] || usedP[x.p] {
			return true
		}
		usedG[x.g], usedP[x.p] = true, true
		return false
	})
}

// takeOver gives the Gmail thread g what the imported thread p has besides,
// and answers how many messages it added.
func takeOver(kept map[int]*MailThread, twin map[mailAt]mailAt, mail []MailThread, g, p int, files *mailFiles) int {
	t, from := kept[g], mail[p]
	first := t.PipedriveID == 0
	added := 0
	for j, m := range from.Messages {
		at, ok := twin[mailAt{p, j}]
		if !ok {
			t.Messages = append(t.Messages, m)
			added++
			continue
		}
		x := &kept[at.thread].Messages[at.msg]
		x.PipedriveID = m.PipedriveID
		if strings.TrimSpace(x.BodyHTML) == "" && m.BodyHTML != "" && common(mailWords("", m.BodyHTML), mailWords(x.BodyText, "")) < 0.5 {
			x.BodyHTML = m.BodyHTML // the text part of the mail said something else
		}
	}
	for j, m := range from.Messages {
		if at, ok := twin[mailAt{p, j}]; ok {
			files.join(&kept[at.thread].Messages[at.msg], m, mail[at.thread].ID, from.ID)
		}
	}
	slices.SortStableFunc(t.Messages, func(a, b MailMessage) int { return strings.Compare(a.At, b.At) })
	t.At = max(t.At, from.At)
	for _, a := range from.Participants {
		AddParticipants(t, a)
	}
	// Pipedrive's deal is one somebody chose; the sync's is a guess, unless
	// it was picked here.
	links := MailLinks{PersonIDs: from.PersonIDs, CompanyID: from.CompanyID, DealID: from.DealID}
	if first && from.DealID != "" && !t.DealPicked {
		t.DealID, t.CompanyID = from.DealID, cmp.Or(from.CompanyID, t.CompanyID)
	} else if first && from.CompanyID != "" && t.DealID == "" {
		t.CompanyID = from.CompanyID
	}
	t.DealPicked = t.DealPicked || (first && from.DealPicked)
	t.PersonIDs = slices.Clone(t.PersonIDs)
	if t.DealPicked {
		links.DealID = "" // no deal may be the choice
	}
	MergeLinks(t, links)
	// Never more visible than the more private of the two.
	t.Shared = t.Shared && from.Shared
	ids := append([]int{from.PipedriveID}, from.PipedriveIDs...)
	if first {
		t.PipedriveID, ids = ids[0], ids[1:]
	}
	t.PipedriveIDs = append(slices.Clone(t.PipedriveIDs), ids...)
	t.MergedIDs = append(append(slices.Clone(t.MergedIDs), from.ID), from.MergedIDs...)
	for k, v := range from.Extra {
		if _, has := t.Extra[k]; !has {
			extra := map[string]any{k: v}
			for k2, v2 := range t.Extra {
				extra[k2] = v2
			}
			t.Extra = extra
		}
	}
	return added
}

// mailFiles are the files of the threads being merged.
type mailFiles struct {
	list    []File
	byID    map[string]int
	touched map[int]bool
	dropped map[int]bool
}

func newMailFiles(fs []File) *mailFiles {
	x := &mailFiles{list: slices.Clone(fs), byID: map[string]int{}, touched: map[int]bool{}, dropped: map[int]bool{}}
	for i, f := range fs {
		x.byID[f.ID] = i
	}
	return x
}

// join adds to a message the attachments its other record has and it does
// not: neither among its own files nor among its thread's.
func (x *mailFiles) join(to *MailMessage, from MailMessage, toThread, fromThread string) {
	have := map[string]bool{}
	for _, f := range x.list {
		if f.ThreadID == toThread {
			have[f.SHA256] = true
		}
	}
	for _, id := range from.FileIDs {
		i, ok := x.byID[id]
		if !ok || x.list[i].ThreadID != fromThread || x.list[i].Inline || have[x.list[i].SHA256] {
			continue
		}
		have[x.list[i].SHA256] = true
		to.FileIDs = append(slices.Clone(to.FileIDs), id)
	}
}

// settle gives every file of the dropped threads to the kept ones. A second
// record of bytes the kept thread has goes, unless a message shows it; the
// record that stays takes its ids over.
func (x *mailFiles) settle(merged map[string]string, mail []MailThread, twin map[mailAt]mailAt, kept map[int]*MailThread) {
	if len(merged) == 0 {
		return
	}
	shown := map[string]bool{}
	for _, t := range kept {
		for _, m := range t.Messages {
			for _, id := range m.FileIDs {
				shown[id] = true
			}
			for _, part := range strings.Split(m.BodyHTML, "/api/files/")[1:] {
				if n := strings.IndexFunc(part, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '_' }); n >= 0 {
					part = part[:n]
				}
				shown[part] = true
			}
		}
	}
	// A message's twin may be in another Gmail thread than the one its
	// imported thread went to: its files follow the message.
	home := map[string]string{}
	for p, t := range mail {
		if merged[t.ID] == "" {
			continue
		}
		for j, m := range t.Messages {
			if at, ok := twin[mailAt{p, j}]; ok {
				for _, id := range m.FileIDs {
					home[id] = mail[at.thread].ID
				}
			}
		}
	}
	bySHA := map[string]int{}
	for i, f := range x.list {
		if k := f.ThreadID + "\n" + f.SHA256; merged[f.ThreadID] == "" && f.ThreadID != "" {
			if _, ok := bySHA[k]; !ok {
				bySHA[k] = i
			}
		}
	}
	for i := range x.list {
		f := &x.list[i]
		if merged[f.ThreadID] == "" {
			continue
		}
		f.ThreadID = cmp.Or(home[f.ID], merged[f.ThreadID])
		x.touched[i] = true
		j, same := bySHA[f.ThreadID+"\n"+f.SHA256]
		if !same || f.SHA256 == "" {
			bySHA[f.ThreadID+"\n"+f.SHA256] = i
			continue
		}
		if shown[f.ID] {
			continue
		}
		stays := &x.list[j]
		stays.MergedIDs = append(append(slices.Clone(stays.MergedIDs), f.ID), f.MergedIDs...)
		if f.PipedriveID != 0 {
			stays.PipedriveIDs = append(append(slices.Clone(stays.PipedriveIDs), f.PipedriveID), f.PipedriveIDs...)
		}
		x.touched[j], x.dropped[i] = true, true
	}
}

func (x *mailFiles) changed() (files []File, gone []string) {
	for i, f := range x.list {
		switch {
		case x.dropped[i]:
			gone = append(gone, f.ID)
		case x.touched[i]:
			files = append(files, f)
		}
	}
	return files, gone
}
