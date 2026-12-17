package service

import (
	"context"

	"github.com/aenix-io/aemarket/internal/sequences"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// SequenceHooks are what the sequence executor asks of the CRM: a graph
// playbook's create_deal on a meeting opens the company's deal ("Create
// deal") with the person of the intent.
func (s *Service) SequenceHooks() sequences.Hooks { return sequenceHooks{s} }

type sequenceHooks struct{ s *Service }

// CreateDeal opens the deal of the intent's company in its category's
// pipeline, with the intent's person (else everyone who replied or went
// further). A company that already has its deal is left as it is, so an
// intent handed twice opens one deal.
func (h sequenceHooks) CreateDeal(_ context.Context, in model.Intent) error {
	s := h.s
	c, ok := findCompany(s.store.Data(), in.CompanyID)
	if !ok {
		return NotFound("company", in.CompanyID)
	}
	if c.Pipedrive != nil && (c.Pipedrive.CRMDealID != "" || c.Pipedrive.DealID != 0) {
		return nil
	}
	var people []string
	if in.PersonID != "" {
		if p, err := s.person(s.store.Data(), in.PersonID); err == nil && p.CompanyID == c.ID {
			people = []string{p.ID}
		}
	}
	_, err := s.CreateCompanyDeal(sequences.Actor, c.ID, HandoverInput{PersonIDs: people})
	return err
}
