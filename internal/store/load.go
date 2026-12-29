package store

import (
	"io"
	"log/slog"
	"path"
	"runtime"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"gopkg.in/yaml.v3"

	pub "github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// Loading. One goroutine reads the files of the head's tree in order, the
// decoding of their YAML is spread over the processors, and the results are
// put into the cache one file after another in the tree's order again. So
// the lists, the paths, the broken files and the log come out as if every
// file had been decoded where it was read.

// loaded is what load reads from the repository.
type loaded struct {
	data    model.Dataset
	paths   map[string]string
	extra   crmExtra
	content ContentData
	publish PublishData
	broken  []BrokenFile
	damaged []string
	// settingsRun is set when the day of the fx rates came from the history
	// (fxdates.go).
	settingsRun *settingsRun

	articles     contentLoader
	settingsBlob plumbing.Hash
}

// load decodes every file of the layout at the repository's head. A file
// that does not decode is logged, skipped rather than taking the module
// down (the repository may be edited by hand), and added to broken: the
// health check names it and writes to it are refused (broken.go). A file
// with strings an earlier version wrote wrong is read as it was meant and
// added to damaged. run is what an earlier load learnt about the settings
// file's history; nil when nothing is known.
func load(repo *gitstore.Repo, run *settingsRun) (*loaded, error) {
	l := newLoaded()
	head := repo.Head()
	if head.IsZero() {
		l.content = l.articles.finish()
		return l, nil
	}
	c, err := repo.CommitObject(head)
	if err != nil {
		return nil, err
	}
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	d := newDecoders(l, runtime.GOMAXPROCS(0))
	defer d.stop()
	if err := walkRecords(tree, d.add); err != nil {
		return nil, err
	}
	d.finish()
	l.finish()
	if missingFXDates(l.data.Settings) && !l.settingsBlob.IsZero() {
		var day string
		day, l.settingsRun = settingsDay(c, l.settingsBlob, run)
		datesFX(&l.data.Settings, day)
	}
	return l, nil
}

func newLoaded() *loaded {
	l := &loaded{data: model.Dataset{Settings: model.DefaultSettings()}, paths: map[string]string{}}
	l.data.CRM.Config.Lists = model.DefaultLists()
	return l
}

// finish orders the records and joins those that live in several files.
func (l *loaded) finish() {
	if len(l.damaged) > 0 {
		slog.Warn("sales: files with strings that were written wrong are read repaired; `aemarket data repair` rewrites them", "files", len(l.damaged))
	}
	sortSales(&l.data)
	sortV3(&l.data)
	sortCRM(&l.data)
	finishCampaigns(&l.data, &l.extra)
	sortPublish(&l.publish)
	l.content = l.articles.finish()
}

// rawFile is one file on its way into the cache.
type rawFile struct {
	name string
	// top is the first directory of the name, id the record the file name
	// stands for.
	top, id string
	hash    plumbing.Hash
	raw     []byte

	// What decode made of it: damaged is set when strings were repaired, err
	// when it does not read, and put adds it to the cache.
	damaged bool
	put     putFunc
	err     error
}

// putFunc adds a decoded file to the cache. It runs in the tree's order,
// for one file at a time.
type putFunc func(*loaded) error

// walkRecords reads every file of the layout, in the tree's order.
func walkRecords(tree *object.Tree, fn func(*rawFile)) error {
	return gitdb.WalkFiles(tree, func(f *object.File) error {
		if !strings.HasSuffix(f.Name, ".yaml") && !isTemplatePath(f.Name) && !isContentPath(f.Name) {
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
		top, _, _ := strings.Cut(f.Name, "/")
		fn(&rawFile{name: f.Name, top: top, hash: f.Hash, raw: raw,
			id: strings.TrimSuffix(strings.TrimSuffix(path.Base(f.Name), ".yaml"), ".md")})
		return nil
	})
}

func isTemplatePath(name string) bool {
	return strings.HasPrefix(name, templatesDir+"/") && strings.HasSuffix(name, ".md")
}

// decode reads the file's YAML; it touches nothing but f, so any number of
// files may be decoded at a time.
func (f *rawFile) decode() {
	if strings.HasSuffix(f.name, ".yaml") {
		fixed, rep := yamlsafe.Repair(f.raw)
		f.raw, f.damaged = fixed, rep.Strings > 0
	}
	if k, ok := recordKinds[f.kind()]; ok {
		f.put, f.err = k(f)
		f.raw = nil
		return
	}
	switch f.top {
	case "assistant", "access", "portal", strategyDir:
		// The users' personal spaces (pkg/platform/assistant), the access
		// policy, the portals (internal/portal) and the strategy
		// (strategy.go) are read elsewhere; here
		// it only counts whether they read.
		var n yaml.Node
		f.err = yaml.Unmarshal(f.raw, &n)
		f.raw = nil
	default:
		// A single file, or one of a kind that several files make up.
		f.put = func(l *loaded) error { return l.loadShared(f) }
	}
}

// kind is the directory of the file's record kind.
func (f *rawFile) kind() string {
	if f.top != contentDir {
		return f.top
	}
	for _, dir := range []string{postsDir, videosDir, browserDir} {
		if strings.HasPrefix(f.name, dir+"/") {
			return dir
		}
	}
	if f.name == accountsPath || isContentPath(f.name) {
		return ""
	}
	return contentDir
}

// add puts a decoded file into the cache, or names it as broken.
func (l *loaded) add(f *rawFile) {
	if f.damaged {
		l.damaged = append(l.damaged, f.name)
	}
	err := f.err
	if err == nil && f.put != nil {
		err = f.put(l)
	}
	if err != nil {
		slog.Warn("sales: skipping a file that does not decode; writes to it are refused until it is fixed", "path", f.name, "err", err)
		l.broken = append(l.broken, BrokenFile{Path: f.name, Err: err.Error()})
	}
}

// loadShared decodes a file that is not one record of a kind by itself.
func (l *loaded) loadShared(f *rawFile) error {
	switch {
	case f.name == accountsPath:
		return loadAccounts(&l.publish, f.raw)
	case f.name == settingsPath:
		st := model.DefaultSettings()
		// The file's fx table is the table: yaml would lay it over the
		// defaults' and bring back a currency it no longer has.
		st.FX = nil
		err := yaml.Unmarshal(f.raw, &st)
		l.data.Settings, l.settingsBlob = st, f.hash
		return err
	case isContentPath(f.name):
		_, err := l.articles.load(f.name, f.raw)
		return err
	case isTemplatePath(f.name):
		t, err := decodeTemplate(f.raw)
		if err == nil {
			t.ID = f.id
			l.data.Templates = append(l.data.Templates, t)
		}
		return err
	}
	if ok, err := loadCampaigns(&l.data, &l.extra, f.name, f.top, f.raw); ok {
		return err
	}
	_, err := loadCRMConfig(&l.data.CRM, &l.extra, f.name, f.raw)
	return err
}

// recordKinds are the kinds that keep one record per file, by directory.
var recordKinds = map[string]func(*rawFile) (putFunc, error){
	companiesDir: kind(func(x *model.Company, id string) { x.ID = id }, func(l *loaded) *[]model.Company { return &l.data.Companies }, nil),
	peopleDir:    kind(func(x *model.Person, id string) { x.ID = id }, func(l *loaded) *[]model.Person { return &l.data.People }, nil),
	touchesDir:   kind(func(x *model.Touch, id string) { x.ID = id }, func(l *loaded) *[]model.Touch { return &l.data.Touches }, bareKey),
	signalsDir:   kind(func(x *model.Signal, id string) { x.ID = id }, func(l *loaded) *[]model.Signal { return &l.data.Signals }, bareKey),
	eventsDir:    kind(func(x *model.Event, id string) { x.ID = id }, func(l *loaded) *[]model.Event { return &l.data.Events }, nil),
	contentDir:   kind(func(x *model.Content, id string) { x.ID = id }, func(l *loaded) *[]model.Content { return &l.data.Content }, nil),
	feedbackDir:  kind(func(x *model.Feedback, id string) { x.ID = id }, func(l *loaded) *[]model.Feedback { return &l.data.Feedback }, nil),

	playbooksDir: kind(func(x *model.Playbook, id string) { x.ID = id }, func(l *loaded) *[]model.Playbook { return &l.data.Playbooks }, nil),
	sequencesDir: kind(func(x *model.Sequence, id string) { x.CompanyID = id }, func(l *loaded) *[]model.Sequence { return &l.data.Sequences }, nil),
	draftsDir:    kind(func(x *model.Draft, id string) { x.ID = id }, func(l *loaded) *[]model.Draft { return &l.data.Drafts }, nil),
	mailboxesDir: kind(func(x *model.Mailbox, id string) { x.ID = id }, func(l *loaded) *[]model.Mailbox { return &l.data.Mailboxes }, nil),
	creditsDir:   kind(func(x *model.Credit, id string) { x.ID = id }, func(l *loaded) *[]model.Credit { return &l.data.Credits }, bareKey),

	dealsDir:         kind(func(x *model.Deal, id string) { x.ID = id }, func(l *loaded) *[]model.Deal { return &l.data.CRM.Deals }, nil),
	activitiesDir:    kind(func(x *model.Activity, id string) { x.ID = id }, func(l *loaded) *[]model.Activity { return &l.data.CRM.Activities }, pathKey),
	notesDir:         kind(func(x *model.Note, id string) { x.ID = id }, func(l *loaded) *[]model.Note { return &l.data.CRM.Notes }, pathKey),
	mailDir:          kind(func(x *model.MailThread, id string) { x.ID = id }, func(l *loaded) *[]model.MailThread { return &l.data.CRM.Mail }, pathKey),
	filesDir:         kind(func(x *model.File, id string) { x.ID = id }, func(l *loaded) *[]model.File { return &l.data.CRM.Files }, pathKey),
	formsDir:         kind(func(x *model.Form, id string) { x.ID = id }, func(l *loaded) *[]model.Form { return &l.data.CRM.Forms }, nil),
	conferencesDir:   kind(func(x *model.Conference, id string) { x.ID = id }, func(l *loaded) *[]model.Conference { return &l.data.CRM.Conferences }, nil),
	submissionsDir:   kind(func(x *model.Submission, id string) { x.ID = id }, func(l *loaded) *[]model.Submission { return &l.data.CRM.Submissions }, pathKey),
	notificationsDir: kind(func(x *model.Notification, id string) { x.ID = id }, func(l *loaded) *[]model.Notification { return &l.data.CRM.Notifications }, pathKey),
	auditDir:         kind(func(x *model.AuditEvent, id string) { x.ID = id }, func(l *loaded) *[]model.AuditEvent { return &l.data.CRM.Audit }, pathKey),
	undoDir:          kind(func(x *model.UndoEntry, id string) { x.ID = id }, func(l *loaded) *[]model.UndoEntry { return &l.data.CRM.Undo }, pathKey),

	postsDir:   kind(func(x *pub.Variant, id string) { x.ID = id }, func(l *loaded) *[]pub.Variant { return &l.publish.Variants }, pathKey),
	videosDir:  kind(func(x *pub.Video, id string) { x.ID = id }, func(l *loaded) *[]pub.Video { return &l.publish.Videos }, nil),
	browserDir: kind(func(x *pub.BrowserJob, id string) { x.ID = id }, func(l *loaded) *[]pub.BrowserJob { return &l.publish.Jobs }, pathKey),
}

// bareKey is the path key of the first version's dated records.
func bareKey(_, id string) string { return id }

// kind decodes the records of one kind: setID gives a record the id of its
// file, list is where it goes. A dated record is filed by day, so the cache
// keeps its path under key(directory, id); key is nil for the others.
func kind[T any](setID func(*T, string), list func(*loaded) *[]T, key func(dir, id string) string) func(*rawFile) (putFunc, error) {
	return func(f *rawFile) (putFunc, error) {
		var x T
		if err := yaml.Unmarshal(f.raw, &x); err != nil {
			return nil, err
		}
		setID(&x, f.id)
		return func(l *loaded) error {
			xs := list(l)
			*xs = append(*xs, x)
			if key != nil {
				l.paths[key(f.kind(), f.id)] = f.name
			}
			return nil
		}, nil
	}
}

// The files go to the decoders in chunks: a chunk is closed at chunkFiles
// files or chunkBytes bytes, whichever comes first. At most two chunks per
// decoder are read ahead of the cache, which bounds the memory a load takes
// on top of the data.
const (
	chunkFiles = 64
	chunkBytes = 1 << 20
)

type chunk struct {
	files []*rawFile
	bytes int
	done  chan struct{}
}

// decoders decode chunks of files at a time and add them to l in the order
// they were given. All methods belong to the goroutine that reads the tree.
type decoders struct {
	l    *loaded
	jobs chan *chunk
	wg   sync.WaitGroup
	next *chunk
	// waiting are the chunks given to the decoders and not yet added,
	// oldest first; never more than jobs has room for.
	waiting []*chunk
}

func newDecoders(l *loaded, n int) *decoders {
	d := &decoders{l: l, jobs: make(chan *chunk, 2*n)}
	for range n {
		d.wg.Go(func() {
			for c := range d.jobs {
				for _, f := range c.files {
					f.decode()
				}
				close(c.done)
			}
		})
	}
	return d
}

// add gives a file to the decoders; it waits for the oldest chunk when too
// many are on their way.
func (d *decoders) add(f *rawFile) {
	if d.next == nil {
		d.next = &chunk{done: make(chan struct{})}
	}
	d.next.files = append(d.next.files, f)
	d.next.bytes += len(f.raw)
	if len(d.next.files) >= chunkFiles || d.next.bytes >= chunkBytes {
		d.send()
	}
}

func (d *decoders) send() {
	if d.next == nil {
		return
	}
	if len(d.waiting) == cap(d.jobs) {
		d.take()
	}
	d.jobs <- d.next
	d.waiting = append(d.waiting, d.next)
	d.next = nil
}

// take adds the oldest chunk's files once they are decoded.
func (d *decoders) take() {
	c := d.waiting[0]
	d.waiting[0] = nil
	d.waiting = d.waiting[1:]
	<-c.done
	for _, f := range c.files {
		d.l.add(f)
	}
}

// finish adds everything that was given.
func (d *decoders) finish() {
	d.send()
	for len(d.waiting) > 0 {
		d.take()
	}
}

// stop ends the decoders, also those of a load that failed half-way.
func (d *decoders) stop() {
	close(d.jobs)
	d.wg.Wait()
}
