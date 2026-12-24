package portal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/crmapi"
	"github.com/aenix-io/aemarket/pkg/platform/mail"
	"github.com/aenix-io/aemarket/pkg/portal"
)

// contractFile is a delivery made of names and addresses nobody would type
// on purpose. The portal's repository feeds it to the portal's own parser
// and store (internal/intake, TestContract), so the two programs agree on
// what is written here and not on two descriptions of it.
const contractFile = "testdata/delivery.json"

// strangeCRM has whatever records it is given; everything else of the CRM
// is not asked for.
type strangeCRM struct {
	crmapi.CRM
	companies map[string]crmapi.Company
	people    map[string]crmapi.Person
	staff     map[string]crmapi.Employee
}

func (c strangeCRM) Company(id string) (crmapi.Company, error)  { return c.companies[id], nil }
func (c strangeCRM) Person(id string) (crmapi.Person, error)    { return c.people[id], nil }
func (c strangeCRM) Employee(l string) (crmapi.Employee, error) { return c.staff[l], nil }
func (c strangeCRM) Deals(id string) ([]crmapi.Deal, error) {
	if len(id)%2 == 0 {
		return []crmapi.Deal{{Status: crmapi.DealWon}}, nil
	}
	return nil, nil
}

// strangeTexts are names as they come out of forms, spreadsheets and
// attacks, then random ones.
func strangeTexts(rnd *rand.Rand, n int) []string {
	out := []string{
		"Anna Keller", "Анна Келлер", "", " ", "\n", "\x00", "Anna\nKeller", "Anna\r\nBcc: x@evil.example", "\tAnna\t", "Anna\u0085Keller", "Anna\u2028Keller",
		"<b>Anna</b> & \"Sons\"", "\u202eannA", "\xff\xfe broken", "a\u0301\u0301\u0301", "👩‍👩‍👧‍👦", "Anna\x7f", "\ufeffAnna",
		strings.Repeat("a", maxText), strings.Repeat("a", maxText+1), strings.Repeat("я", maxText+1), strings.Repeat("\n", maxText+1),
		strings.Repeat("a", maxText-1) + "\n\nb", strings.Repeat("👩", 2*maxText), strings.Repeat("\xff", maxText+1),
	}
	alphabet := []rune("aZя漢 \n\r\t\x00\x1f\x7f\u0080\u009f\u00a0\u2028\u202e\ufeff\ufffd<>&\"\\'👩İß")
	for len(out) < n {
		s := make([]rune, rnd.IntN(2*maxText))
		for i := range s {
			s[i] = alphabet[rnd.IntN(len(alphabet))]
		}
		out = append(out, string(s))
	}
	return out
}

func strangeAddresses() []string {
	return []string{
		"vera@seller.example", "Vera@Seller.Example", " vera@seller.example ", "", "vera", "vera@seller", "Vera <vera@seller.example>", "vera@seller.example\nBcc: x@evil.example",
		"vera@-seller.example", "vera@seller..example", "a,b@seller.example", "\"vera s\"@seller.example", "вера@продавец.example", "İvera@seller.example",
		strings.Repeat("Ⱥ", 116) + "@seller.example", strings.Repeat("v", 300) + "@seller.example", "vera@[192.0.2.1]", "vera@seller.example.", "ve\x00ra@seller.example",
	}
}

func contract(t *testing.T) []byte {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	texts, addresses := strangeTexts(rand.New(rand.NewPCG(20261224, 49)), 60), strangeAddresses()
	crm := strangeCRM{companies: map[string]crmapi.Company{}, people: map[string]crmapi.Person{}, staff: map[string]crmapi.Employee{}}
	var d portal.Data
	for i, text := range texts {
		id := func(kind string) string { return fmt.Sprintf("%s%d", kind, i) }
		address := addresses[i%len(addresses)]
		crm.companies[id("c")] = crmapi.Company{ID: id("c"), Name: text, Domain: "acme.example"}
		crm.staff[id("e")] = crmapi.Employee{Login: id("e"), Name: texts[(i+7)%len(texts)], Email: address}
		d.Spaces = append(d.Spaces, portal.Space{ID: id("s"), Face: portal.Client, CompanyID: id("c"), State: portal.SpaceOpen, Responsible: id("e"),
			Title: texts[(i+13)%len(texts)], Language: portal.Languages[i%2]})
		for j, a := range []string{fmt.Sprintf("Guest.%d@Acme.example", i), address} {
			email, ok := mail.Normalize(a) // as an invitation does
			if !ok || j == 1 && strings.HasPrefix(email, "ⱥ") {
				continue // no such invitation
			}
			m := portal.Membership{ID: fmt.Sprintf("m%d-%d", i, j), SpaceID: id("s"), PersonID: fmt.Sprintf("p%d-%d", i, j), Email: email, Role: portal.RoleMember,
				State: []portal.MemberState{portal.MemberInvited, portal.MemberActive}[j], Version: int64(i + 1), ExpiresAt: stamp(now.Add(portal.TrialTerm))}
			crm.people[m.PersonID] = crmapi.Person{ID: m.PersonID, Name: texts[(i+j+1)%len(texts)]}
			d.Members = append(d.Members, m)
		}
	}
	want, err := desired(crm, d, portal.Client, now)
	if err != nil {
		t.Fatal(err)
	}
	x := plan(want, nil, nil)
	x.Mark, x.Revision = "contract", 1
	raw, err := json.Marshal(x)
	if err != nil {
		t.Fatal(err)
	}
	return append(raw, '\n')
}

// TestContractFile: the delivery the portal is tested with is the one this
// program makes. After a change of the projections write it anew with
// UPDATE_CONTRACT=1, and run the portal's TestContract with this commit.
func TestContractFile(t *testing.T) {
	got := contract(t)
	if os.Getenv("UPDATE_CONTRACT") != "" {
		if err := os.WriteFile(contractFile, got, 0o644); err != nil { //nolint:gosec // a public test file
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("the projections have changed: %s is another delivery than the program makes", contractFile)
	}
}
