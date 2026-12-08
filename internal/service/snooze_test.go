package service_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestSnoozeABatchSpreadsTheReturns(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	var ids []string
	for i := 0; i < 8; i++ {
		p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str(fmt.Sprintf("P%d", i)), CompanyID: &co.ID}))
		ids = append(ids, p.ID)
	}
	gone := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Gone"), CompanyID: &co.ID}))
	salestest.Must[model.Person](t)(f.Svc.ExcludePerson("leo", gone.ID, service.ExcludeInput{Reason: "duplicate"}))

	if _, err := f.Svc.SnoozePeople("leo", ids, service.SnoozeInput{Days: 7}); err == nil {
		t.Fatal("days is 14, 30, 60 or 90")
	}
	if _, err := f.Svc.SnoozePeople("leo", ids, service.SnoozeInput{Reason: "bored"}); err == nil {
		t.Fatal("an unknown reason is refused")
	}
	head := f.Store.Head()
	res, err := f.Svc.SnoozePeople("leo", append(append([]string{}, ids...), gone.ID, "nobody"), service.SnoozeInput{Note: " no posts "})
	if err != nil {
		t.Fatal(err)
	}
	per := map[string]int{}
	for _, d := range res.People {
		per[d.Until]++
	}
	// The fixture's today is 2026-12-01: 14 days on is 2026-12-15, three a day.
	if len(res.People) != 8 || per["2026-12-15"] != 3 || per["2026-12-16"] != 3 || per["2026-12-17"] != 2 || len(res.Skipped) != 2 {
		t.Fatalf("returns: %v, skipped %v", per, res.Skipped)
	}
	if n := commitsSince(t, f, head); n != 1 {
		t.Fatalf("one commit for the batch, got %d", n)
	}
	v := f.Svc.View()
	for _, p := range v.People {
		if p.ID == ids[0] && (!p.SnoozedNow || p.Snoozed.Reason != model.SnoozeQuietLinkedIn || p.Snoozed.Note != "no posts" || p.Snoozed.By != "leo") {
			t.Fatalf("snoozed: %+v", p.Snoozed)
		}
	}
	if n := len(v.Actions[len(v.Actions)-3].Items); n != 0 {
		t.Fatalf("no start warming rows while everyone is snoozed: %d", n)
	}

	// A single snooze, then a touch brings the person back.
	p := salestest.Must[model.Person](t)(f.Svc.UnsnoozePerson("leo", ids[0]))
	if p.Snoozed != nil {
		t.Fatalf("unsnoozed: %+v", p.Snoozed)
	}
	if _, err := f.Svc.UnsnoozePerson("leo", ids[0]); err == nil {
		t.Fatal("a person who is not snoozed cannot be unsnoozed")
	}
	p = salestest.Must[model.Person](t)(f.Svc.SnoozePerson("leo", ids[0], service.SnoozeInput{Days: 30, Reason: "other"}))
	if p.Snoozed == nil || p.Snoozed.Until != "2026-12-31" || p.Snoozed.Reason != model.SnoozeOther {
		t.Fatalf("thirty days: %+v", p.Snoozed)
	}
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "like", PersonID: ids[0]}))
	for _, x := range f.Svc.View().People {
		if x.ID == ids[0] && x.Snoozed != nil {
			t.Fatal("a touch clears the snooze")
		}
	}
	// What was written is what a fresh clone reads.
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := salestest.NewService(salestest.OpenAt(t, f.Remote), nil)
	snoozed := 0
	for _, x := range again.View().People {
		if x.SnoozedNow {
			snoozed++
		}
	}
	if snoozed != 7 {
		t.Fatalf("after a reload %d people are snoozed, want 7", snoozed)
	}
}

func TestBatchesOfExcludeAndPost(t *testing.T) {
	f := salestest.New(t)
	a := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna")}))
	b := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bo")}))
	head := f.Store.Head()
	res, err := f.Svc.SetPosts("leo", []service.PostItem{
		{PersonID: a.ID, PostInput: service.PostInput{URL: "https://li/p/1", About: "On GPUs"}},
		{PersonID: b.ID, PostInput: service.PostInput{URL: "nope"}},
	})
	if err != nil || len(res.People) != 1 || len(res.Skipped) != 1 {
		t.Fatalf("posts: %+v %v", res, err)
	}
	if _, err := f.Svc.ExcludePeople("leo", []string{a.ID, b.ID}, service.ExcludeInput{Reason: "gone"}); err == nil {
		t.Fatal("an unknown reason is refused")
	}
	res, err = f.Svc.ExcludePeople("leo", []string{a.ID, b.ID}, service.ExcludeInput{Reason: "not_relevant"})
	if err != nil || len(res.People) != 2 {
		t.Fatalf("exclude: %+v %v", res, err)
	}
	if n := commitsSince(t, f, head); n != 2 {
		t.Fatalf("one commit a call, got %d", n)
	}
	if v := f.Svc.View(); len(v.Excluded) != 2 {
		t.Fatalf("excluded: %d", len(v.Excluded))
	}
}

// commitsSince pushes what the store committed and counts the commits on
// the remote after head.
func commitsSince(t *testing.T, f *salestest.Fixture, head plumbing.Hash) int {
	t.Helper()
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	r, err := git.PlainOpen(f.Remote.URL)
	if err != nil {
		t.Fatal(err)
	}
	it, err := r.Log(&git.LogOptions{From: f.Store.Head()})
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for {
		c, err := it.Next()
		if err != nil || c.Hash == head {
			return n
		}
		n++
	}
}
