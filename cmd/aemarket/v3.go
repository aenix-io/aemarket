package main

import (
	"log/slog"

	"github.com/aenix-io/aemarket/internal/connectors"
	"github.com/aenix-io/aemarket/internal/connectors/apollo"
	"github.com/aenix-io/aemarket/internal/connectors/clay"
	"github.com/aenix-io/aemarket/internal/connectors/fake"
	"github.com/aenix-io/aemarket/internal/connectors/gmail"
	"github.com/aenix-io/aemarket/internal/connectors/mailreach"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/sequences"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
)

// devKey seals the fake mailboxes' fake tokens in a local demo: nothing it
// guards is a secret.
const devKey = "dev-fake-connectors: not a secret, a demo only"

// registry is the connectors the configuration switches on.
func registry(c serveConfig, svc *service.Service, pd service.Pipedrive, hub *fake.Hub) *connectors.Registry {
	r := &connectors.Registry{CRMReadOnly: c.PipedriveReadOnly, CRMWebhooks: c.HookPassword != "", SecretKey: c.SecretKey != ""}
	if pd != nil {
		r.CRM = pd
	}
	if hub != nil {
		r.Enrichers = []connectors.Enricher{fake.Enricher{}, fake.Enricher{Source: "clay"}}
		r.Mail, r.Warmup, r.SecretKey, r.Fake = fake.Mail{Hub: hub}, fake.Warmup{Hub: hub}, true, true
		return r
	}
	if c.ApolloKey != "" {
		r.Enrichers = append(r.Enrichers, apollo.New(c.ApolloKey))
	}
	if c.ClayKey != "" {
		r.Enrichers = append(r.Enrichers, clay.New(c.ClayKey, func() (string, string) {
			st := svc.Settings().Enrichment
			return st.ClayPeopleRoutine, st.ClayCompanyRoutine
		}))
	}
	if c.GoogleClientID != "" {
		r.Mail = gmail.New(c.GoogleClientID, c.GoogleClientSecret)
	}
	if c.MailReachKey != "" {
		mr := mailreach.New(c.MailReachKey)
		mr.Workspace = c.MailReachWorkspace
		r.Warmup = mr
	}
	return r
}

// wireV3 gives the service its connectors, sealing key and executor.
func wireV3(c serveConfig, svc *service.Service, st *store.Store, pd service.Pipedrive, log *slog.Logger) error {
	var hub *fake.Hub
	key := c.SecretKey
	if c.DevFakeConnectors {
		hub = fake.NewHub()
		key = devKey
	}
	var box *secretbox.Box
	if key != "" {
		b, err := secretbox.New(key)
		if err != nil {
			return err
		}
		box = b
	}
	reg := registry(c, svc, pd, hub)
	exec := sequences.New(st, reg, box)
	exec.Location, exec.Log, exec.StateDir = c.Location, log, svc.StateDir
	exec.Hooks = svc.SequenceHooks()
	svc.V3 = service.V3{Reg: reg, Box: box, Exec: exec, FakeHub: hub}
	return nil
}
