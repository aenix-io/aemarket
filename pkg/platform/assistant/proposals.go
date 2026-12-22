package assistant

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// The states of a proposal: Claude makes it pending; the user applies or
// discards it in the product, or Claude withdraws it.
const (
	StatusPending   = "pending"
	StatusApplied   = "applied"
	StatusDiscarded = "discarded"
	StatusWithdrawn = "withdrawn"
)

// Proposal is a change the user's Claude proposed. It stays in the user's
// inbox in the product until the user applies or discards it; nothing
// changes before Apply.
type Proposal struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Summary string `json:"summary"`
	// Reason is why Claude proposes it: what it saw, how often, when.
	Reason string `json:"reason,omitempty"`
	// Details are short lines of what the change contains (the widgets of
	// a dashboard, the conditions of a rule).
	Details  []string        `json:"details,omitempty"`
	Payload  json.RawMessage `json:"payload"`
	Status   string          `json:"status"`
	ChangeID string          `json:"change_id,omitempty"`
	// Note is the reason the user gave for discarding it, or Claude's for
	// withdrawing it; the audits read it so as not to propose it again.
	Note    string `json:"note,omitempty"`
	At      string `json:"at"`
	Decided string `json:"decided,omitempty"`
}

// maxPending is how many proposals may wait in a user's inbox; maxKept how
// many decided ones are kept for the audits to read.
const (
	maxPending = 50
	maxKept    = 200
)

// propose stores a new pending proposal in the caller's inbox.
func (a *Assistant) propose(c Caller, kind, summary, reason string, details []string, payload any) (Proposal, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Proposal{}, err
	}
	p := Proposal{ID: newID(), Kind: kind, Summary: summary, Reason: clip(reason, 1000), Details: details, Payload: raw, Status: StatusPending, At: stamp(a.cfg.Now())}
	_, err = a.cfg.Files.UpdateProposals(c.Login, func(list []Proposal) ([]Proposal, error) {
		pending := 0
		for _, x := range list {
			if x.Status == StatusPending {
				pending++
			}
		}
		if pending >= maxPending {
			return nil, conflict("the user already has %d proposals waiting; wait until they apply or discard some, or withdraw your older ones", pending)
		}
		return trimDecided(append(list, p)), nil
	})
	return p, err
}

// trimDecided drops the oldest decided proposals beyond maxKept.
func trimDecided(list []Proposal) []Proposal {
	decided := 0
	for _, p := range list {
		if p.Status != StatusPending {
			decided++
		}
	}
	for i := 0; decided > maxKept && i < len(list); {
		if list[i].Status != StatusPending {
			list = slices.Delete(list, i, i+1)
			decided--
			continue
		}
		i++
	}
	return list
}

// Proposals lists the caller's proposals, the newest first; with status,
// only those in that state.
func (a *Assistant) Proposals(c Caller, status string) ([]Proposal, error) {
	list, err := a.cfg.Files.Proposals(c.Login)
	if err != nil {
		return nil, err
	}
	out := []Proposal{}
	for i := len(list) - 1; i >= 0; i-- {
		if status == "" || list[i].Status == status {
			out = append(out, list[i])
		}
	}
	return out, nil
}

// PendingCount is how many proposals wait for the caller.
func (a *Assistant) PendingCount(c Caller) (int, error) {
	list, err := a.Proposals(c, StatusPending)
	return len(list), err
}

func (a *Assistant) proposal(c Caller, id string) (Proposal, error) {
	list, err := a.cfg.Files.Proposals(c.Login)
	if err != nil {
		return Proposal{}, err
	}
	i := slices.IndexFunc(list, func(p Proposal) bool { return p.ID == id })
	if i < 0 {
		return Proposal{}, ErrNotFound
	}
	return list[i], nil
}

// decide moves a pending proposal of the caller to status.
func (a *Assistant) decide(c Caller, id, status, changeID, note string) (Proposal, error) {
	var out Proposal
	_, err := a.cfg.Files.UpdateProposals(c.Login, func(list []Proposal) ([]Proposal, error) {
		i := slices.IndexFunc(list, func(p Proposal) bool { return p.ID == id })
		if i < 0 {
			return nil, ErrNotFound
		}
		if list[i].Status != StatusPending {
			out = list[i]
			return nil, conflict("this proposal was already %s", list[i].Status)
		}
		list[i].Status, list[i].ChangeID, list[i].Note, list[i].Decided = status, changeID, clip(note, 1000), stamp(a.cfg.Now())
		out = list[i]
		return list, nil
	})
	return out, err
}

// DiscardProposal marks one of the caller's pending proposals discarded,
// with the user's reason when they gave one.
func (a *Assistant) DiscardProposal(c Caller, id, reason string) (Proposal, error) {
	return a.decide(c, id, StatusDiscarded, "", reason)
}

// WithdrawProposal is Claude taking back one of its pending proposals.
func (a *Assistant) WithdrawProposal(c Caller, id, reason string) (Proposal, error) {
	return a.decide(c, id, StatusWithdrawn, "", reason)
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

// CompanyAudit is when an administrator's Claude last started the company
// audit, so audits by several administrators do not repeat each other.
type CompanyAudit struct {
	At    string `json:"at"`
	Login string `json:"login"`
}

// LastCompanyAudit reads the last company audit; zero when there was none.
func (f *Files) LastCompanyAudit() (CompanyAudit, error) {
	var out CompanyAudit
	raw, err := os.ReadFile(filepath.Join(f.Dir, "assistant", "company-audit.json"))
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(raw, &out)
}

// SetCompanyAudit records the start of a company audit.
func (f *Files) SetCompanyAudit(ca CompanyAudit) error {
	raw, err := json.Marshal(ca)
	if err != nil {
		return err
	}
	f.amu.Lock()
	defer f.amu.Unlock()
	dir := filepath.Join(f.Dir, "assistant")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".company-audit.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "company-audit.json"))
}
