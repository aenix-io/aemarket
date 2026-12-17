// Package store holds the sales repository: a clone of the private data
// repository read into memory, one commit per write, and a background loop
// that pushes, fetches and replays. The rules live in pkg/sales; design:
// docs/design/sales.md.
package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/storage/filesystem/dotgit"
	"gopkg.in/yaml.v3"

	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The repository layout.
const (
	settingsPath = "sales.yaml"
	companiesDir = "companies"
	peopleDir    = "people"
	touchesDir   = "touches"
	signalsDir   = "signals"
	eventsDir    = "events"
	contentDir   = "content"
	feedbackDir  = "feedback"
	playbooksDir = "playbooks"
	templatesDir = "templates"
	sequencesDir = "sequences"
	draftsDir    = "drafts"
	mailboxesDir = "mailboxes"
	creditsDir   = "credits"
)

func playbookPath(id string) string { return playbooksDir + "/" + id + ".yaml" }
func templatePath(id string) string { return templatesDir + "/" + id + ".md" }
func sequencePath(id string) string { return sequencesDir + "/" + id + ".yaml" }
func draftPath(id string) string    { return draftsDir + "/" + id + ".yaml" }
func mailboxPath(id string) string  { return mailboxesDir + "/" + id + ".yaml" }

// encodeTemplate writes a template as Markdown with YAML front matter.
func encodeTemplate(t model.Template) ([]byte, error) {
	front, err := yaml.Marshal(t)
	if err != nil {
		return nil, err
	}
	body := strings.TrimLeft(t.Body, "\n")
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return []byte("---\n" + string(front) + "---\n" + body), nil
}

// decodeTemplate reads one.
func decodeTemplate(raw []byte) (model.Template, error) {
	var t model.Template
	front, body := model.ParseTemplate(string(raw))
	if front != "" {
		if err := yaml.Unmarshal([]byte(front), &t); err != nil {
			return t, err
		}
	}
	t.Body = body
	return t, nil
}

func companyPath(id string) string  { return companiesDir + "/" + id + ".yaml" }
func personPath(id string) string   { return peopleDir + "/" + id + ".yaml" }
func eventPath(id string) string    { return eventsDir + "/" + id + ".yaml" }
func contentPath(id string) string  { return contentDir + "/" + id + ".yaml" }
func feedbackPath(id string) string { return feedbackDir + "/" + id + ".yaml" }

// datedPath files a dated record under its year and month, so no directory
// grows without bound.
func datedPath(dir, id, at string) string {
	ym := "undated"
	if t, ok := model.Day(at); ok {
		ym = t.Format("2006/01")
	}
	return dir + "/" + ym + "/" + id + ".yaml"
}

// Store holds the sales repository in memory over its clone: reads come
// from the cache, every write is one commit applied to the cache at once,
// and a background loop pushes and fetches.
type Store struct {
	repo   *gitstore.Repo
	remote gitstore.Remote
	log    *slog.Logger

	mu   sync.RWMutex
	data model.Dataset
	// version counts the changes of the cache (see version.go).
	version uint64
	// paths remembers where each dated record lives, for its delete.
	paths map[string]string
	// crmExtra keeps the unknown keys of the CRM's configuration files.
	crmExtra crmExtra
	// content holds the Content section's articles and tasks (content.go).
	content ContentData
	// publish are the Content section's publishing records
	// (content_publish.go).
	publish PublishData

	kick chan struct{}
	// syncMu single-flights a sync round (push, fetch, replay).
	syncMu sync.Mutex
	// writeMu keeps a commit and a replay or push apart: the on-disk
	// storer rewrites the branch ref in place, and a push reading it
	// mid-write finds it empty.
	writeMu    sync.Mutex
	policyHead plumbing.Hash
	policyRaw  []byte
	// lastErr is the latest sync failure, for health; nil when in step.
	errMu   sync.Mutex
	lastErr error
	// broken are the files that did not decode at the last load
	// (broken.go); guarded by mu.
	broken []BrokenFile

	// Sync and packing (sync.go, maintain.go); zero values are the
	// defaults, tests set them.
	backoffBase, backoffMax       time.Duration
	looseThreshold, packThreshold int
	packsNoted                    bool
	pushes, repacks               atomic.Int64
}

// Open opens the clone in dir, or clones the sales repository there when
// dir holds no commit; initialises an empty remote with default settings;
// brings the clone up to the remote; loads it; and pushes what an earlier
// run acknowledged but did not push. A clone that holds commits is never
// deleted: an empty branch ref is recovered from its commits (recover.go),
// and when that fails Open refuses with ErrUnrecoverable.
func Open(ctx context.Context, dir string, remote gitstore.Remote, opts gitstore.Options, log *slog.Logger) (*Store, error) {
	if log == nil {
		log = slog.Default()
	}
	opts.Dir = dir
	storer := newStorer(dir)
	repo := gitstore.Open(storer, opts)
	if repo.Head().IsZero() {
		if _, err := repairHead(storer, dir, repo.Branch(), log); err != nil {
			return nil, err
		}
	}
	if !repo.Head().IsZero() {
		if err := dropTornRefs(dir, repo.Branch(), log); err != nil {
			return nil, fmt.Errorf("sales: check the refs of %s: %w", dir, err)
		}
	}
	if repo.Head().IsZero() {
		// No commit here: whatever is on disk is a clone that failed before
		// it received one, and cloning over it is refused. Start from an
		// empty dir; nothing written is lost.
		if err := os.RemoveAll(dir); err != nil {
			return nil, fmt.Errorf("sales: reset %s: %w", dir, err)
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, fmt.Errorf("sales: %w", err)
		}
		storer = newStorer(dir)
		cloned, err := clone(ctx, storer, remote, opts, log)
		switch {
		case err == nil:
			repo = cloned
		case errors.Is(err, gitstore.ErrEmptyRepository) || errors.Is(err, transport.ErrEmptyRemoteRepository):
			// A fresh repository: the first commit is the settings file. The
			// failed clone left an unborn store behind; start from nothing.
			if err := os.RemoveAll(dir); err != nil {
				return nil, fmt.Errorf("sales: reset %s: %w", dir, err)
			}
			if err := os.MkdirAll(dir, 0o750); err != nil {
				return nil, fmt.Errorf("sales: %w", err)
			}
			storer = newStorer(dir)
			repo, err = gitstore.Init(storer, opts)
			if err != nil {
				return nil, fmt.Errorf("sales: init %s: %w", remote.URL, err)
			}
			data, err := yaml.Marshal(model.DefaultSettings())
			if err != nil {
				return nil, err
			}
			if _, err := repo.Commit(gitstore.Action{Name: "sales-init", Summary: "sales: start the sales repository"},
				[]gitstore.FileWrite{{Path: settingsPath, Data: data}}); err != nil {
				return nil, fmt.Errorf("sales: first commit: %w", err)
			}
			if err := repo.Push(ctx, remote); err != nil {
				return nil, fmt.Errorf("sales: push the first commit to %s: %w", remote.URL, err)
			}
		default:
			if strings.HasPrefix(err.Error(), "sales:") {
				return nil, err
			}
			return nil, fmt.Errorf("sales: clone %s: %w", remote.URL, err)
		}
	} else if tip, _, err := repo.Fetch(ctx, remote); err != nil {
		log.Warn("sales: fetch on start failed; serving the local clone", "err", err)
	} else if _, err := repo.Rebase(tip); err != nil {
		return nil, fmt.Errorf("sales: bring the clone up to %s: %w", tip, err)
	}
	s := &Store{repo: repo, remote: remote, log: log, kick: make(chan struct{}, 1)}
	if err := s.reload(); err != nil {
		return nil, err
	}
	s.pushOnStart(ctx)
	return s, nil
}

// reload reads the whole repository at its head into the cache.
func (s *Store) reload() error {
	var broken []BrokenFile
	d, paths, extra, cd, pd, err := load(s.repo, &broken)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.data, s.paths, s.crmExtra, s.content, s.publish, s.broken = d, paths, extra, cd, pd, broken
	s.version++
	s.mu.Unlock()
	return nil
}

// load decodes every file of the layout at the repository's head. A file
// that does not decode is logged, skipped rather than taking the module
// down (the repository may be edited by hand), and added to broken: the
// health check names it and writes to it are refused (broken.go).
func load(repo *gitstore.Repo, broken *[]BrokenFile) (model.Dataset, map[string]string, crmExtra, ContentData, PublishData, error) {
	d := model.Dataset{Settings: model.DefaultSettings()}
	d.CRM.Config.Lists = model.DefaultLists()
	paths := map[string]string{}
	var extra crmExtra
	var cl contentLoader
	var pd PublishData
	var settingsBlob plumbing.Hash
	head := repo.Head()
	if head.IsZero() {
		return d, paths, extra, cl.finish(), pd, nil
	}
	c, err := repo.CommitObject(head)
	if err != nil {
		return d, paths, extra, ContentData{}, pd, err
	}
	tree, err := c.Tree()
	if err != nil {
		return d, paths, extra, ContentData{}, pd, err
	}
	err = tree.Files().ForEach(func(f *object.File) error {
		isTemplate := strings.HasPrefix(f.Name, templatesDir+"/") && strings.HasSuffix(f.Name, ".md")
		if !strings.HasSuffix(f.Name, ".yaml") && !isTemplate && !isContentPath(f.Name) {
			return nil
		}
		rd, err := f.Reader()
		if err != nil {
			return err
		}
		raw, err := io.ReadAll(rd)
		_ = rd.Close()
		if err != nil {
			return err
		}
		id := strings.TrimSuffix(strings.TrimSuffix(path.Base(f.Name), ".yaml"), ".md")
		top := strings.SplitN(f.Name, "/", 2)[0]
		var derr error
		switch {
		case isPublishPath(f.Name):
			_, derr = loadPublish(&pd, paths, f.Name, id, raw)
		case f.Name == settingsPath:
			st := model.DefaultSettings()
			// The file's fx table is the table: yaml would lay it over the
			// defaults' and bring back a currency it no longer has.
			st.FX = nil
			derr = yaml.Unmarshal(raw, &st)
			d.Settings = st
			settingsBlob = f.Hash
		case top == companiesDir:
			var x model.Company
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Companies = append(d.Companies, x)
			}
		case top == peopleDir:
			var x model.Person
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.People = append(d.People, x)
			}
		case top == touchesDir:
			var x model.Touch
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Touches = append(d.Touches, x)
				paths[id] = f.Name
			}
		case top == signalsDir:
			var x model.Signal
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Signals = append(d.Signals, x)
				paths[id] = f.Name
			}
		case top == eventsDir:
			var x model.Event
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Events = append(d.Events, x)
			}
		case isContentPath(f.Name):
			_, derr = cl.load(f.Name, raw)
		case top == contentDir:
			var x model.Content
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Content = append(d.Content, x)
			}
		case top == feedbackDir:
			var x model.Feedback
			if derr = yaml.Unmarshal(raw, &x); derr == nil {
				x.ID = id
				d.Feedback = append(d.Feedback, x)
			}
		default:
			var crm bool
			if crm, derr = loadCRM(&d, paths, &extra, f.Name, top, id, raw); !crm {
				derr = loadV3(&d, paths, f.Name, top, id, raw, isTemplate)
			}
		}
		if derr != nil {
			slog.Warn("sales: skipping a file that does not decode; writes to it are refused until it is fixed", "path", f.Name, "err", derr)
			*broken = append(*broken, BrokenFile{Path: f.Name, Err: derr.Error()})
		}
		return nil
	})
	if err != nil {
		return d, paths, extra, ContentData{}, pd, err
	}
	sortSales(&d)
	sortV3(&d)
	sortCRM(&d)
	finishCampaigns(&d, &extra)
	sortPublish(&pd)
	if missingFXDates(d.Settings) && !settingsBlob.IsZero() {
		datesFX(&d.Settings, settingsDay(c, settingsBlob))
	}
	return d, paths, extra, cl.finish(), pd, nil
}

// sortSales puts the first version's records in their order: companies
// and people by name, events by date, the rest by id.
func sortSales(d *model.Dataset) {
	sort.Slice(d.Companies, func(i, j int) bool {
		return strings.ToLower(d.Companies[i].Name) < strings.ToLower(d.Companies[j].Name)
	})
	sort.Slice(d.People, func(i, j int) bool { return strings.ToLower(d.People[i].Name) < strings.ToLower(d.People[j].Name) })
	sort.Slice(d.Touches, func(i, j int) bool { return d.Touches[i].ID < d.Touches[j].ID })
	sort.Slice(d.Signals, func(i, j int) bool { return d.Signals[i].ID < d.Signals[j].ID })
	sort.Slice(d.Events, func(i, j int) bool { return d.Events[i].Date < d.Events[j].Date })
	sort.Slice(d.Content, func(i, j int) bool { return d.Content[i].ID < d.Content[j].ID })
	sort.Slice(d.Feedback, func(i, j int) bool { return d.Feedback[i].ID < d.Feedback[j].ID })
}

// missingFXDates reports a rate of the fx table without the day it was set:
// a table saved before the days were kept.
func missingFXDates(st model.Settings) bool {
	for code := range st.FX {
		if st.FXDates[code] == "" {
			return true
		}
	}
	return false
}

// datesFX gives every rate without a day the given one. The next save of
// the settings writes them.
func datesFX(st *model.Settings, day string) {
	if day == "" {
		return
	}
	dates := make(map[string]string, len(st.FX))
	for code := range st.FX {
		dates[code] = st.FXDates[code]
		if dates[code] == "" {
			dates[code] = day
		}
	}
	st.FXDates = dates
}

// settingsDays caches settingsDay by the blob of sales.yaml: the walk reads
// the history and a reload must not repeat it.
var settingsDays sync.Map

// settingsDayWalk bounds the walk through the history.
const settingsDayWalk = 50000

// settingsDay is the day (UTC) the settings file took its current content:
// the oldest commit of the head's first-parent line that still holds the
// blob without a break.
func settingsDay(head *object.Commit, blob plumbing.Hash) string {
	if v, ok := settingsDays.Load(blob); ok {
		return v.(string)
	}
	c := head
	for i := 0; i < settingsDayWalk && c.NumParents() > 0; i++ {
		p, err := c.Parent(0)
		if err != nil {
			break
		}
		f, err := p.File(settingsPath)
		if err != nil || f.Hash != blob {
			break
		}
		c = p
	}
	day := c.Committer.When.UTC().Format("2006-01-02")
	settingsDays.Store(blob, day)
	return day
}

// Data is a copy of the dataset: the caller may keep and change it.
func (s *Store) Data() model.Dataset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	d := s.data
	d.Companies = append([]model.Company(nil), d.Companies...)
	d.People = append([]model.Person(nil), d.People...)
	d.Touches = append([]model.Touch(nil), d.Touches...)
	d.Signals = append([]model.Signal(nil), d.Signals...)
	d.Events = append([]model.Event(nil), d.Events...)
	d.Content = append([]model.Content(nil), d.Content...)
	d.Feedback = append([]model.Feedback(nil), d.Feedback...)
	d.Playbooks = append([]model.Playbook(nil), d.Playbooks...)
	d.Templates = append([]model.Template(nil), d.Templates...)
	d.Sequences = append([]model.Sequence(nil), d.Sequences...)
	d.Drafts = append([]model.Draft(nil), d.Drafts...)
	d.Mailboxes = append([]model.Mailbox(nil), d.Mailboxes...)
	d.Credits = append([]model.Credit(nil), d.Credits...)
	d.CRM = copyCRM(d.CRM)
	return d
}

// Change is one write: records to put (create or replace) and ids to
// remove, per kind.
type Change struct {
	Settings        *model.Settings
	Companies       []model.Company
	People          []model.Person
	Touches         []model.Touch
	Signals         []model.Signal
	Events          []model.Event
	Content         []model.Content
	Feedback        []model.Feedback
	DeleteCompanies []string
	DeletePeople    []string
	DeleteTouches   []string
	DeleteSignals   []string
	DeleteEvents    []string
	DeleteContent   []string
	// v3
	Playbooks       []model.Playbook
	Templates       []model.Template
	Sequences       []model.Sequence
	Drafts          []model.Draft
	Mailboxes       []model.Mailbox
	Credits         []model.Credit
	DeletePlaybooks []string
	DeleteTemplates []string
	DeleteSequences []string
	DeleteDrafts    []string
	DeleteMailboxes []string
	// CRM: docs/design/crm.md.
	CRM CRMChange
	// ContentSection: the Content section's articles, their texts and the
	// Claude tasks (docs/design/content.md).
	ContentSection ContentChange
	// Publish: the Content section's variants, videos, accounts and
	// browser jobs (docs/design/content.md).
	Publish PublishChange
}

func (c Change) empty() bool {
	return c.Settings == nil && len(c.Companies)+len(c.People)+len(c.Touches)+len(c.Signals)+len(c.Events)+len(c.Content)+len(c.Feedback)+
		len(c.DeleteCompanies)+len(c.DeletePeople)+len(c.DeleteTouches)+len(c.DeleteSignals)+len(c.DeleteEvents)+len(c.DeleteContent) == 0 &&
		c.emptyV3() && c.CRM.empty() && c.ContentSection.empty() && c.Publish.empty()
}

// Apply writes a change as one commit by actor and applies it to the cache.
// A failed write is logged: the caller only shows the error to whoever
// asked.
func (s *Store) Apply(actor, summary string, c Change) error {
	err := s.apply(actor, summary, c)
	if err != nil {
		s.log.Warn("sales: a write failed", "summary", summary, "actor", actor, "err", err)
	}
	return err
}

func (s *Store) apply(actor, summary string, c Change) error {
	if c.empty() {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.applyHeld(actor, summary, c)
}

// applyHeld commits a change and mirrors it in the cache; the caller holds
// writeMu, so a read-modify-write can read the cache and commit in one step.
func (s *Store) applyHeld(actor, summary string, c Change) error {
	if c.empty() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resolveEdits(&c)
	newPaths := map[string]string{}
	writes, err := s.writesSales(c, newPaths)
	if err != nil {
		return err
	}
	v3, err := s.writesV3(c, newPaths)
	if err != nil {
		return err
	}
	writes = append(writes, v3...)
	crm, err := s.writesCRM(c.CRM, newPaths)
	if err != nil {
		return err
	}
	writes = append(writes, crm...)
	cnt, err := s.writesContent(c.ContentSection)
	if err != nil {
		return err
	}
	writes = append(writes, cnt...)
	pw, err := s.writesPublish(c.Publish, newPaths)
	if err != nil {
		return err
	}
	writes = append(writes, pw...)
	if err := s.refuseBroken(writes); err != nil {
		return err
	}
	if err := s.reindexed("commit", func() error {
		_, err := s.repo.Commit(gitstore.Action{Name: "sales", Actor: actor, Summary: "sales: " + summary}, writes)
		return err
	}); err != nil {
		return fmt.Errorf("sales: commit: %w", err)
	}
	s.applyLocked(c, newPaths)
	s.version++
	select {
	case s.kick <- struct{}{}:
	default:
	}
	return nil
}

// resolveEdits turns a change's edit functions into plain records, run on
// the cache as it is now (the caller holds mu).
func (s *Store) resolveEdits(c *Change) {
	if edit := c.CRM.EditSuppressions; edit != nil {
		cur := append([]model.Suppression(nil), s.data.CRM.Suppressions...)
		if c.CRM.Suppressions != nil {
			cur = append([]model.Suppression(nil), (*c.CRM.Suppressions)...)
		}
		next := edit(cur)
		c.CRM.Suppressions, c.CRM.EditSuppressions = &next, nil
	}
	if len(c.CRM.EditCampaigns) > 0 {
		ids := make([]string, 0, len(c.CRM.EditCampaigns))
		for id := range c.CRM.EditCampaigns {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			for _, x := range s.data.CRM.Campaigns {
				if x.ID == id {
					c.CRM.Campaigns = append(c.CRM.Campaigns, c.CRM.EditCampaigns[id](x))
				}
			}
		}
		c.CRM.EditCampaigns = nil
	}
}

// writesSales are the file writes of a change's first-version records;
// newPaths gets the dated records' paths.
func (s *Store) writesSales(c Change, newPaths map[string]string) ([]gitstore.FileWrite, error) {
	var writes []gitstore.FileWrite
	put := func(p string, v any) error {
		data, err := yaml.Marshal(v)
		if err != nil {
			return err
		}
		writes = append(writes, gitstore.FileWrite{Path: p, Data: data})
		return nil
	}
	if c.Settings != nil {
		if err := put(settingsPath, c.Settings); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Companies {
		if err := put(companyPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.People {
		if err := put(personPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Touches {
		p := s.paths[x.ID]
		if p == "" {
			p = datedPath(touchesDir, x.ID, x.At)
		}
		newPaths[x.ID] = p
		if err := put(p, x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Signals {
		p := s.paths[x.ID]
		if p == "" {
			p = datedPath(signalsDir, x.ID, x.At)
		}
		newPaths[x.ID] = p
		if err := put(p, x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Events {
		if err := put(eventPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Content {
		if err := put(contentPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Feedback {
		if err := put(feedbackPath(x.ID), x); err != nil {
			return nil, err
		}
	}
	del := func(p string) { writes = append(writes, gitstore.FileWrite{Path: p}) }
	for _, id := range c.DeleteCompanies {
		del(companyPath(id))
	}
	for _, id := range c.DeletePeople {
		del(personPath(id))
	}
	for _, id := range append(append([]string(nil), c.DeleteTouches...), c.DeleteSignals...) {
		if p := s.paths[id]; p != "" {
			del(p)
		}
	}
	for _, id := range c.DeleteEvents {
		del(eventPath(id))
	}
	for _, id := range c.DeleteContent {
		del(contentPath(id))
	}
	return writes, nil
}

// applyLocked mirrors a committed change in the cache.
func (s *Store) applyLocked(c Change, newPaths map[string]string) {
	d := &s.data
	if c.Settings != nil {
		d.Settings = *c.Settings
	}
	d.Companies = upsert(d.Companies, c.Companies, func(x model.Company) string { return x.ID }, c.DeleteCompanies)
	d.People = upsert(d.People, c.People, func(x model.Person) string { return x.ID }, c.DeletePeople)
	d.Touches = upsert(d.Touches, c.Touches, func(x model.Touch) string { return x.ID }, c.DeleteTouches)
	d.Signals = upsert(d.Signals, c.Signals, func(x model.Signal) string { return x.ID }, c.DeleteSignals)
	d.Events = upsert(d.Events, c.Events, func(x model.Event) string { return x.ID }, c.DeleteEvents)
	d.Content = upsert(d.Content, c.Content, func(x model.Content) string { return x.ID }, c.DeleteContent)
	d.Feedback = upsert(d.Feedback, c.Feedback, func(x model.Feedback) string { return x.ID }, nil)
	applyV3(d, c)
	for id, p := range newPaths {
		s.paths[id] = p
	}
	s.applyCRM(c.CRM)
	s.applyContent(c.ContentSection)
	s.applyPublish(c.Publish)
	for _, id := range append(append([]string(nil), c.DeleteTouches...), c.DeleteSignals...) {
		delete(s.paths, id)
	}
}

// upsert replaces records by id, appends new ones and drops the deleted.
func upsert[T any](xs, put []T, id func(T) string, drop []string) []T {
	gone := map[string]bool{}
	for _, d := range drop {
		gone[d] = true
	}
	idx := map[string]int{}
	out := make([]T, 0, len(xs)+len(put))
	for _, x := range xs {
		if gone[id(x)] {
			continue
		}
		idx[id(x)] = len(out)
		out = append(out, x)
	}
	for _, x := range put {
		if i, ok := idx[id(x)]; ok {
			out[i] = x
			continue
		}
		idx[id(x)] = len(out)
		out = append(out, x)
	}
	return out
}

// reindexed runs a git operation and, when it fails on an object that reads
// as missing, rebuilds the storer's pack index and runs it once more. The
// deployment repacks the clone from outside (git repack -a -d) and deletes
// the packs it replaced, while go-git caches its pack index for the life of
// the process: every object of a deleted pack then reads as missing until
// the index is built again. aeman's gitstore.Repo.Maintain does the same
// after its own repack; the server image has no git to run that in-process.
func (s *Store) reindexed(op string, f func() error) error {
	err := f()
	if !objectMissing(err) {
		return err
	}
	s.log.Warn("sales: an object reads as missing, likely after an outside repack; rebuilding the pack index and retrying", "op", op, "err", err)
	if rs, ok := s.repo.Storer().(interface{ Reindex() }); ok {
		rs.Reindex()
	}
	return f()
}

// objectMissing reports an error of an object or pack the storer could not
// find, also when a layer wrapped it without %w.
func objectMissing(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, plumbing.ErrObjectNotFound) || errors.Is(err, dotgit.ErrPackfileNotFound) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, plumbing.ErrObjectNotFound.Error()) || strings.Contains(msg, dotgit.ErrPackfileNotFound.Error())
}

// Head is the commit the cache was read at — for tests and health.
func (s *Store) Head() plumbing.Hash { return s.repo.Head() }
