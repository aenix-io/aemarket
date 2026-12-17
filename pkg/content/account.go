package content

import (
	"time"
)

// AccountState is the state of a connected account.
type AccountState string

// The account states.
const (
	AccountOK AccountState = "ok"
	// AccountExpiring: the token expires within ExpiringWithin.
	AccountExpiring AccountState = "expiring"
	AccountExpired  AccountState = "expired"
	AccountRevoked  AccountState = "revoked"
	// AccountLogin: a browser account waiting for the owner's login.
	AccountLogin AccountState = "login"
)

// ExpiringWithin is how early the bell and the Channels tab ask for a
// reconnect.
const ExpiringWithin = 7 * 24 * time.Hour

// Account is one connected account or channel, in content/accounts.yaml.
// The token itself is never here: SecretRef names its entry in the secret
// aemarket-content (or the local secrets file).
type Account struct {
	ID          string      `yaml:"id" json:"id"`
	Destination Destination `yaml:"destination" json:"destination"`
	Name        string      `yaml:"name" json:"name"`
	Handle      string      `yaml:"handle,omitempty" json:"handle,omitempty"`
	URL         string      `yaml:"url,omitempty" json:"url,omitempty"`
	// RemoteID is the destination's id of the account: a person or
	// organization URN, a page id, a channel id, a DID, a chat id.
	RemoteID string `yaml:"remote_id,omitempty" json:"remote_id,omitempty"`
	// Instance is the server of a Mastodon or Bluesky account.
	Instance string `yaml:"instance,omitempty" json:"instance,omitempty"`
	// MaxCharacters is the instance's post limit (Mastodon).
	MaxCharacters int `yaml:"max_characters,omitempty" json:"max_characters,omitempty"`
	// Premium: an X account with long posts.
	Premium     bool     `yaml:"premium,omitempty" json:"premium,omitempty"`
	ConnectedBy string   `yaml:"connected_by" json:"connected_by"`
	ConnectedAt string   `yaml:"connected_at" json:"connected_at"`
	Scopes      []string `yaml:"scopes,omitempty" json:"scopes,omitempty"`
	// ExpiresAt is when the token (or the refresh token) runs out; empty:
	// it does not.
	ExpiresAt string       `yaml:"expires_at,omitempty" json:"expires_at,omitempty"`
	State     AccountState `yaml:"state" json:"state"`
	// StateNote says why: the destination's error on revocation.
	StateNote string `yaml:"state_note,omitempty" json:"state_note,omitempty"`
	SecretRef string `yaml:"secret_ref,omitempty" json:"-"`
	// Slots are the posting times of the queue and the calendar: weekday
	// (0 Sunday … 6 Saturday) and "HH:MM" in the service's time zone.
	Slots []Slot `yaml:"slots,omitempty" json:"slots,omitempty"`
	// Notified is the state the owner was last told about (the bell), so
	// the loop tells once per change.
	Notified AccountState   `yaml:"notified,omitempty" json:"-"`
	Extra    map[string]any `yaml:",inline" json:"-"`
}

// StateAt is the account's state at now, from its expiry: a revoked or
// expired account stays so until it is connected again.
func (a Account) StateAt(now time.Time) AccountState {
	switch a.State {
	case AccountRevoked, AccountExpired, AccountLogin:
		return a.State
	}
	if a.ExpiresAt == "" {
		return AccountOK
	}
	at, err := time.Parse(time.RFC3339, a.ExpiresAt)
	if err != nil {
		return AccountOK
	}
	switch {
	case !at.After(now):
		return AccountExpired
	case at.Sub(now) <= ExpiringWithin:
		return AccountExpiring
	}
	return AccountOK
}

// Usable reports an account the publisher may post with.
func (a Account) Usable(now time.Time) bool {
	s := a.StateAt(now)
	return s == AccountOK || s == AccountExpiring
}

// AccountsFile is content/accounts.yaml.
type AccountsFile struct {
	Accounts []Account      `yaml:"accounts"`
	Extra    map[string]any `yaml:",inline"`
}

// Slot is one posting time of an account.
type Slot struct {
	Weekday int    `yaml:"weekday" json:"weekday"`
	Time    string `yaml:"time" json:"time"`
}
