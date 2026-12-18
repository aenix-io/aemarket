package service

import (
	"fmt"
	"net/http"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// EnrolResult is what enrolling a list of companies in a playbook did (or,
// on a dry run, would do): the companies started and those left out, each
// with the reason.
type EnrolResult struct {
	Playbook string         `json:"playbook"`
	DryRun   bool           `json:"dry_run"`
	Started  []EnrolRow     `json:"started"`
	Skipped  []EnrolRow     `json:"skipped"`
	Failed   []EnrolRow     `json:"failed"`
	Counts   map[string]int `json:"counts"`
}

// EnrolRow is one company of an enrolment.
type EnrolRow struct {
	CompanyID string `json:"company_id"`
	Name      string `json:"name"`
	Reason    string `json:"reason,omitempty"`
}

// enrolCap is the most companies one enrolment starts, so a list chosen by
// mistake cannot flood the mailboxes and the LinkedIn tasks at once.
const enrolCap = 200

// enrolSkip says why a company cannot start the playbook now, or "".
func enrolSkip(pb model.Playbook, people []model.PersonView, c model.Company, running map[string]model.Sequence) string {
	switch q, ok := running[c.ID]; {
	case c.Parked:
		return "parked"
	case c.Pipedrive != nil && (c.Pipedrive.CRMDealID != "" || c.Pipedrive.DealID != 0):
		return "already has a deal"
	case ok && (q.Status == model.SeqActive || q.Status == model.SeqPaused):
		return "already in a sequence"
	}
	old := running[c.ID]
	if pb.IsGraph() {
		if len(model.GraphCandidates(pb, model.Sequence{Declined: old.Declined, Bounced: old.Bounced}, people, c.ID)) > 0 {
			return ""
		}
	} else if len(model.SwitchOrder(pb.Roles, people, c.ID, old.Tried, old.Declined, old.Bounced)) > 0 {
		return ""
	}
	return "nobody left to work through"
}

// EnrolSequences starts the playbook at each of the companies (a list a
// screen chose: a CRM list's filter or a segment), skipping those parked,
// handed over, already in a sequence or without people, at most enrolCap
// at once. A dry run only says what would happen.
func (s *Service) EnrolSequences(actor, playbookID string, companyIDs []string, dry bool) (EnrolResult, error) {
	d := s.store.Data()
	var pb *model.Playbook
	for i := range d.Playbooks {
		if d.Playbooks[i].ID == playbookID {
			pb = &d.Playbooks[i]
		}
	}
	if pb == nil {
		return EnrolResult{}, NotFound("playbook", playbookID)
	}
	if len(companyIDs) == 0 {
		return EnrolResult{}, invalid("Choose the companies to enrol: no company matches the list.")
	}
	byID := map[string]model.Company{}
	for _, c := range d.Companies {
		byID[c.ID] = c
	}
	people := s.View().People
	running := map[string]model.Sequence{}
	for _, q := range d.Sequences {
		running[q.CompanyID] = q
	}
	out := EnrolResult{Playbook: playbookID, DryRun: dry, Started: []EnrolRow{}, Skipped: []EnrolRow{}, Failed: []EnrolRow{}, Counts: map[string]int{}}
	seen := map[string]bool{}
	for _, id := range companyIDs {
		c, ok := byID[id]
		if !ok || seen[id] {
			continue
		}
		seen[id] = true
		row := EnrolRow{CompanyID: c.ID, Name: c.Name}
		if why := enrolSkip(*pb, people, c, running); why != "" {
			row.Reason = why
			out.Skipped = append(out.Skipped, row)
			out.Counts[why]++
			continue
		}
		if len(out.Started) >= enrolCap {
			row.Reason = fmt.Sprintf("over the %d a single enrolment starts", enrolCap)
			out.Skipped = append(out.Skipped, row)
			out.Counts["over the cap"]++
			continue
		}
		if !dry {
			if _, err := s.StartSequence(actor, c.ID, playbookID); err != nil {
				row.Reason = err.Error()
				if e, ok := AsError(err); ok {
					row.Reason = e.Detail
				}
				out.Failed = append(out.Failed, row)
				continue
			}
		}
		out.Started = append(out.Started, row)
	}
	if !dry && len(out.Started) == 0 && len(out.Failed) > 0 {
		return out, errf(http.StatusConflict, "enrolFailed", "No company started: %s", out.Failed[0].Reason)
	}
	return out, nil
}
