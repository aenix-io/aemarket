package store_test

import (
	"context"
	"reflect"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func TestSavedViewsRoundTrip(t *testing.T) {
	f := salestest.New(t)
	views := []model.SavedView{
		{ID: "v1", Entity: "company", Name: "Dream 100", Shared: true, Columns: []model.ViewColumn{{Key: "name", Width: 240}},
			Filters: []model.ViewFilter{{Field: "segment", Op: "any_of", Values: []string{"dream100"}}}, Sorts: []model.ViewSort{{Field: "name", Dir: "asc"}},
			Aggregates: map[string]string{"open_amount": "sum"}, Default: true},
		{ID: "v2", Entity: "person", Name: "Mine", Owner: "tim", Columns: []model.ViewColumn{{Key: "name", Width: 200}}},
	}
	if err := f.Store.Apply("tim", "views", store.Change{CRM: store.CRMChange{Views: &views}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Store.File("crm/views.yaml"); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string][]model.SavedView{"cache": f.Store.Data().CRM.Views, "another clone": salestest.OpenAt(t, f.Remote).Data().CRM.Views} {
		if !reflect.DeepEqual(got, views) {
			t.Fatalf("%s: %+v", name, got)
		}
	}
}
