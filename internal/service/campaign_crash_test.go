package service_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/mailsend"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// crashAfterSend delivers the batch through the relay, then dies before
// the server records the results (what a SIGKILL or an OOM after SendBatch
// and before the commit leaves behind).
type crashAfterSend struct{ real service.CampaignMailer }

func (c crashAfterSend) SendBatch(ctx context.Context, msgs []mailsend.Message) []mailsend.Result {
	c.real.SendBatch(ctx, msgs)
	panic("process killed after the relay took the batch")
}

// The reliability review's crash test (R10-3): a crash between the relay
// taking a batch and the server recording it must not mail anyone twice.
func TestCampaignCrashMidBatchSendsOnce(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	c := w.campaign(t)
	salestest.Must[model.Campaign](t)(svc.ScheduleCampaign(ctx, "tim", c.ID, ""))
	real := svc.Campaigns.Mailer
	svc.Campaigns.Mailer = crashAfterSend{real}
	func() {
		defer func() { _ = recover() }()
		_ = svc.SendCampaigns(ctx)
	}()
	first := len(w.relay.Mails())
	if first == 0 {
		t.Fatal("the relay got nothing before the crash")
	}
	// The restarted server: same repository, a working relay.
	svc.Campaigns.Mailer = real
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	per := map[string]int{}
	for _, m := range w.relay.Mails() {
		per[strings.ToLower(m.To)]++
	}
	for to, n := range per {
		if n > 1 {
			t.Errorf("%s got the campaign %d times", to, n)
		}
	}
	got := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if got.Stats.Unknown != first || got.Stats.Queued != 0 {
		t.Fatalf("after the restart: %+v, want %d unknown", got.Stats, first)
	}
	if got.Status != model.CampaignSent {
		t.Fatalf("campaign status %s, want sent", got.Status)
	}
	// Each unknown recipient keeps the Message-ID it was sent with: the
	// relay's delivery event settles it.
	page := salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "unknown", 0, 100))
	if len(page.Recipients) != first {
		t.Fatalf("unknown recipients: %+v", page.Recipients)
	}
	r := page.Recipients[0]
	if r.MessageID == "" || r.MessageID != mailsend.StableMessageID(c.ID, r.Email, "news.aenix.io") {
		t.Fatalf("message id %q", r.MessageID)
	}
	found := false
	for _, m := range w.relay.Mails() {
		if strings.EqualFold(m.To, r.Email) && strings.Contains(m.Data, "Message-ID: "+r.MessageID) {
			found = true
		}
	}
	if !found {
		t.Fatalf("the relay's copy to %s does not carry %s", r.Email, r.MessageID)
	}
	n, err := svc.CampaignEvents([]mailsend.Event{{Kind: mailsend.EventDelivery, MessageID: r.MessageID, Email: r.Email}})
	if err != nil || n != 1 {
		t.Fatalf("delivery event: %d %v", n, err)
	}
	page = salestest.Must[service.RecipientPage](t)(svc.CampaignRecipients(c.ID, "delivered", 0, 100))
	if len(page.Recipients) != 1 || page.Recipients[0].Email != r.Email {
		t.Fatalf("delivered: %+v", page.Recipients)
	}
}

// A temporary refusal puts the recipient back in the queue: the next
// round sends to it.
func TestCampaignTemporaryRefusalRequeues(t *testing.T) {
	w := newCampaignWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	c := w.campaign(t)
	salestest.Must[model.Campaign](t)(svc.ScheduleCampaign(ctx, "tim", c.ID, ""))
	real := svc.Campaigns.Mailer
	svc.Campaigns.Mailer = refuseAll{}
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	got := salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if got.Stats.Queued != got.Stats.Recipients || got.Stats.Unknown != 0 {
		t.Fatalf("after a refusal: %+v", got.Stats)
	}
	svc.Campaigns.Mailer = real
	if err := svc.SendCampaigns(ctx); err != nil {
		t.Fatal(err)
	}
	got = salestest.Must[service.CampaignBrief](t)(svc.Campaign(c.ID))
	if got.Stats.Sent != got.Stats.Recipients || len(w.relay.Mails()) != got.Stats.Recipients {
		t.Fatalf("after the retry: %+v, relay %d", got.Stats, len(w.relay.Mails()))
	}
}

type refuseAll struct{}

func (refuseAll) SendBatch(_ context.Context, msgs []mailsend.Message) []mailsend.Result {
	out := make([]mailsend.Result, len(msgs))
	for i := range out {
		out[i].Err = &mailsend.SMTPError{Code: 451, Msg: "try again later"}
	}
	return out
}
