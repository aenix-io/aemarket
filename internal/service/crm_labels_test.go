package service_test

import (
	"context"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestImportPipedriveLabels(t *testing.T) {
	f := salestest.New(t)
	if err := f.Store.Apply("tim", "seed", store.Change{
		Companies: []model.Company{
			{ID: "acme", Name: "Acme", PipedriveID: 7, Tags: []string{"hot lead", "partner"}},
			{ID: "beta", Name: "Beta", PipedriveID: 8},
		},
		People: []model.Person{{ID: "ann", Name: "Ann", CompanyID: "acme", PipedriveID: 9}},
	}); err != nil {
		t.Fatal(err)
	}
	r, err := f.Svc.ImportPipedriveLabels(context.Background(), "tim")
	if err != nil || r.Companies != 1 || r.People != 1 {
		t.Fatalf("import %+v %v", r, err)
	}
	d := f.Store.Data()
	for _, c := range d.Companies {
		if c.ID == "acme" && len(c.Tags) != 3 {
			t.Fatalf("acme keeps its tags and gains Customer once: %v", c.Tags)
		}
		if c.ID == "beta" && len(c.Tags) != 0 {
			t.Fatalf("beta has no labels: %v", c.Tags)
		}
	}
	if p := d.People[0]; len(p.Tags) != 1 || p.Tags[0] != "Champion" {
		t.Fatalf("ann %v", p.Tags)
	}
	if r, err := f.Svc.ImportPipedriveLabels(context.Background(), "tim"); err != nil || r.Companies+r.People != 0 {
		t.Fatalf("a second run changes nothing: %+v %v", r, err)
	}
}
