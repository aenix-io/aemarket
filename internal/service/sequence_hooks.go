package service

import (
	"context"
	"fmt"
	"slices"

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

// CreateReplyTask plans a CRM task due today to answer the person whose
// reply stopped the sequence, owned by the company's owner (else whoever
// started the sequence, else the default assistant's principal) and linked
// to the company's deal when it has one. An open task for the same reply
// already on record is left as it is, so an intent handed twice plans one
// task.
func (h sequenceHooks) CreateReplyTask(_ context.Context, in model.Intent) error {
	s := h.s
	d := s.store.Data()
	c, ok := findCompany(d, in.CompanyID)
	if !ok {
		return NotFound("company", in.CompanyID)
	}
	p, err := s.person(d, in.PersonID)
	if err != nil {
		return err
	}
	subject := "Answer " + p.Name + "'s reply"
	for _, a := range d.CRM.Activities {
		if !a.Done && a.Subject == subject && slices.Contains(a.PersonIDs, p.ID) {
			return nil
		}
	}
	owner := c.Owner
	for _, q := range d.Sequences {
		if owner == "" && q.CompanyID == c.ID {
			for i := len(q.History) - 1; i >= 0; i-- {
				if e := q.History[i]; (e.Kind == "manual" || e.Kind == "start") && e.By != "" {
					owner = e.By
					break
				}
			}
		}
	}
	if owner == "" {
		owner = model.DefaultPrepFor
	}
	playbook := in.Playbook
	for _, pb := range d.Playbooks {
		if pb.ID == in.Playbook && pb.Name != "" {
			playbook = pb.Name
		}
	}
	kind, due := string(model.ActivityTask), s.Now().In(s.Location).Format("2006-01-02")
	note := fmt.Sprintf("%s at %s answered the sequence \"%s\" (%s). The sequence has stopped for the whole company.", p.Name, c.Name, playbook, in.Reason)
	ai := ActivityInput{Kind: &kind, Subject: &subject, Due: &due, Owner: &owner, CompanyID: &c.ID, PersonIDs: &[]string{p.ID}, Note: &note}
	if c.Pipedrive != nil && c.Pipedrive.CRMDealID != "" {
		ai.DealID = &c.Pipedrive.CRMDealID
	}
	_, err = s.CreateActivity(sequences.Actor, ai)
	return err
}
