package api_test

import (
	"net/http"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Enrolling a CRM list: the filter in the query string picks the companies,
// a dry run only counts, and the companies that cannot start are named with
// the reason.
func TestEnrolACRMListInAPlaybook(t *testing.T) {
	f := salestest.New(t)
	f.V3(t)
	mk := func(name, segment string) model.Company {
		return salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str(name), Segment: salestest.Str(segment)}))
	}
	acme, beta, empty, other := mk("Acme", "dream100"), mk("Beta", "dream100"), mk("Empty", "dream100"), mk("Other", "integrator")
	for _, c := range []model.Company{acme, beta, other} {
		salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Ann " + c.Name), CompanyID: salestest.Str(c.ID),
			Role: salestest.Str("champion"), Email: salestest.Str("ann@" + c.Name + ".com")}))
	}
	if _, err := f.Svc.SavePlaybook("tim", "touch", "name: Touch\napplies_to: {manual: true}\nsteps:\n  - id: w\n    wait: 2d\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.StartSequence("tim", beta.ID, "touch"); err != nil {
		t.Fatal(err)
	}
	srv := serve(t, f, service.Visitor{Login: "tim", CanRead: true, CanWrite: true})

	code, out := call(t, srv, "POST", "/api/sequences/enrol?segment=dream100", map[string]any{"playbook": "touch", "dry_run": true})
	if code != http.StatusOK || len(out["started"].([]any)) != 1 || len(out["skipped"].([]any)) != 2 {
		t.Fatalf("a dry run of Dream 100: Acme would start, Beta and Empty not: %d %v", code, out)
	}
	if c := out["counts"].(map[string]any); c["already in a sequence"] != 1.0 || c["nobody left to work through"] != 1.0 {
		t.Fatalf("the reasons are counted: %v", c)
	}
	for _, q := range f.Store.Data().Sequences {
		if q.CompanyID == acme.ID {
			t.Fatal("a dry run starts nothing")
		}
	}

	code, out = call(t, srv, "POST", "/api/sequences/enrol?segment=dream100", map[string]any{"playbook": "touch"})
	if code != http.StatusOK || out["started"].([]any)[0].(map[string]any)["company_id"] != acme.ID {
		t.Fatalf("Acme starts: %d %v", code, out)
	}
	started := 0
	for _, q := range f.Store.Data().Sequences {
		if q.Status == model.SeqActive {
			started++
		}
		if q.CompanyID == other.ID || q.CompanyID == empty.ID {
			t.Fatalf("only the list's companies start: %+v", q)
		}
	}
	if started != 2 {
		t.Fatalf("Acme and Beta run: %d", started)
	}

	if code, _ := call(t, srv, "POST", "/api/sequences/enrol", map[string]any{"playbook": "nope", "company_ids": []string{acme.ID}}); code != http.StatusNotFound {
		t.Fatalf("an unknown playbook: %d", code)
	}
	reader := serve(t, f, service.Visitor{Login: "ro", CanRead: true})
	if code, _ := call(t, reader, "POST", "/api/sequences/enrol", map[string]any{"playbook": "touch", "company_ids": []string{other.ID}}); code != http.StatusForbidden {
		t.Fatalf("a reader enrols nothing: %d", code)
	}
}
