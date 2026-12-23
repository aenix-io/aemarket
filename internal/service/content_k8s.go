package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"

	content "github.com/aenix-io/aemarket/internal/content"
	k8s "github.com/aenix-io/aemarket/internal/content/k8sblog"
	"github.com/aenix-io/aemarket/internal/store"
	pub "github.com/aenix-io/aemarket/pkg/content"
	blog "github.com/aenix-io/aemarket/pkg/content/k8sblog"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// K8sDeps set up the Kubernetes blog destination (docs/design/content.md,
// "Kubernetes blog"). The token and the fork come from the connected
// account, whose credentials live in the Secret aemarket-content; the
// commit's author, the CLA email and the products come from the settings.
type K8sDeps struct {
	// CacheDir holds the shallow bare copy of the fork (<data>/k8s-fork).
	CacheDir string
	// GitHubAPI is https://api.github.com by default; GitURL turns
	// "owner/name" into the clone URL (https://github.com/owner/name.git).
	GitHubAPI string
	GitURL    func(fork string) string
	// NoSync leaves the fork's base branch as it is (tests).
	NoSync bool
	// HTTP is the client of the GitHub API.
	HTTP *http.Client
}

// The steps a Kubernetes blog variant keeps in its result: the article's
// hold after the step, the post's future URL and the schedule PR.
const (
	k8sStepHold      = "hold"
	k8sStepCanonical = "canonical_url"
	k8sStepPR        = "pr"
	k8sStepBranch    = "branch"
	k8sCheckEvery    = time.Hour
)

// k8sPublisher is the k8s_blog connector of the registry: it connects the
// account with a GitHub token (through the Git sites' check of the fork),
// and publishes by mapping the variant onto the k8sblog connector.
type k8sPublisher struct {
	s       *Service
	connect content.TokenConnector
}

// NewK8sBlog is the k8s_blog connector for the registry.
func NewK8sBlog(s *Service) content.Publisher {
	return &k8sPublisher{s: s, connect: content.NewGitSite(content.GitSiteConfig{
		Dest: pub.DestK8sBlog, Upstream: "kubernetes/website", Fork: true, API: s.Publish.K8s.GitHubAPI, HTTP: s.Publish.K8s.HTTP})}
}

func (k *k8sPublisher) Destination() pub.Destination { return pub.DestK8sBlog }

// Connect checks the token and that it may push to the fork.
func (k *k8sPublisher) Connect(ctx context.Context, values map[string]string) (content.Credentials, content.Identity, error) {
	return k.connect.Connect(ctx, values)
}

// Publish pushes the branch and opens the PR of the approved variant.
func (k *k8sPublisher) Publish(ctx context.Context, r content.Request) (content.Published, error) {
	s := k.s
	kv, media, err := s.k8sVariant(r.Variant, true)
	if err != nil {
		return content.Published{}, content.Permanent("%v", err)
	}
	conn, err := s.k8sConnector(r.Credentials, kv.Input.Blog)
	if err != nil {
		return content.Published{}, content.Permanent("%v", err)
	}
	out, perr := conn.Publish(ctx, kv, media)
	if perr != nil {
		return content.Published{}, k8sFailure(perr)
	}
	if b, err := json.Marshal(out.Hold); err == nil {
		_ = r.Save(k8sStepHold, string(b))
	}
	if out.CanonicalURL != "" {
		_ = r.Save(k8sStepCanonical, out.CanonicalURL)
	}
	if out.Branch != "" {
		_ = r.Save(k8sStepBranch, out.Branch)
	}
	if out.PRURL != "" {
		_ = r.Save(k8sStepPR, out.PRURL)
	}
	if r.Variant.ArticleID != "" && s.Publish.Articles.SetHold != nil {
		if err := s.Publish.Articles.SetHold(ContentActor, r.Variant.ArticleID, out.Hold); err != nil {
			slog.Warn("content: the article's Kubernetes hold", "article", r.Variant.ArticleID, "err", err)
		}
	}
	if out.Status == k8s.StatusHandedOff {
		return content.Published{HandedOff: true, Handoff: out.OpenURL, URL: out.PRURL}, nil
	}
	return content.Published{RemoteID: strconv.Itoa(out.PRNumber), URL: out.PRURL}, nil
}

// k8sFailure turns the connector's error into the loop's: a refused
// token expires the account, a check or a refusal is permanent, anything
// else is retried.
func k8sFailure(err error) error {
	var ae *k8s.APIError
	if errors.As(err, &ae) && ae.Status == http.StatusUnauthorized {
		return &content.Failure{Expired: true, Status: ae.Status, Message: err.Error()}
	}
	if k8s.Permanent(err) {
		return &content.Failure{Message: err.Error()}
	}
	return &content.Failure{Temporary: true, Message: err.Error()}
}

// k8sConnector builds the k8sblog Publisher of the account's token.
func (s *Service) k8sConnector(cred content.Credentials, b blog.Blog) (*k8s.Publisher, error) {
	d := s.Publish.K8s
	if d.CacheDir == "" {
		return nil, errors.New("the Kubernetes blog is not set up on this server: it needs a cache folder for the fork")
	}
	tok := cred.AccessToken
	if tok == "" {
		return nil, errors.New("the Kubernetes blog account has no GitHub token; connect it again in Content → Channels")
	}
	fork := k8sFork(s.Settings().K8sBlog.Fork, cred.Values["login"], b)
	if fork == "" {
		return nil, errors.New("the fork of the Kubernetes blog is unknown: set it in the settings or connect the account again")
	}
	gitURL := "https://github.com/" + fork + ".git"
	if d.GitURL != nil {
		gitURL = d.GitURL(fork)
	}
	cfg := k8s.Config{CacheDir: filepath.Join(d.CacheDir, strings.ReplaceAll(fork, "/", "_")), ForkURL: gitURL}
	if strings.HasPrefix(gitURL, "https://") || strings.HasPrefix(gitURL, "http://") {
		// The token is GitHub's basic auth; a local fork takes none.
		cfg.Auth = &githttp.BasicAuth{Username: "x-access-token", Password: tok}
	}
	repo, err := k8s.NewRepo(cfg)
	if err != nil {
		return nil, err
	}
	return &k8s.Publisher{Repo: repo, GitHub: &k8s.GitHub{BaseURL: d.GitHubAPI, Token: tok, HTTP: d.HTTP}, Fork: fork, SyncFork: !d.NoSync, Now: s.Now}, nil
}

// k8sFork is the owner's fork: the setting, or the login's copy of the
// blog's repository.
func k8sFork(setting, login string, b blog.Blog) string {
	if f := strings.TrimSpace(setting); f != "" && b != blog.BlogContributor {
		return f
	}
	if login == "" {
		return ""
	}
	_, name, _ := strings.Cut(b.Repository(), "/")
	return login + "/" + name
}

// k8sMedia reads the variant's images from the blob store by their name
// in the article.
type k8sMedia struct {
	s     *Service
	names map[string]string
}

// Open returns the image's bytes.
func (m k8sMedia) Open(_ context.Context, name string) ([]byte, error) {
	sha, ok := m.names[name]
	if !ok {
		sha, ok = m.names[path.Base(name)]
	}
	if !ok || m.s.Files == nil {
		return nil, fmt.Errorf("the post has no image %q; attach it to the post", name)
	}
	f, err := m.s.Files.Open(sha)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, 64<<20))
}

// k8sVariant maps a k8s_blog variant onto the connector's: the post is
// the variant's text (the article's English text when the variant has
// none), its images are the variant's media, the publications are the
// article's posts that are out, and the commit message and PR text are
// what the owner wrote in the variant's fields. approved passes the
// owner's approval on, after this service's own check of it.
func (s *Service) k8sVariant(v pub.Variant, approved bool) (k8s.Variant, k8sMedia, error) {
	st := s.Settings().K8sBlog
	p := s.store.Publishing()
	body := strings.TrimSpace(v.Text())
	lang := v.Lang
	if body == "" && v.ArticleID != "" && s.Publish.Articles.Text != nil {
		if t, _, ok := s.Publish.Articles.Text(v.ArticleID, "en"); ok {
			body, lang = t, "en"
		}
	}
	if lang == "" {
		lang = "en"
	}
	in := blog.Input{
		Blog: blog.Blog(v.Field("blog")), Title: strings.TrimSpace(v.Title), Slug: v.Field("slug"), Lang: lang, Body: body,
		Year: s.Now().In(blog.Pacific).Year(), CanonicalURL: v.Field("canonical_url"), Summary: v.Field("summary"),
		Products: st.Products, PitchURL: v.Field("pitch_url"), DraftURL: v.Field("draft_url"),
	}
	if in.Title == "" {
		in.Title = v.Field("title")
	}
	if !in.Blog.Valid() {
		in.Blog = blog.BlogMain
	}
	for _, a := range st.Authors {
		in.Authors = append(in.Authors, blog.Author{Name: a.Name, GitHub: a.GitHub, Affiliation: a.Affiliation})
	}
	m := k8sMedia{s: s, names: map[string]string{}}
	for _, part := range v.Parts {
		for _, md := range part.Media {
			if md.Name == "" {
				continue
			}
			m.names[md.Name] = md.SHA
			if _, dup := m.names[path.Base(md.Name)]; !dup {
				m.names[path.Base(md.Name)] = md.SHA
			}
			in.Images = append(in.Images, blog.Image{Name: md.Name, Alt: md.Alt, ContentType: md.Type, Size: md.Size, Width: md.Width, Height: md.Height,
				Diagram: strings.EqualFold(path.Ext(md.Name), ".svg")})
		}
	}
	if v.ArticleID != "" {
		for _, o := range p.Variants {
			if o.ArticleID == v.ArticleID && o.ID != v.ID && o.Destination != pub.DestK8sBlog && o.Status == pub.StatusPublished && o.Result.URL != "" {
				in.Publications = append(in.Publications, blog.Publication{Destination: string(o.Destination), URL: o.Result.URL, Text: o.Text()})
			}
		}
	}
	kv := k8s.Variant{
		ID: v.ID, ArticleID: v.ArticleID, Kind: v.Field("kind"), Input: in,
		Submission: blog.Submission{
			CommitMessage: v.Field("commit_message"), PRTitle: v.Field("pr_title"), PRBody: v.Field("pr_body"),
			Author: blog.Identity{Name: st.GitName, Email: st.GitEmail}, CLAEmail: st.CLAEmail,
		},
	}
	if kv.Kind == "" {
		kv.Kind = k8s.KindSubmit
	}
	if kv.Kind == k8s.KindSchedule {
		date, err := k8sDate(v.Field("date"))
		if err != nil {
			return kv, m, err
		}
		kv.Date = date
		if o := v.Field("original_date"); o != "" {
			if kv.OriginalDate, err = k8sDate(o); err != nil {
				return kv, m, err
			}
		}
		kv.SubmitPR = s.k8sSubmitPR(p, v)
	}
	if approved {
		if !v.Approved() {
			return kv, m, errors.New("the Kubernetes blog post is not approved in its current text")
		}
		at, _ := time.Parse(time.RFC3339, v.ApprovedAt)
		kv.Status, kv.ApprovedBy, kv.ApprovedAt = "approved", v.ApprovedBy, at
		kv.ApprovedHash = kv.Hash()
	}
	return kv, m, nil
}

// k8sDate reads a schedule date: YYYY-MM-DD HH:MM in Pacific time (the
// blog's own zone), or RFC 3339.
func k8sDate(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	for _, layout := range []string{"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, blog.Pacific); err == nil {
			return t, nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("the schedule needs a date as YYYY-MM-DD HH:MM (Pacific time), not %q", s)
}

// k8sSubmitPR is the submission PR of the article, for the schedule PR's
// description.
func (s *Service) k8sSubmitPR(p store.PublishData, v pub.Variant) string {
	for _, o := range p.Variants {
		if o.Destination == pub.DestK8sBlog && o.ID != v.ID && o.ArticleID == v.ArticleID && o.ArticleID != "" &&
			(o.Field("kind") == "" || o.Field("kind") == k8s.KindSubmit) && o.Result.URL != "" {
			return o.Result.URL
		}
	}
	return ""
}

// runChecks are a variant's checks: the destination's own, and for a
// Kubernetes blog submission the blog's rules, so that a post the
// connector would refuse cannot be approved.
func (s *Service) runChecks(p store.PublishData, v pub.Variant) []pub.Check {
	cs := pub.Run(v, s.checkEnv(p, v))
	if v.Destination != pub.DestK8sBlog || (v.Field("kind") != "" && v.Field("kind") != k8s.KindSubmit) {
		return cs
	}
	pv, err := s.k8sPanel(context.Background(), v)
	if err != nil {
		return append(cs, pub.Check{Level: pub.LevelError, Code: "k8s_input", Message: err.Error()})
	}
	for _, list := range [][]blog.Finding{pv.Findings, pv.CommitFindings, pv.PRFindings} {
		for _, f := range list {
			lvl := pub.LevelWarning
			if f.Level == blog.LevelError {
				lvl = pub.LevelError
			} else if f.Level != blog.LevelWarning {
				continue
			}
			cs = append(cs, pub.Check{Level: lvl, Code: "k8s_" + f.Code, Message: f.Message})
		}
	}
	return cs
}

// K8sPreviewView is what the composer's Kubernetes blog panel shows.
type K8sPreviewView struct {
	Preview blog.Preview `json:"preview"`
	Hold    blog.Hold    `json:"hold"`
}

// K8sPreview builds the panel of a k8s_blog variant: the bundle with its
// images measured, every check, the commit message and the PR text.
func (s *Service) K8sPreview(ctx context.Context, id string) (K8sPreviewView, error) {
	v, ok := findVariant(s.store.Publishing().Variants, id)
	if !ok {
		return K8sPreviewView{}, errf(http.StatusNotFound, "notFound", "no post %s", id)
	}
	if v.Destination != pub.DestK8sBlog {
		return K8sPreviewView{}, errf(http.StatusUnprocessableEntity, "notK8sBlog", "the post %s is not for the Kubernetes blog", id)
	}
	pv, err := s.k8sPanel(ctx, v)
	if err != nil {
		return K8sPreviewView{}, errf(http.StatusUnprocessableEntity, "badField", "%v", err)
	}
	return K8sPreviewView{Preview: pv, Hold: s.articleHold(s.store.Publishing(), v.ArticleID)}, nil
}

// k8sPanel builds the panel's preview with the images measured.
func (s *Service) k8sPanel(ctx context.Context, v pub.Variant) (blog.Preview, error) {
	kv, m, err := s.k8sVariant(v, false)
	if err != nil {
		return blog.Preview{}, err
	}
	in := kv.Input
	in.Images = append([]blog.Image(nil), in.Images...)
	for i, img := range in.Images {
		if b, err := m.Open(ctx, img.Name); err == nil {
			in.Images[i] = blog.MeasureImage(img, b)
		}
	}
	pv := blog.NewPreview(in, kv.Submission)
	// The panel iterates the lists: none is null.
	for _, l := range []*[]blog.Finding{&pv.Findings, &pv.PRFindings, &pv.CommitFindings} {
		if *l == nil {
			*l = []blog.Finding{}
		}
	}
	if pv.Tree == nil {
		pv.Tree = []string{}
	}
	if pv.Checklist == nil {
		pv.Checklist = []blog.ChecklistItem{}
	}
	return pv, nil
}

// articleHold is the article's hold_until_k8s: the articles' own record
// when there is one, else the last one a Kubernetes blog variant of the
// article left.
func (s *Service) articleHold(p store.PublishData, articleID string) blog.Hold {
	if articleID == "" {
		return blog.Hold{}
	}
	if s.Publish.Articles.Hold != nil {
		if h, ok := s.Publish.Articles.Hold(articleID); ok {
			return h
		}
	}
	// A post that is out lifts the hold, whichever variant saw it; else
	// the hold of the article's last step stands.
	var h blog.Hold
	last := ""
	for _, v := range p.Variants {
		raw := v.Result.Steps[k8sStepHold]
		if v.Destination != pub.DestK8sBlog || v.ArticleID != articleID || raw == "" {
			continue
		}
		var x blog.Hold
		if json.Unmarshal([]byte(raw), &x) != nil {
			continue
		}
		if x.PublishedURL != "" {
			return x
		}
		if stamp := v.Result.LastAttemptAt; stamp >= last {
			h, last = x, stamp
		}
	}
	return h
}

// k8sHoldFor applies the hold rule to one variant of the article.
func (s *Service) k8sHoldFor(p store.PublishData, v pub.Variant) blog.HoldDecision {
	if v.ArticleID == "" || v.Destination == pub.DestK8sBlog {
		return blog.HoldDecision{VariantID: v.ID}
	}
	h := s.articleHold(p, v.ArticleID)
	if !h.Pending && h.PublishedURL == "" {
		return blog.HoldDecision{VariantID: v.ID}
	}
	article := ""
	if s.Publish.Articles.Text != nil {
		article, _, _ = s.Publish.Articles.Text(v.ArticleID, "en")
	}
	if article == "" {
		for _, o := range p.Variants {
			if o.ArticleID == v.ArticleID && o.Destination == pub.DestK8sBlog {
				article = o.Text()
				break
			}
		}
	}
	ds := blog.HoldUntilK8s(h, article, []blog.HoldVariant{{ID: v.ID, Destination: string(v.Destination), Text: v.Text()}})
	return ds[0]
}

// tickK8sHolds lifts the hold of an article once its Kubernetes post is
// out: the schedule PR's date has passed and the fork's base branch,
// brought up to upstream, carries the post with that date. It looks at
// each article at most once an hour.
func (s *Service) tickK8sHolds(ctx context.Context) error {
	p := s.store.Publishing()
	now := s.Now()
	var errs []error
	for _, v := range p.Variants {
		if v.Destination != pub.DestK8sBlog || v.Field("kind") != k8s.KindSchedule || v.Status != pub.StatusPublished || v.ArticleID == "" {
			continue
		}
		canonical := v.Result.Steps[k8sStepCanonical]
		h := s.articleHold(p, v.ArticleID)
		if canonical == "" || !h.Active() {
			continue
		}
		date, err := k8sDate(v.Field("date"))
		if err != nil || now.Before(date) {
			continue
		}
		if t, ok := s.publishSt.holdChecked[v.ID]; ok && now.Sub(t) < k8sCheckEvery {
			continue
		}
		a, _ := findAccount(p.Accounts, v.AccountID)
		cred, err := s.credentials(ctx, a)
		if err != nil {
			continue
		}
		out, err := s.k8sMerged(ctx, cred, v, date)
		if s.publishSt.holdChecked == nil {
			s.publishSt.holdChecked = map[string]time.Time{}
		}
		s.publishSt.holdChecked[v.ID] = now
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !out {
			continue
		}
		h.PublishedURL = canonical
		if b, err := json.Marshal(h); err == nil {
			v.Result.Steps = maps.Clone(v.Result.Steps)
			v.Result.Steps[k8sStepHold] = string(b)
		}
		if s.Publish.Articles.SetHold != nil {
			if err := s.Publish.Articles.SetHold(ContentActor, v.ArticleID, h); err != nil {
				errs = append(errs, err)
			}
		}
		notes := []model.Notification{s.notifyContent(v.CreatedBy, "The Kubernetes blog published the post",
			"The article's other posts may go out now, with "+canonical+" as their canonical link.", v.ID, "")}
		if err := s.store.Apply(ContentActor, "content: the Kubernetes blog published the post of "+v.ArticleID,
			store.Change{Publish: store.PublishChange{Variants: []pub.Variant{v}}, CRM: store.CRMChange{Notifications: notes}}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// k8sMerged reports the schedule PR merged: the post on the base branch
// carries the agreed date and is no longer a draft.
func (s *Service) k8sMerged(ctx context.Context, cred content.Credentials, v pub.Variant, date time.Time) (bool, error) {
	kv, _, err := s.k8sVariant(v, false)
	if err != nil {
		return false, err
	}
	conn, err := s.k8sConnector(cred, kv.Input.Blog)
	if err != nil {
		return false, err
	}
	if conn.SyncFork {
		if err := conn.GitHub.SyncFork(ctx, conn.Fork, "main"); err != nil {
			return false, err
		}
	}
	b := blog.Build(kv.Input)
	files, err := conn.Repo.ReadBase(ctx, b.IndexPath)
	if err != nil {
		if errors.Is(err, k8s.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	index := string(files[b.IndexPath])
	got, ok := blog.PostDate(index)
	if !ok || !got.Equal(date) {
		return false, nil
	}
	fm, _, _ := blog.SplitIndex(index)
	return !strings.Contains(fm, "draft: true"), nil
}

// setK8sPublished records the owner's own mark of a Kubernetes post as
// out: its kubernetes.io URL lifts the article's hold.
func (s *Service) setK8sPublished(v *pub.Variant, url string) {
	if v.Destination != pub.DestK8sBlog || v.ArticleID == "" {
		return
	}
	h := s.articleHold(s.store.Publishing(), v.ArticleID)
	h.Pending, h.PublishedURL = true, url
	if b, err := json.Marshal(h); err == nil {
		if v.Result.Steps == nil {
			v.Result.Steps = map[string]string{}
		}
		v.Result.Steps[k8sStepHold] = string(b)
	}
	if s.Publish.Articles.SetHold != nil {
		if err := s.Publish.Articles.SetHold(ContentActor, v.ArticleID, h); err != nil {
			slog.Warn("content: the article's Kubernetes hold", "article", v.ArticleID, "err", err)
		}
	}
}
