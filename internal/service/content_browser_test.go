package service_test

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

var testPNG = append([]byte("\x89PNG\r\n\x1a\n"), []byte("rest of the image")...)

// browserWorld is a service with a Habr account, a Medium account, an
// OpenNet account and a Habr variant that the loop queued.
func browserWorld(t *testing.T) (*salestest.Fixture, *time.Time) {
	t.Helper()
	f := salestest.New(t)
	now := salestest.Today
	f.Svc.Now = func() time.Time { return now }
	files, err := blobstore.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = files
	accts := []pub.Account{
		{ID: "habr1", Destination: pub.DestHabr, Name: "Habr", ConnectedBy: "tim", State: pub.AccountOK},
		{ID: "med1", Destination: pub.DestMedium, Name: "Medium", ConnectedBy: "tim", State: pub.AccountOK},
		{ID: "on1", Destination: pub.DestOpenNet, Name: "OpenNet", ConnectedBy: "tim", State: pub.AccountLogin},
		{ID: "x1", Destination: pub.DestX, Name: "X", ConnectedBy: "tim", State: pub.AccountOK},
	}
	v := pub.Variant{ID: "v1", ArticleID: "a1", Destination: pub.DestHabr, AccountID: "habr1", Title: "Заголовок",
		Parts:  []pub.Part{{Text: "# Раздел\n\nТекст.", Media: []pub.Media{{SHA: strings.Repeat("a", 64), Name: "img/01.png", Type: "image/png", Alt: "схема"}}}},
		Status: pub.StatusPublishing, CreatedBy: "tim", CreatedAt: now.Format(time.RFC3339)}
	job, err := service.EnqueueBrowserJob(f.Svc, v, accts[0])
	if err != nil {
		t.Fatal(err)
	}
	job.ID = "j1"
	if err := f.Store.Apply("tim", "seed", store.Change{Publish: store.PublishChange{Accounts: &accts, Variants: []pub.Variant{v}, Jobs: []pub.BrowserJob{job}}}); err != nil {
		t.Fatal(err)
	}
	return f, &now
}

func TestEnqueueBrowserJob(t *testing.T) {
	f := salestest.New(t)
	img := pub.Media{SHA: strings.Repeat("b", 64), Name: "img/cover.png", Type: "image/png"}
	cases := []struct {
		dest   pub.Destination
		fields map[string]string
		script string
		check  func(t *testing.T, j pub.BrowserJob)
	}{
		{pub.DestHabr, map[string]string{"title": "From fields"}, pub.ScriptHabr, func(t *testing.T, j pub.BrowserJob) {
			if j.Input.Title != "From fields" || j.Input.BodyHTML != "" || j.Input.Cover == nil || len(j.Input.Images) != 1 {
				t.Errorf("habr input: %+v", j.Input)
			}
		}},
		{pub.DestMedium, map[string]string{"original_url": "https://aenix.io/blog/x/", "tags": "kubernetes, cloud ,", "publish": "publish"}, pub.ScriptMediumImport, func(t *testing.T, j pub.BrowserJob) {
			if j.Input.OriginalURL != "https://aenix.io/blog/x/" || len(j.Input.Tags) != 2 || j.Input.Tags[1] != "cloud" || !j.Input.Publish {
				t.Errorf("medium input: %+v", j.Input)
			}
		}},
		{pub.DestLinkedInArticle, map[string]string{"newsletter": "Cozy notes"}, pub.ScriptLinkedInArticle, func(t *testing.T, j pub.BrowserJob) {
			if j.Input.Newsletter != "Cozy notes" || !strings.Contains(j.Input.BodyHTML, "<h2>Part</h2>") {
				t.Errorf("linkedin input: %+v", j.Input)
			}
		}},
		{pub.DestOpenNet, map[string]string{"url": "https://cozystack.io/"}, pub.ScriptOpenNet, func(t *testing.T, j pub.BrowserJob) {
			if j.Input.OriginalURL != "https://cozystack.io/" || j.Input.Publish {
				t.Errorf("opennet input: %+v", j.Input)
			}
		}},
	}
	for _, c := range cases {
		v := pub.Variant{ID: "v-" + string(c.dest), Destination: c.dest, Fields: c.fields,
			Parts: []pub.Part{{Text: "## Part\n\nBody **bold**.", Media: []pub.Media{img}}}}
		j, err := service.EnqueueBrowserJob(f.Svc, v, pub.Account{ID: "acc", Destination: c.dest})
		if err != nil {
			t.Fatalf("%s: %v", c.dest, err)
		}
		if j.Script != c.script || j.Status != pub.JobQueued || j.VariantID != v.ID || j.AccountID != "acc" || j.ID == "" || j.CreatedAt == "" {
			t.Errorf("%s: job %+v", c.dest, j)
		}
		c.check(t, j)
	}
	if _, err := service.EnqueueBrowserJob(f.Svc, pub.Variant{Destination: pub.DestX}, pub.Account{ID: "a"}); err == nil {
		t.Error("an API destination became a browser job")
	}
	if _, err := service.EnqueueBrowserJob(f.Svc, pub.Variant{Destination: pub.DestHabr}, pub.Account{}); err == nil {
		t.Error("a browser job without an account")
	}
	if _, err := service.EnqueueBrowserJob(f.Svc, pub.Variant{Destination: pub.DestHabr}, pub.Account{ID: "a", Destination: pub.DestMedium}); err == nil {
		t.Error("a Medium account ran a Habr job")
	}
}

func TestClaimBrowserJobLease(t *testing.T) {
	f, now := browserWorld(t)
	j, err := f.Svc.ClaimBrowserJob("w1")
	if err != nil || j == nil || j.ID != "j1" || j.Status != pub.JobTaken || j.TakenBy != "w1" || j.Attempts != 1 {
		t.Fatalf("claim: %+v %v", j, err)
	}
	if again, err := f.Svc.ClaimBrowserJob("w2"); err != nil || again != nil {
		t.Fatalf("a held job was given out again: %+v %v", again, err)
	}
	*now = now.Add(service.BrowserLease)
	again, err := f.Svc.ClaimBrowserJob("w2")
	if err != nil || again == nil || again.TakenBy != "w2" || again.Attempts != 2 {
		t.Fatalf("the lease ran out but the job stayed: %+v %v", again, err)
	}
}

func TestBrowserJobScreenshot(t *testing.T) {
	f, _ := browserWorld(t)
	if _, err := f.Svc.BrowserJobScreenshot("j1", "open", bytes.NewReader(testPNG)); err == nil {
		t.Fatal("a screenshot of a queued job was kept")
	}
	if _, err := f.Svc.ClaimBrowserJob("w"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Svc.BrowserJobScreenshot("j1", "open", strings.NewReader("not a png at all")); err == nil {
		t.Fatal("a non-PNG was kept")
	}
	shot, err := f.Svc.BrowserJobScreenshot("j1", "open", bytes.NewReader(testPNG))
	if err != nil || shot.Step != "open" || !f.Svc.Files.Has(shot.SHA) {
		t.Fatalf("shot %+v %v", shot, err)
	}
	p := f.Store.Publishing()
	if len(p.Jobs[0].Steps) != 1 || len(p.Variants[0].Result.Screenshots) != 1 || p.Variants[0].Result.Screenshots[0].SHA != shot.SHA {
		t.Fatalf("not listed: %+v %+v", p.Jobs[0].Steps, p.Variants[0].Result)
	}
}

func TestFinishBrowserJob(t *testing.T) {
	cases := []struct {
		name   string
		in     service.BrowserJobResult
		status pub.Status
		check  func(t *testing.T, v pub.Variant, notes []model.Notification, recorded []service.ArticlePublication)
	}{
		{"done", service.BrowserJobResult{Status: pub.JobDone, URL: "https://habr.com/ru/articles/1/"}, pub.StatusPublished,
			func(t *testing.T, v pub.Variant, notes []model.Notification, rec []service.ArticlePublication) {
				if v.Result.URL != "https://habr.com/ru/articles/1/" || v.Result.PublishedAt == "" || len(notes) != 0 {
					t.Errorf("%+v %d", v.Result, len(notes))
				}
				if len(rec) != 1 || rec[0].URL != v.Result.URL || rec[0].VariantID != "v1" {
					t.Errorf("article not told: %+v", rec)
				}
			}},
		{"handed off", service.BrowserJobResult{Status: pub.JobHandedOff, URL: "https://habr.com/ru/article/edit/1/"}, pub.StatusHandedOff,
			func(t *testing.T, v pub.Variant, notes []model.Notification, rec []service.ArticlePublication) {
				if v.Result.Handoff != "https://habr.com/ru/article/edit/1/" || len(notes) != 0 || len(rec) != 0 {
					t.Errorf("%+v", v.Result)
				}
			}},
		{"handed off without a url", service.BrowserJobResult{Status: pub.JobHandedOff}, pub.StatusHandedOff,
			func(t *testing.T, v pub.Variant, _ []model.Notification, _ []service.ArticlePublication) {
				if v.Result.Handoff != service.BrowserViewPath {
					t.Errorf("%+v", v.Result)
				}
			}},
		{"failed", service.BrowserJobResult{Status: pub.JobFailed, Error: "step title: the title field is missing."}, pub.StatusFailed,
			func(t *testing.T, v pub.Variant, notes []model.Notification, _ []service.ArticlePublication) {
				if v.Result.Error == "" || v.Result.Attempts != 1 || v.Notified == "" {
					t.Errorf("%+v", v)
				}
				if len(notes) != 1 || notes[0].Login != "tim" || notes[0].Kind != model.NotifyContent || notes[0].VariantID != "v1" {
					t.Errorf("bell: %+v", notes)
				}
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f, _ := browserWorld(t)
			var rec []service.ArticlePublication
			f.Svc.Publish.Articles.Published = func(_, articleID string, p service.ArticlePublication) error {
				if articleID == "a1" {
					rec = append(rec, p)
				}
				return nil
			}
			if _, err := f.Svc.FinishBrowserJob("j1", c.in); err == nil {
				t.Fatal("a queued job was finished")
			}
			if _, err := f.Svc.ClaimBrowserJob("w"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.Svc.FinishBrowserJob("j1", service.BrowserJobResult{Status: "maybe"}); err == nil {
				t.Fatal("an unknown status was taken")
			}
			j, err := f.Svc.FinishBrowserJob("j1", c.in)
			if err != nil || j.Status != c.in.Status || j.DoneAt == "" {
				t.Fatalf("finish: %+v %v", j, err)
			}
			v := f.Store.Publishing().Variants[0]
			if v.Status != c.status {
				t.Fatalf("variant %s, want %s", v.Status, c.status)
			}
			c.check(t, v, f.Store.Data().CRM.Notifications, rec)
		})
	}
}

func TestLoginJob(t *testing.T) {
	f, now := browserWorld(t)
	*now = now.Add(time.Minute)
	if _, err := f.Svc.LoginJob("tim", "x1"); err == nil {
		t.Fatal("an API account got a browser login")
	}
	if _, err := f.Svc.LoginJob("tim", "nobody"); err == nil {
		t.Fatal("an unknown account got a login")
	}
	// OpenNet needs no login: the account is ready at once.
	j, err := f.Svc.LoginJob("tim", "on1")
	if err != nil || j.Status != pub.JobDone {
		t.Fatalf("opennet: %+v %v", j, err)
	}
	acct := func(id string) pub.Account {
		for _, a := range f.Store.Publishing().Accounts {
			if a.ID == id {
				return a
			}
		}
		t.Fatalf("no account %s", id)
		return pub.Account{}
	}
	if acct("on1").State != pub.AccountOK {
		t.Fatalf("opennet state %s", acct("on1").State)
	}
	j, err = f.Svc.LoginJob("tim", "med1")
	if err != nil || j.Status != pub.JobQueued || j.Script != pub.ScriptLogin || j.Input.LoginURL != "https://medium.com/m/signin" {
		t.Fatalf("medium: %+v %v", j, err)
	}
	if acct("med1").State != pub.AccountLogin {
		t.Fatalf("medium state %s", acct("med1").State)
	}
	// The habr job of the world is older; the login comes second.
	if first, _ := f.Svc.ClaimBrowserJob("w"); first == nil || first.ID != "j1" {
		t.Fatalf("first claim: %+v", first)
	}
	claimed, _ := f.Svc.ClaimBrowserJob("w")
	if claimed == nil || claimed.ID != j.ID {
		t.Fatalf("login claim: %+v", claimed)
	}
	if _, err := f.Svc.FinishBrowserJob(j.ID, service.BrowserJobResult{Status: pub.JobFailed, Error: "timed out"}); err != nil {
		t.Fatal(err)
	}
	if a := acct("med1"); a.State != pub.AccountLogin || !strings.Contains(a.StateNote, "timed out") {
		t.Fatalf("failed login: %+v", a)
	}
	*now = now.Add(time.Minute)
	j2, _ := f.Svc.LoginJob("tim", "med1")
	if c, _ := f.Svc.ClaimBrowserJob("w"); c == nil || c.ID != j2.ID {
		t.Fatalf("second login claim: %+v", c)
	}
	if _, err := f.Svc.FinishBrowserJob(j2.ID, service.BrowserJobResult{Status: pub.JobDone}); err != nil {
		t.Fatal(err)
	}
	if a := acct("med1"); a.State != pub.AccountOK || a.StateNote != "" {
		t.Fatalf("done login: %+v", a)
	}
	if got := f.Svc.BrowserJobs("", "med1"); len(got) != 2 || got[0].ID != j2.ID {
		t.Fatalf("jobs of the account, newest first: %+v", got)
	}
}

func TestBrowserJobMedia(t *testing.T) {
	f, _ := browserWorld(t)
	sha := strings.Repeat("a", 64)
	if f.Svc.BrowserJobMedia(sha) {
		t.Fatal("a queued job's file was given out")
	}
	if _, err := f.Svc.ClaimBrowserJob("w"); err != nil {
		t.Fatal(err)
	}
	if !f.Svc.BrowserJobMedia(sha) || f.Svc.BrowserJobMedia(strings.Repeat("c", 64)) {
		t.Fatal("media of a taken job")
	}
}

func TestMarkdownHTML(t *testing.T) {
	cases := []struct{ in, want string }{
		{"# Title", "<h1>Title</h1>"},
		{"## Part two ##", "<h2>Part two</h2>"},
		{"One line\nsame paragraph\n\nNext", "<p>One line same paragraph</p>\n<p>Next</p>"},
		{"- a\n- b\n\n1. c\n2) d", "<ul>\n<li>a</li>\n<li>b</li>\n</ul>\n<ol>\n<li>c</li>\n<li>d</li>\n</ol>"},
		{"**bold** and *it* and _it2_ and snake_case_name", "<p><strong>bold</strong> and <em>it</em> and <em>it2</em> and snake_case_name</p>"},
		{"[Cozystack](https://cozystack.io/?a=1&b=2)", `<p><a href="https://cozystack.io/?a=1&amp;b=2">Cozystack</a></p>`},
		{"![A diagram](img/01.png)", `<figure><img src="img/01.png" alt="A diagram"></figure>`},
		{"use `kubectl get *pods*` <now>", "<p>use <code>kubectl get *pods*</code> &lt;now&gt;</p>"},
		{"```yaml\nkind: Pod\n<x>\n```", "<pre><code>kind: Pod\n&lt;x&gt;</code></pre>"},
		{"> quoted", "<blockquote><p>quoted</p></blockquote>"},
	}
	for _, c := range cases {
		if got := service.MarkdownHTML(c.in); got != c.want {
			t.Errorf("%q:\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}
