package main

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/aenix-io/aemarket/internal/crmbridge"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/portal"
)

const portalUsage = `  AEMARKET_PORTAL_CLIENT_URL, AEMARKET_PORTAL_CLIENT_KEY_FILE, AEMARKET_PORTAL_CLIENT_CA_FILE
                            the client portal's internal https:// address, the file with the CRM's key for
                            it and the certificate authority of that address (optional)
  AEMARKET_PORTAL_CLIENT_ADDRESS
                            the address clients open, shown on the Portal tab
  AEMARKET_PORTAL_PARTNER_...  the same four for the partner portal
`

// parsePortals reads the connections to the client and partner portals. A
// face without an address is not connected.
func parsePortals(env func(string) string) (map[model.Face]portal.LinkConfig, error) {
	out := map[model.Face]portal.LinkConfig{}
	for _, f := range model.Faces {
		prefix := "AEMARKET_PORTAL_" + strings.ToUpper(string(f)) + "_"
		get := func(k string) string { return strings.TrimSpace(env(prefix + k)) }
		c := portal.LinkConfig{URL: get("URL"), KeyFile: get("KEY_FILE"), CAFile: get("CA_FILE"), PublicURL: strings.TrimRight(get("ADDRESS"), "/")}
		switch {
		case c == portal.LinkConfig{}:
			continue
		case c.URL == "" || c.KeyFile == "":
			return nil, fmt.Errorf("set both %sURL and %sKEY_FILE, or none of %s*", prefix, prefix, prefix)
		case c.PublicURL != "" && !strings.HasPrefix(c.PublicURL, "https://"):
			return nil, errors.New(prefix + "ADDRESS must start with https://")
		}
		out[f] = c
	}
	return out, nil
}

// openPortal wires the module of the client and partner portals.
func openPortal(c serveConfig, st *store.Store, svc *service.Service, log *slog.Logger) (*portal.Module, error) {
	m, err := portal.New(portal.Config{CRM: crmbridge.New(svc, st), DB: st.DB(), Links: c.Portals, Log: log})
	if err != nil {
		return nil, err
	}
	svc.MergeGuard = m.GuardMerge
	return m, nil
}
