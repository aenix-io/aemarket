package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/store"
)

func TestStrategyFilesRoundTrip(t *testing.T) {
	f := salestest.New(t)
	plan, text, march := []byte("year: 2027\n"), []byte("# Text\n"), []byte("month: 2027-03\n")
	if err := f.Store.WriteStrategy("alice", "strategy 2027: import", 2027, map[string][]byte{
		store.StrategyPlanFile: plan, store.StrategyTextFile: text, store.StrategyFactsFile("2027-03"): march,
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.Store.WriteStrategy("alice", "x", 2027, map[string][]byte{"../access/policy.yaml": []byte("x")}); err == nil {
		t.Error("a file outside the strategy's names was written")
	}
	check := func(s *store.Store) {
		t.Helper()
		years, err := s.StrategyYears()
		if err != nil || !slices.Equal(years, []int{2027}) {
			t.Fatalf("years = %v %v", years, err)
		}
		y, ok, err := s.Strategy(2027)
		if err != nil || !ok {
			t.Fatalf("2027: %v %v", ok, err)
		}
		if string(y.Plan) != string(plan) || string(y.Text) != string(text) || string(y.Facts["2027-03"]) != string(march) || y.PlanVersion == "" {
			t.Fatalf("2027 = %+v", y)
		}
		if _, ok, _ := s.Strategy(2028); ok {
			t.Error("2028 has no files")
		}
	}
	check(f.Store)
	// The sales data does not take the strategy's files for its own.
	if b := f.Store.BrokenFiles(); len(b) != 0 {
		t.Fatalf("the strategy's files read as broken sales data: %+v", b)
	}
	if err := f.Store.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	check(salestest.OpenAt(t, f.Remote))
}
