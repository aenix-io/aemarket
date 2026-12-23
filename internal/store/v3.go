package store

import (
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The v3 records: playbooks/<id>.yaml, templates/<id>.md,
// sequences/<company-id>.yaml, drafts/<id>.yaml, mailboxes/<id>.yaml and
// credits/<yyyy>/<mm>/<id>.yaml.

func loadV3(d *model.Dataset, paths map[string]string, name, top, id string, raw []byte, isTemplate bool) error {
	switch {
	case isTemplate:
		t, err := decodeTemplate(raw)
		if err == nil {
			t.ID = id
			d.Templates = append(d.Templates, t)
		}
		return err
	case top == playbooksDir:
		var x model.Playbook
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			d.Playbooks = append(d.Playbooks, x)
		}
		return err
	case top == sequencesDir:
		var x model.Sequence
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.CompanyID = id
			d.Sequences = append(d.Sequences, x)
		}
		return err
	case top == draftsDir:
		var x model.Draft
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			d.Drafts = append(d.Drafts, x)
		}
		return err
	case top == mailboxesDir:
		var x model.Mailbox
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			d.Mailboxes = append(d.Mailboxes, x)
		}
		return err
	case top == creditsDir:
		var x model.Credit
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			d.Credits = append(d.Credits, x)
			paths[id] = name
		}
		return err
	}
	return nil
}

func sortV3(d *model.Dataset) {
	sort.Slice(d.Playbooks, func(i, j int) bool { return d.Playbooks[i].ID < d.Playbooks[j].ID })
	sort.Slice(d.Templates, func(i, j int) bool { return d.Templates[i].ID < d.Templates[j].ID })
	sort.Slice(d.Sequences, func(i, j int) bool { return d.Sequences[i].CompanyID < d.Sequences[j].CompanyID })
	sort.Slice(d.Drafts, func(i, j int) bool { return d.Drafts[i].ID < d.Drafts[j].ID })
	sort.Slice(d.Mailboxes, func(i, j int) bool { return d.Mailboxes[i].Email < d.Mailboxes[j].Email })
	sort.Slice(d.Credits, func(i, j int) bool { return d.Credits[i].ID < d.Credits[j].ID })
}

func (c Change) emptyV3() bool {
	return len(c.Playbooks)+len(c.Templates)+len(c.Sequences)+len(c.Drafts)+len(c.Mailboxes)+len(c.Credits)+
		len(c.DeletePlaybooks)+len(c.DeleteTemplates)+len(c.DeleteSequences)+len(c.DeleteDrafts)+len(c.DeleteMailboxes) == 0
}

// writesV3 are the file writes of a change's v3 records.
func (s *Store) writesV3(c Change, newPaths map[string]string) ([]gitstore.FileWrite, error) {
	var writes []gitstore.FileWrite
	put := func(p string, v any) error {
		data, err := yamlsafe.Marshal(v)
		if err != nil {
			return err
		}
		writes = append(writes, gitstore.FileWrite{Path: p, Data: data})
		return nil
	}
	for _, x := range c.Playbooks {
		if err := put(playbookPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Templates {
		data, err := encodeTemplate(x)
		if err != nil {
			return nil, err
		}
		writes = append(writes, gitstore.FileWrite{Path: templatePath(x.ID), Data: data})
	}
	for _, x := range c.Sequences {
		if err := put(sequencePath(x.CompanyID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Drafts {
		if err := put(draftPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Mailboxes {
		if err := put(mailboxPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Credits {
		p := s.paths[x.ID]
		if p == "" {
			p = datedPath(creditsDir, x.ID, x.At)
		}
		newPaths[x.ID] = p
		if err := put(p, x); err != nil {
			return nil, err
		}
	}
	del := func(p string) { writes = append(writes, gitstore.FileWrite{Path: p}) }
	for _, id := range c.DeletePlaybooks {
		del(playbookPath(id))
	}
	for _, id := range c.DeleteTemplates {
		del(templatePath(id))
	}
	for _, id := range c.DeleteSequences {
		del(sequencePath(id))
	}
	for _, id := range c.DeleteDrafts {
		del(draftPath(id))
	}
	for _, id := range c.DeleteMailboxes {
		del(mailboxPath(id))
	}
	return writes, nil
}

func applyV3(d *model.Dataset, c Change) {
	d.Playbooks = upsert(d.Playbooks, c.Playbooks, func(x model.Playbook) string { return x.ID }, c.DeletePlaybooks)
	d.Templates = upsert(d.Templates, c.Templates, func(x model.Template) string { return x.ID }, c.DeleteTemplates)
	d.Sequences = upsert(d.Sequences, c.Sequences, func(x model.Sequence) string { return x.CompanyID }, c.DeleteSequences)
	d.Drafts = upsert(d.Drafts, c.Drafts, func(x model.Draft) string { return x.ID }, c.DeleteDrafts)
	d.Mailboxes = upsert(d.Mailboxes, c.Mailboxes, func(x model.Mailbox) string { return x.ID }, c.DeleteMailboxes)
	d.Credits = upsert(d.Credits, c.Credits, func(x model.Credit) string { return x.ID }, nil)
}

// File is one file of the repository at its head, for tests and the
// template's raw view.
func (s *Store) File(name string) (string, error) {
	var out string
	err := s.db.Locked(func() error {
		return s.reindexed("read "+name, func() error {
			c, err := s.repo.CommitObject(s.repo.Head())
			if err != nil {
				return err
			}
			f, err := c.File(name)
			if err != nil {
				return err
			}
			out, err = f.Contents()
			return err
		})
	})
	return out, err
}
