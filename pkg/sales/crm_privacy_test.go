package sales

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestThreadOwnerAndVisible(t *testing.T) {
	boxes := []Mailbox{{ID: "mb1", Owner: "tim"}, {ID: "mb2", ConnectedBy: "valera"}}
	for _, tc := range []struct {
		name  string
		t     MailThread
		login string
		admin bool
		owner string
		reads bool
	}{
		{"the owner reads a private thread", MailThread{MailboxID: "mb1"}, "tim", false, "tim", true},
		{"another user does not", MailThread{MailboxID: "mb1"}, "valera", false, "tim", false},
		{"an admin does", MailThread{MailboxID: "mb1"}, "boss", true, "tim", true},
		{"everyone reads a shared thread", MailThread{MailboxID: "mb1", Shared: true}, "valera", false, "tim", true},
		{"the thread's own owner wins over the mailbox's", MailThread{MailboxID: "mb1", Owner: "valera"}, "valera", false, "valera", true},
		{"a mailbox connected before owners: who connected it", MailThread{MailboxID: "mb2"}, "valera", false, "valera", true},
		{"no owner: admins only", MailThread{}, "valera", false, "", false},
		{"no owner, an empty login is nobody's", MailThread{}, "", false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := ThreadOwner(tc.t, boxes)
			if owner != tc.owner {
				t.Fatalf("owner %q, want %q", owner, tc.owner)
			}
			if got := ThreadVisible(tc.t, owner, tc.login, tc.admin); got != tc.reads {
				t.Fatalf("visible %v, want %v", got, tc.reads)
			}
		})
	}
}

func TestRedactThread(t *testing.T) {
	th := MailThread{ID: "t1", Subject: "Price", Participants: []string{"a@b.c"}, DealID: "d", CompanyID: "c", PersonIDs: []string{"p"},
		At: "2026-12-01T10:00:00Z", Messages: []MailMessage{{BodyText: "secret"}}, MailboxID: "mb1", GmailThreadID: "g"}
	got := RedactThread(th, "tim")
	want := MailThread{ID: "t1", DealID: "d", CompanyID: "c", PersonIDs: []string{"p"}, At: "2026-12-01T10:00:00Z", Messages: []MailMessage{},
		MailboxID: "mb1", Owner: "tim", Private: true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
}

func TestBlindSubmission(t *testing.T) {
	f := Form{Review: true, Reviewers: []string{"rev"}, Fields: []FormField{
		{Key: "name", Type: FieldText, MapsTo: "person.name"},
		{Key: "contact", Type: FieldEmail},
		{Key: "org", Type: FieldText, MapsTo: "company.name"},
		{Key: "speaker_bio", Type: FieldTextarea},
		{Key: "talk_title", Type: FieldText, MapsTo: "deal.title"},
		{Key: "abstract", Type: FieldTextarea},
		{Key: "level", Type: FieldSelect},
	}}
	x := Submission{ID: "s1", FormID: "f1", At: "2026-12-01", Status: SubmissionNew, Page: "https://x", Referrer: "r",
		Origin: "o", Note: "n", PersonID: "p", CompanyID: "c", DealID: "d", UTM: UTM{Source: "li"}, Reviews: []Review{{By: "a", Score: 3}},
		Answers: map[string]any{"name": "Anna", "contact": "anna@x.io", "org": "Acme", "speaker_bio": "I am", "talk_title": "VMs", "abstract": "About VMs",
			"level": "deep", "removed_question": "who knows"}}
	got := BlindSubmission(f, x)
	want := Submission{ID: "s1", FormID: "f1", At: "2026-12-01", Status: SubmissionNew, Reviews: []Review{{By: "a", Score: 3}},
		Answers: map[string]any{"talk_title": "VMs", "abstract": "About VMs", "level": "deep"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%+v", got)
	}
	if !f.ReviewedBy("rev") || f.ReviewedBy("other") || f.ReviewedBy("") {
		t.Fatal("ReviewedBy")
	}
	f.Review = false
	if f.ReviewedBy("rev") {
		t.Fatal("a form without review has no reviewers")
	}
}

// Records written with the visitor's address and browser still read, and
// lose them when they are written again.
func TestOldVisitorFieldsAreNotWrittenBack(t *testing.T) {
	var x Submission
	if err := yaml.Unmarshal([]byte("form_id: f1\nat: 2026-11-01\nanswers:\n    ip: my answer\nip: 1.2.3.4\nuser_agent: Mozilla\nstatus: new\nlater_field: kept\n"), &x); err != nil {
		t.Fatal(err)
	}
	var p Person
	if err := yaml.Unmarshal([]byte("name: Fay\nconsent:\n    source: form:news\n    at: 2026-11-01\n    ip: 1.2.3.4\n    marketing: true\n    confirm_ip: 1.2.3.4\n"), &p); err != nil {
		t.Fatal(err)
	}
	if x.FormID != "f1" || x.Answers["ip"] != "my answer" || x.Extra["later_field"] != "kept" || !p.MarketingConsent() {
		t.Fatalf("read: %+v %+v", x, p)
	}
	out, err := yaml.Marshal(UndoEntry{Before: RecordSet{Submissions: []Submission{x}, People: []Person{p}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"1.2.3.4", "Mozilla"} {
		if strings.Contains(string(out), s) {
			t.Fatalf("written back:\n%s", out)
		}
	}
	if !strings.Contains(string(out), "ip: my answer") || !strings.Contains(string(out), "later_field: kept") {
		t.Fatalf("the rest stays:\n%s", out)
	}
}
