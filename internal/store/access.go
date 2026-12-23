package store

import (
	"errors"
	"fmt"

	"github.com/aenix-io/aemarket/pkg/platform/access"
	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Policy returns the policy at the current data repository commit.
func (s *Store) Policy() (access.Policy, error) {
	var p access.Policy
	err := s.db.Locked(func() error {
		head := s.repo.Head()
		if s.policyHead != head {
			var raw []byte
			err := s.reindexed("read policy", func() error {
				var err error
				raw, err = s.readPolicyLocked()
				return err
			})
			if err != nil {
				return err
			}
			s.policyRaw, s.policyHead = raw, head
		}
		if err := yamlsafe.Unmarshal(s.policyRaw, &p); err != nil {
			return errors.New("invalid stored access policy")
		}
		return nil
	})
	return p, err
}

// SetPolicy commits a policy under the acting user's stable id.
func (s *Store) SetPolicy(actor string, p access.Policy) error {
	raw, err := yamlsafe.Marshal(p)
	if err != nil {
		return err
	}
	if err := s.db.Commit(actor, "update the access policy", []gitstore.FileWrite{{Path: "access/policy.yaml", Data: raw}}, nil); err != nil {
		return errors.New("could not commit access policy")
	}
	return nil
}

func (s *Store) readPolicyLocked() ([]byte, error) {
	commit, err := s.repo.CommitObject(s.repo.Head())
	if err != nil {
		return nil, fmt.Errorf("cannot read access policy: %w", err)
	}
	// gitdb.File: a policy that cannot be read must not pass for no policy.
	file, err := gitdb.File(commit, "access/policy.yaml")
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
