package service

import (
	"net/http"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Views are the saved views of a list one user sees: the shared ones and
// their own.
func (s *Service) Views(login, entity string) ([]model.SavedView, error) {
	if !slicesContains(model.ViewEntities, entity) {
		return nil, invalid("unknown list %q (%s)", entity, strings.Join(model.ViewEntities, ", "))
	}
	return model.VisibleViews(s.store.Data().CRM.Views, entity, login), nil
}

// PutView creates or replaces a saved view. A new view belongs to the
// caller; a shared view is any writer's to change, a personal one only
// its owner's, who also keeps it when someone shares it. Default is one
// view per list and owner: marking a view the default clears the mark on
// the others the caller sees.
func (s *Service) PutView(actor string, v model.SavedView) (model.SavedView, error) {
	if err := model.CheckView(&v); err != nil {
		return v, invalid("%v", err)
	}
	d := s.store.Data()
	views := append([]model.SavedView(nil), d.CRM.Views...)
	at := -1
	for i, x := range views {
		if x.ID == v.ID {
			at = i
			break
		}
	}
	v.Owner = actor
	if at >= 0 {
		old := views[at]
		if !model.CanChangeView(old, actor) {
			return v, errf(http.StatusForbidden, "notYourView", "view %q is %s's personal view", old.Name, old.Owner)
		}
		if old.Entity != v.Entity {
			return v, invalid("view %q belongs to the %s list", old.Name, old.Entity)
		}
		v.Owner = old.Owner
		if !v.Shared && old.Owner != actor {
			return v, errf(http.StatusForbidden, "notYourView", "only %s makes view %q personal again", old.Owner, old.Name)
		}
	}
	v.UpdatedAt, v.UpdatedBy = s.stamp(), actor
	if v.Default {
		for i := range views {
			x := &views[i]
			if x.ID != v.ID && x.Entity == v.Entity && x.Default && (x.Shared || x.Owner == actor) && model.CanChangeView(*x, actor) {
				x.Default = false
			}
		}
	}
	if at >= 0 {
		views[at] = v
	} else {
		views = append(views, v)
	}
	return v, s.store.Apply(actor, "save the view "+v.Name, store.Change{CRM: store.CRMChange{Views: &views}})
}

// DeleteView removes a saved view the caller may change.
func (s *Service) DeleteView(actor, id string) error {
	d := s.store.Data()
	views := []model.SavedView{}
	var gone *model.SavedView
	for _, x := range d.CRM.Views {
		if x.ID == id && (x.Shared || x.Owner == actor) {
			x := x
			gone = &x
			continue
		}
		views = append(views, x)
	}
	if gone == nil {
		return NotFound("view", id)
	}
	return s.store.Apply(actor, "remove the view "+gone.Name, store.Change{CRM: store.CRMChange{Views: &views}})
}

func slicesContains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}
