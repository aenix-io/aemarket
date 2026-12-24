package portal_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/portal"
	"github.com/aenix-io/aemarket/pkg/sales"
)

func asError(err error, into **portal.Error) bool { return errors.As(err, into) }

// TestFieldLists: what the program sends is what projections.yaml lists.
func TestFieldLists(t *testing.T) {
	raw, err := os.ReadFile("projections.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var want map[string][]string
	if err := yaml.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	got := map[string][]string{}
	for kind, rec := range portal.Records {
		for f := range reflect.TypeOf(rec).Fields() {
			got[kind] = append(got[kind], f.Tag.Get("json"))
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("the structures have %v, the list %v", got, want)
	}
}

func TestInvite(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	if got := w.portal.member(x.ID); got["email"] != "anna@acme.example" || got["state"] != "invited" || got["name"] != "Anna" {
		t.Fatalf("the portal holds %v", got)
	}
	if want := salestest.Today.Add(90 * 24 * time.Hour).Format(time.RFC3339); x.ExpiresAt != want {
		t.Errorf("before a purchase the access lasts until %s, want %s", x.ExpiresAt, want)
	}
	org := w.portal.organization(x.SpaceID)
	want := map[string]string{"name": "Acme", "phase": "sale", "language": "en", "contact_name": "Vera Sales", "contact_title": "", "contact_email": "vera@seller.example"}
	if !reflect.DeepEqual(org, want) {
		t.Errorf("organization %v, want %v", org, want)
	}
	if strings.Contains(x.SpaceID, w.acme.ID) {
		t.Error("the key guests see is the CRM's id")
	}
	// The first sign-in, as the portal reports it.
	w.portal.set(func() { w.portal.joined[x.ID] = "2026-12-01T11:00:00Z" })
	w.tick()
	if v := w.view(x.ID); v.State != model.MemberActive || v.JoinedAt == "" {
		t.Errorf("after the sign-in: %+v", v)
	}
	w.tick()
	if got := w.portal.member(x.ID); got["state"] != "active" {
		t.Errorf("the portal holds %v", got)
	}
}

func (w *world) win() {
	w.t.Helper()
	p := salestest.Must[sales.Pipeline](w.t)(w.Svc.CreatePipeline("tim", service.PipelineInput{Name: str("Sales"), Stages: &[]service.StageInput{
		{Name: str("Open")}, {Name: str("Won"), Kind: str("won")}, {Name: str("Lost"), Kind: str("lost")}}}))
	d := salestest.Must[sales.DealView](w.t)(w.Svc.CreateDeal("tim", service.DealInput{Title: str("Platform"), CompanyID: &w.acme.ID, PipelineID: p.ID}))
	if _, err := w.Svc.WinDeal("tim", d.ID); err != nil {
		w.t.Fatal(err)
	}
}

// TestTerms: a client gets a year, and winning the deal moves the space
// into the project phase by itself.
func TestTerms(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	w.win()
	w.tick()
	if org := w.portal.organization(x.SpaceID); org["phase"] != "project" {
		t.Errorf("the phase is %s", org["phase"])
	}
	y := w.invite(w.boris, portal.WarnFreeMail)
	if want := salestest.Today.Add(365 * 24 * time.Hour).Format(time.RFC3339); y.ExpiresAt != want {
		t.Errorf("a client's access lasts until %s, want %s", y.ExpiresAt, want)
	}
	z := salestest.Must[model.Membership](t)(w.m.Extend(t.Context(), "vera", x.ID, 0))
	if z.ExpiresAt != y.ExpiresAt || w.portal.member(x.ID)["expires_at"] != z.ExpiresAt {
		t.Errorf("extended until %s, the portal has %v", z.ExpiresAt, w.portal.member(x.ID))
	}
	if _, err := w.m.Extend(t.Context(), "vera", x.ID, 10); code(err) != "notLonger" {
		t.Errorf("an extension that shortens: %v", err)
	}
	if _, err := w.m.Extend(t.Context(), "vera", x.ID, 400); code(err) != "badTerm" {
		t.Errorf("400 days: %v", err)
	}
}

func TestInviteRefusals(t *testing.T) {
	w := setup(t)
	carl := w.person("Carl", "carl@elsewhere.example", w.acme.ID)
	nobody := w.person("Nobody", "", w.acme.ID)
	other := salestest.Must[sales.Company](t)(w.Svc.CreateCompany("tim", service.CompanyInput{Name: str("Other"), Segment: str("other")}))
	dan := w.person("Dan", "dan@other.example", other.ID)
	with := func(p sales.Person, change func(*portal.Invitation)) portal.Invitation {
		in := w.invitation(p)
		change(&in)
		return in
	}
	for _, c := range []struct {
		name string
		in   portal.Invitation
		by   string
		want string
	}{
		{"a public mail provider", w.invitation(w.boris), "vera", "confirmAddress"},
		{"another domain", w.invitation(carl), "vera", "confirmAddress"},
		{"the wrong warning confirmed", w.invitation(carl, portal.WarnFreeMail), "vera", "confirmAddress"},
		{"a company without a domain", w.invitation(dan), "vera", "confirmAddress"},
		{"no address", w.invitation(nobody), "vera", "noAddress"},
		{"an address that was changed meanwhile", with(w.anna, func(in *portal.Invitation) { in.Email = "old@acme.example" }), "vera", "addressMoved"},
		{"a person of another company", with(w.anna, func(in *portal.Invitation) { in.CompanyID = other.ID }), "vera", "personElsewhere"},
		{"a face that is not connected", with(w.anna, func(in *portal.Invitation) { in.Face = model.Partner }), "vera", "portalNotConnected"},
		{"a responsible employee without the right", w.invitation(w.anna), "ed", "noResponsible"},
		{"an unknown employee", with(w.anna, func(in *portal.Invitation) { in.Responsible = "ghost" }), "vera", "noResponsible"},
		{"too long a term", with(w.anna, func(in *portal.Invitation) { in.Days = 366 }), "vera", "badTerm"},
		{"another language", with(w.anna, func(in *portal.Invitation) { in.Language = "de" }), "vera", "badLanguage"},
		{"a position of two lines", with(w.anna, func(in *portal.Invitation) { in.Title = "CEO\r\nBcc: x" }), "vera", "badTitle"},
	} {
		if _, err := w.m.Invite(t.Context(), c.by, c.in); code(err) != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
	}
	if s := salestest.Must[[]portal.SpaceView](t)(w.m.Spaces()); len(s) != 0 {
		t.Errorf("a refusal left the spaces %+v", s)
	}
	var e *portal.Error
	if _, err := w.m.Invite(t.Context(), "vera", w.invitation(w.boris)); !asError(err, &e) || !slices.Equal(e.Warnings, []string{portal.WarnFreeMail}) {
		t.Errorf("the refusal does not name its warnings: %+v", e)
	}
	w.invite(w.anna)
	if _, err := w.m.Invite(t.Context(), "vera", w.invitation(w.anna)); code(err) != "alreadyMember" {
		t.Errorf("a second invitation: %v", err)
	}
}

// TestAddressIsFrozen: whoever edits the person's card does not get in. The
// mismatch is shown, and a new invitation closes the old access.
func TestAddressIsFrozen(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	if _, err := w.Svc.UpdatePerson("tim", w.anna.ID, service.PersonInput{Email: str("mallory@evil.example")}); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if got := w.portal.member(x.ID)["email"]; got != "anna@acme.example" {
		t.Fatalf("the sign-in moved to %s", got)
	}
	if v := w.view(x.ID); v.CardEmail != "mallory@evil.example" || v.Email != "anna@acme.example" {
		t.Errorf("the mismatch is not shown: %+v", v)
	}
	if _, err := w.Svc.UpdatePerson("tim", w.anna.ID, service.PersonInput{Email: str("anna.new@acme.example")}); err != nil {
		t.Fatal(err)
	}
	w.anna.Email = "anna.new@acme.example"
	if _, err := w.m.Invite(t.Context(), "vera", w.invitation(w.anna)); code(err) != "addressChanged" {
		t.Fatalf("an invitation to a new address: %v", err)
	}
	in := w.invitation(w.anna)
	in.Replace = true
	y := salestest.Must[model.Membership](t)(w.m.Invite(t.Context(), "vera", in))
	if w.portal.member(x.ID) != nil || w.portal.member(y.ID)["email"] != "anna.new@acme.example" {
		t.Errorf("the old access is still there: %v, %v", w.portal.member(x.ID), w.portal.member(y.ID))
	}
	if v := w.view(x.ID); v.State != model.MemberRevoked || v.Reason != model.ReasonReplaced || v.Unconfirmed {
		t.Errorf("the old access is %+v", v)
	}
}

// TestClose: "closed" is said only after the portal said it, and the module
// keeps telling a portal that does not answer.
func TestClose(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	w.portal.set(func() { w.portal.down = true })
	got := salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", x.ID))
	if got.State != model.MemberRevoked || got.ConfirmedAt != "" || !w.view(x.ID).Unconfirmed {
		t.Fatalf("closed before the portal answered: %+v", got)
	}
	if w.portal.member(x.ID) == nil {
		t.Fatal("the test's portal closed the access while it was down")
	}
	if l := w.m.Links()[0]; l.State != "failing" || l.Error == "" {
		t.Errorf("the link is %+v", l)
	}
	w.portal.set(func() { w.portal.down = false })
	w.tick()
	if v := w.view(x.ID); v.ConfirmedAt == "" || v.Unconfirmed || w.portal.member(x.ID) != nil {
		t.Errorf("after the portal came back: %+v", v)
	}
	if _, err := w.m.Extend(t.Context(), "vera", x.ID, 0); code(err) != "accessClosed" {
		t.Errorf("a closed access was extended: %v", err)
	}
	y := w.invite(w.anna)
	if y.ID == x.ID || w.portal.member(y.ID) == nil {
		t.Error("a new invitation does not open a new access")
	}
}

func TestCloseSpace(t *testing.T) {
	w := setup(t)
	x, y := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
	w.portal.set(func() { w.portal.down = true })
	if s := salestest.Must[model.Space](t)(w.m.CloseSpace(t.Context(), "vera", x.SpaceID)); s.State != model.SpaceClosing {
		t.Fatalf("the space is %s while the portal is down", s.State)
	}
	if _, err := w.m.Invite(t.Context(), "vera", w.invitation(w.anna)); code(err) != "spaceClosing" {
		t.Errorf("an invitation into a closing space: %v", err)
	}
	w.portal.set(func() { w.portal.down = false })
	w.tick()
	s := salestest.Must[portal.SpaceView](t)(w.m.Space(x.SpaceID))
	if s.State != model.SpaceClosed || w.portal.member(x.ID) != nil || w.portal.member(y.ID) != nil || len(w.portal.organization(x.SpaceID)) != 0 {
		t.Errorf("after the portal came back: %+v", s)
	}
	if z := w.invite(w.anna); z.SpaceID == x.SpaceID {
		t.Error("a closed space was opened again")
	}
}

// TestPeopleLeave: the table of what happens to an access with the person's
// record.
func TestPeopleLeave(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(w *world) error
		why  model.Reason
	}{
		{"left the company", func(w *world) error {
			_, err := w.Svc.MovePerson("tim", w.anna.ID, service.MoveInput{Employer: "Elsewhere"})
			return err
		}, model.ReasonLeft},
		{"was excluded", func(w *world) error {
			_, err := w.Svc.ExcludePerson("tim", w.anna.ID, service.ExcludeInput{Reason: string(sales.ExcludedWrongPerson)})
			return err
		}, model.ReasonExcluded},
		{"was deleted", func(w *world) error { return w.Svc.DeletePerson("tim", w.anna.ID) }, model.ReasonDeleted},
		{"the company was deleted", func(w *world) error {
			// A company with people is not deleted, so they go first.
			if err := w.Svc.DeletePerson("tim", w.boris.ID); err != nil {
				return err
			}
			if err := w.Svc.DeletePerson("tim", w.anna.ID); err != nil {
				return err
			}
			return w.Svc.DeleteCompany("tim", w.acme.ID)
		}, model.ReasonDeleted},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := setup(t)
			x := w.invite(w.anna)
			if err := c.do(w); err != nil {
				t.Fatal(err)
			}
			w.tick()
			v := w.view(x.ID)
			if v.State != model.MemberRevoked || v.Reason != c.why || v.ConfirmedAt == "" || w.portal.member(x.ID) != nil {
				t.Fatalf("the access is %+v", v)
			}
			if c.why == model.ReasonDeleted && v.Email != "" {
				t.Errorf("the address of a deleted person stays: %s", v.Email)
			}
			bell := w.Svc.Notifications("vera", true).Notifications
			if len(bell) != 1 || bell[0].Kind != sales.NotifyPortal || !strings.Contains(bell[0].Subject, "closed") {
				t.Errorf("the responsible employee's bell: %+v", bell)
			}
			w.tick()
			if n := len(w.Svc.Notifications("vera", true).Notifications); n != 1 {
				t.Errorf("%d notifications after another round", n)
			}
		})
	}
}

// TestMerges: a space follows the surviving company; two spaces hold the
// merge until an employee closes one; a merged person keeps their address.
func TestMerges(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	twin := salestest.Must[sales.Company](t)(w.Svc.CreateCompany("tim", service.CompanyInput{Name: str("Acme Holding"), Domain: str("acme-holding.example"), Segment: str("other")}))
	eve := w.person("Eve", "eve@acme-holding.example", twin.ID)
	y := w.invite(eve)
	merge := service.MergeInput{Kind: "company", KeepID: twin.ID, OtherID: w.acme.ID}
	if _, err := w.Svc.Merge("tim", merge); err == nil || !strings.Contains(err.Error(), "Close one of them") {
		t.Fatalf("two spaces were merged: %v", err)
	}
	if _, err := w.m.CloseSpace(t.Context(), "vera", y.SpaceID); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.Merge("tim", merge); err != nil {
		t.Fatal(err)
	}
	w.tick()
	s := salestest.Must[portal.SpaceView](t)(w.m.Space(x.SpaceID))
	if s.CompanyID != twin.ID || w.view(x.ID).State != model.MemberInvited || w.portal.organization(x.SpaceID)["name"] != "Acme Holding" {
		t.Fatalf("the space did not follow the company: %+v", s)
	}
	keep := w.person("Anna Smith", "anna.smith@acme-holding.example", twin.ID)
	if _, err := w.Svc.Merge("tim", service.MergeInput{Kind: "person", KeepID: keep.ID, OtherID: w.anna.ID, Choices: map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	w.tick()
	if got := w.portal.member(x.ID); got["email"] != "anna@acme.example" {
		t.Errorf("the merge moved the sign-in: %v", got)
	}
}

func TestExpiry(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	tasks := func() []sales.Activity {
		var out []sales.Activity
		for _, a := range w.Store.Data().CRM.Activities {
			if strings.HasPrefix(a.Subject, "Extend the access of Anna") {
				out = append(out, a)
			}
		}
		return out
	}
	w.now = w.now.Add(75 * 24 * time.Hour)
	w.tick()
	if n := len(tasks()); n != 0 {
		t.Fatalf("%d tasks fifteen days before the end", n)
	}
	w.now = w.now.Add(24*time.Hour + time.Minute)
	w.tick()
	w.tick()
	if ts := tasks(); len(ts) != 1 || ts[0].Owner != "vera" || ts[0].Due != "2027-03-01" || ts[0].CompanyID != w.acme.ID {
		t.Fatalf("tasks %+v", ts)
	}
	w.now = x.Expires()
	w.tick()
	if v := w.view(x.ID); v.State != model.MemberExpired || w.portal.member(x.ID) != nil {
		t.Fatalf("after the term: %+v, the portal holds %v", v, w.portal.member(x.ID))
	}
	// An extension opens what only expired.
	if _, err := w.m.Extend(t.Context(), "vera", x.ID, 30); err != nil {
		t.Fatal(err)
	}
	if w.portal.member(x.ID) == nil {
		t.Error("the extension did not open the access")
	}
}

// TestResponsibleLosesRight: guests stay, an administrator is asked, and
// nobody new is invited until another employee answers.
func TestResponsibleLosesRight(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	w.policy() // Vera is out
	w.tick()
	w.tick()
	if w.portal.member(x.ID) == nil || w.portal.organization(x.SpaceID)["contact_name"] != "" {
		t.Errorf("the guest lost access, or still sees the former employee: %v", w.portal.organization(x.SpaceID))
	}
	asked := 0
	for _, a := range w.Store.Data().CRM.Activities {
		if a.Owner == "tim" && strings.HasPrefix(a.Subject, "Name who answers") {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("the administrator got %d tasks", asked)
	}
	if _, err := w.m.Invite(t.Context(), "tim", w.invitation(w.boris, portal.WarnFreeMail)); code(err) != "noResponsible" {
		t.Errorf("an invitation without a responsible employee: %v", err)
	}
	if _, err := w.m.SetSpace(t.Context(), "tim", x.SpaceID, portal.SpaceChange{Responsible: str("tim"), Title: str("Director"), Language: str("ru")}); err != nil {
		t.Fatal(err)
	}
	if org := w.portal.organization(x.SpaceID); org["contact_name"] != "Tim Admin" || org["contact_title"] != "Director" || org["language"] != "ru" {
		t.Errorf("organization %v", org)
	}
	if _, err := w.m.Invite(t.Context(), "tim", w.invitation(w.boris, portal.WarnFreeMail)); err != nil {
		t.Errorf("after a new employee was named: %v", err)
	}
}

// TestCertificate: a portal with another certificate, or without TLS, never
// sees the key.
func TestCertificate(t *testing.T) {
	w := setup(t)
	impostor := newFakePortal(t)
	good, bad := w.portal.config(), impostor.config()
	bad.CAFile = writeOther(t)
	m := w.module(bad)
	if err := m.Tick(t.Context()); err == nil || !strings.Contains(err.Error(), "certificate") {
		t.Fatalf("a foreign certificate: %v", err)
	}
	if len(impostor.calls) != 0 {
		t.Errorf("the impostor was called: %v", impostor.calls)
	}
	good.URL = strings.Replace(good.URL, "https://", "http://", 1)
	if _, err := portal.New(portal.Config{Links: map[model.Face]portal.LinkConfig{model.Client: good}}); err == nil || !strings.Contains(err.Error(), "https://") {
		t.Errorf("a plain address: %v", err)
	}
	w.portal.set(func() { w.portal.face = "partner" })
	if err := w.m.Tick(t.Context()); err == nil || !strings.Contains(err.Error(), "partner face") {
		t.Errorf("the address of the other face: %v", err)
	}
}

// writeOther is an authority that signed nothing here.
func writeOther(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "other.crt")
	if err := os.WriteFile(name, []byte(otherAuthority(t)), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// TestJournal: a change is written with its event, which names the fields
// and never a value.
func TestJournal(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	if _, err := w.m.Close(t.Context(), "vera", x.ID); err != nil {
		t.Fatal(err)
	}
	var events []model.Event
	err := w.Store.History(func(c store.Commit) (bool, error) {
		if strings.Contains(c.Summary, "anna@acme.example") {
			t.Errorf("a commit message has the address: %s", c.Summary)
		}
		return true, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range filesUnder(t, w, "portal/events") {
		var e model.Event
		if err := yaml.Unmarshal(raw, &e); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "anna") {
			t.Errorf("an event carries a value: %s", raw)
		}
		events = append(events, e)
	}
	if !slices.ContainsFunc(events, func(e model.Event) bool {
		return e.Kind == model.EventMembership && e.Ref == x.ID && e.Actor == "vera" && slices.Contains(e.Fields, "revoked_at")
	}) {
		t.Errorf("no event of the closing in %+v", events)
	}
}
