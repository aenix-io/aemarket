package sales

import (
	"fmt"
	"strings"
)

// DealRoles are the roles a person plays on a deal (crm-ux.md 6.6).
var DealRoles = []string{"decision_maker", "champion", "technical", "finance", "user"}

// CleanPersonRoles checks a deal's roles against its people and the role
// list, and drops people without a role and repeated roles; the roles of a
// person who left the deal are dropped too. Pure.
func CleanPersonRoles(roles map[string][]string, people []string) (map[string][]string, error) {
	out := map[string][]string{}
	on := map[string]bool{}
	for _, p := range people {
		on[p] = true
	}
	for person, rs := range roles {
		person = strings.TrimSpace(person)
		if !on[person] {
			continue
		}
		var clean []string
		for _, r := range rs {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			if !containsString(DealRoles, r) {
				return nil, fmt.Errorf("unknown role %q (%s)", r, strings.Join(DealRoles, ", "))
			}
			if !containsString(clean, r) {
				clean = append(clean, r)
			}
		}
		if len(clean) > 0 {
			out[person] = clean
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}
