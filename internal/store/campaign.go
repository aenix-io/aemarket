package store

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The newsletter service's records (docs/design/crm.md, "Campaigns"):
//
//	crm/senders.yaml                          the sender identities
//	crm/suppressions.yaml                     the suppression list
//	crm/mailsync.yaml                         where each mailbox's sync stands
//	campaigns/<id>.yaml                       one campaign, without its recipients
//	campaigns/<id>/recipients/<xx>.yaml       the recipients whose address hashes to xx
//
// A campaign of 10 000 recipients gets an event (a delivery, a bounce, an
// unsubscribe) for each of them, one at a time, and every write is a
// commit. The recipients therefore live in 256 shard files per campaign,
// by the first byte of the SHA-256 of the address: an event rewrites one
// file of about 40 recipients, a batch of sends the shards it touched,
// and the campaign file itself only changes with the campaign.
const (
	campaignsDir     = "campaigns"
	sendersPath      = crmDir + "/senders.yaml"
	suppressionsPath = crmDir + "/suppressions.yaml"
	mailSyncPath     = crmDir + "/mailsync.yaml"
	// mailTemplatesPath holds the one-to-one email templates.
	mailTemplatesPath = crmDir + "/mail_templates.yaml"
	recipientsDir     = "recipients"
)

func campaignPath(id string) string { return campaignsDir + "/" + id + ".yaml" }

// RecipientShard is the shard of an address: two hex digits of the
// SHA-256 of its lower-case form.
func RecipientShard(email string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email))))
	return hex.EncodeToString(sum[:1])
}

func shardPath(campaignID, shard string) string {
	return campaignsDir + "/" + campaignID + "/" + recipientsDir + "/" + shard + ".yaml"
}

type sendersFile struct {
	Senders []model.SenderIdentity `yaml:"senders"`
	Extra   map[string]any         `yaml:",inline"`
}

type suppressionsFile struct {
	Suppressions []model.Suppression `yaml:"suppressions"`
	Extra        map[string]any      `yaml:",inline"`
}

type mailSyncFile struct {
	Mailboxes []model.MailboxSync `yaml:"mailboxes"`
	Extra     map[string]any      `yaml:",inline"`
}

type mailTemplatesFile struct {
	Templates []model.MailTemplate `yaml:"templates"`
	Extra     map[string]any       `yaml:",inline"`
}

type shardFile struct {
	Recipients []model.RecipientResult `yaml:"recipients"`
}

// CampaignResults are recipient results to put on a campaign: each
// replaces the result of the same address, or is added.
type CampaignResults struct {
	CampaignID string
	Results    []model.RecipientResult
	// Remove drops the results of these addresses (an erased person's).
	Remove []string
}

// loadCampaigns decodes one file of the newsletter service; handled is
// false for any other path.
func loadCampaigns(d *model.Dataset, extra *crmExtra, name, top string, raw []byte) (bool, error) {
	c := &d.CRM
	switch {
	case name == sendersPath:
		var f sendersFile
		err := yaml.Unmarshal(raw, &f)
		c.Senders = f.Senders
		return true, err
	case name == suppressionsPath:
		var f suppressionsFile
		err := yaml.Unmarshal(raw, &f)
		c.Suppressions = f.Suppressions
		return true, err
	case name == mailSyncPath:
		var f mailSyncFile
		err := yaml.Unmarshal(raw, &f)
		c.MailSync = f.Mailboxes
		return true, err
	case name == mailTemplatesPath:
		var f mailTemplatesFile
		err := yaml.Unmarshal(raw, &f)
		c.MailTemplates = f.Templates
		return true, err
	case top != campaignsDir:
		return false, nil
	}
	parts := strings.Split(name, "/")
	switch {
	case len(parts) == 2:
		var x model.Campaign
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = strings.TrimSuffix(parts[1], ".yaml")
			c.Campaigns = append(c.Campaigns, x)
		}
		return true, err
	case len(parts) == 4 && parts[2] == recipientsDir:
		var f shardFile
		err := yaml.Unmarshal(raw, &f)
		if err == nil {
			if extra.shards == nil {
				extra.shards = map[string][]model.RecipientResult{}
			}
			extra.shards[parts[1]] = append(extra.shards[parts[1]], f.Recipients...)
		}
		return true, err
	}
	return true, nil
}

// finishCampaigns puts the loaded shards on their campaigns, ordered by
// address, and totals them.
func finishCampaigns(d *model.Dataset, extra *crmExtra) {
	for i := range d.CRM.Campaigns {
		c := &d.CRM.Campaigns[i]
		if rs := extra.shards[c.ID]; len(rs) > 0 {
			c.Recipients = mergeResults(c.Recipients, rs)
		}
		if len(c.Recipients) > 0 {
			c.Stats = model.StatsOf(c.Recipients)
		}
	}
	extra.shards = nil
	sort.Slice(d.CRM.Campaigns, func(i, j int) bool { return d.CRM.Campaigns[i].ID < d.CRM.Campaigns[j].ID })
}

// mergeResults puts results over a list by address and keeps it ordered
// by address; the list given is not changed.
func mergeResults(cur, put []model.RecipientResult) []model.RecipientResult {
	idx := make(map[string]int, len(cur)+len(put))
	out := make([]model.RecipientResult, 0, len(cur)+len(put))
	for _, r := range cur {
		k := strings.ToLower(r.Email)
		if i, ok := idx[k]; ok {
			out[i] = r
			continue
		}
		idx[k] = len(out)
		out = append(out, r)
	}
	for _, r := range put {
		k := strings.ToLower(r.Email)
		if i, ok := idx[k]; ok {
			out[i] = r
			continue
		}
		idx[k] = len(out)
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Email) < strings.ToLower(out[j].Email) })
	return out
}

// cachedCampaign is the cached campaign with this id, or the zero campaign.
func (s *Store) cachedCampaign(id string) model.Campaign {
	for _, c := range s.data.CRM.Campaigns {
		if c.ID == id {
			return c
		}
	}
	return model.Campaign{}
}

// campaignRecipients is each campaign's recipients after a change: the
// cached ones with the change's results put over them.
func (s *Store) campaignRecipients(c CRMChange) map[string][]model.RecipientResult {
	out := map[string][]model.RecipientResult{}
	for _, cr := range c.CampaignResults {
		cur, ok := out[cr.CampaignID]
		if !ok {
			cached := s.cachedCampaign(cr.CampaignID)
			cur = cached.Recipients
		}
		cur = mergeResults(cur, cr.Results)
		if len(cr.Remove) > 0 {
			drop := map[string]bool{}
			for _, e := range cr.Remove {
				drop[strings.ToLower(e)] = true
			}
			kept := make([]model.RecipientResult, 0, len(cur))
			for _, r := range cur {
				if !drop[strings.ToLower(r.Email)] {
					kept = append(kept, r)
				}
			}
			cur = kept
		}
		out[cr.CampaignID] = cur
	}
	return out
}

// writesCampaigns are the file writes of a change's newsletter records.
func (s *Store) writesCampaigns(c CRMChange, put func(string, any) error, del func(string)) error {
	if c.Senders != nil {
		if err := put(sendersPath, sendersFile{Senders: orNone(*c.Senders)}); err != nil {
			return err
		}
	}
	if c.Suppressions != nil {
		if err := put(suppressionsPath, suppressionsFile{Suppressions: orNone(*c.Suppressions)}); err != nil {
			return err
		}
	}
	if c.MailSync != nil {
		if err := put(mailSyncPath, mailSyncFile{Mailboxes: orNone(*c.MailSync)}); err != nil {
			return err
		}
	}
	if c.MailTemplates != nil {
		if err := put(mailTemplatesPath, mailTemplatesFile{Templates: orNone(*c.MailTemplates)}); err != nil {
			return err
		}
	}
	merged := s.campaignRecipients(c)
	for _, x := range c.Campaigns {
		rs, ok := merged[x.ID]
		if !ok {
			cached := s.cachedCampaign(x.ID)
			rs = cached.Recipients
		}
		// The file holds no recipients, only their totals as of the write.
		x.Stats = model.StatsOf(rs)
		x.Recipients = nil
		if err := put(campaignPath(x.ID), x); err != nil {
			return err
		}
	}
	for _, cr := range c.CampaignResults {
		touched := map[string]bool{}
		for _, r := range cr.Results {
			touched[RecipientShard(r.Email)] = true
		}
		for _, e := range cr.Remove {
			touched[RecipientShard(e)] = true
		}
		byShard := map[string][]model.RecipientResult{}
		for _, r := range merged[cr.CampaignID] {
			if sh := RecipientShard(r.Email); touched[sh] {
				byShard[sh] = append(byShard[sh], r)
			}
		}
		shards := make([]string, 0, len(touched))
		for sh := range touched {
			shards = append(shards, sh)
		}
		sort.Strings(shards)
		for _, sh := range shards {
			if err := put(shardPath(cr.CampaignID, sh), shardFile{Recipients: byShard[sh]}); err != nil {
				return err
			}
		}
	}
	for _, id := range c.DeleteCampaigns {
		del(campaignPath(id))
		cached := s.cachedCampaign(id)
		seen := map[string]bool{}
		for _, r := range cached.Recipients {
			if sh := RecipientShard(r.Email); !seen[sh] {
				seen[sh] = true
				del(shardPath(id, sh))
			}
		}
	}
	return nil
}

// applyCampaigns mirrors a committed change's newsletter records in the
// cache.
func (s *Store) applyCampaigns(c CRMChange) {
	d := &s.data.CRM
	merged := s.campaignRecipients(c)
	if c.Senders != nil {
		d.Senders = append([]model.SenderIdentity(nil), *c.Senders...)
	}
	if c.Suppressions != nil {
		d.Suppressions = append([]model.Suppression(nil), *c.Suppressions...)
	}
	if c.MailSync != nil {
		d.MailSync = append([]model.MailboxSync(nil), *c.MailSync...)
	}
	if c.MailTemplates != nil {
		d.MailTemplates = append([]model.MailTemplate(nil), *c.MailTemplates...)
	}
	if len(c.Campaigns)+len(c.CampaignResults)+len(c.DeleteCampaigns) == 0 {
		return
	}
	puts := make([]model.Campaign, 0, len(c.Campaigns))
	for _, x := range c.Campaigns {
		cached := s.cachedCampaign(x.ID)
		x.Recipients = cached.Recipients
		puts = append(puts, x)
	}
	// upsert keeps the list as it is when only results came; what follows
	// changes its records in place, so it needs a list of its own.
	d.Campaigns = slices.Clone(upsert(d.Campaigns, puts, func(x model.Campaign) string { return x.ID }, c.DeleteCampaigns))
	for i := range d.Campaigns {
		x := &d.Campaigns[i]
		if rs, ok := merged[x.ID]; ok {
			x.Recipients = rs
		}
		x.Stats = model.StatsOf(x.Recipients)
	}
}

func copyCampaigns(c *model.CRMData) {
	c.Campaigns = append([]model.Campaign(nil), c.Campaigns...)
	c.Senders = append([]model.SenderIdentity(nil), c.Senders...)
	c.Suppressions = append([]model.Suppression(nil), c.Suppressions...)
	c.MailSync = append([]model.MailboxSync(nil), c.MailSync...)
	c.MailTemplates = append([]model.MailTemplate(nil), c.MailTemplates...)
}

func (c CRMChange) emptyCampaigns() bool {
	return c.Senders == nil && c.Suppressions == nil && c.EditSuppressions == nil && len(c.EditCampaigns) == 0 && c.MailSync == nil && c.MailTemplates == nil &&
		len(c.Campaigns)+len(c.CampaignResults)+len(c.DeleteCampaigns) == 0
}

// writesCampaignsTo adds the newsletter writes to a list.
func (s *Store) writesCampaignsTo(c CRMChange, writes *[]gitstore.FileWrite) error {
	put := func(p string, v any) error {
		data, err := yamlsafe.Marshal(v)
		if err != nil {
			return err
		}
		*writes = append(*writes, gitstore.FileWrite{Path: p, Data: data})
		return nil
	}
	return s.writesCampaigns(c, put, func(p string) { *writes = append(*writes, gitstore.FileWrite{Path: p}) })
}
