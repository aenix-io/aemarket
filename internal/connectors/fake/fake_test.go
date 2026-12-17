package fake

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/connectors"
)

func TestMailboxReadsAndSendsForTheCRM(t *testing.T) {
	hub := NewHub()
	box, ok := Mail{Hub: hub}.Open("Anna@Example.test", "token").(connectors.MailReader)
	if !ok {
		t.Fatal("a fake mailbox is a MailReader")
	}
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		thread string
		want   string
	}{
		{"a new thread gets its own id", "", "thread-1"},
		{"a reply stays in its thread", "t-42", "t-42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, err := box.SendRaw(ctx, []byte("Subject: hi\r\n\r\nbody"), tc.thread)
			if err != nil || s.ThreadID != tc.want {
				t.Fatalf("SendRaw: %+v %v, want thread %s", s, err, tc.want)
			}
		})
	}
	if len(hub.Raw) != 2 || hub.Raw[0].From != "anna@example.test" || string(hub.Raw[1].Raw) != "Subject: hi\r\n\r\nbody" {
		t.Fatalf("recorded: %+v", hub.Raw)
	}
	if ids, _, err := box.ListMessages(ctx, "newer_than:90d", ""); err != nil || len(ids) != 0 {
		t.Fatalf("ListMessages: %v %v", ids, err)
	}
	if _, next, err := box.History(ctx, "0"); err != nil || next != "2" {
		t.Fatalf("History: %q %v", next, err)
	}
	if _, err := box.Message(ctx, "msg-1"); err == nil {
		t.Fatal("the fake keeps no messages to read")
	}
	g, err := Mail{Hub: hub}.Exchange(ctx, "fake:anna@example.test", "")
	if err != nil || len(g.Scopes) == 0 {
		t.Fatalf("Exchange grants the CRM scopes: %+v %v", g, err)
	}
}
