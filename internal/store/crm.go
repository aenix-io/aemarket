package store

import (
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The CRM records (docs/design/crm.md, "Storage"):
//
//	crm/pipelines.yaml, crm/fields.yaml, crm/layouts.yaml, crm/lists.yaml, crm/views.yaml
//	crm/duplicates.yaml
//	deals/<id>.yaml
//	activities/<yyyy>/<mm>/<id>.yaml
//	notes/<yyyy>/<mm>/<id>.yaml
//	mail/<yyyy>/<mm>/<thread-id>.yaml
//	files/<yyyy>/<mm>/<id>.yaml
//	forms/<id>.yaml
//	conferences/<id>.yaml
//	submissions/<yyyy>/<mm>/<id>.yaml
//	notifications/<login>/<yyyy>/<mm>/<id>.yaml
//	audit/<yyyy>/<mm>/<id>.yaml
//
// A dated record stays where it was first written, also when its date
// changes; the store remembers each one's path under "<dir>/<id>", so the
// same id in two kinds never collides.
const (
	crmDir           = "crm"
	pipelinesPath    = crmDir + "/pipelines.yaml"
	fieldsPath       = crmDir + "/fields.yaml"
	layoutsPath      = crmDir + "/layouts.yaml"
	listsPath        = crmDir + "/lists.yaml"
	viewsPath        = crmDir + "/views.yaml"
	duplicatesPath   = crmDir + "/duplicates.yaml"
	dealsDir         = "deals"
	activitiesDir    = "activities"
	notesDir         = "notes"
	mailDir          = "mail"
	filesDir         = "files"
	formsDir         = "forms"
	submissionsDir   = "submissions"
	conferencesDir   = "conferences"
	notificationsDir = "notifications"
	auditDir         = "audit"
)

func dealPath(id string) string { return dealsDir + "/" + id + ".yaml" }
func formPath(id string) string { return formsDir + "/" + id + ".yaml" }

func conferencePath(id string) string { return conferencesDir + "/" + id + ".yaml" }

// notificationPath files a user's notification under their login, made
// safe for a path, then the year and month.
func notificationPath(n model.Notification) string {
	login := loginJunk.ReplaceAllString(n.Login, "_")
	if login == "" || login == "." || login == ".." {
		login = "_"
	}
	return datedPath(notificationsDir+"/"+login, n.ID, n.At)
}

var loginJunk = regexp.MustCompile(`[^A-Za-z0-9._@-]+`)

func pathKey(dir, id string) string {
	return dir + "/" + id
}

// The configuration files hold one list under a key, so a file can grow
// other keys later; keys this version does not know are kept.
type pipelinesFile struct {
	Pipelines []model.Pipeline `yaml:"pipelines"`
	Extra     map[string]any   `yaml:",inline"`
}

type fieldsFile struct {
	Fields []model.FieldDef `yaml:"fields"`
	Extra  map[string]any   `yaml:",inline"`
}

type layoutsFile struct {
	Layouts []model.Layout `yaml:"layouts"`
	Extra   map[string]any `yaml:",inline"`
}

type viewsFile struct {
	Views []model.SavedView `yaml:"views"`
	Extra map[string]any    `yaml:",inline"`
}

type duplicatesFile struct {
	Duplicates []model.Duplicate `yaml:"duplicates"`
	Extra      map[string]any    `yaml:",inline"`
}

// crmExtra keeps the unknown keys of the configuration files between a
// load and the next write.
type crmExtra struct {
	pipelines, fields, layouts, views, duplicates map[string]any
	// shards are the campaigns' recipients read before their campaigns.
	shards map[string][]model.RecipientResult
}

// activityDate is the day an activity is filed under: its creation, else
// its due day.
func activityDate(a model.Activity) string {
	if a.CreatedAt != "" {
		return a.CreatedAt
	}
	return a.Due
}

// loadCRM decodes one CRM file; handled is false for a path outside the
// CRM's layout.
func loadCRM(d *model.Dataset, paths map[string]string, extra *crmExtra, name, top, id string, raw []byte) (bool, error) {
	c := &d.CRM
	if ok, err := loadCampaigns(d, extra, name, top, raw); ok {
		return true, err
	}
	if ok, err := loadCRMConfig(c, extra, name, raw); ok {
		return true, err
	}
	switch top {
	case crmDir:
		return true, nil
	case undoDir:
		return true, loadUndo(d, paths, name, id, raw)
	}
	return loadCRMRecord(c, paths, name, top, id, raw)
}

// loadCRMConfig decodes one of the CRM's configuration files; handled is
// false for any other path.
func loadCRMConfig(c *model.CRMData, extra *crmExtra, name string, raw []byte) (bool, error) {
	switch name {
	case pipelinesPath:
		var f pipelinesFile
		err := yaml.Unmarshal(raw, &f)
		c.Config.Pipelines, extra.pipelines = f.Pipelines, f.Extra
		return true, err
	case fieldsPath:
		var f fieldsFile
		err := yaml.Unmarshal(raw, &f)
		c.Config.Fields, extra.fields = f.Fields, f.Extra
		return true, err
	case layoutsPath:
		var f layoutsFile
		err := yaml.Unmarshal(raw, &f)
		c.Config.Layouts, extra.layouts = f.Layouts, f.Extra
		return true, err
	case viewsPath:
		var f viewsFile
		err := yaml.Unmarshal(raw, &f)
		c.Views, extra.views = f.Views, f.Extra
		return true, err
	case duplicatesPath:
		var f duplicatesFile
		err := yaml.Unmarshal(raw, &f)
		c.Duplicates, extra.duplicates = f.Duplicates, f.Extra
		return true, err
	case listsPath:
		l := model.DefaultLists()
		err := yaml.Unmarshal(raw, &l)
		if err == nil {
			c.Config.Lists = l
		}
		return true, err
	}
	return false, nil
}

// loadCRMRecord decodes one CRM record file; handled is false for a path
// outside the record folders.
func loadCRMRecord(c *model.CRMData, paths map[string]string, name, top, id string, raw []byte) (bool, error) {
	// dated records are filed by day: the cache keeps their paths.
	dated := func(err error) error {
		if err == nil {
			paths[pathKey(top, id)] = name
		}
		return err
	}
	switch top {
	case dealsDir:
		return true, loadRecord(raw, func(x *model.Deal) { x.ID = id }, &c.Deals)
	case activitiesDir:
		return true, dated(loadRecord(raw, func(x *model.Activity) { x.ID = id }, &c.Activities))
	case notesDir:
		return true, dated(loadRecord(raw, func(x *model.Note) { x.ID = id }, &c.Notes))
	case mailDir:
		return true, dated(loadRecord(raw, func(x *model.MailThread) { x.ID = id }, &c.Mail))
	case filesDir:
		return true, dated(loadRecord(raw, func(x *model.File) { x.ID = id }, &c.Files))
	case formsDir:
		return true, loadRecord(raw, func(x *model.Form) { x.ID = id }, &c.Forms)
	case conferencesDir:
		return true, loadRecord(raw, func(x *model.Conference) { x.ID = id }, &c.Conferences)
	case notificationsDir:
		return true, dated(loadRecord(raw, func(x *model.Notification) { x.ID = id }, &c.Notifications))
	case auditDir:
		return true, dated(loadRecord(raw, func(x *model.AuditEvent) { x.ID = id }, &c.Audit))
	case submissionsDir:
		return true, dated(loadRecord(raw, func(x *model.Submission) { x.ID = id }, &c.Submissions))
	}
	return false, nil
}

// loadRecord decodes a record file, gives the record its id and adds it to
// its list; a file that does not decode adds nothing.
func loadRecord[T any](raw []byte, setID func(*T), list *[]T) error {
	var x T
	if err := yaml.Unmarshal(raw, &x); err != nil {
		return err
	}
	setID(&x)
	*list = append(*list, x)
	return nil
}

func sortCRM(d *model.Dataset) {
	c := &d.CRM
	sort.SliceStable(c.Config.Pipelines, func(i, j int) bool {
		a, b := c.Config.Pipelines[i], c.Config.Pipelines[j]
		if a.Order != b.Order {
			return a.Order < b.Order
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	sort.Slice(c.Deals, func(i, j int) bool { return c.Deals[i].ID < c.Deals[j].ID })
	sort.Slice(c.Activities, func(i, j int) bool { return c.Activities[i].ID < c.Activities[j].ID })
	sort.Slice(c.Notes, func(i, j int) bool { return c.Notes[i].ID < c.Notes[j].ID })
	sort.Slice(c.Mail, func(i, j int) bool { return c.Mail[i].ID < c.Mail[j].ID })
	sort.Slice(c.Files, func(i, j int) bool { return c.Files[i].ID < c.Files[j].ID })
	sort.Slice(c.Forms, func(i, j int) bool { return c.Forms[i].ID < c.Forms[j].ID })
	sort.Slice(c.Conferences, func(i, j int) bool { return c.Conferences[i].ID < c.Conferences[j].ID })
	sort.Slice(c.Submissions, func(i, j int) bool { return c.Submissions[i].ID < c.Submissions[j].ID })
	sort.Slice(c.Notifications, func(i, j int) bool { return c.Notifications[i].ID < c.Notifications[j].ID })
	sortUndo(d)
	sort.Slice(c.Audit, func(i, j int) bool { return c.Audit[i].ID < c.Audit[j].ID })
}

// copyCRM gives a caller its own slices of the CRM records.
func copyCRM(c model.CRMData) model.CRMData {
	c.Config.Pipelines = append([]model.Pipeline(nil), c.Config.Pipelines...)
	c.Config.Fields = append([]model.FieldDef(nil), c.Config.Fields...)
	c.Config.Layouts = append([]model.Layout(nil), c.Config.Layouts...)
	c.Views = append([]model.SavedView(nil), c.Views...)
	c.Duplicates = append([]model.Duplicate(nil), c.Duplicates...)
	c.Deals = append([]model.Deal(nil), c.Deals...)
	c.Activities = append([]model.Activity(nil), c.Activities...)
	c.Notes = append([]model.Note(nil), c.Notes...)
	c.Mail = append([]model.MailThread(nil), c.Mail...)
	c.Files = append([]model.File(nil), c.Files...)
	c.Forms = append([]model.Form(nil), c.Forms...)
	c.Submissions = append([]model.Submission(nil), c.Submissions...)
	c.Conferences = append([]model.Conference(nil), c.Conferences...)
	c.Notifications = append([]model.Notification(nil), c.Notifications...)
	c.Undo = append([]model.UndoEntry(nil), c.Undo...)
	c.Audit = append([]model.AuditEvent(nil), c.Audit...)
	copyCampaigns(&c)
	return c
}

// CRMChange is a change's CRM part: whole configuration files to replace
// (nil leaves one as it is), records to put and ids to remove, per kind.
type CRMChange struct {
	Pipelines *[]model.Pipeline
	Fields    *[]model.FieldDef
	Layouts   *[]model.Layout
	Lists     *model.Lists
	Views     *[]model.SavedView
	// Duplicates replaces the list of possible duplicates.
	Duplicates *[]model.Duplicate

	Deals       []model.Deal
	Activities  []model.Activity
	Notes       []model.Note
	Mail        []model.MailThread
	Files       []model.File
	Forms       []model.Form
	Submissions []model.Submission
	Conferences []model.Conference
	// Notifications are put only; nothing deletes one.
	Notifications []model.Notification
	// Audit records are written once; nothing changes or deletes one.
	Audit []model.AuditEvent

	DeleteDeals       []string
	DeleteActivities  []string
	DeleteNotes       []string
	DeleteMail        []string
	DeleteFiles       []string
	DeleteForms       []string
	DeleteSubmissions []string
	DeleteConferences []string

	// The newsletter service and the mail sync (campaign.go).
	Campaigns       []model.Campaign
	CampaignResults []CampaignResults
	DeleteCampaigns []string
	Senders         *[]model.SenderIdentity
	Suppressions    *[]model.Suppression
	MailSync        *[]model.MailboxSync
	// MailTemplates replaces the one-to-one email templates.
	MailTemplates *[]model.MailTemplate
	// EditSuppressions changes the suppression list as it is when the
	// write happens (under the store's lock), so writers that read the list
	// earlier (a sending round, the relay's events, the sequence executor)
	// never drop each other's entries. It runs after Suppressions, if both
	// are set.
	EditSuppressions func([]model.Suppression) []model.Suppression
	// EditCampaigns change campaigns as they are when the write happens
	// (the seeds' results, a seed's click), so a relay event does not
	// undo an edit or a schedule made since it read the campaign.
	EditCampaigns map[string]func(model.Campaign) model.Campaign

	// Undo are reversible changes to put, DeleteUndo the expired ones to
	// remove (undo.go).
	Undo       []model.UndoEntry
	DeleteUndo []string
}

func (c CRMChange) empty() bool {
	return c.Pipelines == nil && c.Fields == nil && c.Layouts == nil && c.Lists == nil && c.Views == nil && c.Duplicates == nil &&
		len(c.Deals)+len(c.Activities)+len(c.Notes)+len(c.Mail)+len(c.Files)+len(c.Forms)+len(c.Submissions)+len(c.Conferences)+len(c.Notifications)+len(c.Audit)+
			len(c.DeleteDeals)+len(c.DeleteActivities)+len(c.DeleteNotes)+len(c.DeleteMail)+len(c.DeleteFiles)+
			len(c.DeleteForms)+len(c.DeleteSubmissions)+len(c.DeleteConferences)+len(c.Undo)+len(c.DeleteUndo) == 0 && c.emptyCampaigns()
}

// writesCRM are the file writes of a change's CRM records; newPaths gets
// the dated records' paths.
func (s *Store) writesCRM(c CRMChange, newPaths map[string]string) ([]gitstore.FileWrite, error) {
	var writes []gitstore.FileWrite
	put := func(p string, v any) error {
		data, err := yamlsafe.Marshal(v)
		if err != nil {
			return err
		}
		writes = append(writes, gitstore.FileWrite{Path: p, Data: data})
		return nil
	}
	if err := s.writesCRMConfig(c, put); err != nil {
		return nil, err
	}
	if err := s.writesCRMRecords(c, newPaths, put); err != nil {
		return nil, err
	}
	if err := s.writesCampaignsTo(c, &writes); err != nil {
		return nil, err
	}
	if err := s.writesUndo(c, newPaths, &writes); err != nil {
		return nil, err
	}
	del := func(p string) { writes = append(writes, gitstore.FileWrite{Path: p}) }
	for _, id := range c.DeleteDeals {
		del(dealPath(id))
	}
	for _, id := range c.DeleteForms {
		del(formPath(id))
	}
	for _, id := range c.DeleteConferences {
		del(conferencePath(id))
	}
	for dir, ids := range map[string][]string{activitiesDir: c.DeleteActivities, notesDir: c.DeleteNotes, mailDir: c.DeleteMail,
		filesDir: c.DeleteFiles, submissionsDir: c.DeleteSubmissions} {
		for _, id := range ids {
			if p := s.paths[pathKey(dir, id)]; p != "" {
				del(p)
			}
		}
	}
	return writes, nil
}

// writesCRMConfig puts the configuration files a change replaces.
func (s *Store) writesCRMConfig(c CRMChange, put func(string, any) error) error {
	if c.Pipelines != nil {
		if err := put(pipelinesPath, pipelinesFile{Pipelines: orNone(*c.Pipelines), Extra: s.crmExtra.pipelines}); err != nil {
			return err
		}
	}
	if c.Fields != nil {
		if err := put(fieldsPath, fieldsFile{Fields: orNone(*c.Fields), Extra: s.crmExtra.fields}); err != nil {
			return err
		}
	}
	if c.Layouts != nil {
		if err := put(layoutsPath, layoutsFile{Layouts: orNone(*c.Layouts), Extra: s.crmExtra.layouts}); err != nil {
			return err
		}
	}
	if c.Lists != nil {
		if err := put(listsPath, c.Lists); err != nil {
			return err
		}
	}
	if c.Views != nil {
		if err := put(viewsPath, viewsFile{Views: orNone(*c.Views), Extra: s.crmExtra.views}); err != nil {
			return err
		}
	}
	if c.Duplicates != nil {
		if err := put(duplicatesPath, duplicatesFile{Duplicates: orNone(*c.Duplicates), Extra: s.crmExtra.duplicates}); err != nil {
			return err
		}
	}
	return nil
}

// writesCRMRecords puts a change's records; newPaths gets the dated
// records' paths.
func (s *Store) writesCRMRecords(c CRMChange, newPaths map[string]string, put func(string, any) error) error {
	dated := func(dir, id, at string, v any) error {
		k := pathKey(dir, id)
		p := s.paths[k]
		if p == "" {
			p = newPaths[k]
		}
		if p == "" {
			p = datedPath(dir, id, at)
		}
		newPaths[k] = p
		return put(p, v)
	}
	for _, x := range c.Deals {
		if err := put(dealPath(x.ID), x); err != nil {
			return err
		}
	}
	for _, x := range c.Activities {
		if err := dated(activitiesDir, x.ID, activityDate(x), x); err != nil {
			return err
		}
	}
	for _, x := range c.Notes {
		if err := dated(notesDir, x.ID, x.At, x); err != nil {
			return err
		}
	}
	for _, x := range c.Mail {
		if err := dated(mailDir, x.ID, x.At, x); err != nil {
			return err
		}
	}
	for _, x := range c.Files {
		if err := dated(filesDir, x.ID, x.At, x); err != nil {
			return err
		}
	}
	for _, x := range c.Forms {
		if err := put(formPath(x.ID), x); err != nil {
			return err
		}
	}
	for _, x := range c.Conferences {
		if err := put(conferencePath(x.ID), x); err != nil {
			return err
		}
	}
	for _, x := range c.Submissions {
		if err := dated(submissionsDir, x.ID, x.At, x); err != nil {
			return err
		}
	}
	for _, x := range c.Audit {
		if err := dated(auditDir, x.ID, x.At, x); err != nil {
			return err
		}
	}
	for _, x := range c.Notifications {
		k := pathKey(notificationsDir, x.ID)
		p := s.paths[k]
		if p == "" {
			p = newPaths[k]
		}
		if p == "" {
			p = notificationPath(x)
		}
		newPaths[k] = p
		if err := put(p, x); err != nil {
			return err
		}
	}
	return nil
}

// orNone keeps an empty list a list in the file.
func orNone[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

// applyCRM mirrors a committed CRM change in the cache.
func (s *Store) applyCRM(c CRMChange) {
	s.applyCampaigns(c)
	s.applyUndo(c)
	d := &s.data.CRM
	if c.Pipelines != nil {
		d.Config.Pipelines = append([]model.Pipeline(nil), *c.Pipelines...)
	}
	if c.Fields != nil {
		d.Config.Fields = append([]model.FieldDef(nil), *c.Fields...)
	}
	if c.Layouts != nil {
		d.Config.Layouts = append([]model.Layout(nil), *c.Layouts...)
	}
	if c.Lists != nil {
		d.Config.Lists = *c.Lists
	}
	if c.Views != nil {
		d.Views = append([]model.SavedView(nil), *c.Views...)
	}
	if c.Duplicates != nil {
		d.Duplicates = append([]model.Duplicate(nil), *c.Duplicates...)
	}
	d.Deals = upsert(d.Deals, c.Deals, func(x model.Deal) string { return x.ID }, c.DeleteDeals)
	d.Activities = upsert(d.Activities, c.Activities, func(x model.Activity) string { return x.ID }, c.DeleteActivities)
	d.Notes = upsert(d.Notes, c.Notes, func(x model.Note) string { return x.ID }, c.DeleteNotes)
	d.Mail = upsert(d.Mail, c.Mail, func(x model.MailThread) string { return x.ID }, c.DeleteMail)
	d.Files = upsert(d.Files, c.Files, func(x model.File) string { return x.ID }, c.DeleteFiles)
	d.Forms = upsert(d.Forms, c.Forms, func(x model.Form) string { return x.ID }, c.DeleteForms)
	d.Submissions = upsert(d.Submissions, c.Submissions, func(x model.Submission) string { return x.ID }, c.DeleteSubmissions)
	d.Conferences = upsert(d.Conferences, c.Conferences, func(x model.Conference) string { return x.ID }, c.DeleteConferences)
	d.Notifications = upsert(d.Notifications, c.Notifications, func(x model.Notification) string { return x.ID }, nil)
	d.Audit = upsert(d.Audit, c.Audit, func(x model.AuditEvent) string { return x.ID }, nil)
	for dir, ids := range map[string][]string{activitiesDir: c.DeleteActivities, notesDir: c.DeleteNotes, mailDir: c.DeleteMail,
		filesDir: c.DeleteFiles, submissionsDir: c.DeleteSubmissions} {
		for _, id := range ids {
			delete(s.paths, pathKey(dir, id))
		}
	}
}
