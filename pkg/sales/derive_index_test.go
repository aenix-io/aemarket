package sales

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// indexFixture is a dataset with signals of every shape: about a company,
// about one of its people, about a person filed under another company, and
// about a person with no company.
func indexFixture(companies, people, signals int, seed int64) Dataset {
	r := rand.New(rand.NewSource(seed))
	d := Dataset{Settings: DefaultSettings()}
	for i := 0; i < companies; i++ {
		d.Companies = append(d.Companies, company(fmt.Sprintf("c%03d", i)))
	}
	for i := 0; i < people; i++ {
		co := ""
		if r.Intn(5) > 0 {
			co = d.Companies[r.Intn(companies)].ID
		}
		d.People = append(d.People, person(fmt.Sprintf("p%04d", i), co))
	}
	for i := 0; i < signals; i++ {
		s := Signal{ID: fmt.Sprintf("s%04d", i), At: fmt.Sprintf("2026-11-%02d", 1+r.Intn(28)), Title: "t", Relevance: r.Intn(4), Category: "post"}
		switch r.Intn(4) {
		case 0:
			s.CompanyID = d.Companies[r.Intn(companies)].ID
		case 1:
			p := d.People[r.Intn(people)]
			s.PersonID, s.CompanyID = p.ID, p.CompanyID
		case 2:
			s.PersonID, s.CompanyID = d.People[r.Intn(people)].ID, d.Companies[r.Intn(companies)].ID
		default:
			s.PersonID = d.People[r.Intn(people)].ID
		}
		d.Signals = append(d.Signals, s)
	}
	for i := 0; i < 20; i++ {
		d.Content = append(d.Content, Content{ID: fmt.Sprintf("x%02d", i), PersonIDs: []string{d.People[r.Intn(people)].ID}, CompanyIDs: []string{d.Companies[r.Intn(companies)].ID}})
	}
	return d
}

// The index gives every company and person exactly the signals the old
// full scans picked, in the same order.
func TestSignalIndexMatchesTheScan(t *testing.T) {
	d := indexFixture(30, 400, 900, 7)
	ix := indexSignals(d.Signals)
	targets := newTargetSet(d.Content)
	staff := map[string][]PersonView{}
	in := map[string]map[string]bool{}
	for _, p := range d.People {
		if p.CompanyID != "" {
			staff[p.CompanyID] = append(staff[p.CompanyID], PersonView{Person: p})
			if in[p.CompanyID] == nil {
				in[p.CompanyID] = map[string]bool{}
			}
			in[p.CompanyID][p.ID] = true
		}
	}
	for _, c := range d.Companies {
		var want, wantOwn []Signal
		for _, s := range d.Signals {
			if s.CompanyID == c.ID || (s.CompanyID == "" && in[c.ID][s.PersonID]) {
				want = append(want, s)
			}
			if s.CompanyID == c.ID {
				wantOwn = append(wantOwn, s)
			}
		}
		if got := ix.forCompany(d.Signals, c.ID, staff[c.ID]); !reflect.DeepEqual(orEmpty(got), orEmpty(want)) {
			t.Fatalf("company %s: got %d signals, want %d", c.ID, len(got), len(want))
		}
		if got := ix.ofCompany(d.Signals, c.ID); !reflect.DeepEqual(orEmpty(got), orEmpty(wantOwn)) {
			t.Fatalf("company %s own: got %d, want %d", c.ID, len(got), len(wantOwn))
		}
		scan := false
		for _, x := range d.Content {
			scan = scan || x.Targets(c.ID)
		}
		if targets.any(c.ID) != scan {
			t.Fatalf("company %s targeted: index %v, scan %v", c.ID, !scan, scan)
		}
	}
	byID := map[string]*Company{}
	for i := range d.Companies {
		byID[d.Companies[i].ID] = &d.Companies[i]
	}
	for _, p := range d.People {
		co := byID[p.CompanyID]
		var want []Signal
		for _, s := range d.Signals {
			if s.PersonID == p.ID || (co != nil && s.CompanyID == co.ID && s.PersonID == "") {
				want = append(want, s)
			}
		}
		if got := ix.forPerson(d.Signals, p.ID, co); !reflect.DeepEqual(orEmpty(got), orEmpty(want)) {
			t.Fatalf("person %s: got %d signals, want %d", p.ID, len(got), len(want))
		}
	}
}

// The history of Progress reads the same people and companies from the
// core derivation as from the full one.
func TestDeriveCoreAgreesWithDerive(t *testing.T) {
	d := indexFixture(20, 150, 300, 3)
	for i, p := range d.People {
		if i%3 == 0 {
			d.Touches = append(d.Touches, touch(fmt.Sprintf("t%03d", i), p.ID, p.CompanyID, "comment", "2026-11-20"))
		}
	}
	full := Derive(d, day)
	core, _ := deriveCore(d, day)
	if !reflect.DeepEqual(full.People, core.People) || !reflect.DeepEqual(full.Companies, core.Companies) || !reflect.DeepEqual(full.Excluded, core.Excluded) {
		t.Fatal("deriveCore and Derive disagree on people or companies")
	}
}

func BenchmarkDerive(b *testing.B) {
	for _, n := range []int{1, 3} {
		d := indexFixture(1600*n, 8400*n, 2000*n, 1)
		b.Run(fmt.Sprintf("x%d", n), func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				Derive(d, day)
			}
		})
	}
}
