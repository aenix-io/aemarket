package k8sblog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// PullRequests is what the connector needs from GitHub: bring the fork's
// base branch up to the upstream one, and find or open the PR.
type PullRequests interface {
	SyncFork(ctx context.Context, fork, branch string) error
	FindPR(ctx context.Context, upstream, head string) (PR, bool, error)
	OpenPR(ctx context.Context, upstream string, pr NewPR) (PR, error)
}

// PR is an open pull request.
type PR struct {
	Number int    `json:"number"`
	URL    string `json:"html_url"`
}

// NewPR is a pull request to open. Head is "<fork owner>:<branch>".
type NewPR struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Head  string `json:"head"`
	Base  string `json:"base"`
	// Draft stays false: the blog wants the PR ready for review, and the
	// post itself is the draft (draft: true), rule 36.
	Draft bool `json:"draft"`
}

// GitHub is the REST client for PullRequests.
type GitHub struct {
	// BaseURL is https://api.github.com by default.
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// APIError is an answer of GitHub that is not a success.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("github: %d %s", e.Status, e.Message) }

// Temporary reports an error worth retrying: rate limits and server errors.
func (e *APIError) Temporary() bool {
	return e.Status == http.StatusTooManyRequests || e.Status >= 500 || e.Status == http.StatusForbidden && strings.Contains(strings.ToLower(e.Message), "rate limit")
}

func (g *GitHub) do(ctx context.Context, method, path string, in, out any) error {
	base := g.BaseURL
	if base == "" {
		base = "https://api.github.com"
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := g.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Message == "" {
			e.Message = http.StatusText(resp.StatusCode)
		}
		return &APIError{Status: resp.StatusCode, Message: e.Message}
	}
	if out != nil {
		return json.Unmarshal(data, out)
	}
	return nil
}

// SyncFork brings the fork's branch up to the upstream branch (GitHub's
// "Sync fork"), so the post branches from the current upstream state.
func (g *GitHub) SyncFork(ctx context.Context, fork, branch string) error {
	return g.do(ctx, http.MethodPost, "/repos/"+fork+"/merge-upstream", map[string]string{"branch": branch}, nil)
}

// FindPR returns the open PR from head, if there is one.
func (g *GitHub) FindPR(ctx context.Context, upstream, head string) (PR, bool, error) {
	var prs []PR
	q := url.Values{"head": {head}, "state": {"open"}}
	if err := g.do(ctx, http.MethodGet, "/repos/"+upstream+"/pulls?"+q.Encode(), nil, &prs); err != nil {
		return PR{}, false, err
	}
	if len(prs) == 0 {
		return PR{}, false, nil
	}
	return prs[0], true, nil
}

// OpenPR opens the pull request.
func (g *GitHub) OpenPR(ctx context.Context, upstream string, pr NewPR) (PR, error) {
	var out PR
	err := g.do(ctx, http.MethodPost, "/repos/"+upstream+"/pulls", pr, &out)
	return out, err
}

// CompareURL is GitHub's page that opens the PR with the title and body
// filled in, for when the owner opens it himself.
func CompareURL(upstream, base, forkOwner, branch, title, body string) string {
	q := url.Values{"expand": {"1"}, "title": {title}, "body": {body}}
	return fmt.Sprintf("https://github.com/%s/compare/%s...%s:%s?%s", upstream, base, forkOwner, branch, q.Encode())
}
