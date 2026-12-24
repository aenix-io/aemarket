package main

import (
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/portal"
	model "github.com/aenix-io/aemarket/pkg/portal"
)

func TestParsePortals(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	got, err := parsePortals(env(map[string]string{
		"AEMARKET_PORTAL_CLIENT_URL": "https://portal-client-internal.portals.svc", "AEMARKET_PORTAL_CLIENT_KEY_FILE": "/keys/client",
		"AEMARKET_PORTAL_CLIENT_CA_FILE": "/ca/ca.crt", "AEMARKET_PORTAL_CLIENT_ADDRESS": "https://clients.example.com/",
	}))
	want := portal.LinkConfig{URL: "https://portal-client-internal.portals.svc", KeyFile: "/keys/client", CAFile: "/ca/ca.crt", PublicURL: "https://clients.example.com"}
	if err != nil || len(got) != 1 || got[model.Client] != want {
		t.Fatalf("%+v, %v", got, err)
	}
	if got, err := parsePortals(env(nil)); err != nil || len(got) != 0 {
		t.Fatalf("no portal: %+v, %v", got, err)
	}
	for name, m := range map[string]map[string]string{
		"KEY_FILE": {"AEMARKET_PORTAL_PARTNER_URL": "https://x.example"},
		"URL":      {"AEMARKET_PORTAL_PARTNER_KEY_FILE": "/k"},
		"ADDRESS":  {"AEMARKET_PORTAL_PARTNER_URL": "https://x.example", "AEMARKET_PORTAL_PARTNER_KEY_FILE": "/k", "AEMARKET_PORTAL_PARTNER_ADDRESS": "http://partners.example.com"},
	} {
		if _, err := parsePortals(env(m)); err == nil || !strings.Contains(err.Error(), "AEMARKET_PORTAL_PARTNER_"+name) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
