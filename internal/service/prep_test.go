package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestExcludeAndRestoreAPerson(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), CompanyID: &co.ID}))
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: anna.ID}))

	if _, err := f.Svc.ExcludePerson("leo", anna.ID, service.ExcludeInput{Reason: "gone"}); err == nil {
		t.Fatal("an unknown reason is refused")
	}
	if _, err := f.Svc.RestorePerson("leo", anna.ID); err == nil {
		t.Fatal("a person who is not excluded cannot be restored")
	}
	p := salestest.Must[model.Person](t)(f.Svc.ExcludePerson("leo", anna.ID, service.ExcludeInput{Reason: "broken_account", Note: " profile empty "}))
	if p.Excluded == nil || p.Excluded.By != "leo" || p.Excluded.Note != "profile empty" || p.Excluded.At == "" {
		t.Fatalf("exclusion: %+v", p.Excluded)
	}
	// What was written is what a fresh clone reads.
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := salestest.NewService(salestest.OpenAt(t, f.Remote), nil)
	v := again.View()
	if len(v.People) != 0 || len(v.Excluded) != 1 || v.Excluded[0].Excluded.Reason != model.ExcludedBrokenAccount || len(v.Touches) != 1 {
		t.Fatalf("after a reload: %d people, excluded %+v, %d touches", len(v.People), v.Excluded, len(v.Touches))
	}
	if _, err := f.Svc.Prepare("leo", "", []service.PrepItem{{Kind: "person", ID: anna.ID}}); err != nil {
		t.Fatal(err)
	}
	p = salestest.Must[model.Person](t)(f.Svc.RestorePerson("leo", anna.ID))
	if p.Excluded != nil || p.Prepared != nil || len(f.Svc.View().People) != 1 {
		t.Fatalf("restored, and an excluded person was never prepared: %+v", p)
	}
}

func TestThePostToCommentOn(t *testing.T) {
	f := salestest.New(t)
	anna := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna")}))
	if _, err := f.Svc.SetPost("leo", anna.ID, service.PostInput{URL: "linkedin.com/posts/1"}); err == nil {
		t.Fatal("a post's address is http or https")
	}
	long := make([]byte, model.PostAboutMax+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := f.Svc.SetPost("leo", anna.ID, service.PostInput{URL: "https://li/p/1", About: string(long)}); err == nil {
		t.Fatal("about is at most 200 characters")
	}
	p := salestest.Must[model.Person](t)(f.Svc.SetPost("leo", anna.ID, service.PostInput{URL: " https://li/p/1 ", About: "On VMware exits"}))
	if p.Post == nil || p.Post.URL != "https://li/p/1" || p.Post.By != "leo" {
		t.Fatalf("post: %+v", p.Post)
	}
	// A like leaves the post; a comment uses it up and keeps its address.
	salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "like", PersonID: anna.ID}))
	if f.Svc.View().People[0].Post == nil {
		t.Fatal("a like does not use the post up")
	}
	tc := salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: anna.ID}))
	if tc.URL != "https://li/p/1" || f.Svc.View().People[0].Post != nil {
		t.Fatalf("the comment keeps the post's address and clears it: %+v", tc)
	}
	salestest.Must[model.Person](t)(f.Svc.SetPost("leo", anna.ID, service.PostInput{URL: "https://li/p/2"}))
	tc = salestest.Must[model.Touch](t)(f.Svc.LogTouch("tim", service.TouchInput{Kind: "comment_post", PersonID: anna.ID, URL: "https://li/p/3"}))
	if tc.URL != "https://li/p/3" {
		t.Fatalf("an address given wins: %q", tc.URL)
	}
	salestest.Must[model.Person](t)(f.Svc.SetPost("leo", anna.ID, service.PostInput{URL: "https://li/p/4"}))
	if p := salestest.Must[model.Person](t)(f.Svc.ClearPost("leo", anna.ID)); p.Post != nil {
		t.Fatal("cleared")
	}
}

func TestPrepareRowsForTheOwner(t *testing.T) {
	f := salestest.New(t)
	acme := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Owner: salestest.Str("ann")}))
	beta := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Beta")}))
	a := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("A"), CompanyID: &acme.ID}))
	b := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("B"), CompanyID: &beta.ID, Owner: salestest.Str("bob")}))
	res := salestest.Must[service.PrepResult](t)(f.Svc.Prepare("leo", "", []service.PrepItem{
		{Kind: "person", ID: a.ID}, {Kind: "person", ID: b.ID}, {Kind: "company", ID: beta.ID}, {Kind: "company", ID: "nope"}, {Kind: "signal", ID: "x"},
	}))
	if res.Date != "2026-12-01" || len(res.Prepared) != 3 || len(res.Skipped) != 2 {
		t.Fatalf("result: %+v", res)
	}
	v := f.Svc.View()
	who := map[string]string{}
	for _, p := range v.People {
		who[p.ID] = p.Prepared.For
	}
	for _, c := range v.Companies {
		if c.Prepared != nil {
			who[c.ID] = c.Prepared.For
		}
	}
	if who[a.ID] != "ann" || who[b.ID] != "bob" || who[beta.ID] != model.DefaultPrepFor {
		t.Fatalf("defaults: the person's owner, the company's, tym83: %v", who)
	}
	salestest.Must[service.PrepResult](t)(f.Svc.Prepare("leo", "tim", []service.PrepItem{{Kind: "person", ID: a.ID}}))
	for _, p := range f.Svc.View().People {
		if p.ID == a.ID && (p.Prepared.For != "tim" || p.Prepared.By != "leo" || p.Prepared.Date != "2026-12-01") {
			t.Fatalf("for given: %+v", p.Prepared)
		}
	}
	salestest.Must[service.PrepResult](t)(f.Svc.Unprepare("leo", []service.PrepItem{{Kind: "person", ID: a.ID}, {Kind: "company", ID: beta.ID}}))
	for _, p := range f.Svc.View().People {
		if p.ID == a.ID && p.Prepared != nil {
			t.Fatal("unprepared")
		}
	}
	if _, err := f.Svc.Prepare("leo", "", nil); err == nil {
		t.Fatal("no rows is refused")
	}
}

func TestEnrichmentLeavesAnExcludedPersonAlone(t *testing.T) {
	f := salestest.New(t)
	f.V3(t)
	ctx := context.Background()
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Domain: salestest.Str("acme.com")}))
	p := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna Berg"), CompanyID: &co.ID}))
	salestest.Must[model.Person](t)(f.Svc.ExcludePerson("leo", p.ID, service.ExcludeInput{Reason: "not_relevant"}))
	res, err := f.Svc.EnrichPeople(ctx, "tim", []string{p.ID}, "", false)
	if err != nil || len(res.People) != 0 || len(res.Skipped) != 1 || res.Credits != 0 {
		t.Fatalf("enrichment: %+v %v", res, err)
	}
}
