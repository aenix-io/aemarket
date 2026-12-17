package store_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestEditsApplyToTheCurrentData(t *testing.T) {
	f := salestest.New(t)
	c := model.Campaign{ID: "c1", Name: "December", Status: model.CampaignDraft, Seeds: []model.SeedResult{{Email: "seed@gmail.com", MessageID: "<m1@x>", Status: model.RecipientSent}}}
	if err := f.Store.Apply("tim", "campaign", store.Change{CRM: store.CRMChange{Campaigns: []model.Campaign{c},
		CampaignResults: []store.CampaignResults{{CampaignID: "c1", Results: []model.RecipientResult{
			{Email: "ann@acme.com", Status: model.RecipientSent}, {Email: "bob@acme.com", Status: model.RecipientSent}}}}}}); err != nil {
		t.Fatal(err)
	}
	stale := f.Store.Data()
	// Meanwhile a sending round suppresses Ann and the campaign is scheduled.
	if err := f.Store.Apply("campaigns", "bounce", store.Change{CRM: store.CRMChange{
		EditSuppressions: model.SuppressionAdds([]model.Suppression{{Email: "ann@acme.com", Reason: model.SuppressHardBounce}})}}); err != nil {
		t.Fatal(err)
	}
	cur := f.Store.Data().CRM.Campaigns[0]
	cur.Status = model.CampaignScheduled
	if err := f.Store.Apply("tim", "schedule", store.Change{CRM: store.CRMChange{Campaigns: []model.Campaign{cur}}}); err != nil {
		t.Fatal(err)
	}
	// An event computed from the stale data adds Bob and the seed's delivery.
	list, _ := model.AddSuppression(append([]model.Suppression(nil), stale.CRM.Suppressions...), model.Suppression{Email: "bob@acme.com", Reason: model.SuppressComplaint})
	seed := func(x model.Campaign) model.Campaign {
		x.Seeds = append([]model.SeedResult(nil), x.Seeds...)
		x.Seeds[0].Status = model.RecipientDelivered
		return x
	}
	if err := f.Store.Apply("ses", "events", store.Change{CRM: store.CRMChange{EditSuppressions: model.SuppressionAdds(list[len(stale.CRM.Suppressions):]),
		EditCampaigns: map[string]func(model.Campaign) model.Campaign{"c1": seed}}}); err != nil {
		t.Fatal(err)
	}
	d := f.Store.Data()
	for _, e := range []string{"ann@acme.com", "bob@acme.com"} {
		if _, ok := model.Suppressed(d.CRM.Suppressions, e); !ok {
			t.Fatalf("%s lost: %+v", e, d.CRM.Suppressions)
		}
	}
	if got := d.CRM.Campaigns[0]; got.Status != model.CampaignScheduled || got.Seeds[0].Status != model.RecipientDelivered || len(got.Recipients) != 2 {
		t.Fatalf("the schedule stays and the seed is delivered: %+v", got)
	}

	// Removing a recipient (an erasure) drops the address from its shard.
	if err := f.Store.Apply("tim", "erase", store.Change{CRM: store.CRMChange{CampaignResults: []store.CampaignResults{{CampaignID: "c1",
		Results: []model.RecipientResult{{Email: "erased-1@erased.invalid", Status: model.RecipientSent}}, Remove: []string{"bob@acme.com"}}}}}); err != nil {
		t.Fatal(err)
	}
	got := f.Store.Data().CRM.Campaigns[0]
	if len(got.Recipients) != 2 {
		t.Fatalf("recipients: %+v", got.Recipients)
	}
	for _, r := range got.Recipients {
		if strings.Contains(r.Email, "bob") {
			t.Fatalf("Bob stays: %+v", got.Recipients)
		}
	}
	raw, _ := f.Store.File("campaigns/c1/recipients/" + store.RecipientShard("bob@acme.com") + ".yaml")
	if strings.Contains(raw, "bob@acme.com") {
		t.Fatalf("Bob's shard still names him:\n%s", raw)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, r := range salestest.OpenAt(t, f.Remote).Data().CRM.Campaigns[0].Recipients {
		if strings.Contains(r.Email, "bob") {
			t.Fatal("another clone still has Bob")
		}
	}
}
