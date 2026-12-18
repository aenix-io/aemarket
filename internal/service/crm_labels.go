package service

import (
	"context"
	"net/http"

	"github.com/aenix-io/aemarket/internal/pipedrive"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// PipedriveLabels is the part of the Pipedrive client that reads the
// labels of organizations and persons.
type PipedriveLabels interface {
	RecordLabels(ctx context.Context) (pipedrive.Labels, error)
}

// LabelImport says how many companies and people got a Pipedrive label as
// a tag.
type LabelImport struct {
	Companies int `json:"companies"`
	People    int `json:"people"`
}

// ImportPipedriveLabels adds each Pipedrive organization's and person's
// labels to the matched company's or person's tags. It only adds: a tag
// removed here comes back on the next run only while Pipedrive keeps the
// label, and tags set here stay.
func (s *Service) ImportPipedriveLabels(ctx context.Context, actor string) (LabelImport, error) {
	var res LabelImport
	if s.pd == nil || !s.pd.Configured() {
		return res, ErrNotConfigured
	}
	src, ok := s.pd.(PipedriveLabels)
	if !ok {
		return res, errf(http.StatusNotImplemented, "pipedriveNoLabels", "This Pipedrive connection cannot read labels.")
	}
	l, err := src.RecordLabels(ctx)
	if err != nil {
		return res, failed(http.StatusBadGateway, "pipedriveFailed", "Pipedrive did not answer as expected. Try again later.", err)
	}
	d := s.store.Data()
	var ch store.Change
	for _, c := range d.Companies {
		if add := l.Orgs[int64(c.PipedriveID)]; c.PipedriveID != 0 && len(add) > 0 {
			if tags := model.ApplyTags(c.Tags, add, nil); len(tags) > len(c.Tags) {
				c.Tags = tags
				ch.Companies = append(ch.Companies, c)
			}
		}
	}
	for _, p := range d.People {
		if add := l.Persons[int64(p.PipedriveID)]; p.PipedriveID != 0 && len(add) > 0 {
			if tags := model.ApplyTags(p.Tags, add, nil); len(tags) > len(p.Tags) {
				p.Tags = tags
				ch.People = append(ch.People, p)
			}
		}
	}
	res = LabelImport{Companies: len(ch.Companies), People: len(ch.People)}
	if res.Companies+res.People == 0 {
		return res, nil
	}
	return res, s.store.Apply(actor, "labels from Pipedrive as tags", ch)
}
