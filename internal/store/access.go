package store

import (
	"errors"
	"fmt"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/go-git/go-git/v5/plumbing/object"
	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Policy returns the policy at the current data repository commit.
func (s *Store) Policy() (access.Policy, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var p access.Policy
	head := s.repo.Head()
	if s.policyHead != head {
		var raw []byte
		err := s.reindexed("read policy", func() error {
			var err error
			raw, err = s.readPolicyLocked()
			return err
		})
		if err != nil {
			return p, err
		}
		s.policyRaw, s.policyHead = raw, head
	}
	if err := yaml.Unmarshal(s.policyRaw, &p); err != nil {
		return p, errors.New("invalid stored access policy")
	}
	return p, nil
}

// SetPolicy commits a policy under the acting user's stable id.
func (s *Store) SetPolicy(actor string, p access.Policy) error {
	raw, err := yaml.Marshal(p)
	if err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_, err = s.repo.Commit(gitstore.Action{Name: "access-policy", Actor: actor, Summary: "access: update policy"}, []gitstore.FileWrite{{Path: "access/policy.yaml", Data: raw}})
	if err != nil {
		return errors.New("could not commit access policy")
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

func (s *Store) readPolicyLocked() ([]byte, error) {
	commit, err := s.repo.CommitObject(s.repo.Head())
	if err != nil {
		return nil, fmt.Errorf("cannot read access policy: %w", err)
	}
	file, err := commit.File("access/policy.yaml")
	if errors.Is(err, object.ErrFileNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read access policy: %w", err)
	}
	raw, err := file.Contents()
	if err != nil {
		return nil, fmt.Errorf("cannot read access policy: %w", err)
	}
	return []byte(raw), nil
}
