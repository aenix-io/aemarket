package service_test

import (
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// A person without a company of ours who answers commercially is handed
// over on their own: listed in Hand over, then a deal with them alone, then
// off the list.
func TestPersonWithoutACompanyHandsOver(t *testing.T) {
	f := salestest.New(t)
	pipeline(t, f)
	eva := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Eva Lind"),
		Employer: salestest.Str("Volvo Cars"), Segment: salestest.Str("industry")}))
	ola := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Ola Berg"), Segment: salestest.Str("community")}))
	pushed := func() []string {
		var ids []string
		for _, it := range group(f.Svc.View(), model.ActionPush).Items {
			ids = append(ids, it.PersonID)
		}
		return ids
	}
	_, err := f.Svc.CreatePersonDeal("tim", eva.ID, service.HandoverInput{})
	code(t, err, "notReadyForDeal")
	for _, p := range []model.Person{eva, ola} {
		salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: p.ID, Note: "on the fleet post"}))
		salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "meeting", PersonID: p.ID}))
	}
	if got := pushed(); len(got) != 1 || got[0] != eva.ID {
		t.Fatalf("Eva is listed to hand over; a community person is not: %v", got)
	}
	_, err = f.Svc.CreatePersonDeal("tim", ola.ID, service.HandoverInput{})
	code(t, err, "notReadyForDeal")
	x := salestest.Must[model.DealView](t)(f.Svc.CreatePersonDeal("tim", eva.ID, service.HandoverInput{}))
	if x.Title != "Volvo Cars — Cozystack" || x.PrimaryPersonID != eva.ID || len(x.PersonIDs) != 1 || x.CompanyID != "" || x.Status != model.DealOpen || x.Owner != "tim" {
		t.Fatalf("deal %+v", x)
	}
	notes := f.Store.Data().CRM.Notes
	if len(notes) != 1 || notes[0].DealID != x.ID || !strings.Contains(notes[0].Body, "on the fleet post") {
		t.Fatalf("the history goes with the deal: %+v", notes)
	}
	if got := pushed(); len(got) != 0 {
		t.Fatalf("Eva leaves Hand over once the deal is open: %v", got)
	}
	_, err = f.Svc.CreatePersonDeal("tim", eva.ID, service.HandoverInput{})
	code(t, err, "notReadyForDeal")
}
