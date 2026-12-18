package service

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/pipedrive"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// PipedriveTemplates is the part of the Pipedrive client that lists the
// mail templates; a client without it cannot bring them over.
type PipedriveTemplates interface {
	MailTemplates(ctx context.Context) ([]pipedrive.MailTemplate, error)
}

// MailTemplates lists the one-to-one email templates by name.
func (s *Service) MailTemplates() []model.MailTemplate {
	out := append([]model.MailTemplate(nil), s.store.Data().CRM.MailTemplates...)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	if out == nil {
		out = []model.MailTemplate{}
	}
	return out
}

// PutMailTemplate adds a template (no id) or replaces the one with its id.
func (s *Service) PutMailTemplate(actor string, t model.MailTemplate) (model.MailTemplate, error) {
	t.Name, t.Subject = strings.TrimSpace(t.Name), strings.TrimSpace(t.Subject)
	t.Body = strings.TrimRight(t.Body, " \n\t")
	if t.Name == "" {
		return t, invalid("A template needs a name.")
	}
	if strings.TrimSpace(t.Body) == "" {
		return t, invalid("A template needs a body: the text of the email.")
	}
	d := s.store.Data()
	list := append([]model.MailTemplate(nil), d.CRM.MailTemplates...)
	t.UpdatedAt = s.stamp()
	if t.ID == "" {
		t.ID = newID(s.Now())
		t.CreatedBy = actor
		list = append(list, t)
	} else {
		found := false
		for i := range list {
			if list[i].ID == t.ID {
				t.CreatedBy, t.PipedriveID, t.Extra = list[i].CreatedBy, list[i].PipedriveID, list[i].Extra
				list[i], found = t, true
			}
		}
		if !found {
			return t, NotFound("template", t.ID)
		}
	}
	return t, s.store.Apply(actor, "mail template "+t.Name, store.Change{CRM: store.CRMChange{MailTemplates: &list}})
}

// DeleteMailTemplate removes a template.
func (s *Service) DeleteMailTemplate(actor, id string) error {
	d := s.store.Data()
	var list []model.MailTemplate
	name := ""
	for _, t := range d.CRM.MailTemplates {
		if t.ID == id {
			name = t.Name
			continue
		}
		list = append(list, t)
	}
	if name == "" {
		return NotFound("template", id)
	}
	if list == nil {
		list = []model.MailTemplate{}
	}
	return s.store.Apply(actor, "remove mail template "+name, store.Change{CRM: store.CRMChange{MailTemplates: &list}})
}

// TemplateImport says how many Pipedrive templates were brought over and
// how many were here already.
type TemplateImport struct {
	Added   int `json:"added"`
	Already int `json:"already"`
}

// ImportPipedriveTemplates brings the Pipedrive mail templates that are not
// here yet (by their Pipedrive id), their HTML turned into plain text. A
// template brought earlier is never overwritten, so edits made here stay.
func (s *Service) ImportPipedriveTemplates(ctx context.Context, actor string) (TemplateImport, error) {
	var res TemplateImport
	if s.pd == nil || !s.pd.Configured() {
		return res, ErrNotConfigured
	}
	src, ok := s.pd.(PipedriveTemplates)
	if !ok {
		return res, errf(http.StatusNotImplemented, "pipedriveNoTemplates", "This Pipedrive connection cannot list mail templates.")
	}
	pts, err := src.MailTemplates(ctx)
	if err != nil {
		return res, failed(http.StatusBadGateway, "pipedriveFailed", "Pipedrive did not answer as expected. Try again later.", err)
	}
	d := s.store.Data()
	have := map[int]bool{}
	for _, t := range d.CRM.MailTemplates {
		if t.PipedriveID != 0 {
			have[t.PipedriveID] = true
		}
	}
	list := append([]model.MailTemplate(nil), d.CRM.MailTemplates...)
	now := s.Now()
	for _, p := range pts {
		if have[int(p.ID)] {
			res.Already++
			continue
		}
		body := pipedriveMerge(strings.TrimSpace(pdimport.HTMLToText(p.Content)))
		if body == "" {
			body = "(Pipedrive kept no text for this template.)"
		}
		list = append(list, model.MailTemplate{ID: newID(now), Name: strings.TrimSpace(p.Name), Subject: pipedriveMerge(strings.TrimSpace(p.Subject)),
			Body: body, PipedriveID: int(p.ID), CreatedBy: actor, UpdatedAt: s.stamp()})
		res.Added++
	}
	if res.Added == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, "mail templates from Pipedrive", store.Change{CRM: store.CRMChange{MailTemplates: &list}})
}

// pdMergeField is Pipedrive's merge field as a template's subject keeps
// it: ![field={person};placeholder={First name};name=...;key=...;value={};].
var pdMergeField = regexp.MustCompile(`!?\[field=\{([^}]*)\};placeholder=\{([^}]*)\}[^\]]*\]`)

// pdPlaceholder is a merge field as the body's text keeps it: [First name].
var pdPlaceholder = regexp.MustCompile(`\[([^\[\]\n]{1,40})\]`)

// pipedriveMerge turns Pipedrive's merge fields into ours where there is
// one ({{first_name}}, {{name}}, {{company}}, {{deal}}, {{my_name}}) and
// into a visible [placeholder] otherwise, which the sender fills by hand.
func pipedriveMerge(s string) string {
	s = pdMergeField.ReplaceAllStringFunc(s, func(m string) string {
		return "[" + pdMergeField.FindStringSubmatch(m)[2] + "]"
	})
	return pdPlaceholder.ReplaceAllStringFunc(s, func(m string) string {
		switch strings.ToLower(strings.TrimSpace(m[1 : len(m)-1])) {
		case "first name", "person first name", "имя":
			return "{{first_name}}"
		case "person name", "full name", "contact person":
			return "{{name}}"
		case "organization name", "organization", "company", "company name":
			return "{{company}}"
		case "deal title", "deal name":
			return "{{deal}}"
		case "sender name", "my name", "user name", "your name":
			return "{{my_name}}"
		}
		return m
	})
}
