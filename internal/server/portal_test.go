package server

import (
	"testing"

	"github.com/aenix-io/aemarket/internal/crmbridge"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/salestest"
)

// portalModule is the module over the fixture, connected to no portal.
func portalModule(t *testing.T, f *salestest.Fixture) *portal.Module {
	t.Helper()
	m, err := portal.New(portal.Config{CRM: crmbridge.New(f.Svc, f.Store), DB: f.Store.DB(), Now: f.Svc.Now})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
