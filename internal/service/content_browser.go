package service

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The browser connector type (docs/design/content.md, "Connectors"): a
// variant of a destination without a usable API becomes a job for the
// browser worker (cmd/aemarket-browser), which runs it in the account's
// persistent browser profile, posts a screenshot of every step and
// reports how it ended. The worker reads nothing but the job: everything
// it fills in is in the job's input.

// BrowserLease is how long a worker holds a job before it goes back to
// the queue.
const BrowserLease = 10 * time.Minute

// MaxScreenshot bounds one screenshot.
const MaxScreenshot = 20 << 20

// BrowserViewPath is where the server shows the browser to admins.
const BrowserViewPath = "/content/browser-view/"

// BrowserActor is who the worker's commits are by.
const BrowserActor = "aemarket-browser"

// browserScripts maps the browser destinations to their scripts.
var browserScripts = map[pub.Destination]string{
	pub.DestHabr:            pub.ScriptHabr,
	pub.DestMedium:          pub.ScriptMediumImport,
	pub.DestLinkedInArticle: pub.ScriptLinkedInArticle,
	pub.DestOpenNet:         pub.ScriptOpenNet,
}

// browserLoginURLs is where the owner logs in once per account; a
// destination without an entry needs no login.
var browserLoginURLs = map[pub.Destination]string{
	pub.DestHabr:            "https://habr.com/ru/feed/",
	pub.DestMedium:          "https://medium.com/m/signin",
	pub.DestLinkedInArticle: "https://www.linkedin.com/login",
}

// BrowserJobResult is how a worker ended a job.
type BrowserJobResult struct {
	// Status: done, handed_off or failed.
	Status pub.JobStatus `json:"status"`
	URL    string        `json:"url,omitempty"`
	Error  string        `json:"error,omitempty"`
}

// enqueueBrowserJob builds the job of a variant of a browser destination;
// the caller commits it together with the variant.
func (s *Service) enqueueBrowserJob(v pub.Variant, a pub.Account) (pub.BrowserJob, error) {
	script, ok := browserScripts[v.Destination]
	if !ok {
		return pub.BrowserJob{}, invalid("%s is not published through the browser", v.Destination)
	}
	if a.ID == "" {
		return pub.BrowserJob{}, invalid("a browser post needs an account: its browser profile holds the login")
	}
	if a.Destination != "" && a.Destination != v.Destination {
		return pub.BrowserJob{}, invalid("the account %s is for %s, not %s", a.Name, a.Destination, v.Destination)
	}
	now := s.Now()
	in := pub.BrowserInput{
		Title:       strings.TrimSpace(v.Title),
		OriginalURL: firstNonEmpty(v.Field("original_url"), v.Field("url")),
		Newsletter:  v.Field("newsletter"),
		Publish:     v.Field("publish") == "publish",
	}
	if in.Title == "" {
		in.Title = v.Field("title")
	}
	in.Body = strings.TrimSpace(v.Text())
	if v.Destination == pub.DestLinkedInArticle {
		in.BodyHTML = MarkdownHTML(in.Body)
	}
	for _, t := range strings.Split(v.Field("tags"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			in.Tags = append(in.Tags, t)
		}
	}
	for _, p := range v.Parts {
		for _, m := range p.Media {
			in.Images = append(in.Images, m)
			if in.Cover == nil && m.IsImage() {
				c := m
				in.Cover = &c
			}
		}
	}
	return pub.BrowserJob{
		ID: newID(now), VariantID: v.ID, AccountID: a.ID, Destination: v.Destination, Script: script,
		Input: in, Status: pub.JobQueued, CreatedAt: now.UTC().Format(time.RFC3339),
	}, nil
}

func firstNonEmpty(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

// leaseOver reports a taken job its worker held too long.
func leaseOver(j pub.BrowserJob, now time.Time) bool {
	at, err := time.Parse(time.RFC3339, j.TakenAt)
	return err != nil || now.Sub(at) >= BrowserLease
}

// ClaimBrowserJob gives a worker the oldest queued job, or a taken one
// whose lease ran out, and marks it taken; nil when there is none.
func (s *Service) ClaimBrowserJob(worker string) (*pub.BrowserJob, error) {
	worker = strings.TrimSpace(worker)
	if worker == "" {
		worker = "browser"
	}
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	now := s.Now()
	jobs := s.store.Publishing().Jobs
	sort.SliceStable(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt != jobs[j].CreatedAt {
			return jobs[i].CreatedAt < jobs[j].CreatedAt
		}
		return jobs[i].ID < jobs[j].ID
	})
	for _, j := range jobs {
		if j.Status != pub.JobQueued && (j.Status != pub.JobTaken || !leaseOver(j, now)) {
			continue
		}
		j.Status, j.TakenBy, j.TakenAt = pub.JobTaken, worker, now.UTC().Format(time.RFC3339)
		j.Attempts++
		if err := s.store.Apply(BrowserActor, fmt.Sprintf("content: %s takes the browser job %s (%s)", worker, j.ID, j.Script),
			store.Change{Publish: store.PublishChange{Jobs: []pub.BrowserJob{j}}}); err != nil {
			return nil, err
		}
		return &j, nil
	}
	return nil, nil
}

// browserJob finds a job.
func (s *Service) browserJob(id string) (pub.BrowserJob, store.PublishData, error) {
	p := s.store.Publishing()
	for _, j := range p.Jobs {
		if j.ID == id {
			return j, p, nil
		}
	}
	return pub.BrowserJob{}, p, contentNotFound("browserJob", id)
}

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

// BrowserJobScreenshot keeps a step's screenshot (PNG) in the file store
// and lists it on the job and on its variant, in one commit.
func (s *Service) BrowserJobScreenshot(id, step string, r io.Reader) (pub.Screenshot, error) {
	step = strings.TrimSpace(step)
	if step == "" {
		return pub.Screenshot{}, invalid("a screenshot needs the step it shows")
	}
	if s.Files == nil {
		return pub.Screenshot{}, errf(http.StatusServiceUnavailable, "noFileStore", "this server has no file store for screenshots")
	}
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	j, p, err := s.browserJob(id)
	if err != nil {
		return pub.Screenshot{}, err
	}
	if j.Status != pub.JobTaken {
		return pub.Screenshot{}, errf(http.StatusConflict, "jobNotTaken", "The browser job %s is %s, not taken by a worker.", id, words(j.Status))
	}
	head := make([]byte, len(pngMagic))
	n, _ := io.ReadFull(r, head)
	if n < len(pngMagic) || !bytes.Equal(head, pngMagic) {
		return pub.Screenshot{}, errf(http.StatusUnsupportedMediaType, "notPNG", "a screenshot must be a PNG image")
	}
	sha, _, err := s.Files.Put(io.MultiReader(bytes.NewReader(head), r), MaxScreenshot)
	if errors.Is(err, blobstore.ErrTooLarge) {
		return pub.Screenshot{}, errf(http.StatusRequestEntityTooLarge, "tooLarge", "a screenshot may be at most 20 MB")
	}
	if err != nil {
		return pub.Screenshot{}, err
	}
	shot := pub.Screenshot{Step: step, SHA: sha, At: s.stamp()}
	j.Steps = append(j.Steps, shot)
	ch := store.Change{Publish: store.PublishChange{Jobs: []pub.BrowserJob{j}}}
	if v, ok := findVariant(p.Variants, j.VariantID); ok {
		v.Result.Screenshots = append(v.Result.Screenshots, shot)
		ch.Publish.Variants = []pub.Variant{v}
	}
	if err := s.store.Apply(BrowserActor, fmt.Sprintf("content: browser job %s, step %s", id, step), ch); err != nil {
		return pub.Screenshot{}, err
	}
	return shot, nil
}

// FinishBrowserJob records how a job ended and moves its variant: done
// publishes it, handed_off waits for the owner in the browser view, failed
// fails it and tells the owner. A login job marks its account connected.
func (s *Service) FinishBrowserJob(id string, in BrowserJobResult) (pub.BrowserJob, error) {
	s.publishSt.mu.Lock()
	j, p, err := s.browserJob(id)
	if err != nil {
		s.publishSt.mu.Unlock()
		return pub.BrowserJob{}, err
	}
	switch in.Status {
	case pub.JobDone, pub.JobHandedOff, pub.JobFailed:
	default:
		s.publishSt.mu.Unlock()
		return pub.BrowserJob{}, invalid("A browser job ends as done, handed off or failed, not \"%s\".", in.Status)
	}
	if j.Status != pub.JobTaken {
		s.publishSt.mu.Unlock()
		return pub.BrowserJob{}, errf(http.StatusConflict, "jobNotTaken", "The browser job %s is %s, not taken by a worker.", id, words(j.Status))
	}
	now := s.Now()
	stamp := now.UTC().Format(time.RFC3339)
	j.Status, j.URL, j.Error, j.DoneAt = in.Status, strings.TrimSpace(in.URL), strings.TrimSpace(in.Error), stamp
	if j.Status == pub.JobFailed && j.Error == "" {
		j.Error = "the browser script stopped without saying why"
	}
	ch := store.Change{Publish: store.PublishChange{Jobs: []pub.BrowserJob{j}}}
	summary := fmt.Sprintf("content: browser job %s %s", id, j.Status)
	var published *ArticlePublication
	var articleID string

	if j.Script == pub.ScriptLogin {
		accts := append([]pub.Account(nil), p.Accounts...)
		for i := range accts {
			if accts[i].ID != j.AccountID {
				continue
			}
			if j.Status == pub.JobFailed {
				accts[i].State, accts[i].StateNote = pub.AccountLogin, "The login did not finish: "+j.Error
			} else {
				accts[i].State, accts[i].StateNote = pub.AccountOK, ""
			}
			ch.Publish.Accounts = &accts
		}
	} else if v, ok := findVariant(p.Variants, j.VariantID); ok {
		a, _ := findAccount(p.Accounts, j.AccountID)
		switch j.Status {
		case pub.JobDone:
			v.Status = pub.StatusPublished
			v.Result.URL, v.Result.PublishedAt = j.URL, stamp
			v.Result.Error, v.Result.ErrorCode, v.Result.NextAttemptAt, v.Result.Handoff = "", "", "", ""
			if v.ArticleID != "" && j.URL != "" {
				articleID = v.ArticleID
				published = &ArticlePublication{Destination: v.Destination, AccountID: v.AccountID, URL: j.URL, At: stamp, VariantID: v.ID}
			}
		case pub.JobHandedOff:
			v.Status = pub.StatusHandedOff
			v.Result.Handoff = firstNonEmpty(j.URL, BrowserViewPath)
			v.Result.Error = ""
		case pub.JobFailed:
			v.Status = pub.StatusFailed
			v.Result.Error = j.Error
			v.Result.Attempts++
			v.Result.NextAttemptAt = ""
			to := firstNonEmpty(v.CreatedBy, a.ConnectedBy)
			if to != "" {
				label := string(v.Destination)
				if info, ok := pub.Info(v.Destination); ok {
					label = info.Label
				}
				ch.CRM.Notifications = []model.Notification{s.notifyContent(to, "The "+label+" post was not published",
					"The browser stopped at a step it could not do: "+j.Error+" Open the post to see the screenshots, then retry.", v.ID, v.AccountID)}
				v.Notified = stamp
			}
		}
		v.UpdatedAt, v.UpdatedBy = stamp, BrowserActor
		ch.Publish.Variants = []pub.Variant{v}
	}
	err = s.store.Apply(BrowserActor, summary, ch)
	s.publishSt.mu.Unlock()
	if err != nil {
		return pub.BrowserJob{}, err
	}
	if published != nil && s.Publish.Articles.Published != nil {
		if err := s.Publish.Articles.Published(BrowserActor, articleID, *published); err != nil {
			return j, fmt.Errorf("the post is out, but the article did not record it: %w", err)
		}
	}
	return j, nil
}

// BrowserJobs lists the jobs of a variant or an account (both empty: all),
// newest first.
func (s *Service) BrowserJobs(variantID, accountID string) []pub.BrowserJob {
	out := []pub.BrowserJob{}
	for _, j := range s.store.Publishing().Jobs {
		if (variantID != "" && j.VariantID != variantID) || (accountID != "" && j.AccountID != accountID) {
			continue
		}
		out = append(out, j)
	}
	sort.SliceStable(out, func(i, k int) bool {
		if out[i].CreatedAt != out[k].CreatedAt {
			return out[i].CreatedAt > out[k].CreatedAt
		}
		return out[i].ID > out[k].ID
	})
	return out
}

// BrowserJobMedia reports a blob a taken job refers to: the worker may
// download only those.
func (s *Service) BrowserJobMedia(sha string) bool {
	for _, j := range s.store.Publishing().Jobs {
		if j.Status != pub.JobTaken {
			continue
		}
		if j.Input.Cover != nil && j.Input.Cover.SHA == sha {
			return true
		}
		for _, m := range j.Input.Images {
			if m.SHA == sha {
				return true
			}
		}
	}
	return false
}

// LoginJob queues the login of a browser account: the worker opens the
// destination's login page in the account's profile, and the owner logs
// in through the browser view. A destination that needs no login (OpenNet)
// marks the account connected at once.
func (s *Service) LoginJob(actor, accountID string) (pub.BrowserJob, error) {
	s.publishSt.mu.Lock()
	defer s.publishSt.mu.Unlock()
	p := s.store.Publishing()
	a, ok := findAccount(p.Accounts, accountID)
	if !ok {
		return pub.BrowserJob{}, contentNotFound("account", accountID)
	}
	if info, ok := pub.Info(a.Destination); !ok || info.Auth != pub.AuthBrowser {
		return pub.BrowserJob{}, invalid("%s is not connected through the browser", a.Destination)
	}
	now := s.Now()
	stamp := now.UTC().Format(time.RFC3339)
	j := pub.BrowserJob{ID: newID(now), AccountID: a.ID, Destination: a.Destination, Script: pub.ScriptLogin, CreatedAt: stamp}
	accts := append([]pub.Account(nil), p.Accounts...)
	url, needs := browserLoginURLs[a.Destination]
	for i := range accts {
		if accts[i].ID != a.ID {
			continue
		}
		if needs {
			accts[i].State, accts[i].StateNote = pub.AccountLogin, "Log in through the browser view."
		} else {
			accts[i].State, accts[i].StateNote = pub.AccountOK, ""
		}
	}
	if needs {
		j.Status, j.Input.LoginURL = pub.JobQueued, url
	} else {
		j.Status, j.DoneAt = pub.JobDone, stamp
	}
	ch := store.Change{Publish: store.PublishChange{Jobs: []pub.BrowserJob{j}, Accounts: &accts}}
	if err := s.store.Apply(actor, fmt.Sprintf("content: log in to %s (%s) in the browser", a.Destination, a.Name), ch); err != nil {
		return pub.BrowserJob{}, err
	}
	return j, nil
}

// ---- Markdown to HTML, for LinkedIn's article editor ----

var (
	mdHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	mdBullet  = regexp.MustCompile(`^\s*[-*+]\s+(.*)$`)
	mdNumber  = regexp.MustCompile(`^\s*\d+[.)]\s+(.*)$`)
	mdImage   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdLink    = regexp.MustCompile(`\[([^\]]+)\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)
	mdBold    = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	mdItalic  = regexp.MustCompile(`(^|[^*\w])\*([^*\s][^*]*)\*|(^|[^_\w])_([^_\s][^_]*)_`)
)

// MarkdownHTML converts the Markdown the owner writes into the HTML an
// article editor takes: headings, paragraphs, lists, block quotes, fenced
// code, inline code, links, bold, italic and images. It is deliberately
// small: what it does not know stays as text.
func MarkdownHTML(md string) string {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var para []string
	list := ""
	flushPara := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + inlineHTML(strings.Join(para, " ")) + "</p>\n")
			para = nil
		}
	}
	closeList := func() {
		if list != "" {
			b.WriteString("</" + list + ">\n")
			list = ""
		}
	}
	openList := func(tag string) {
		if list != tag {
			closeList()
			b.WriteString("<" + tag + ">\n")
			list = tag
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "```"):
			flushPara()
			closeList()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case t == "":
			flushPara()
			closeList()
		case mdHeading.MatchString(t):
			flushPara()
			closeList()
			m := mdHeading.FindStringSubmatch(t)
			n := len(m[1])
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", n, inlineHTML(m[2]), n)
		case mdBullet.MatchString(line):
			flushPara()
			openList("ul")
			b.WriteString("<li>" + inlineHTML(mdBullet.FindStringSubmatch(line)[1]) + "</li>\n")
		case mdNumber.MatchString(line):
			flushPara()
			openList("ol")
			b.WriteString("<li>" + inlineHTML(mdNumber.FindStringSubmatch(line)[1]) + "</li>\n")
		case strings.HasPrefix(t, ">"):
			flushPara()
			closeList()
			b.WriteString("<blockquote><p>" + inlineHTML(strings.TrimSpace(strings.TrimPrefix(t, ">"))) + "</p></blockquote>\n")
		case mdImage.MatchString(t) && mdImage.FindString(t) == t:
			flushPara()
			closeList()
			m := mdImage.FindStringSubmatch(t)
			b.WriteString(`<figure><img src="` + html.EscapeString(m[2]) + `" alt="` + html.EscapeString(m[1]) + `"></figure>` + "\n")
		default:
			closeList()
			para = append(para, t)
		}
	}
	flushPara()
	closeList()
	return strings.TrimRight(b.String(), "\n")
}

// inlineHTML converts the inline Markdown of one block; code spans are
// kept apart so nothing inside them is converted.
func inlineHTML(s string) string {
	parts := strings.Split(s, "`")
	var b strings.Builder
	for i, p := range parts {
		if i%2 == 1 && i < len(parts)-1 {
			b.WriteString("<code>" + html.EscapeString(p) + "</code>")
			continue
		}
		if i%2 == 1 { // an unclosed backtick
			b.WriteString(html.EscapeString("`"))
		}
		b.WriteString(inlineSpan(p))
	}
	return b.String()
}

func inlineSpan(s string) string {
	s = html.EscapeString(s)
	s = mdImage.ReplaceAllString(s, `<img src="$2" alt="$1">`)
	s = mdLink.ReplaceAllString(s, `<a href="$2">$1</a>`)
	s = mdBold.ReplaceAllStringFunc(s, func(m string) string {
		x := mdBold.FindStringSubmatch(m)
		return "<strong>" + x[1] + x[2] + "</strong>"
	})
	s = mdItalic.ReplaceAllStringFunc(s, func(m string) string {
		x := mdItalic.FindStringSubmatch(m)
		if x[2] != "" {
			return x[1] + "<em>" + x[2] + "</em>"
		}
		return x[3] + "<em>" + x[4] + "</em>"
	})
	return s
}
