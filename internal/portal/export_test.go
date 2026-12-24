package portal

import (
	"context"
	"errors"
)

// Tick is one round of the loop: the sweep, then every portal.
func (m *Module) Tick(ctx context.Context) error {
	errs := []error{m.sweep()}
	for _, l := range m.links {
		if err := m.reconcile(ctx, l); !errors.Is(err, errStopped) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Records are the shapes of what leaves the CRM, by kind.
var Records = map[string]any{kindOrganization: organizationRecord{}, kindMember: memberRecord{}}
