package sequences_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

type footerHooks struct{}

func (footerHooks) CreateDeal(context.Context, model.Intent) error { return nil }

func (footerHooks) SequenceFooter(_ model.Dataset, dr model.Draft, mailbox string) (string, map[string]string) {
	return "If you would rather not hear from us, reply \"unsubscribe\".\nÆnix s.r.o., Na Poříčí 1, 110 00 Prague, Czech Republic",
		map[string]string{"List-Unsubscribe": "<https://aemarket.test/u?t=x>, <mailto:" + mailbox + "?subject=unsubscribe>", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"}
}

func TestSuppressedPeopleAreNotMailed(t *testing.T) {
	w := setup(t, nil, false)
	w.tick(t)
	d := w.draft(t, "p1")
	w.approve(t, d.ID)
	sup := []model.Suppression{{Email: "ann@acme.com", Reason: model.SuppressUnsubscribed, At: "2026-11-30T10:00:00Z", Source: "u"}}
	if err := w.f.Store.Apply("tim", "suppress", store.Change{CRM: store.CRMChange{Suppressions: &sup}}); err != nil {
		t.Fatal(err)
	}
	w.tick(t)
	for _, m := range w.hub.Sent {
		if m.Message.To == "ann@acme.com" {
			t.Fatal("an approved draft to a suppressed address does not go")
		}
	}
	got := w.draft(t, "p1")
	if got.Status != model.DraftSkipped || !strings.Contains(got.Error, "suppression list") {
		t.Fatalf("the draft says why: %+v", got)
	}
	if s := w.seq(t); s.PersonID == "p1" {
		t.Fatalf("the sequence moves past Ann: %+v", s)
	}
}

func TestSequenceEmailsCarryTheFooterAndHeaders(t *testing.T) {
	w := setup(t, nil, true)
	w.exec.Hooks = footerHooks{}
	w.tick(t)
	if len(w.hub.Sent) != 1 {
		t.Fatalf("sent %d", len(w.hub.Sent))
	}
	m := w.hub.Sent[0].Message
	if !strings.Contains(m.Body, "reply \"unsubscribe\"") || !strings.Contains(m.Body, "Czech Republic") {
		t.Fatalf("footer:\n%s", m.Body)
	}
	if m.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || !strings.Contains(m.Headers["List-Unsubscribe"], "mailto:tim@aenix.io") {
		t.Fatalf("headers: %v", m.Headers)
	}
}

func TestAnOptOutReplySuppressesAndStopsEverything(t *testing.T) {
	w := setup(t, nil, true)
	w.tick(t)
	d := w.draft(t, "p1")
	w.hub.Deliver("tim@aenix.io", connectors.Incoming{ThreadID: d.ThreadID, From: "Ann Berg <ann@acme.com>", Subject: "Re: Acme and Cozystack", Snippet: "Пожалуйста, не пишите мне больше"})
	w.tick(t)
	why, ok := model.Suppressed(w.f.Store.Data().CRM.Suppressions, "ann@acme.com")
	if !ok || why != model.SuppressReplyOptOut {
		t.Fatalf("suppressed: %v %v", why, ok)
	}
	for _, x := range w.f.Store.Data().CRM.Suppressions {
		if x.Email == "ann@acme.com" && (!strings.HasPrefix(x.Source, "reply:") || !strings.Contains(x.Note, "не пишите")) {
			t.Fatalf("the entry keeps its evidence: %+v", x)
		}
	}
	if s := w.seq(t); s.Status == model.SeqActive && s.PersonID == "p1" {
		t.Fatalf("no sequence mails Ann again: %+v", s)
	}
	before := len(w.hub.Sent)
	w.tick(t)
	for _, m := range w.hub.Sent[before:] {
		if m.Message.To == "ann@acme.com" {
			t.Fatal("Ann is mailed after opting out")
		}
	}
}
