package service

import "github.com/aenix-io/aemarket/pkg/platform/access"

// AccessPolicy reads the current policy from the data repository.
func (s *Service) AccessPolicy() (access.Policy, error) { return s.store.Policy() }

// SetAccessPolicy commits the validated policy as the given user.
func (s *Service) SetAccessPolicy(actor string, p access.Policy) error {
	return s.store.SetPolicy(actor, p)
}
