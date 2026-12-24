package portal_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	model "github.com/aenix-io/aemarket/pkg/portal"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// rewrite changes a stored membership behind the module's back.
func (w *world) rewrite(id string, change func(*model.Membership)) {
	w.t.Helper()
	for _, s := range salestest.Must[[]portal.SpaceView](w.t)(w.m.Spaces()) {
		for _, v := range s.Members {
			if v.ID != id {
				continue
			}
			x := v.Membership
			change(&x)
			raw := salestest.Must[[]byte](w.t)(yaml.Marshal(x))
			if err := w.Store.DB().Commit("tim", "rewrite an access", gitWrite("portal/members/"+id+".yaml", string(raw)), nil); err != nil {
				w.t.Fatal(err)
			}
			return
		}
	}
	w.t.Fatalf("no membership %s", id)
}

// TestStrangeNames: a name the CRM accepts reaches the portal as one line of
// a length it takes, and nobody else's delivery waits for it.
func TestStrangeNames(t *testing.T) {
	w := setup(t)
	a, b := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
	p := access.Policy{Admins: []string{"tim"}, Users: map[string]access.User{"tim": {GitHub: "tim"}, "vera": {Name: strings.Repeat("в", 80), Emails: []string{"vera@seller"}}},
		Bindings: []access.Binding{{Role: "portal", Users: []string{"vera"}}}}
	if err := w.Store.SetPolicy("tim", p); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{
		"Anna\nKeller":           "Anna Keller",
		"Anna\x00\x7f":           "Anna",
		strings.Repeat("я", 301): strings.Repeat("я", 300),
	} {
		if _, err := w.Svc.UpdatePerson("tim", w.anna.ID, service.PersonInput{Name: &name}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Svc.UpdateCompany("tim", w.acme.ID, service.CompanyInput{Name: &name}); err != nil {
			t.Fatal(err)
		}
		w.now = w.now.Add(time.Minute)
		w.tick()
		if got := w.portal.member(a.ID)["name"]; got != want {
			t.Errorf("the person %q arrived as %q", name, got)
		}
		org := w.portal.organization(a.SpaceID)
		if org["name"] != want || org["contact_name"] == "" || org["contact_email"] != "" {
			t.Errorf("the company %q arrived as %v", name, org)
		}
		if l := w.m.Links()[0]; l.State != "ok" || len(l.Refused) != 0 || w.portal.member(b.ID) == nil {
			t.Errorf("%q: the link is %+v", name, l)
		}
	}
}

// TestRefusedRecord: a record the portal does not take is named, the others
// are delivered, and a closing goes through.
func TestRefusedRecord(t *testing.T) {
	w := setup(t)
	a, b := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
	w.rewrite(a.ID, func(x *model.Membership) { x.Email = "Anna@acme.example" })
	carl := w.invite(w.person("Carl", "carl@acme.example", w.acme.ID))
	w.tick()
	l := w.m.Links()[0]
	if l.State != "ok" || l.Unavailable || len(l.Refused) != 1 {
		t.Fatalf("the link is %+v", l)
	}
	if r := l.Refused[0]; r.Kind != "member" || r.Name != "Anna" || r.Organization != "Acme" || r.Reason == "" {
		t.Errorf("the refusal is %+v", r)
	}
	if w.portal.member(carl.ID) == nil || w.portal.member(a.ID)["email"] != "anna@acme.example" {
		t.Error("the refused record stopped the others, or replaced the good one")
	}
	if m := salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", b.ID)); m.ConfirmedAt == "" || w.portal.member(b.ID) != nil {
		t.Errorf("the closing waits: %+v", m)
	}
	if m := salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", a.ID)); m.ConfirmedAt == "" || w.portal.member(a.ID) != nil {
		t.Errorf("the access of the refused record does not close: %+v", m)
	}
	if l := w.m.Links()[0]; len(l.Refused) != 0 {
		t.Errorf("the refusal stays: %+v", l.Refused)
	}
}

// TestRefusedClosing: a closing the portal does not take keeps no other one
// waiting, and the delivery after it takes the guest out.
func TestRefusedClosing(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusInternalServerError} {
		w := setup(t)
		ids := []string{w.invite(w.anna).ID, w.invite(w.boris, portal.WarnFreeMail).ID, w.invite(w.person("Carl", "carl@acme.example", w.acme.ID)).ID}
		w.portal.set(func() { w.portal.down = true })
		for _, id := range ids {
			salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", id))
		}
		deaf := ids[1]
		w.portal.set(func() { w.portal.down, w.portal.deaf = false, map[string]int{deaf: status} })
		err := w.m.Tick(t.Context())
		if (err != nil) != (status == http.StatusInternalServerError) {
			t.Errorf("%d: %v", status, err)
		}
		for _, id := range ids {
			open := w.portal.member(id) != nil
			if waits := id == deaf && status == http.StatusInternalServerError; open != waits || w.view(id).Unconfirmed != waits {
				t.Errorf("%d: %s is open at the portal: %v, unconfirmed: %v", status, id, open, w.view(id).Unconfirmed)
			}
		}
	}
}

// TestReplaceAfterMerge: an access made for a card that was merged into
// another one belongs to the person who stays.
func TestReplaceAfterMerge(t *testing.T) {
	w := setup(t)
	old := w.invite(w.anna)
	twin := w.person("Anna K", "anna.k@acme.example", w.acme.ID)
	if _, err := w.Svc.Merge("tim", service.MergeInput{Kind: "person", KeepID: twin.ID, OtherID: w.anna.ID}); err != nil {
		t.Fatal(err)
	}
	kept := salestest.Must[sales.Person](t)(personOf(w, twin.ID))
	kept.Email = "anna.k@acme.example"
	if _, err := w.Svc.UpdatePerson("tim", kept.ID, service.PersonInput{Email: &kept.Email}); err != nil {
		t.Fatal(err)
	}
	if v := w.view(old.ID); v.PersonID != twin.ID || v.CardEmail != kept.Email {
		t.Errorf("the tab shows the access as %s's, with the card's address %q", v.PersonID, v.CardEmail)
	}
	in := w.invitation(kept)
	if _, err := w.m.Invite(t.Context(), "vera", in); code(err) != "addressChanged" {
		t.Fatalf("a second access of one person: %v", err)
	}
	in.Replace = true
	fresh := salestest.Must[model.Membership](t)(w.m.Invite(t.Context(), "vera", in))
	if v := w.view(old.ID); v.Reason != model.ReasonReplaced || w.portal.member(old.ID) != nil || w.portal.member(fresh.ID) == nil {
		t.Errorf("the old address is still open: %+v", v)
	}
}

// TestProposalSaysEverything: an assistant can put into an invitation only
// what its tool describes, and the employee reads all that happens.
func TestProposalSaysEverything(t *testing.T) {
	w := setup(t)
	vera := assistant.Caller{Login: "vera", Portal: true}
	actions := map[string]assistant.Action{}
	for _, a := range w.m.Actions() {
		actions[a.Name] = a
	}
	invite := map[string]any{"company_id": w.acme.ID, "person_id": w.boris.ID, "email": "boris@gmail.com", "face": "client", "confirmed_warnings": []string{"free_mail"}}
	say := func(action string, in map[string]any) (string, error) {
		return actions[action].Summarize(vera, salestest.Must[json.RawMessage](t)(json.Marshal(in)))
	}
	for field, v := range map[string]any{"responsible": "ed", "title": "CEO of everything", "language": "ru", "replace": true} {
		in := map[string]any{field: v}
		for k, v := range invite {
			in[k] = v
		}
		if got, err := say("portal_invite", in); err == nil {
			t.Errorf("a hidden %s was accepted: %s", field, got)
		}
		if _, err := actions["portal_invite"].Apply(t.Context(), vera, salestest.Must[json.RawMessage](t)(json.Marshal(in))); err == nil {
			t.Errorf("a hidden %s was applied", field)
		}
	}
	has := func(what, text string, err error, words ...string) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range words {
			if !strings.Contains(text, s) {
				t.Errorf("%s does not say %q: %s", what, s, text)
			}
		}
	}
	text, err := say("portal_invite", invite)
	has("the first invitation", text, err, "Boris (boris@gmail.com) of Acme to the client portal until 1 March 2027", "90 days", "sends a letter", "will see Vera Sales as their contact", "in English",
		"public mail provider", "Applying confirms it")
	x := w.invite(w.anna)
	if _, err := w.m.SetSpace(t.Context(), "vera", x.SpaceID, portal.SpaceChange{Responsible: str("tim"), Language: str("ru")}); err != nil {
		t.Fatal(err)
	}
	invite["days"] = 30
	text, err = say("portal_invite", invite)
	has("a later invitation", text, err, "30 days", "go on seeing Tim Admin", "in Russian")
	text, err = say("portal_extend", map[string]any{"member_id": x.ID, "days": 200})
	has("an extension", text, err, "Extend the access of Anna (anna@acme.example) of Acme to the client portal from 1 March 2027 to", "200 days")
	w.now = x.Expires().Add(time.Hour)
	text, err = say("portal_extend", map[string]any{"member_id": x.ID})
	has("an extension of an ended access", text, err, "Open again", "90 days", "usual term")
}

// TestImpossibleVersion: a portal that reports a version the CRM never gave
// changes nothing here, and every access can still be closed.
func TestImpossibleVersion(t *testing.T) {
	for _, version := range []int64{math.MaxInt64, math.MaxInt64 - 1, 2000, 0, -1, math.MinInt64} {
		for _, mark := range []string{"known", "unknown"} {
			t.Run(fmt.Sprint(version, mark), func(t *testing.T) {
				w := setup(t)
				x, y := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
				w.portal.set(func() {
					if mark == "unknown" {
						w.portal.mark = mark
					}
					r := w.portal.records["member "+x.ID]
					r.Version = version
					w.portal.records["member "+x.ID] = r
				})
				if err := w.m.Tick(t.Context()); err == nil || !strings.Contains(err.Error(), "never gave it") {
					t.Fatalf("the version was believed: %v", err)
				}
				if l := w.m.Links()[0]; l.Difference != nil || l.State != "failing" {
					t.Errorf("an administrator is asked to confirm it: %+v", l)
				}
				for _, id := range []string{x.ID, y.ID} {
					if m := salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", id)); m.ConfirmedAt == "" || m.Version != 2 || w.portal.member(id) != nil {
						t.Errorf("the access does not close: %+v", m)
					}
				}
			})
		}
	}
	// The same for a closing that is reported.
	w := setup(t)
	x := w.invite(w.anna)
	w.portal.set(func() {
		w.portal.mark = "unknown"
		delete(w.portal.records, "member "+x.ID)
		w.portal.revoked[x.ID] = math.MaxInt64
	})
	if err := w.m.Tick(t.Context()); err == nil || !strings.Contains(err.Error(), "never gave it") {
		t.Errorf("the closing's version was believed: %v", err)
	}
}

// TestVersionAtTheEnd: also a record whose version was already pushed to the
// end of the range, or around it, closes, and keeps no other from closing.
func TestVersionAtTheEnd(t *testing.T) {
	for _, version := range []int64{math.MaxInt64, -5} {
		w := setup(t)
		x, y := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
		w.rewrite(x.ID, func(m *model.Membership) { m.Version = version })
		for _, id := range []string{y.ID, x.ID} {
			m, err := w.m.Close(t.Context(), "vera", id)
			if err != nil || m.State != model.MemberRevoked || m.Version < 1 {
				t.Errorf("version %d: %+v, %v", version, m, err)
			}
			if m.ConfirmedAt == "" || w.portal.member(id) != nil {
				t.Errorf("version %d: the portal still lets %s in", version, id)
			}
		}
	}
}
