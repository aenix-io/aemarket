package service

import (
	"fmt"
	"strings"
	"sync"

	model "github.com/aenix-io/aemarket/pkg/sales"
)

// viewCache keeps what is derived from the whole dataset until the data
// or the day changes: the view behind GET /api/state and the MCP tools,
// the directory of names and the Progress tab. Deriving the view takes
// hundreds of milliseconds on a large repository, and the UI asks for it
// every minute from every open tab.
type viewCache struct {
	mu   sync.Mutex
	key  string
	view *model.View
	dir  *Directory
	// progress per segment and number of weeks.
	progress map[string]model.Progress
}

// at drops what was kept for an older key; the caller holds mu.
func (c *viewCache) at(key string) {
	if c.key != key {
		c.key, c.view, c.dir, c.progress = key, nil, nil, nil
	}
}

// dataKey names the data version and the day a derivation is for.
func (s *Service) dataKey() (model.Dataset, string) {
	d, v := s.store.DataVersion()
	return d, fmt.Sprintf("%d-%s", v, s.Today())
}

// View derives today's picture. The value is shared between callers until
// the data changes: read it, never change its slices.
func (s *Service) View() model.View {
	v, _ := s.ViewKeyed()
	return v
}

// ViewKeyed is View with a key that changes whenever the view may: the
// data's version and the day.
func (s *Service) ViewKeyed() (model.View, string) {
	key := s.currentKey()
	s.views.mu.Lock()
	defer s.views.mu.Unlock()
	s.views.at(key)
	if s.views.view != nil {
		return *s.views.view, key
	}
	d, key := s.dataKey()
	s.views.at(key)
	v := model.Derive(d, strings.SplitN(key, "-", 2)[1])
	s.views.view = &v
	return v, key
}

// DataKey is the key of the data as it is now (its version and the day),
// without deriving anything: an answer tagged with it is still current.
func (s *Service) DataKey() string { return s.currentKey() }

// currentKey is the key of the data as it is now, without copying it.
func (s *Service) currentKey() string {
	return fmt.Sprintf("%d-%s", s.store.Version(), s.Today())
}

// progress is BuildProgress, kept per data version.
func (s *Service) progress(segment string, weeks int) model.Progress {
	key := s.currentKey()
	s.views.mu.Lock()
	defer s.views.mu.Unlock()
	s.views.at(key)
	pk := fmt.Sprintf("%s/%d", segment, weeks)
	if p, ok := s.views.progress[pk]; ok {
		return p
	}
	d, key := s.dataKey()
	s.views.at(key)
	p := model.BuildProgress(d, strings.SplitN(key, "-", 2)[1], segment, weeks)
	if s.views.progress == nil {
		s.views.progress = map[string]model.Progress{}
	}
	s.views.progress[pk] = p
	return p
}

// Directory is every company and person by name, for the screens that show
// names of records without the whole Dream 100 state: the CRM, campaigns,
// forms and content, and the command palette.
type Directory struct {
	Companies []DirCompany `json:"companies"`
	People    []DirPerson  `json:"people"`
}

// DirCompany is a company as the directory lists it.
type DirCompany struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Domain  string        `json:"domain,omitempty"`
	Segment model.Segment `json:"segment,omitempty"`
}

// DirPerson is a person as the directory lists it. Excluded people are
// listed too, marked, so their names still read.
type DirPerson struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Title     string `json:"title,omitempty"`
	Email     string `json:"email,omitempty"`
	CompanyID string `json:"company_id,omitempty"`
	Alumni    bool   `json:"alumni,omitempty"`
	Excluded  bool   `json:"excluded,omitempty"`
}

// DirectoryKeyed is the directory with the key of the data it was read at.
func (s *Service) DirectoryKeyed() (Directory, string) {
	key := s.currentKey()
	s.views.mu.Lock()
	defer s.views.mu.Unlock()
	s.views.at(key)
	if s.views.dir != nil {
		return *s.views.dir, key
	}
	d, key := s.dataKey()
	s.views.at(key)
	dir := Directory{Companies: make([]DirCompany, 0, len(d.Companies)), People: make([]DirPerson, 0, len(d.People))}
	for _, c := range d.Companies {
		dir.Companies = append(dir.Companies, DirCompany{ID: c.ID, Name: c.Name, Domain: c.Domain, Segment: c.Segment})
	}
	for _, p := range d.People {
		dir.People = append(dir.People, DirPerson{ID: p.ID, Name: p.Name, Title: p.Title, Email: p.Email, CompanyID: p.CompanyID, Alumni: p.Alumni, Excluded: p.Excluded != nil})
	}
	s.views.dir = &dir
	return dir, key
}
