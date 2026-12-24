package portal_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	mrand "math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	model "github.com/aenix-io/aemarket/pkg/portal"
	"github.com/aenix-io/aemarket/pkg/sales"
)

func otherAuthority(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	c := &x509.Certificate{SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func filesUnder(t *testing.T, w *world, dir string) [][]byte {
	t.Helper()
	c, err := w.Store.DB().Repo().CommitObject(w.Store.Head())
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.Tree()
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	err = gitdb.WalkFiles(tree, func(f *object.File) error {
		if !strings.HasPrefix(f.Name, dir+"/") {
			return nil
		}
		s, err := f.Contents()
		out = append(out, []byte(s))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// restore brings the CRM's data back to an earlier commit, as a restored
// backup does.
func (w *world) restore(h plumbing.Hash) {
	w.t.Helper()
	if err := w.Store.DB().Repo().ResetTo(h); err != nil {
		w.t.Fatal(err)
	}
	if err := w.Store.DB().Reload(); err != nil {
		w.t.Fatal(err)
	}
}

// TestRestore: a CRM from a backup delivers nothing until an administrator
// confirmed what it would change, and never opens what was closed since.
func TestRestore(t *testing.T) {
	w := setup(t)
	x, y := w.invite(w.anna), w.invite(w.boris, portal.WarnFreeMail)
	backup := w.Store.Head()
	if _, err := w.m.Close(t.Context(), "vera", x.ID); err != nil {
		t.Fatal(err)
	}
	eve := w.person("Eve", "eve@acme.example", w.acme.ID)
	z := w.invite(eve)
	if _, err := w.m.Extend(t.Context(), "vera", y.ID, 200); err != nil {
		t.Fatal(err)
	}
	longer := w.portal.member(y.ID)["expires_at"]

	w.restore(backup)
	w.m = w.module(w.portal.config()) // the server starts again
	w.tick()
	l := w.m.Links()[0]
	if l.State != "stopped" || l.Difference == nil {
		t.Fatalf("the link is %+v", l)
	}
	got := map[string]string{}
	for _, it := range l.Difference.Items {
		got[it.Membership] = it.Effect + " " + it.Name + " " + it.Email
	}
	want := map[string]string{
		x.ID: "stays_closed Anna anna@acme.example",
		y.ID: "new_term Boris boris@gmail.com",
		z.ID: "loses_access Eve eve@acme.example",
	}
	for id, s := range want {
		if got[id] != s {
			t.Errorf("the difference says %q, want %q", got[id], s)
		}
	}
	if len(got) != len(want) {
		t.Errorf("the difference is %v", got)
	}
	// Whatever is written meanwhile, the link stays stopped.
	if _, err := w.m.Extend(t.Context(), "vera", y.ID, 100); err != nil {
		t.Fatal(err)
	}
	if w.portal.member(x.ID) != nil || w.portal.member(z.ID) == nil || w.portal.member(y.ID)["expires_at"] != longer {
		t.Fatal("the stopped link changed the portal")
	}
	if _, err := w.m.Confirm(t.Context(), "tim", model.Client, l.Difference.ID); code(err) != "differenceChanged" {
		t.Fatalf("an old difference was confirmed: %v", err)
	}
	// Closing works while the link is stopped.
	if m := salestest.Must[model.Membership](t)(w.m.Close(t.Context(), "vera", y.ID)); m.ConfirmedAt == "" || w.portal.member(y.ID) != nil {
		t.Fatalf("closing waits for the decision: %+v", m)
	}
	id := w.m.Links()[0].Difference.ID
	if l := salestest.Must[portal.LinkState](t)(w.m.Confirm(t.Context(), "tim", model.Client, id)); l.State != "ok" {
		t.Fatalf("after the confirmation: %+v", l)
	}
	for _, id := range []string{x.ID, y.ID, z.ID} {
		if w.portal.member(id) != nil {
			t.Errorf("the access %s is open after the confirmation", id)
		}
	}
	if v := w.view(x.ID); v.State != model.MemberRevoked || v.Reason != model.ReasonRestored {
		t.Errorf("the CRM still shows the closed access as %+v", v)
	}
	// The link works on: a new invitation arrives.
	if n := w.invite(w.anna); w.portal.member(n.ID) == nil {
		t.Error("an invitation after the confirmation did not arrive")
	}
}

// TestEmptyPortal: a portal that lost its volume gets everything again
// without a question, since it holds nothing to disagree about.
func TestEmptyPortal(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	w.portal.set(func() {
		w.portal.mark, w.portal.records, w.portal.revoked = "", map[string]record{}, map[string]int64{}
	})
	w.tick()
	if w.portal.member(x.ID) == nil || w.m.Links()[0].State != "ok" {
		t.Errorf("the link is %+v", w.m.Links()[0])
	}
}

// TestDamagedRecord: a file that does not read stops the deliveries; the
// membership in it is not taken for a closed one.
func TestDamagedRecord(t *testing.T) {
	w := setup(t)
	x := w.invite(w.anna)
	if err := w.Store.DB().Commit("tim", "break a file", gitWrite("portal/members/"+x.ID+".yaml", "version: [\n"), nil); err == nil {
		t.Fatal("the engine accepted a file that does not read")
	}
	if err := w.Store.DB().Commit("tim", "break a file", gitWrite("portal/members/"+x.ID+".yaml", "version: many\n"), nil); err != nil {
		t.Fatal(err)
	}
	if err := w.m.Tick(t.Context()); err == nil || !strings.Contains(err.Error(), "do not read") {
		t.Errorf("got %v", err)
	}
	if w.portal.member(x.ID) == nil {
		t.Error("the access was closed because its file is damaged")
	}
}

// TestInvariants plays random days: invitations, closings, extensions,
// departures, returns, outages and time. After every step the portal holds
// no access the CRM confirmed as closed; after every complete round it holds
// exactly the live ones.
func TestInvariants(t *testing.T) {
	seeds := 12
	if testing.Short() {
		seeds = 3
	}
	for seed := range seeds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			play(t, mrand.New(mrand.NewPCG(uint64(seed), 7)))
		})
	}
}

func play(t *testing.T, rnd *mrand.Rand) {
	w := setup(t)
	other := salestest.Must[sales.Company](t)(w.Svc.CreateCompany("tim", service.CompanyInput{Name: str("Other"), Domain: str("other.example"), Segment: str("other")}))
	people := []sales.Person{w.anna, w.boris, w.person("Carl", "carl@acme.example", w.acme.ID), w.person("Dana", "dana@acme.example", w.acme.ID)}
	var ids []string
	versions := map[string]int64{}
	any := func() string {
		if len(ids) == 0 {
			return "none"
		}
		return ids[rnd.IntN(len(ids))]
	}
	for step := range 60 {
		what := rnd.IntN(9)
		switch what {
		case 0, 1, 2:
			p := salestest.Must[sales.Person](t)(personOf(w, people[rnd.IntN(len(people))].ID))
			in := w.invitation(p, portal.WarnFreeMail, portal.WarnOtherDomain)
			in.Replace = rnd.IntN(2) == 0
			if m, err := w.m.Invite(t.Context(), "vera", in); err == nil {
				ids = append(ids, m.ID)
			}
		case 3:
			_, _ = w.m.Close(t.Context(), "vera", any())
		case 4:
			_, _ = w.m.Extend(t.Context(), "vera", any(), 1+rnd.IntN(365))
		case 5: // somebody moves between the two companies
			p := salestest.Must[sales.Person](t)(personOf(w, people[rnd.IntN(len(people))].ID))
			to := other.ID
			if p.CompanyID == other.ID {
				to = w.acme.ID
			}
			if _, err := w.Svc.MovePerson("tim", p.ID, service.MoveInput{CompanyID: to}); err != nil {
				t.Fatal(err)
			}
		case 6:
			w.portal.set(func() { w.portal.down = !w.portal.down })
		case 7:
			w.now = w.now.Add(time.Duration(rnd.IntN(60)) * 24 * time.Hour)
		case 8:
			if m := any(); w.portal.member(m) != nil {
				w.portal.set(func() { w.portal.joined[m] = w.now.UTC().Format(time.RFC3339) })
			}
		}
		round := rnd.IntN(2) == 0
		if round {
			_ = w.m.Tick(t.Context())
		}
		w.portal.set(func() {
			for k, r := range w.portal.records {
				if r.Version < versions[k] {
					t.Errorf("step %d (%d): %s went from version %d back to %d", step, what, k, versions[k], r.Version)
				}
				versions[k] = r.Version
			}
		})
		link := w.m.Links()[0]
		for _, id := range ids {
			v := w.view(id)
			held := w.portal.member(id) != nil
			if v.ConfirmedAt != "" && held {
				t.Fatalf("step %d (%d): %s is confirmed as closed and open at the portal", step, what, id)
			}
			live := v.State == model.MemberInvited || v.State == model.MemberActive
			if round && link.State == "ok" && live != held {
				t.Fatalf("step %d (%d): %s is %s in the CRM, and at the portal: %v", step, what, id, v.State, held)
			}
		}
		if link.State == "stopped" {
			t.Fatalf("step %d (%d): the link stopped without a restore: %+v", step, what, link.Difference)
		}
	}
}

// TestRestoreIsNoticed: an invitation sent after the backup is enough to
// stop; it is not closed without a question.
func TestRestoreIsNoticed(t *testing.T) {
	w := setup(t)
	w.invite(w.anna)
	backup := w.Store.Head()
	x := w.invite(w.boris, portal.WarnFreeMail)
	w.restore(backup)
	w.m = w.module(w.portal.config())
	// The CRM goes on writing before it reaches the portal.
	w.portal.set(func() { w.portal.down = true })
	for range 3 {
		if _, err := w.m.SetSpace(t.Context(), "vera", x.SpaceID, portal.SpaceChange{Title: str(fmt.Sprint(w.Store.Head()))}); err != nil {
			t.Fatal(err)
		}
	}
	w.portal.set(func() { w.portal.down = false })
	w.tick()
	if l := w.m.Links()[0]; l.State != "stopped" || w.portal.member(x.ID) == nil {
		t.Fatalf("the restored CRM changed the portal; the link is %+v", l)
	}
}
