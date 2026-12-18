package server

import "time"

// sessionCookie is aemarket's session cookie.
const sessionCookie = "aemarket_session"

// persistedSession is what the tests sign in with.
type persistedSession struct {
	Principal string
	Emails    []string
	Groups    []string
	Bearer    bool
	Created   time.Time
}

// putSession signs a principal in through the shared gate.
func (s *Server) putSession(p persistedSession) string {
	return s.gate.IssueSession(p.Principal, p.Emails, p.Groups, p.Bearer)
}
