package portal_test

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/internal/crmbridge"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/mail"
	model "github.com/aenix-io/aemarket/pkg/portal"
	"github.com/aenix-io/aemarket/pkg/sales"
)

const testKey = "client.crm.test-key"

type record struct {
	Kind         string          `json:"kind"`
	Key          string          `json:"key"`
	Organization string          `json:"organization"`
	Version      int64           `json:"version"`
	Hash         string          `json:"hash"`
	Record       json.RawMessage `json:"record"`
}

// fakePortal follows the protocol of the portal's internal listener: a
// delivery is applied whole on top of its base mark, a revocation is never
// taken back by the same or a lower version.
type fakePortal struct {
	t    *testing.T
	face string
	srv  *httptest.Server

	mu        sync.Mutex
	down      bool
	mark      string
	revision  int64
	completed string
	records   map[string]record
	revoked   map[string]int64
	joined    map[string]string
	calls     []string
	// deaf are the memberships whose closing it answers with this status.
	deaf map[string]int
}

func newFakePortal(t *testing.T) *fakePortal {
	t.Helper()
	p := &fakePortal{t: t, face: "client", records: map[string]record{}, revoked: map[string]int64{}, joined: map[string]string{}}
	p.srv = httptest.NewTLSServer(p)
	t.Cleanup(p.srv.Close)
	return p
}

// config is the connection of a CRM that trusts the portal's certificate.
func (p *fakePortal) config() portal.LinkConfig {
	p.t.Helper()
	dir := p.t.TempDir()
	key, ca := filepath.Join(dir, "key"), filepath.Join(dir, "ca.crt")
	raw := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.srv.Certificate().Raw})
	for name, data := range map[string][]byte{key: []byte(testKey + "\n"), ca: raw} {
		if err := os.WriteFile(name, data, 0o600); err != nil {
			p.t.Fatal(err)
		}
	}
	return portal.LinkConfig{URL: p.srv.URL, KeyFile: key, CAFile: ca, PublicURL: "https://clients.example.com"}
}

func refuseCall(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "detail": code})
}

func (p *fakePortal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	defer p.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/internal/v1/")
	p.calls = append(p.calls, r.Method+" "+path)
	if r.Header.Get("Authorization") != "Bearer "+testKey {
		refuseCall(w, http.StatusUnauthorized, "badKey")
		return
	}
	if p.down {
		refuseCall(w, http.StatusServiceUnavailable, "down")
		return
	}
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	switch r.Method + " " + path {
	case "GET status":
		reply(map[string]any{"face": p.face, "app": "crm"})
	case "GET reconciliations":
		reply(map[string]any{"mark": p.mark, "revision": p.revision, "completed_at": p.completed})
	case "GET projections/organization":
		reply(p.list("organization"))
	case "GET members":
		reply(p.list("member"))
	case "GET revocations":
		out := []map[string]any{}
		for id, v := range p.revoked {
			out = append(out, map[string]any{"membership": id, "version": v})
		}
		reply(out)
	case "POST revocations":
		var in struct {
			Membership string
			Version    int64
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			p.t.Error(err)
		}
		if status, ok := p.deaf[in.Membership]; ok {
			refuseCall(w, status, "deaf")
			return
		}
		if in.Version < 1 {
			refuseCall(w, http.StatusUnprocessableEntity, "badRecord")
			return
		}
		p.close(in.Membership, in.Version)
		reply(map[string]any{})
	case "POST reconciliations":
		p.deliver(w, r)
	default:
		if key, ok := strings.CutPrefix(path, "projections/member/"); ok && r.Method == http.MethodGet {
			if x, ok := p.records["member "+key]; ok {
				reply(x.Record)
				return
			}
		}
		refuseCall(w, http.StatusNotFound, "notFound")
	}
}

func (p *fakePortal) list(kind string) []map[string]any {
	out := []map[string]any{}
	for _, x := range p.records {
		if x.Kind == kind {
			out = append(out, map[string]any{"key": x.Key, "hash": x.Hash, "version": x.Version, "joined_at": p.joined[x.Key]})
		}
	}
	return out
}

func (p *fakePortal) close(id string, version int64) {
	if x, ok := p.records["member "+id]; ok {
		version = max(version, x.Version)
		delete(p.records, "member "+id)
	}
	p.revoked[id] = max(version, p.revoked[id])
}

func (p *fakePortal) deliver(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base, Mark string
		Revision   int64
		Put        []record
		Remove     []record
		Expect     map[string]string
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		p.t.Error(err)
	}
	if in.Base != p.mark {
		refuseCall(w, http.StatusConflict, "otherBase")
		return
	}
	for _, x := range in.Put {
		sum := sha256.Sum256(x.Record)
		if hex.EncodeToString(sum[:]) != x.Hash {
			p.t.Errorf("the hash of %s %s is not of its record", x.Kind, x.Key)
		}
		if x.Kind == "member" && p.revoked[x.Key] >= x.Version {
			refuseCall(w, http.StatusConflict, "revoked")
			return
		}
	}
	refused := []map[string]string{}
	seen := map[string]record{} // what it was offered and did not take
	for _, x := range in.Remove {
		if x.Kind == "member" {
			p.close(x.Key, x.Version)
		}
		delete(p.records, x.Kind+" "+x.Key)
	}
	for _, x := range in.Put {
		if why := p.objects(x); why != "" {
			refused = append(refused, map[string]string{"kind": x.Kind, "key": x.Key, "reason": why})
			seen[x.Kind+" "+x.Key] = x
			continue
		}
		p.records[x.Kind+" "+x.Key] = x
	}
	for kind, want := range in.Expect {
		if got := p.digest(kind, seen); got != want {
			p.t.Errorf("%s: the portal holds %s, the CRM expects %s", kind, got, want)
		}
	}
	p.mark, p.revision, p.completed = in.Mark, in.Revision, time.Now().UTC().Format(time.RFC3339)
	_ = json.NewEncoder(w).Encode(map[string]any{"refused": refused})
}

// objects is why the portal does not take a record: the rules of its parser
// that a name or an address can break, and the ones of its store.
func (p *fakePortal) objects(x record) string {
	var f map[string]string
	if err := json.Unmarshal(x.Record, &f); err != nil {
		return "it does not read"
	}
	for _, k := range []string{"name", "contact_name", "contact_title"} {
		if utf8.RuneCountInString(f[k]) > 300 || strings.ContainsFunc(f[k], unicode.IsControl) {
			return k + " must be one line"
		}
	}
	address := cmp.Or(f["email"], strings.ToLower(f["contact_email"]))
	if a, ok := mail.Normalize(address); address != "" && (!ok || a != address) {
		return "not a mail address"
	}
	if x.Kind == "member" {
		if f["email"] == "" {
			return "no address"
		}
		if _, ok := p.records["organization "+x.Organization]; !ok {
			return "no organization"
		}
		if old, ok := p.records["member "+x.Key]; ok && old.Version > x.Version {
			return "a lower version"
		}
	} else if f["name"] == "" {
		return "no name"
	}
	return ""
}

// digest is of what it holds, with the records it did not take in their
// places: they are not missing, they are named in the answer.
func (p *fakePortal) digest(kind string, refused map[string]record) string {
	all := maps.Clone(p.records)
	maps.Copy(all, refused)
	var own []record
	for _, x := range all {
		if x.Kind == kind {
			own = append(own, x)
		}
	}
	slices.SortFunc(own, func(a, b record) int { return cmp.Compare(a.Key, b.Key) })
	var b strings.Builder
	for _, x := range own {
		fmt.Fprintf(&b, "%s\t%d\t%s\n", x.Key, x.Version, x.Hash)
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

func (p *fakePortal) set(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn()
}

// member is the delivered record of a membership; nil when the portal does
// not hold it.
func (p *fakePortal) member(id string) map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	x, ok := p.records["member "+id]
	if !ok {
		return nil
	}
	out := map[string]string{}
	if err := json.Unmarshal(x.Record, &out); err != nil {
		p.t.Fatal(err)
	}
	return out
}

func (p *fakePortal) organization(id string) map[string]string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]string{}
	if x, ok := p.records["organization "+id]; ok {
		if err := json.Unmarshal(x.Record, &out); err != nil {
			p.t.Fatal(err)
		}
	}
	return out
}

// world is a CRM with a company, two people, and the client portal.
type world struct {
	*salestest.Fixture
	t      *testing.T
	portal *fakePortal
	m      *portal.Module
	now    time.Time
	acme   sales.Company
	anna   sales.Person
	boris  sales.Person
}

var str = salestest.Str

func setup(t *testing.T) *world {
	t.Helper()
	w := &world{Fixture: salestest.New(t), t: t, portal: newFakePortal(t), now: salestest.Today}
	w.Svc.Now = func() time.Time { return w.now }
	w.policy("vera")
	w.acme = salestest.Must[sales.Company](t)(w.Svc.CreateCompany("tim", service.CompanyInput{Name: str("Acme"), Domain: str("acme.example"), Segment: str(string(sales.SegmentOther))}))
	w.anna = w.person("Anna", "anna@acme.example", w.acme.ID)
	w.boris = w.person("Boris", "boris@gmail.com", w.acme.ID)
	w.m = w.module(w.portal.config())
	return w
}

// policy has an administrator and, with the right to manage portals, the
// logins given.
func (w *world) policy(managers ...string) {
	w.t.Helper()
	p := access.Policy{Admins: []string{"tim"}, Users: map[string]access.User{
		"tim": {Name: "Tim Admin", GitHub: "tim"}, "vera": {Name: "Vera Sales", GitHub: "vera", Emails: []string{"vera@seller.example"}}, "ed": {GitHub: "ed"},
	}, Bindings: []access.Binding{{Role: "editor", Users: []string{"ed"}}, {Role: "portal", Users: managers}}}
	if err := w.Store.SetPolicy("tim", p); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) person(name, email, company string) sales.Person {
	w.t.Helper()
	return salestest.Must[sales.Person](w.t)(w.Svc.CreatePerson("tim", service.PersonInput{Name: &name, Email: &email, CompanyID: &company}))
}

func (w *world) module(conf portal.LinkConfig) *portal.Module {
	w.t.Helper()
	m, err := portal.New(portal.Config{CRM: crmbridge.New(w.Svc, w.Store), DB: w.Store.DB(), Now: func() time.Time { return w.now }, Log: slog.New(slog.DiscardHandler),
		Links: map[model.Face]portal.LinkConfig{model.Client: conf}})
	if err != nil {
		w.t.Fatal(err)
	}
	w.Svc.MergeGuard = m.GuardMerge
	return m
}

func (w *world) invitation(p sales.Person, confirmed ...string) portal.Invitation {
	return portal.Invitation{Face: model.Client, CompanyID: p.CompanyID, PersonID: p.ID, Email: p.Email, Confirmed: confirmed}
}

func (w *world) invite(p sales.Person, confirmed ...string) model.Membership {
	w.t.Helper()
	return salestest.Must[model.Membership](w.t)(w.m.Invite(w.t.Context(), "vera", w.invitation(p, confirmed...)))
}

// view is a membership as the Portal tab shows it.
func (w *world) view(id string) portal.MemberView {
	w.t.Helper()
	for _, s := range salestest.Must[[]portal.SpaceView](w.t)(w.m.Spaces()) {
		for _, m := range s.Members {
			if m.ID == id {
				return m
			}
		}
	}
	w.t.Fatalf("no membership %s", id)
	return portal.MemberView{}
}

func (w *world) tick() {
	w.t.Helper()
	if err := w.m.Tick(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

// code is the code of a refusal.
func code(err error) string {
	var e *portal.Error
	if asError(err, &e) {
		return e.Code
	}
	return fmt.Sprint(err)
}

func gitWrite(name, data string) []gitstore.FileWrite {
	return []gitstore.FileWrite{{Path: name, Data: []byte(data)}}
}

func personOf(w *world, id string) (sales.Person, error) {
	for _, p := range w.Store.Data().People {
		if p.ID == id {
			return p, nil
		}
	}
	return sales.Person{}, fmt.Errorf("no person %s", id)
}
