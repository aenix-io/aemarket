package store_test

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestCampaignRecordsRoundTripAndShardTheRecipients(t *testing.T) {
	f := salestest.New(t)
	c := model.Campaign{ID: "c1", Name: "December", SenderID: "news", Subject: "News", Status: model.CampaignSending,
		Blocks: []model.Block{{Type: model.BlockText, Text: "Hello"}}, Audience: model.Audience{Segments: []model.Segment{model.SegmentDream100}}}
	var queued []model.RecipientResult
	for i := 0; i < 300; i++ {
		queued = append(queued, model.RecipientResult{PersonID: fmt.Sprintf("p%d", i), Email: fmt.Sprintf("u%03d@acme.com", i), Status: model.RecipientQueued})
	}
	err := f.Store.Apply("tim", "campaign", store.Change{CRM: store.CRMChange{
		Campaigns:       []model.Campaign{c},
		CampaignResults: []store.CampaignResults{{CampaignID: "c1", Results: queued}},
		Senders:         &[]model.SenderIdentity{{ID: "news", FromName: "Ænix", FromEmail: "news@news.aenix.io", PostalAddress: "Prague"}},
		Suppressions:    &[]model.Suppression{{Email: "gone@acme.com", Reason: model.SuppressComplaint, At: "2026-12-01T10:00:00Z", Source: "ses"}},
		MailSync:        &[]model.MailboxSync{{MailboxID: "m1", Cursor: "42", SyncedAt: "2026-12-01T10:00:00Z"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := f.Store.File("campaigns/c1.yaml")
	if err != nil || strings.Contains(string(raw), "u000@acme.com") || !strings.Contains(string(raw), "queued: 300") {
		t.Fatalf("the campaign file holds the totals, not the recipients: %v\n%s", err, raw)
	}
	shard := store.RecipientShard("u000@acme.com")
	raw, err = f.Store.File("campaigns/c1/recipients/" + shard + ".yaml")
	if err != nil || !strings.Contains(string(raw), "u000@acme.com") {
		t.Fatalf("shard %s: %v\n%s", shard, err, raw)
	}
	head := f.Store.Head()

	// One event rewrites one shard, not the campaign or the other shards.
	ev := model.RecipientResult{PersonID: "p0", Email: "u000@acme.com", Status: model.RecipientBouncedHard, At: "2026-12-01T10:00:00Z"}
	if err := f.Store.Apply("ses", "bounce", store.Change{CRM: store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: "c1", Results: []model.RecipientResult{ev}}}}}); err != nil {
		t.Fatal(err)
	}
	changed := f.Store.ChangedFiles(t, head)
	if !reflect.DeepEqual(changed, []string{"campaigns/c1/recipients/" + shard + ".yaml"}) {
		t.Fatalf("an event wrote %v", changed)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, d := range map[string]model.CRMData{"cache": f.Store.Data().CRM, "another clone": salestest.OpenAt(t, f.Remote).Data().CRM} {
		if len(d.Campaigns) != 1 || len(d.Campaigns[0].Recipients) != 300 {
			t.Fatalf("%s: %d campaigns", name, len(d.Campaigns))
		}
		got := d.Campaigns[0]
		if got.Stats.Queued != 299 || got.Stats.BouncedHard != 1 || got.Recipients[0].Status != model.RecipientBouncedHard || got.Name != "December" {
			t.Fatalf("%s: %+v", name, got.Stats)
		}
		if len(d.Senders) != 1 || d.Senders[0].FromEmail != "news@news.aenix.io" || len(d.Suppressions) != 1 || len(d.MailSync) != 1 || d.MailSync[0].Cursor != "42" {
			t.Fatalf("%s: %+v %+v %+v", name, d.Senders, d.Suppressions, d.MailSync)
		}
	}

	// A deleted campaign takes its shards along.
	if err := f.Store.Apply("tim", "delete", store.Change{CRM: store.CRMChange{DeleteCampaigns: []string{"c1"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.File("campaigns/c1/recipients/" + shard + ".yaml"); err == nil {
		t.Fatal("the shard stayed")
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(f.Store.Data().CRM.Campaigns) != 0 || len(salestest.OpenAt(t, f.Remote).Data().CRM.Campaigns) != 0 {
		t.Fatal("the campaign stayed")
	}
}
