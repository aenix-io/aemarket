package main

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

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// client talks to aemarket's worker routes (/hooks/content-browser/) with
// the worker's bearer token.
type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(base, token string) *client {
	return &client{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 2 * time.Minute}}
}

// apiError is an answer that is not 2xx.
type apiError struct {
	Status int
	Body   string
}

func (e *apiError) Error() string { return fmt.Sprintf("aemarket answered %d: %s", e.Status, e.Body) }

func (c *client) do(ctx context.Context, method, path, ctype string, body io.Reader, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return resp.StatusCode, &apiError{Status: resp.StatusCode, Body: msg}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent && len(bytes.TrimSpace(raw)) > 0 {
		if w, ok := out.(io.Writer); ok {
			_, err = w.Write(raw)
			return resp.StatusCode, err
		}
		return resp.StatusCode, json.Unmarshal(raw, out)
	}
	return resp.StatusCode, nil
}

func jsonBody(v any) io.Reader {
	raw, _ := json.Marshal(v)
	return bytes.NewReader(raw)
}

// claim takes the next job; nil when the queue is empty.
func (c *client) claim(ctx context.Context, worker string) (*pub.BrowserJob, error) {
	var j pub.BrowserJob
	status, err := c.do(ctx, http.MethodPost, "/hooks/content-browser/claim", "application/json", jsonBody(map[string]string{"worker": worker}), &j)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent {
		return nil, nil
	}
	return &j, nil
}

// screenshot posts a step's PNG.
func (c *client) screenshot(ctx context.Context, jobID, step string, png []byte) error {
	_, err := c.do(ctx, http.MethodPost, "/hooks/content-browser/"+url.PathEscape(jobID)+"/screenshot?step="+url.QueryEscape(step), "image/png", bytes.NewReader(png), nil)
	return err
}

// finish reports how the job ended.
func (c *client) finish(ctx context.Context, jobID string, status pub.JobStatus, link, errText string) error {
	_, err := c.do(ctx, http.MethodPost, "/hooks/content-browser/"+url.PathEscape(jobID)+"/finish", "application/json",
		jsonBody(map[string]string{"status": string(status), "url": link, "error": errText}), nil)
	return err
}

// media downloads a file of the job.
func (c *client) media(ctx context.Context, sha string, w io.Writer) error {
	_, err := c.do(ctx, http.MethodGet, "/hooks/content-browser/media/"+url.PathEscape(sha), "", nil, w)
	return err
}
