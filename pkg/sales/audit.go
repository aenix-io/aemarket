package sales

// AuditKind is what an audit record is about. Data changes need no record
// of their own: every write is a git commit with its actor as the author.
// The audit log keeps what leaves no commit: who signed in or out, and
// who took data out of the CRM; and the data subject requests (a person's
// data exported for them, a person erased), which an auditor looks for in
// one place.
type AuditKind string

// The audit kinds.
const (
	AuditSignIn  AuditKind = "sign_in"
	AuditSignOut AuditKind = "sign_out"
	AuditExport  AuditKind = "export"
	AuditErase   AuditKind = "erase"
)

// AuditEvent is one record of the audit log
// (audit/<yyyy>/<mm>/<id>.yaml), written once and never changed.
type AuditEvent struct {
	ID    string    `yaml:"-" json:"id"`
	At    string    `yaml:"at" json:"at"`
	Actor string    `yaml:"actor" json:"actor"`
	Kind  AuditKind `yaml:"kind" json:"kind"`
	// What is the provider of a sign-in (github, oidc) or the list an
	// export took (people, companies, deals, …); Count the rows exported.
	What  string `yaml:"what,omitempty" json:"what,omitempty"`
	Count int    `yaml:"count,omitempty" json:"count,omitempty"`
	// Detail is the principal that signed in, or the view or filter of an
	// export, in a line.
	Detail string         `yaml:"detail,omitempty" json:"detail,omitempty"`
	Extra  map[string]any `yaml:",inline" json:"-"`
}
