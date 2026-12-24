package service

import (
	"net/http"
	"slices"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// This file is what the CRM does for the modules behind pkg/crmapi, besides
// the operations people have too.

// Staff is an employee as a module may know them.
type Staff struct {
	Login, Name, Email string
	Portal, Admin      bool
}

// StaffMember finds an employee by login; false for one the access policy
// does not name or gives no right to, as after they left.
func (s *Service) StaffMember(login string) (Staff, bool) {
	p, err := s.store.Policy()
	if err != nil || login == "" {
		return Staff{}, false
	}
	admins := make([]string, 0, len(s.Ops.Admins))
	for _, a := range s.Ops.Admins {
		admins = append(admins, strings.ToLower(strings.TrimSpace(a)))
	}
	g := p.GrantOf(login, admins)
	if !g.View && !g.Admin && !g.Review {
		return Staff{}, false
	}
	name := p.DisplayNames()[login]
	if name == "" {
		name = login
	}
	return Staff{Login: login, Name: name, Email: s.userEmail(s.store.Data(), login), Portal: g.Portal, Admin: g.Admin}, true
}

// StaffMembers are the employees the access policy names, by login.
func (s *Service) StaffMembers() ([]Staff, error) {
	p, err := s.store.Policy()
	if err != nil {
		return nil, err
	}
	out := []Staff{}
	for id := range p.Users {
		if x, ok := s.StaffMember(id); ok {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b Staff) int { return strings.Compare(a.Login, b.Login) })
	return out, nil
}

// NotifyPortal puts an entry about a portal into an employee's bell.
func (s *Service) NotifyPortal(login, subject, body, companyID string) error {
	n := model.Notification{ID: newID(s.Now()), Login: login, Kind: model.NotifyPortal, At: s.Now().UTC().Format(time.RFC3339),
		Subject: subject, Body: body, CompanyID: companyID}
	return s.store.Apply(RemindActor, "portal: notify "+login, storeNotifications([]model.Notification{n}))
}

// guardMerge asks the modules whether two records may become one.
func (s *Service) guardMerge(in MergeInput) error {
	if s.MergeGuard == nil {
		return nil
	}
	if err := s.MergeGuard(in.Kind, in.KeepID, in.OtherID); err != nil {
		return errf(http.StatusConflict, "mergeBlocked", "%s", err.Error())
	}
	return nil
}
