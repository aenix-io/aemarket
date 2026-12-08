package service_test

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestAPersonsLinkedInPostGoesToTheirRow(t *testing.T) {
	f := salestest.New(t)
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("3M")}))
	bobby := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Bobby George"), CompanyID: &co.ID, LinkedIn: salestest.Str("linkedin.com/in/BobbyKGeorge/")}))
	jon := salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Jonathan Hart"), CompanyID: &co.ID}))

	res, err := f.Svc.AddSignals("leo", "agent", []service.SignalInput{
		{CompanyID: co.ID, Category: "post", Title: "Bobby on sovereign AI", URL: "https://www.linkedin.com/posts/bobbykgeorge_sovereign-ai-activity-1-x", Relevance: 2},
		{CompanyID: co.ID, PersonID: jon.ID, Category: "post", Title: "Jonathan reposts the 3M update", URL: "https://www.linkedin.com/feed/update/urn:li:activity:2/", Relevance: 2},
		{CompanyID: co.ID, Category: "news", Title: "3M opens a data centre", URL: "https://www.linkedin.com/posts/3m_datacentre-activity-3-y", Relevance: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Added) != 1 || res.Added[0].Title != "3M opens a data centre" || len(res.Posts) != 2 {
		t.Fatalf("the company page post stays a signal, the people's posts go to their rows: %+v", res)
	}
	if res.Posts[0].PersonID != bobby.ID || res.Posts[1].PersonID != jon.ID {
		t.Fatalf("Bobby by his handle, Jonathan as named: %+v", res.Posts)
	}
	for _, p := range f.Svc.View().People {
		if p.ID == bobby.ID && (p.Post == nil || p.Post.About != "Bobby on sovereign AI") {
			t.Fatalf("Bobby's post: %+v", p.Post)
		}
	}

	// A signal recorded earlier moves to the person's row by hand.
	sig := res.Added[0]
	if _, err := f.Svc.SignalToPerson("leo", sig.ID, jon.ID); err != nil {
		t.Fatal(err)
	}
	v := f.Svc.View()
	if len(v.Signals) != 0 {
		t.Fatalf("the signal is gone: %+v", v.Signals)
	}
	for _, p := range v.People {
		if p.ID == jon.ID && (p.Post == nil || p.Post.URL != sig.URL || p.Post.About != sig.Title) {
			t.Fatalf("Jonathan's post: %+v", p.Post)
		}
	}
}
