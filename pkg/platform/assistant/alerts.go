package assistant

import (
	"fmt"
	"slices"
)

// Alert is one event that matched a user's rule.
type Alert struct {
	ID    string `json:"id"`
	At    string `json:"at"`
	Rule  string `json:"rule"`
	Title string `json:"title"`
	Link  string `json:"link,omitempty"`
	Read  bool   `json:"read"`
}

// Occurrence is an event that happened in the product: its kind (an event
// of the catalogue), a title, the route of its record and its fields.
type Occurrence struct {
	Event  string
	Title  string
	Link   string
	Fields map[string]any
	// Actor made the change; a rule does not alert its owner about their
	// own changes unless Self is set.
	Actor string
	Self  bool
}

// maxAlerts is how many alerts an inbox keeps.
const maxAlerts = 200

// Notify delivers an occurrence to every user whose rule matches it;
// canRead filters the users still allowed to read the product.
func (a *Assistant) Notify(o Occurrence, canRead func(login string) bool) {
	users, err := a.cfg.Files.Subscribers()
	if err != nil {
		a.cfg.Log.Warn("assistant: read subscribers", "err", err)
		return
	}
	for _, login := range users {
		if canRead != nil && !canRead(login) {
			continue
		}
		if login == o.Actor && !o.Self {
			continue
		}
		s, err := a.cfg.Spaces.Get(login)
		if err != nil {
			a.cfg.Log.Warn("assistant: read space for alert", "err", err)
			continue
		}
		for _, r := range s.Rules {
			if r.Event != o.Event || !matchAll(o.Fields, r.Conditions, login) {
				continue
			}
			al := Alert{ID: newID(), At: stamp(a.cfg.Now()), Rule: r.Name, Title: o.Title}
			if InternalLink(o.Link) {
				al.Link = o.Link
			}
			if err := a.addAlert(login, al); err != nil {
				a.cfg.Log.Warn("assistant: store alert", "err", err)
			}
			break
		}
	}
}

func matchAll(fields map[string]any, conds []Filter, me string) bool {
	for _, c := range conds {
		if !Match(fields, c, me) {
			return false
		}
	}
	return true
}

func (a *Assistant) addAlert(login string, al Alert) error {
	f := a.cfg.Files
	f.amu.Lock()
	defer f.amu.Unlock()
	list, err := f.Alerts(login)
	if err != nil {
		return err
	}
	list = append([]Alert{al}, list...)
	if len(list) > maxAlerts {
		list = list[:maxAlerts]
	}
	return f.SaveAlerts(login, list)
}

// Alerts is the caller's inbox, newest first.
func (a *Assistant) Alerts(c Caller) ([]Alert, error) { return a.cfg.Files.Alerts(c.Login) }

// ReadAlerts marks alerts read: the given ids, or all when ids is empty.
func (a *Assistant) ReadAlerts(c Caller, ids []string) error {
	f := a.cfg.Files
	f.amu.Lock()
	defer f.amu.Unlock()
	list, err := f.Alerts(c.Login)
	if err != nil {
		return err
	}
	for i := range list {
		if len(ids) == 0 || slices.Contains(ids, list[i].ID) {
			list[i].Read = true
		}
	}
	return f.SaveAlerts(c.Login, list)
}

// String is an occurrence in a log line.
func (o Occurrence) String() string { return fmt.Sprintf("%s %q", o.Event, o.Title) }
