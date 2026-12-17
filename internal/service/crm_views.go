package service

import (
	"net/http"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// DeleteView takes one saved view off a list: a shared view, or one of the
// caller's personal ones. Other people's personal views are not found.
func (s *Service) DeleteView(actor, entity, id string) error {
	if problems := model.ValidateViews(entity, nil); len(problems) > 0 {
		return invalid("%s", problems[0])
	}
	d := s.store.Data()
	all, ok := model.RemoveView(d.CRM.Views, entity, actor, id)
	if !ok {
		return errf(http.StatusNotFound, "viewNotFound", "there is no view \"%s\" on the %s list", id, entity)
	}
	return s.store.Apply(actor, "delete a saved view of "+entity+" lists", store.Change{CRM: store.CRMChange{Views: &all}})
}
