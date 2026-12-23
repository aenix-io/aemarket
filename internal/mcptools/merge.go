package mcptools

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/service"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// addMerge adds the tools for duplicate companies and people: the list of
// possible duplicates and a merge proposal. The merge itself is made by a
// person on the merge screen, or by crm_merge once they confirmed it.
func addMerge(s *mcp.Server, t *tools) {
	add(s, &mcp.Tool{Name: "crm_duplicates", Description: "List the companies and people that may be duplicates: the pairs the Pipedrive import kept apart (source pipedrive) and the pairs found now (source live: companies with the same domain or the same name without the legal form, people with a common email address, the same LinkedIn profile or the same name at the same company). Filters: kind (company or person), id (only the pairs of that record), dismissed (also the pairs marked as different records). Each pair names both records (id, of_id, name, of_name) and what they share (reason, value). Propose a merge with crm_propose_merge."}, t.crmDuplicates)
	add(s, &mcp.Tool{Name: "crm_propose_merge", Description: "Work out a merge of two companies or two people without making it: kind (company or person), keep_id (the record that stays) and other_id (the record folded into it). Returns both records, the fields both fill differently with the value each has and the default choice, the survivor as the defaults make it, how many records of each kind would move to the survivor (deals, people, tasks, notes, email threads, files, touches, signals, events, content, form submissions, sequences, drafts) and url, the merge screen with the two records. Give the user the url and your recommendation (which record to keep, which values to choose and why); they merge on that screen, or agree and you call crm_merge."}, t.crmProposeMerge)
}

type crmDuplicatesIn struct {
	Kind      string `json:"kind,omitempty" jsonschema:"company or person; empty lists both"`
	ID        string `json:"id,omitempty" jsonschema:"only the pairs of this company or person"`
	Dismissed bool   `json:"dismissed,omitempty" jsonschema:"also list the pairs marked as different records"`
}

func (t *tools) crmDuplicates(ctx context.Context, _ *mcp.CallToolRequest, in crmDuplicatesIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	list, err := t.svc.Duplicates(service.DuplicatesQuery{Kind: in.Kind, ID: in.ID, Dismissed: in.Dismissed})
	if err != nil {
		return nil, nil, err
	}
	return nil, struct {
		Pairs []model.DuplicateCandidate `json:"pairs"`
		Total int                        `json:"total"`
	}{list, len(list)}, nil
}

type crmProposeMergeIn struct {
	Kind    string `json:"kind" jsonschema:"company or person"`
	KeepID  string `json:"keep_id" jsonschema:"the record that stays"`
	OtherID string `json:"other_id" jsonschema:"the record that would be folded into it and removed"`
}

func (t *tools) crmProposeMerge(ctx context.Context, _ *mcp.CallToolRequest, in crmProposeMergeIn) (*mcp.CallToolResult, any, error) {
	if _, err := t.visitor(ctx, false); err != nil {
		return nil, nil, err
	}
	pv, err := t.svc.MergePreview(service.MergeInput{Kind: in.Kind, KeepID: in.KeepID, OtherID: in.OtherID})
	if err != nil {
		return nil, nil, err
	}
	return nil, pv, nil
}
