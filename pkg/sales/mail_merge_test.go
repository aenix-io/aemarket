package sales

import (
	"slices"
	"strings"
	"testing"
)

const longText = "We would like to discuss the proposal for the storage platform together with your colleagues during next Tuesday"

func gm(id, from, to, at, subject, text string) MailMessage {
	return MailMessage{GmailID: id, MessageID: "<" + id + "@x>", From: from, To: []string{to}, At: at, Subject: subject, BodyText: text}
}

func pd(id int, from, to, at, subject, text string) MailMessage {
	return MailMessage{PipedriveID: id, From: from, To: []string{to}, At: at, Subject: subject, BodyText: text}
}

func twins() Dataset {
	var d Dataset
	d.Mailboxes = []Mailbox{{ID: "mb1", Email: "tim@aenix.io", Owner: "tim"}}
	d.CRM.Mail = []MailThread{
		{ID: "p1", PipedriveID: 11, Owner: "tim", Shared: true, Subject: "RE: Offer", At: "2026-12-01T10:05:09Z", DealID: "d1", CompanyID: "c1", PersonIDs: []string{"x", "y"},
			Participants: []string{"anna@acme.com", "old@acme.com"}, Messages: []MailMessage{
				pd(1, "Anna <Anna@acme.com>", "tim@aenix.io", "2026-06-01T10:00:00Z", "Offer", "the first one, older than the sync"),
				pd(2, "Anna B. <anna@acme.com>", "Tim <tim@aenix.io>", "2026-12-01T10:00:05Z", "Re: Offer", longText),
				pd(3, "tim@aenix.io", "anna@acme.com", "2026-12-01T10:05:09Z", "RE: Offer", "ok")}},
		{ID: "g1", GmailThreadID: "t1", MailboxID: "mb1", Subject: "Offer", At: "2026-12-01T10:05:00Z", DealID: "guess", CompanyID: "c2", PersonIDs: []string{"x", "z"}, Messages: []MailMessage{
			gm("m1", "Anna <anna@acme.com>", "tim@aenix.io", "2026-12-01T10:00:00Z", "Offer", longText),
			gm("m2", "tim@aenix.io", "Anna <anna@acme.com>", "2026-12-01T10:05:00Z", "Re: Offer", "ok")}},
	}
	d.CRM.Mail[0].Messages[1].FileIDs = []string{"fp1", "fp2"}
	d.CRM.Mail[0].Messages[0].FileIDs = []string{"fp3"}
	d.CRM.Mail[1].Messages[0].FileIDs = []string{"fg1"}
	d.CRM.Files = []File{{ID: "fp1", ThreadID: "p1", SHA256: "aa", PipedriveID: 71}, {ID: "fg1", ThreadID: "g1", SHA256: "aa"}, {ID: "fp2", ThreadID: "p1", SHA256: "bb", PipedriveID: 72},
		{ID: "fp3", ThreadID: "p1", SHA256: "aa", PipedriveID: 73}, {ID: "other", ThreadID: "p9", SHA256: "aa"}}
	return d
}

func TestMailMerge(t *testing.T) {
	d := twins()
	m := PlanMailMerge(d, nil)
	if len(m.Threads) != 1 || !slices.Equal(m.DeleteThreads, []string{"p1"}) || m.Messages != 2 || m.Added != 1 || len(m.Unmatched) != 0 || m.Merged["p1"] != "g1" {
		t.Fatalf("%+v", m)
	}
	g := m.Threads[0]
	if g.ID != "g1" || g.PipedriveID != 11 || !slices.Equal(g.MergedIDs, []string{"p1"}) || g.Shared || g.DealID != "d1" || g.CompanyID != "c1" ||
		!slices.Equal(g.PersonIDs, []string{"x", "z", "y"}) || g.At != "2026-12-01T10:05:09Z" || !slices.Contains(g.Participants, "old@acme.com") {
		t.Fatalf("thread: %+v", g)
	}
	if len(g.Messages) != 3 || g.Messages[0].PipedriveID != 1 || g.Messages[1].GmailID != "m1" || g.Messages[1].PipedriveID != 2 || g.Messages[2].PipedriveID != 3 ||
		!slices.Equal(g.Messages[1].FileIDs, []string{"fg1", "fp2"}) || g.Messages[1].From != "Anna <anna@acme.com>" {
		t.Fatalf("messages: %+v", g.Messages)
	}
	if !slices.Equal(m.DeleteFiles, []string{"fp1"}) || len(m.Files) != 3 {
		t.Fatalf("files: %+v gone %v", m.Files, m.DeleteFiles)
	}
	for _, f := range m.Files {
		if f.ThreadID != "g1" || (f.ID == "fg1" && (!slices.Equal(f.PipedriveIDs, []int{71}) || !slices.Equal(f.MergedIDs, []string{"fp1"}))) {
			t.Fatalf("file: %+v", f)
		}
	}
	// The input is left as it was, and a second plan finds nothing.
	if len(d.CRM.Mail[1].Messages) != 2 || d.CRM.Mail[1].Messages[0].PipedriveID != 0 || d.CRM.Files[0].ThreadID != "p1" {
		t.Fatal("the plan changed the data")
	}
	d.CRM.Mail, d.CRM.Files = []MailThread{g}, m.Files
	if again := PlanMailMerge(d, nil); !again.Empty() || len(again.Unmatched) != 0 {
		t.Fatalf("again: %+v", again)
	}
}

func TestMailMergeSharedAndPicked(t *testing.T) {
	for _, tc := range []struct{ a, b, want bool }{{true, true, true}, {true, false, false}, {false, true, false}, {false, false, false}} {
		d := twins()
		d.CRM.Mail[0].Shared, d.CRM.Mail[1].Shared = tc.a, tc.b
		if got := PlanMailMerge(d, nil).Threads[0].Shared; got != tc.want {
			t.Errorf("%v and %v: shared %v", tc.a, tc.b, got)
		}
	}
	d := twins()
	d.CRM.Mail[1].DealPicked = true
	if g := PlanMailMerge(d, nil).Threads[0]; g.DealID != "guess" || g.CompanyID != "c2" {
		t.Errorf("a deal picked here stays: %+v", g)
	}
	d.CRM.Mail[1].DealID = ""
	if g := PlanMailMerge(d, nil).Threads[0]; g.DealID != "" {
		t.Errorf("no deal may be the choice: %+v", g)
	}
}

func TestMailMergeOnlyNamed(t *testing.T) {
	for id, want := range map[string]bool{"g1": true, "p1": true, "zz": false} {
		if got := !PlanMailMerge(twins(), map[string]bool{id: true}).Empty(); got != want {
			t.Errorf("only %s: %v", id, got)
		}
	}
}

func TestSameMail(t *testing.T) {
	a := gm("m", "Anna <anna@acme.com>", "tim@aenix.io", "2026-12-01T10:00:00Z", "Re: Offer", longText)
	for _, tc := range []struct {
		name string
		edit func(*MailMessage)
		want bool
	}{
		{"the same", func(*MailMessage) {}, true},
		{"two minutes later", func(m *MailMessage) { m.At = "2026-12-01T10:02:00Z" }, true},
		{"a second more", func(m *MailMessage) { m.At = "2026-12-01T10:02:01Z" }, false},
		{"another subject", func(m *MailMessage) { m.Subject = "Offer 2" }, false},
		{"the same mail to someone else", func(m *MailMessage) { m.To = []string{"kvaps@aenix.io"} }, false},
		{"one more recipient", func(m *MailMessage) { m.Cc = []string{"kvaps@aenix.io"} }, false},
		{"the sender rewritten, the text the same", func(m *MailMessage) { m.From = "list@acme.com" }, true},
		{"another sender, another text", func(m *MailMessage) { m.From, m.BodyText = "bob@acme.com", strings.ToUpper("something else entirely") }, false},
		{"another sender, a short text", func(m *MailMessage) { m.From = "bob@acme.com"; m.BodyText = "ok" }, false},
		{"no time", func(m *MailMessage) { m.At = "" }, false},
	} {
		b := pd(1, "anna@acme.com", "TIM@aenix.io", "2026-12-01T10:00:00Z", "offer", longText)
		tc.edit(&b)
		if got := SameMail(a, "", b, ""); got != tc.want {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	// Another owner's copy of the same mail is their own.
	d := twins()
	d.CRM.Mail[0].Owner = "kvaps"
	if m := PlanMailMerge(d, nil); !m.Empty() || !slices.Equal(m.Unmatched, []string{"g1"}) {
		t.Errorf("another owner: %+v", m)
	}
}

func TestMailMergeSplitThreads(t *testing.T) {
	// Pipedrive has one thread where Gmail has two, and the other way round.
	d := twins()
	g := d.CRM.Mail[1]
	g2 := g
	g2.ID, g2.GmailThreadID, g2.Messages, g2.At = "g2", "t2", g.Messages[1:], "2026-12-01T10:05:00Z"
	d.CRM.Mail[1].Messages = g.Messages[:1]
	d.CRM.Mail = append(d.CRM.Mail, g2)
	m := PlanMailMerge(d, nil)
	n := 0
	for _, x := range m.Threads {
		n += len(x.Messages)
	}
	if len(m.Threads) != 2 || len(m.DeleteThreads) != 1 || n != 3 {
		t.Fatalf("one into two: %+v", m)
	}
	d = twins()
	p := d.CRM.Mail[0]
	p2 := p
	p2.ID, p2.PipedriveID, p2.Messages = "p2", 12, p.Messages[2:]
	d.CRM.Mail[0].Messages = p.Messages[:2]
	d.CRM.Mail = append(d.CRM.Mail, p2)
	m = PlanMailMerge(d, nil)
	if len(m.Threads) != 1 || len(m.DeleteThreads) != 2 || len(m.Threads[0].Messages) != 3 || !slices.Equal(append([]int{m.Threads[0].PipedriveID}, m.Threads[0].PipedriveIDs...), []int{11, 12}) {
		t.Fatalf("two into one: %+v", m)
	}
}

func TestMailSubject(t *testing.T) {
	for in, want := range map[string]string{"Re: FW: AW:  Offer  2": "offer 2", "RE[2]: Offer": "offer", "Отв: Счёт": "счёт", "Regarding: x": "regarding: x", "": ""} {
		if got := MailSubject(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
