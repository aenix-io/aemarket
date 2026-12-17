package sales

import (
	"strings"
	"testing"
)

func TestCleanPersonRoles(t *testing.T) {
	people := []string{"anna", "max"}
	got, err := CleanPersonRoles(map[string][]string{"anna": {"champion", "champion", " technical "}, "max": {}, "gone": {"finance"}}, people)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || strings.Join(got["anna"], ",") != "champion,technical" {
		t.Fatalf("roles %v", got)
	}
	if _, err := CleanPersonRoles(map[string][]string{"anna": {"boss"}}, people); err == nil || !strings.Contains(err.Error(), "unknown role") {
		t.Fatalf("an unknown role: %v", err)
	}
	if got, err := CleanPersonRoles(nil, people); err != nil || got != nil {
		t.Fatalf("no roles: %v %v", got, err)
	}
}

func TestCleanKeyFields(t *testing.T) {
	got, err := CleanKeyFields([]string{" amount ", "", "amount", "expected_close"})
	if err != nil || strings.Join(got, ",") != "amount,expected_close" {
		t.Fatalf("keys %v %v", got, err)
	}
	if _, err := CleanKeyFields([]string{"a", "b", "c", "d", "e", "f"}); err == nil {
		t.Fatal("six key fields")
	}
}
