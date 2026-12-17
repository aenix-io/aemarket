package service_test

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

func openDeal(t *testing.T, f *salestest.Fixture) model.DealView {
	t.Helper()
	p := pipeline(t, f)
	co, _ := acme(t, f)
	return salestest.Must[model.DealView](t)(f.Svc.CreateDeal("tim", service.DealInput{Title: salestest.Str("Cloud"), CompanyID: &co.ID, PipelineID: p.ID, StageID: p.Stages[0].ID}))
}

func dealNow(t *testing.T, f *salestest.Fixture, id string) model.DealView {
	t.Helper()
	return salestest.Must[model.DealView](t)(f.Svc.Deal(id))
}

func TestDealVersionChangesWithEveryWrite(t *testing.T) {
	f := salestest.New(t)
	x := openDeal(t, f)
	if x.Version == "" || len(x.Version) != 40 {
		t.Fatalf("a deal carries its version: %q", x.Version)
	}
	if got := dealNow(t, f, x.ID).Version; got != x.Version {
		t.Fatalf("a read gives the version written: %s, want %s", got, x.Version)
	}
	y := salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStep: salestest.Str("call")}))
	if y.Version == x.Version || dealNow(t, f, x.ID).Version != y.Version {
		t.Fatalf("an edit gives a new version: %s → %s", x.Version, y.Version)
	}
}

// TestDealMerge is the field-level merge of an edit made on an older
// version: the edits of other fields are kept, a field both changed to
// different values is a conflict, the same change is not.
func TestDealMerge(t *testing.T) {
	for _, tc := range []struct {
		name     string
		theirs   service.DealInput
		mine     service.DealInput
		conflict []string
		want     func(model.DealView) bool
	}{
		{"different fields are both kept",
			service.DealInput{SourceDetail: salestest.Str("theirs")}, service.DealInput{NextStep: salestest.Str("mine")}, nil,
			func(x model.DealView) bool { return x.SourceDetail == "theirs" && x.NextStep == "mine" }},
		{"the same field to another value is a conflict",
			service.DealInput{NextStep: salestest.Str("theirs")}, service.DealInput{NextStep: salestest.Str("mine")}, []string{"next_step"},
			func(x model.DealView) bool { return x.NextStep == "theirs" }},
		{"the same change is no conflict",
			service.DealInput{NextStep: salestest.Str("same")}, service.DealInput{NextStep: salestest.Str("same")}, nil,
			func(x model.DealView) bool { return x.NextStep == "same" }},
		{"a number and a list are separate fields",
			service.DealInput{Amount: fp(10)}, service.DealInput{Labels: sp("hot")}, nil,
			func(x model.DealView) bool { return x.Amount == 10 && slices.Equal(x.Labels, []string{"hot"}) }},
		{"one clash among several fields refuses the edit",
			service.DealInput{Amount: fp(10)}, service.DealInput{Amount: fp(20), NextStep: salestest.Str("mine")}, []string{"amount"},
			func(x model.DealView) bool { return x.Amount == 10 && x.NextStep == "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := salestest.New(t)
			x := openDeal(t, f)
			salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("kate", x.ID, tc.theirs))
			tc.mine.BaseVersion = x.Version
			_, err := f.Svc.UpdateDeal("tim", x.ID, tc.mine)
			if tc.conflict == nil && err != nil {
				t.Fatalf("want a merge, got %v", err)
			}
			if tc.conflict != nil {
				c, ok := service.AsConflict(err)
				if !ok {
					t.Fatalf("want a conflict, got %v", err)
				}
				if !slices.Equal(c.Fields, tc.conflict) || c.By != "kate" || c.Version != dealNow(t, f, x.ID).Version {
					t.Fatalf("conflict %+v", c)
				}
				if cur, ok := c.Current.(model.DealView); !ok || cur.ID != x.ID {
					t.Fatalf("the conflict carries the current deal: %#v", c.Current)
				}
			}
			if got := dealNow(t, f, x.ID); !tc.want(got) {
				t.Fatalf("deal after: %+v", got.Deal)
			}
		})
	}
}

func TestEditOnCurrentVersionAndUnknownVersion(t *testing.T) {
	f := salestest.New(t)
	x := openDeal(t, f)
	y := salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStep: salestest.Str("a"), BaseVersion: x.Version}))
	salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStep: salestest.Str("b"), BaseVersion: y.Version}))
	// A version no store wrote cannot be merged on: the edit is refused
	// rather than guessed.
	_, err := f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStep: salestest.Str("c"), BaseVersion: "0123456789012345678901234567890123456789"})
	if _, ok := service.AsConflict(err); !ok {
		t.Fatalf("want a conflict on an unknown version, got %v", err)
	}
}

func TestCompanyPersonAndFieldsMerge(t *testing.T) {
	f := salestest.New(t)
	co, anna := acme(t, f)
	acc := salestest.Must[service.AccountDetail](t)(f.Svc.Account(co.ID))
	if acc.Company.Version == "" {
		t.Fatal("the company page carries the version")
	}
	salestest.Must[model.Company](t)(f.Svc.UpdateCompany("kate", co.ID, service.CompanyInput{Domain: salestest.Str("acme.io")}))
	c := salestest.Must[model.Company](t)(f.Svc.UpdateCompany("tim", co.ID, service.CompanyInput{Country: salestest.Str("DE"), BaseVersion: acc.Company.Version}))
	if c.Domain != "acme.io" || c.Country != "DE" || c.Version == "" {
		t.Fatalf("company merged %+v", c)
	}
	if _, err := f.Svc.UpdateCompany("tim", co.ID, service.CompanyInput{Domain: salestest.Str("acme.com"), BaseVersion: acc.Company.Version}); err == nil {
		t.Fatal("a domain changed by both is a conflict")
	}
	con := salestest.Must[service.ContactDetail](t)(f.Svc.Contact(anna.ID))
	salestest.Must[model.Person](t)(f.Svc.UpdatePerson("kate", anna.ID, service.PersonInput{Title: salestest.Str("CTO")}))
	if _, err := f.Svc.UpdatePerson("tim", anna.ID, service.PersonInput{Title: salestest.Str("CEO"), BaseVersion: con.Person.Version}); err == nil {
		t.Fatal("a title changed by both is a conflict")
	}
	p := salestest.Must[model.Person](t)(f.Svc.UpdatePerson("tim", anna.ID, service.PersonInput{Phone: salestest.Str("+1"), BaseVersion: con.Person.Version}))
	if p.Title != "CTO" || p.Phone != "+1" {
		t.Fatalf("person merged %+v", p)
	}
}

// TestConcurrentEditsOfOneDeal reproduces R10-2: two tabs edit different
// fields of one deal at the same moment, without versions; both changes
// stay every time.
func TestConcurrentEditsOfOneDeal(t *testing.T) {
	f := salestest.New(t)
	x := openDeal(t, f)
	for i := range 50 {
		var wg sync.WaitGroup
		ns, sd := fmt.Sprintf("ns-%d", i), fmt.Sprintf("sd-%d", i)
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStep: &ns}); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := f.Svc.UpdateDeal("kate", x.ID, service.DealInput{SourceDetail: &sd}); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		if got := dealNow(t, f, x.ID); got.NextStep != ns || got.SourceDetail != sd {
			t.Fatalf("round %d: %s %s", i, got.NextStep, got.SourceDetail)
		}
	}
}

// TestRemindTickKeepsAConcurrentEdit: the reminders tick only marks
// reminders; an edit of the same deal or activity is never written over.
func TestRemindTickKeepsAConcurrentEdit(t *testing.T) {
	f := salestest.New(t)
	x := openDeal(t, f)
	past := f.Svc.Now().UTC().Add(-24 * time.Hour)
	day := past.Format("2006-01-02")
	salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{NextStepAt: &day}))
	remind := past.Format(time.RFC3339)
	a := salestest.Must[model.Activity](t)(f.Svc.CreateActivity("tim", service.ActivityInput{Subject: salestest.Str("Call"), DealID: &x.ID, RemindAt: &remind}))
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(2)
		go func() {
			defer wg.Done()
			s := fmt.Sprintf("edit-%d", i)
			if _, err := f.Svc.UpdateDeal("tim", x.ID, service.DealInput{SourceDetail: &s}); err != nil {
				t.Error(err)
			}
			if _, err := f.Svc.UpdateActivity("tim", a.ID, service.ActivityInput{Note: &s}); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := f.Svc.RemindTick(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	got := dealNow(t, f, x.ID)
	if !slices.Contains(lastEdits(20), got.SourceDetail) {
		t.Fatalf("source detail %q", got.SourceDetail)
	}
	if got.NextStepRemindedFor != day {
		t.Fatalf("the tick marked the next step: %+v", got.Deal)
	}
	d := f.Store.Data()
	for _, y := range d.CRM.Activities {
		if y.ID == a.ID && (y.RemindedAt == "" || y.Note == "") {
			t.Fatalf("activity %+v", y)
		}
	}
	// An edit right before a tick stays.
	s := "final"
	salestest.Must[model.DealView](t)(f.Svc.UpdateDeal("tim", x.ID, service.DealInput{SourceDetail: &s}))
	if _, err := f.Svc.RemindTick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if dealNow(t, f, x.ID).SourceDetail != "final" {
		t.Fatal("the tick wrote over an edit")
	}
}

func lastEdits(n int) []string {
	out := make([]string, n)
	for i := range n {
		out[i] = fmt.Sprintf("edit-%d", i)
	}
	return out
}

// TestUpdateIsAtomic: a read-modify-write through Store.Update sees every
// write before it, so counting by Update never loses an increment.
func TestUpdateIsAtomic(t *testing.T) {
	f := salestest.New(t)
	x := openDeal(t, f)
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := f.Store.Update("tim", "count", func(d *model.Dataset) (store.Change, error) {
				for _, y := range d.CRM.Deals {
					if y.ID == x.ID {
						y.ContractMonths++
						return store.Change{CRM: store.CRMChange{Deals: []model.Deal{y}}}, nil
					}
				}
				return store.Change{}, fmt.Errorf("no deal")
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := dealNow(t, f, x.ID).ContractMonths; got != 30 {
		t.Fatalf("30 increments, got %d", got)
	}
}
