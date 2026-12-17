package service_test

import (
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
)

// The view is derived once per data version and day: a second read shares
// it, a write or a new day derives it again.
func TestViewIsKeptUntilTheDataChanges(t *testing.T) {
	f := salestest.New(t)
	salestest.Must[any](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Segment: salestest.Str("dream100")}))
	v1, k1 := f.Svc.ViewKeyed()
	v2, k2 := f.Svc.ViewKeyed()
	if k1 != k2 || &v1.Companies[0] != &v2.Companies[0] {
		t.Fatalf("a second read derives again: %s %s", k1, k2)
	}
	if k := f.Svc.DataKey(); k != k1 {
		t.Fatalf("the data key %s differs from the view's %s", k, k1)
	}
	dir1, dk1 := f.Svc.DirectoryKeyed()
	if len(dir1.Companies) != 1 || dk1 != k1 {
		t.Fatalf("directory: %v %s", dir1, dk1)
	}
	p1, _ := f.Svc.Progress("dream100", 4)

	salestest.Must[any](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Beta"), Segment: salestest.Str("dream100")}))
	v3, k3 := f.Svc.ViewKeyed()
	if k3 == k1 || len(v3.Companies) != 2 {
		t.Fatalf("after a write: key %s, %d companies", k3, len(v3.Companies))
	}
	if dir, _ := f.Svc.DirectoryKeyed(); len(dir.Companies) != 2 {
		t.Fatalf("the directory after a write: %d", len(dir.Companies))
	}
	if p2, _ := f.Svc.Progress("dream100", 4); p2.Now.Companies != p1.Now.Companies+1 {
		t.Fatalf("progress after a write: %d then %d", p1.Now.Companies, p2.Now.Companies)
	}

	f.Svc.Now = func() time.Time { return salestest.Today.AddDate(0, 0, 1) }
	if _, k4 := f.Svc.ViewKeyed(); k4 == k3 {
		t.Fatal("a new day derives again")
	}
}
