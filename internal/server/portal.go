package server

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/service"
)

// registerPortal adds the routes of the client and partner portals.
func (s *Server) registerPortal(mux router) {
	if s.cfg.Portal == nil {
		return
	}
	s.cfg.Portal.Register(mux, portal.Access{
		Who: func(r *http.Request) (portal.Caller, error) {
			v, err := s.visitor(r)
			return portalCaller(v), err
		},
		SameOrigin: func(r *http.Request) bool {
			if s.cfg.DevLogin != "" {
				// The local demo has no public address to compare with.
				return r.Header.Get("Origin") == "http://"+r.Host
			}
			return s.gate.SameOrigin(r)
		},
	})
}

func portalCaller(v service.Visitor) portal.Caller {
	return portal.Caller{Login: v.Login, Read: v.CanRead, Portal: v.CanPortal, Admin: v.CanAdmin}
}
