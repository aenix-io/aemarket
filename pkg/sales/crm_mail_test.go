package sales

import (
	"reflect"
	"testing"
)

func TestMailAddresses(t *testing.T) {
	if got := MailAddress("Anna Berg <Anna@Acme.com>"); got != "anna@acme.com" {
		t.Fatalf("one address: %q", got)
	}
	if MailAddress("not an address") != "" || MailAddress("") != "" {
		t.Fatal("junk gives nothing")
	}
	got := MailAddresses(`"Berg, Anna" <anna@acme.com>, bob@acme.com, broken`)
	if !reflect.DeepEqual(got, []string{"anna@acme.com", "bob@acme.com"}) {
		t.Fatalf("list: %v", got)
	}
}

func TestMatchMail(t *testing.T) {
	d := Dataset{
		Companies: []Company{{ID: "acme", Domain: "acme.com"}, {ID: "eu", Domain: "eu.acme.com"}, {ID: "solo", Domain: "solo.io"}, {ID: "g", Domain: "gmail.com"}},
		People: []Person{{ID: "anna", Email: "Anna@acme.com", CompanyID: "acme"}, {ID: "free", Email: "free@gmail.com"},
			{ID: "colleague", Email: "tim@aenix.io"}, {ID: "second", Email: "main@other.org", Emails: []string{"Alt@Other.org"}}},
	}
	d.CRM.Deals = []Deal{{ID: "d1", CompanyID: "acme", Status: DealOpen}, {ID: "d2", CompanyID: "solo", Status: DealOpen},
		{ID: "d3", CompanyID: "solo", Status: DealOpen}, {ID: "d4", CompanyID: "eu", Status: DealWon}}
	own := map[string]bool{"me@aenix.io": true}
	cases := []struct {
		name  string
		addrs []string
		want  MailLinks
	}{
		{"a person on record links their company and its one open deal", []string{"me@aenix.io", "anna@acme.com"},
			MailLinks{PersonIDs: []string{"anna"}, CompanyID: "acme", DealID: "d1"}},
		{"a tracked company's domain, the longest match", []string{"x@mail.eu.acme.com"}, MailLinks{CompanyID: "eu"}},
		{"several open deals: none picked", []string{"y@solo.io"}, MailLinks{CompanyID: "solo"}},
		{"a free mail domain never matches a company", []string{"who@gmail.com"}, MailLinks{}},
		{"a person on free mail matches by address", []string{"free@gmail.com"}, MailLinks{PersonIDs: []string{"free"}}},
		{"our own side is never matched", []string{"tim@aenix.io", "me@aenix.io"}, MailLinks{}},
		{"a person matches by their other address too", []string{"alt@other.org"}, MailLinks{PersonIDs: []string{"second"}}},
		{"a person wins over a domain", []string{"x@solo.io", "anna@acme.com"}, MailLinks{PersonIDs: []string{"anna"}, CompanyID: "acme", DealID: "d1"}},
	}
	for _, c := range cases {
		got := MatchMail(c.addrs, own, []string{"aenix.io"}, d)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.name, got)
		}
	}
	th := MailThread{PersonIDs: []string{"anna"}, DealID: "picked"}
	MergeLinks(&th, MailLinks{PersonIDs: []string{"anna", "bob"}, CompanyID: "acme", DealID: "d1"})
	if !reflect.DeepEqual(th.PersonIDs, []string{"anna", "bob"}) || th.CompanyID != "acme" || th.DealID != "picked" {
		t.Fatalf("merge: %+v", th)
	}
	AddParticipants(&th, "Anna <anna@acme.com>", "anna@acme.com", "junk")
	if !reflect.DeepEqual(th.Participants, []string{"anna@acme.com"}) {
		t.Fatalf("participants: %v", th.Participants)
	}
}

func TestMailboxScopes(t *testing.T) {
	legacy := Mailbox{ConnectedBy: "tim"}
	sequences := Mailbox{Scopes: []string{ScopeGmailSend, ScopeGmailReadonly}, Owner: "anna", ConnectedBy: "tim"}
	full := Mailbox{Scopes: []string{ScopeGmailModify, ScopeGmailCompose}}
	sendOnly := Mailbox{Scopes: []string{ScopeGmailSend}}
	if !MailboxCanRead(legacy) || !MailboxCanSend(legacy) || !MailboxNeedsReconsent(legacy) {
		t.Fatal("a mailbox without recorded scopes reads and sends, and is asked to consent again")
	}
	if !MailboxCanRead(sequences) || !MailboxCanSend(sequences) || !MailboxNeedsReconsent(sequences) {
		t.Fatal("send and readonly keep working")
	}
	if !MailboxCanRead(full) || !MailboxCanSend(full) || MailboxNeedsReconsent(full) {
		t.Fatal("modify and compose do everything")
	}
	if MailboxCanRead(sendOnly) || !MailboxCanSend(sendOnly) {
		t.Fatal("send alone does not read")
	}
	if MailboxOwner(legacy) != "tim" || MailboxOwner(sequences) != "anna" {
		t.Fatal("the owner, else who connected it")
	}
}
