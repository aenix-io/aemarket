package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// TestKeepStartQueue: the first run keeps today's list from before the
// queue and writes the day's new people down; nobody of a parked company is
// queued, and nobody is restored from earlier days; the next runs of the
// day write nothing, and the queue holds on a fresh clone.
func TestKeepStartQueue(t *testing.T) {
	f := salestest.New(t)
	seg := "dream100"
	parked := true
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Segment: &seg}))
	gone := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Gone"), Segment: &seg, Parked: &parked}))
	for _, n := range []string{"Anna", "Bo", "Cy", "Di", "Ed"} {
		salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str(n), CompanyID: &co.ID}))
	}
	off := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Flo"), CompanyID: &gone.ID}))
	res, err := f.Svc.KeepStartQueue()
	if err != nil {
		t.Fatal(err)
	}
	if res.Queued+res.Seeded != 3 {
		t.Fatalf("three of Acme are queued today: %+v", res)
	}
	queued := map[string]string{}
	for _, p := range f.Svc.View().People {
		if p.StartQueued != "" {
			queued[p.ID] = p.StartQueued
		}
	}
	if len(queued) != 3 || queued[off.ID] != "" {
		t.Fatalf("queued %v: three of Acme, nobody of a parked company", queued)
	}
	if again, err := f.Svc.KeepStartQueue(); err != nil || again.Queued+again.Seeded != 0 {
		t.Fatalf("a second run the same day writes nothing: %+v, %v", again, err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, p := range salestest.NewService(salestest.OpenAt(t, f.Remote), nil).View().People {
		if p.StartQueued != "" {
			n++
		}
	}
	if n != len(queued) {
		t.Fatalf("a fresh clone reads %d queued, want %d", n, len(queued))
	}
}
