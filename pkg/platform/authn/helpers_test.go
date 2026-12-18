package authn

import (
	"net/http"
	"sync"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

// sessionCookie is the session cookie of the tests' product.
const sessionCookie = "aemarket_session"

var writeJSON = problem.JSON

// auditEvent is one call of Config.Audit.
type auditEvent struct{ Actor, Kind, Provider, Detail string }

// fakeHost is what a product gives the gate: a policy kept in memory and
// an audit log.
type fakeHost struct {
	mu     sync.Mutex
	policy access.Policy
	log    []auditEvent
}

// gate is a gate of the "aemarket" product over the host.
func (h *fakeHost) gate(c Config) *Gate {
	c.Product = "aemarket"
	c.Policy = func() (access.Policy, error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.policy, nil
	}
	c.SetPolicy = func(_ string, p access.Policy) error {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.policy = p
		return nil
	}
	c.Audit = func(actor, kind, provider, detail string) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.log = append(h.log, auditEvent{actor, kind, provider, detail})
	}
	return New(c)
}

func (h *fakeHost) events() []auditEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]auditEvent(nil), h.log...)
}

// newTest is a gate over an empty policy.
func newTest(c Config) *Gate { return (&fakeHost{}).gate(c) }

// handler serves the gate's routes and an MCP endpoint behind it.
func (gate *Gate) handler() http.Handler {
	mux := http.NewServeMux()
	gate.Register(mux)
	mux.Handle("/mcp", gate.MCP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := IdentityFrom(r.Context())
		problem.JSON(w, 200, id)
	})))
	return mux
}
