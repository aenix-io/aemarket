package content

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-git/go-billy/v5/memfs"
	"github.com/go-git/go-billy/v5/util"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
	"github.com/go-git/go-git/v5/storage/memory"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// GitSite publishes a blog post to a Hugo site kept in Git on GitHub: it
// writes the page bundle (index.md with the site's front matter and the
// images next to it) on a branch blog/<slug> and opens a pull request.
//
//   - aenix.io (aenix-io/aenix.io, our own repository): the branch goes to
//     the repository itself, and Follow merges the pull request once its
//     checks are green.
//   - cozystack.io (cozystack/website, an upstream repository): the branch
//     goes to the owner's fork, the pull request is opened only on
//     publish, which comes after the owner approved the variant with its
//     PR title and text, and the service never merges it.
//
// Design: docs/design/content.md, "Git sites".
type GitSite struct {
	cfg GitSiteConfig
	c   Client
}

// GitSiteConfig is one site.
type GitSiteConfig struct {
	Dest model.Destination
	// Upstream is the site's repository, owner/name.
	Upstream string
	// Fork: push to the account's fork <login>/<name of Upstream>, and
	// never merge.
	Fork bool
	// Base is the branch the pull request targets (main).
	Base string
	// Merge: merge the pull request after its checks are green.
	Merge bool
	// SiteURL is the site's origin, for the post's URL.
	SiteURL string
	// Bundle is where a post lives: the directory of its bundle and the
	// Markdown file's path. images reports a post with image files.
	Bundle func(date time.Time, slug string, images bool) (dir, file string)
	// Permalink is the post's path on the site.
	Permalink func(date time.Time, slug string) string
	// FrontMatter writes the front matter of a post.
	FrontMatter func(p GitPost) string
	// API is the GitHub API (https://api.github.com); Web the site
	// (https://github.com); GitURL the clone URL of a repository (default
	// Web/<owner>/<name>.git).
	API    string
	Web    string
	GitURL func(repo string) string
	HTTP   *http.Client
	Now    func() time.Time
}

// GitPost is what the front matter is written from.
type GitPost struct {
	Title       string
	Slug        string
	Date        time.Time
	Author      string
	Description string
	// Type is aenix.io's content type (article, tutorial, news…).
	Type string
	// Images are the bundle's image files, by their path in the bundle.
	Images []string
}

// yq quotes a YAML string the way the sites write front matter.
func yq(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// AenixBlogConfig is aenix.io: content/blog/YYYY/MM/<slug>/index.md,
// permalink /blog/:year/:month/:contentbasename/ (the site's hugo.yaml and
// CLAUDE.md). The German locale is switched off, so a post is English only.
func AenixBlogConfig() GitSiteConfig {
	return GitSiteConfig{
		Dest: model.DestAenixBlog, Upstream: "aenix-io/aenix.io", Base: "main", Merge: true, SiteURL: "https://aenix.io",
		Bundle: func(d time.Time, slug string, _ bool) (string, string) {
			dir := "content/blog/" + d.Format("2006/01") + "/" + slug
			return dir, dir + "/index.md"
		},
		Permalink: func(d time.Time, slug string) string { return "/blog/" + d.Format("2006/01") + "/" + slug + "/" },
		FrontMatter: func(p GitPost) string {
			typ := p.Type
			if typ == "" {
				typ = "article"
			}
			var b strings.Builder
			b.WriteString("---\n")
			b.WriteString("title: " + yq(p.Title) + "\n")
			if p.Description != "" {
				b.WriteString("description: " + yq(p.Description) + "\n")
			}
			b.WriteString("date: " + p.Date.Format("2006-01-02") + "\n")
			b.WriteString("author: " + yq(p.Author) + "\n")
			b.WriteString("type: " + yq(typ) + "\n")
			b.WriteString("language: \"en\"\n")
			b.WriteString("---\n")
			return b.String()
		},
	}
}

// CozystackBlogConfig is cozystack.io: a page bundle
// content/en/blog/YYYY-MM-DD-slug/index.md with images, else
// content/en/blog/YYYY-MM-DD-slug.md; permalink :section/:year/:month/:slug/.
func CozystackBlogConfig() GitSiteConfig {
	return GitSiteConfig{
		Dest: model.DestCozystackBlog, Upstream: "cozystack/website", Fork: true, Base: "main", SiteURL: "https://cozystack.io",
		Bundle: func(d time.Time, slug string, images bool) (string, string) {
			name := "content/en/blog/" + d.Format("2006-01-02") + "-" + slug
			if images {
				return name, name + "/index.md"
			}
			return "content/en/blog", name + ".md"
		},
		Permalink: func(d time.Time, slug string) string { return "/blog/" + d.Format("2006/01") + "/" + slug + "/" },
		FrontMatter: func(p GitPost) string {
			var b strings.Builder
			b.WriteString("---\n")
			b.WriteString("title: " + yq(p.Title) + "\n")
			b.WriteString("slug: " + p.Slug + "\n")
			b.WriteString("date: " + p.Date.Format("2006-01-02") + "\n")
			b.WriteString("author: " + yq(p.Author) + "\n")
			if p.Description != "" {
				b.WriteString("description: " + yq(p.Description) + "\n")
			}
			for _, img := range p.Images {
				switch strings.ToLower(path.Ext(img)) {
				case ".png", ".jpg", ".jpeg", ".gif", ".webp":
					// The first raster image is the social card.
					b.WriteString("images:\n  - " + yq(img) + "\n")
				default:
					continue
				}
				break
			}
			b.WriteString("---\n")
			return b.String()
		},
	}
}

// NewGitSite is the connector of one site.
func NewGitSite(cfg GitSiteConfig) *GitSite {
	if cfg.API == "" {
		cfg.API = "https://api.github.com"
	}
	if cfg.Web == "" {
		cfg.Web = "https://github.com"
	}
	cfg.API, cfg.Web = strings.TrimRight(cfg.API, "/"), strings.TrimRight(cfg.Web, "/")
	if cfg.GitURL == nil {
		web := cfg.Web
		cfg.GitURL = func(repo string) string { return web + "/" + repo + ".git" }
	}
	if cfg.Base == "" {
		cfg.Base = "main"
	}
	return &GitSite{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is the site's destination.
func (g *GitSite) Destination() model.Destination { return g.cfg.Dest }

func (g *GitSite) header(tok string) http.Header {
	return http.Header{"Authorization": {"Bearer " + tok}, "Accept": {"application/vnd.github+json"}, "X-GitHub-Api-Version": {"2022-11-28"}}
}

func (g *GitSite) api(ctx context.Context, tok, method, p string, body, out any) (Response, error) {
	return g.c.Do(ctx, Call{Service: "github", Method: method, URL: g.cfg.API + p, Header: g.header(tok), JSON: body, Secrets: []string{tok}}, out)
}

// target is the repository the branch goes to: the upstream, or the
// account's fork of it.
func (g *GitSite) target(login string) string {
	if !g.cfg.Fork {
		return g.cfg.Upstream
	}
	return login + "/" + g.cfg.Upstream[strings.Index(g.cfg.Upstream, "/")+1:]
}

// Connect checks the token: who it is and that it may push to the
// repository the branches go to.
func (g *GitSite) Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error) {
	tok := strings.TrimSpace(values["token"])
	if tok == "" {
		return Credentials{}, Identity{}, Permanent("github: give a token with access to %s", g.cfg.Upstream)
	}
	var me struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	if _, err := g.api(ctx, tok, http.MethodGet, "/user", nil, &me); err != nil {
		return Credentials{}, Identity{}, err
	}
	target := g.target(me.Login)
	var repo struct {
		FullName    string `json:"full_name"`
		Permissions struct {
			Push bool `json:"push"`
		} `json:"permissions"`
	}
	if _, err := g.api(ctx, tok, http.MethodGet, "/repos/"+target, nil, &repo); err != nil {
		if f, ok := AsFailure(err); ok && f.Status == http.StatusNotFound {
			if g.cfg.Fork {
				return Credentials{}, Identity{}, Permanent("github: %s has no fork %s of %s; fork it first", me.Login, target, g.cfg.Upstream)
			}
			return Credentials{}, Identity{}, Permanent("github: the token cannot see %s", target)
		}
		return Credentials{}, Identity{}, err
	}
	if !repo.Permissions.Push {
		return Credentials{}, Identity{}, Permanent("github: the token of %s may not push to %s", me.Login, target)
	}
	name := me.Name
	if name == "" {
		name = me.Login
	}
	email := fmt.Sprintf("%d+%s@users.noreply.github.com", me.ID, me.Login)
	return Credentials{AccessToken: tok, Values: map[string]string{"login": me.Login, "name": name, "email": email}},
		Identity{RemoteID: me.Login, Name: name, Handle: "@" + me.Login, URL: g.cfg.Web + "/" + target}, nil
}

// post reads what the bundle is made of from the variant.
func (g *GitSite) post(r *Request) (GitPost, string, error) {
	v := r.Variant
	title := v.Field("title")
	if title == "" {
		title = v.Title
	}
	if title == "" {
		return GitPost{}, "", Permanent("%s: the post needs a title", g.cfg.Dest)
	}
	slug := v.Field("slug")
	if slug == "" {
		slug = Slugify(title)
	}
	slug = Slugify(slug)
	if slug == "" {
		return GitPost{}, "", Permanent("%s: the post needs a slug of Latin letters or digits", g.cfg.Dest)
	}
	var date time.Time
	if s := v.Field("date"); s != "" {
		d, err := time.Parse("2006-01-02", s)
		if err != nil {
			return GitPost{}, "", Permanent("%s: the date %q is not YYYY-MM-DD", g.cfg.Dest, s)
		}
		date = d
	} else if s, ok := r.Done("date"); ok {
		date, _ = time.Parse("2006-01-02", s)
	}
	if date.IsZero() {
		date = g.c.now().UTC()
		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
	}
	author := v.Field("author")
	if author == "" {
		author = "Timur Tukaev"
	}
	p := GitPost{Title: title, Slug: slug, Date: date, Author: author, Description: v.Field("description"), Type: v.Field("type")}
	body := strings.TrimLeft(v.Text(), "\n")
	// The title lives in the front matter; a leading H1 would repeat it.
	if strings.HasPrefix(body, "# ") {
		if i := strings.Index(body, "\n"); i >= 0 {
			body = strings.TrimLeft(body[i+1:], "\n")
		} else {
			body = ""
		}
	}
	for _, part := range v.Parts {
		for _, md := range part.Media {
			if n := cleanBundlePath(md.Name); n != "" {
				p.Images = append(p.Images, n)
			}
		}
	}
	return p, body, nil
}

// cleanBundlePath is a media name as a path inside the bundle; "" for one
// that would leave it.
func cleanBundlePath(n string) string {
	n = path.Clean(strings.TrimPrefix(strings.TrimSpace(n), "./"))
	if n == "." || n == "" || strings.HasPrefix(n, "/") || strings.HasPrefix(n, "..") {
		return ""
	}
	return n
}

func (g *GitSite) auth(rawURL, tok string) transport.AuthMethod {
	if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
		return &githttp.BasicAuth{Username: "x-access-token", Password: tok}
	}
	return nil
}

// push writes the bundle on blog/<slug> over the base branch of the target
// repository and force-pushes it; it returns the commit.
func (g *GitSite) push(ctx context.Context, r *Request, p GitPost, body string) (string, error) {
	tok := r.Credentials.AccessToken
	login := r.Credentials.Value("login")
	target := g.target(login)
	if g.cfg.Fork {
		// The fork's base must be the upstream's, or the pull request
		// would carry other commits.
		if _, err := g.api(ctx, tok, http.MethodPost, "/repos/"+target+"/merge-upstream", map[string]string{"branch": g.cfg.Base}, nil); err != nil {
			if f, ok := AsFailure(err); ok && f.Status == http.StatusConflict {
				return "", Permanent("github: %s/%s has commits that %s does not have; bring the fork in line with it", target, g.cfg.Base, g.cfg.Upstream)
			}
			return "", err
		}
	}
	remote := g.cfg.GitURL(target)
	auth := g.auth(remote, tok)
	fs := memfs.New()
	repo, err := git.CloneContext(ctx, memory.NewStorage(), fs, &git.CloneOptions{URL: remote, Auth: auth,
		ReferenceName: plumbing.NewBranchReferenceName(g.cfg.Base), SingleBranch: true, Depth: 1})
	if err != nil {
		return "", g.gitFailure("clone "+target, err, tok)
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	branch := "blog/" + p.Slug
	if err := wt.Checkout(&git.CheckoutOptions{Branch: plumbing.NewBranchReferenceName(branch), Create: true}); err != nil {
		return "", err
	}
	dir, file := g.cfg.Bundle(p.Date, p.Slug, len(p.Images) > 0)
	doc := g.cfg.FrontMatter(p) + "\n" + strings.TrimRight(body, "\n") + "\n"
	if err := util.WriteFile(fs, file, []byte(doc), 0o644); err != nil {
		return "", err
	}
	if _, err := wt.Add(file); err != nil {
		return "", err
	}
	written := map[string]bool{}
	for _, part := range r.Variant.Parts {
		for _, md := range part.Media {
			n := cleanBundlePath(md.Name)
			if n == "" || written[n] {
				continue
			}
			written[n] = true
			data, err := ReadAll(r.Media, md.SHA, 50<<20)
			if err != nil {
				return "", err
			}
			fp := dir + "/" + n
			if err := util.WriteFile(fs, fp, data, 0o644); err != nil {
				return "", err
			}
			if _, err := wt.Add(fp); err != nil {
				return "", err
			}
		}
	}
	name, email := r.Credentials.Value("name"), r.Credentials.Value("email")
	if name == "" {
		name = login
	}
	if email == "" {
		email = login + "@users.noreply.github.com"
	}
	sig := &object.Signature{Name: name, Email: email, When: g.c.now()}
	msg := fmt.Sprintf("feat(blog): %s\n\nSigned-off-by: %s <%s>\n", p.Title, name, email)
	hash, err := wt.Commit(msg, &git.CommitOptions{Author: sig, Committer: sig})
	if err != nil {
		return "", err
	}
	ref := "refs/heads/" + branch
	err = repo.PushContext(ctx, &git.PushOptions{RemoteName: "origin", Auth: auth, Force: true,
		RefSpecs: []config.RefSpec{config.RefSpec("+" + ref + ":" + ref)}})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", g.gitFailure("push to "+target, err, tok)
	}
	return hash.String(), nil
}

// gitFailure classifies a Git error: an authentication refusal needs a new
// token, anything else is tried again.
func (g *GitSite) gitFailure(what string, err error, tok string) *Failure {
	msg := "github: " + what + ": " + strings.ReplaceAll(err.Error(), tok, "REDACTED")
	if errors.Is(err, transport.ErrAuthenticationRequired) || errors.Is(err, transport.ErrAuthorizationFailed) {
		return &Failure{Expired: true, Message: msg}
	}
	if errors.Is(err, transport.ErrRepositoryNotFound) {
		return &Failure{Message: msg}
	}
	return &Failure{Temporary: true, Message: msg}
}

// branch pushes the bundle unless the branch already holds this exact
// variant.
func (g *GitSite) branch(ctx context.Context, r *Request) (GitPost, error) {
	if r.Credentials.AccessToken == "" {
		return GitPost{}, &Failure{Expired: true, Message: "github: the site has no token; connect it again"}
	}
	p, body, err := g.post(r)
	if err != nil {
		return p, err
	}
	if _, ok := r.Done("date"); !ok {
		if err := r.Save("date", p.Date.Format("2006-01-02")); err != nil {
			return p, err
		}
	}
	h := r.Variant.Hash()
	if v, ok := r.Done("branch"); ok && strings.HasPrefix(v, h+"|") {
		return p, nil
	}
	commit, err := g.push(ctx, r, p, body)
	if err != nil {
		return p, err
	}
	return p, r.Save("branch", h+"|"+commit)
}

func (g *GitSite) branchURL(r Request, slug string) string {
	return g.cfg.Web + "/" + g.target(r.Credentials.Value("login")) + "/tree/blog/" + slug
}

// Prepare pushes the branch, so the owner can look at it before approving.
func (g *GitSite) Prepare(ctx context.Context, r Request) (Published, error) {
	p, err := g.branch(ctx, &r)
	if err != nil {
		return Published{}, err
	}
	return Published{RemoteID: "blog/" + p.Slug, Handoff: g.branchURL(r, p.Slug)}, nil
}

type ghPull struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
	Merged  bool   `json:"merged"`
	Head    struct {
		SHA string `json:"sha"`
	} `json:"head"`
}

// Publish pushes the branch (if it does not hold this variant yet) and
// opens the pull request; the post is out when Follow sees it merged.
func (g *GitSite) Publish(ctx context.Context, r Request) (Published, error) {
	p, err := g.branch(ctx, &r)
	if err != nil {
		return Published{}, err
	}
	if v, ok := r.Done("pr"); ok {
		n, u, _ := strings.Cut(v, "|")
		return Published{RemoteID: n, HandedOff: true, Handoff: u}, nil
	}
	tok := r.Credentials.AccessToken
	login := r.Credentials.Value("login")
	head := "blog/" + p.Slug
	if g.cfg.Fork {
		head = login + ":" + head
	}
	title := r.Variant.Field("pr_title")
	if title == "" {
		title = "feat(blog): " + p.Title
	}
	body := r.Variant.Field("pr_body")
	if body == "" {
		body = "## Summary\n\nAdds the blog post \"" + p.Title + "\".\n"
	}
	var pr ghPull
	resp, err := g.api(ctx, tok, http.MethodPost, "/repos/"+g.cfg.Upstream+"/pulls",
		map[string]any{"title": title, "head": head, "base": g.cfg.Base, "body": body}, &pr)
	// GitHub names an existing pull request in errors[].message.
	if f, ok := AsFailure(err); ok && f.Status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(string(resp.Body)), "already exists") {
		owner := login
		if !g.cfg.Fork {
			owner = g.cfg.Upstream[:strings.Index(g.cfg.Upstream, "/")]
		}
		var open []ghPull
		q := url.Values{"head": {owner + ":blog/" + p.Slug}, "state": {"open"}}
		if _, lerr := g.api(ctx, tok, http.MethodGet, "/repos/"+g.cfg.Upstream+"/pulls?"+q.Encode(), nil, &open); lerr != nil {
			return Published{}, lerr
		}
		if len(open) == 0 {
			return Published{}, err
		}
		pr, err = open[0], nil
	}
	if err != nil {
		return Published{}, err
	}
	if err := r.Save("pr", strconv.Itoa(pr.Number)+"|"+pr.HTMLURL); err != nil {
		return Published{}, err
	}
	return Published{RemoteID: strconv.Itoa(pr.Number), HandedOff: true, Handoff: pr.HTMLURL}, nil
}

// Follow checks the pull request: merged is done (the post's URL);
// closed without a merge is a final refusal; on our own site a green pull
// request is merged here, a failed check is a refusal that names it.
func (g *GitSite) Follow(ctx context.Context, r Request) (Published, bool, error) {
	v, ok := r.Done("pr")
	if !ok {
		return Published{}, false, Permanent("%s: there is no pull request to follow", g.cfg.Dest)
	}
	n, prURL, _ := strings.Cut(v, "|")
	tok := r.Credentials.AccessToken
	if tok == "" {
		return Published{}, false, &Failure{Expired: true, Message: "github: the site has no token; connect it again"}
	}
	p, _, err := g.post(&r)
	if err != nil {
		return Published{}, false, err
	}
	out := Published{RemoteID: n, URL: g.cfg.SiteURL + g.cfg.Permalink(p.Date, p.Slug)}
	var pr ghPull
	if _, err := g.api(ctx, tok, http.MethodGet, "/repos/"+g.cfg.Upstream+"/pulls/"+n, nil, &pr); err != nil {
		return Published{}, false, err
	}
	switch {
	case pr.Merged:
		return out, true, nil
	case pr.State == "closed":
		return Published{}, false, Permanent("the pull request %s was closed without merging", prURL)
	case !g.cfg.Merge:
		return Published{RemoteID: n, HandedOff: true, Handoff: prURL}, false, nil
	}
	green, failed, err := g.checks(ctx, tok, pr.Head.SHA)
	if err != nil {
		return Published{}, false, err
	}
	if failed != "" {
		return Published{}, false, Permanent("the check %s of the pull request %s failed", failed, prURL)
	}
	if !green {
		return Published{RemoteID: n, HandedOff: true, Handoff: prURL}, false, nil
	}
	var m struct {
		Merged  bool   `json:"merged"`
		Message string `json:"message"`
	}
	if _, err := g.api(ctx, tok, http.MethodPut, "/repos/"+g.cfg.Upstream+"/pulls/"+n+"/merge",
		map[string]string{"merge_method": "squash", "sha": pr.Head.SHA}, &m); err != nil {
		return Published{}, false, err
	}
	if !m.Merged {
		return Published{}, false, Permanent("github did not merge %s: %s", prURL, m.Message)
	}
	return out, true, nil
}

// checks reads the check runs and the commit statuses of a commit: green
// when nothing is pending or failed; failed names the first failure.
func (g *GitSite) checks(ctx context.Context, tok, sha string) (green bool, failed string, err error) {
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
		} `json:"check_runs"`
	}
	if _, err := g.api(ctx, tok, http.MethodGet, "/repos/"+g.cfg.Upstream+"/commits/"+sha+"/check-runs", nil, &runs); err != nil {
		return false, "", err
	}
	var st struct {
		State    string `json:"state"`
		Statuses []struct {
			Context string `json:"context"`
			State   string `json:"state"`
		} `json:"statuses"`
	}
	if _, err := g.api(ctx, tok, http.MethodGet, "/repos/"+g.cfg.Upstream+"/commits/"+sha+"/status", nil, &st); err != nil {
		return false, "", err
	}
	green = true
	for _, c := range runs.CheckRuns {
		if c.Status != "completed" {
			green = false
			continue
		}
		switch c.Conclusion {
		case "failure", "cancelled", "timed_out", "action_required", "startup_failure":
			return false, c.Name, nil
		}
	}
	for _, s := range st.Statuses {
		switch s.State {
		case "failure", "error":
			return false, s.Context, nil
		case "pending":
			green = false
		}
	}
	return green, "", nil
}
