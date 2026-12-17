package pdimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Dumper makes a dump of a Pipedrive account through its API, in the
// layout Load reads: the v1 lists, the v2 deals, persons, organizations and
// activities, every mail thread's messages with their bodies, and every
// file's bytes. It resumes: a thread or a file already on disk is not
// fetched again, so an interrupted dump is finished by running it again.
type Dumper struct {
	// BaseURL is the account's API root, https://<domain>.pipedrive.com/api;
	// v1 and v2 live under it.
	BaseURL string
	Token   string
	HTTP    *http.Client
	Out     string
	// Log receives progress lines; nil is silent.
	Log io.Writer
	// PageSize is the page asked for (Pipedrive serves up to 500).
	PageSize int
	// MaxRetries bounds the retries of one request on 429 and 5xx.
	MaxRetries int
	// Sleep waits between retries; nil is a real wait.
	Sleep func(ctx context.Context, d time.Duration) error
}

// DumpStats say what a dump fetched.
type DumpStats struct {
	Lists         map[string]int `json:"lists"`
	Threads       int            `json:"threads"`
	ThreadsCached int            `json:"threads_cached"`
	Bodies        int            `json:"bodies"`
	Files         int            `json:"files"`
	FilesCached   int            `json:"files_cached"`
	FileFailures  []string       `json:"file_failures,omitempty"`
	MailFailures  []string       `json:"mail_failures,omitempty"`
}

// NewDumper is a dumper for a company domain (<domain>.pipedrive.com).
func NewDumper(domain, token, out string) *Dumper {
	return &Dumper{BaseURL: "https://" + domain + ".pipedrive.com/api", Token: token, Out: out}
}

// tokenHeader carries the API token, kept out of URLs and so out of errors.
const tokenHeader = "x-api-token"

func (d *Dumper) client() *http.Client {
	base := d.HTTP
	if base == nil {
		base = &http.Client{Timeout: 2 * time.Minute}
	}
	c := *base
	// A file download redirects to storage on another host: the token
	// must not follow it there.
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if req.URL.Host != via[0].URL.Host {
			req.Header.Del(tokenHeader)
		}
		return nil
	}
	return &c
}

func (d *Dumper) logf(format string, args ...any) {
	if d.Log != nil {
		_, _ = fmt.Fprintf(d.Log, format+"\n", args...)
	}
}

func (d *Dumper) sleep(ctx context.Context, wait time.Duration) error {
	if d.Sleep != nil {
		return d.Sleep(ctx, wait)
	}
	t := time.NewTimer(wait)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// StatusError is a response Pipedrive refused.
type StatusError struct {
	Path   string
	Status int
}

// Error names the path and the status.
func (e *StatusError) Error() string { return fmt.Sprintf("pipedrive %s: HTTP %d", e.Path, e.Status) }

// get fetches one address, waiting out 429 (Retry-After, else a doubling
// backoff up to a minute) and retrying 5xx and transport errors.
func (d *Dumper) get(ctx context.Context, hc *http.Client, path string, q url.Values) ([]byte, error) {
	u := strings.TrimRight(d.BaseURL, "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	retries := d.MaxRetries
	if retries <= 0 {
		retries = 8
	}
	backoff := time.Second
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set(tokenHeader, d.Token)
		req.Header.Set("Accept", "application/json")
		resp, err := hc.Do(req)
		var body []byte
		status := 0
		if err == nil {
			body, err = io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			status = resp.StatusCode
		}
		if err == nil && status >= 200 && status < 300 {
			return body, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		retry := err != nil || status == http.StatusTooManyRequests || status >= 500
		if !retry || attempt >= retries {
			if err != nil {
				return nil, fmt.Errorf("pipedrive %s: %w", path, scrub(err, d.Token))
			}
			return nil, &StatusError{Path: path, Status: status}
		}
		wait := backoff
		if status == http.StatusTooManyRequests && resp != nil {
			if s, perr := strconv.Atoi(strings.TrimSpace(resp.Header.Get("Retry-After"))); perr == nil && s >= 0 {
				wait = time.Duration(s) * time.Second
			}
		}
		d.logf("pipedrive %s: %s, retrying in %s", path, retryReason(status, err), wait)
		if err := d.sleep(ctx, wait); err != nil {
			return nil, err
		}
		backoff = min(backoff*2, time.Minute)
	}
}

func retryReason(status int, err error) string {
	if err != nil {
		return "transport error"
	}
	return "HTTP " + strconv.Itoa(status)
}

// scrub removes the token from an error's text.
func scrub(err error, token string) error {
	if token == "" || !strings.Contains(err.Error(), token) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), token, "***"))
}

// page is one page of a list, v1 or v2.
type page struct {
	Success        bool            `json:"success"`
	Data           json.RawMessage `json:"data"`
	AdditionalData struct {
		Pagination *struct {
			More      bool `json:"more_items_in_collection"`
			NextStart *int `json:"next_start"`
		} `json:"pagination"`
		More       bool    `json:"more_items_in_collection"`
		NextStart  *int    `json:"next_start"`
		NextCursor *string `json:"next_cursor"`
	} `json:"additional_data"`
}

func (d *Dumper) limit() int {
	if d.PageSize > 0 {
		return d.PageSize
	}
	return 500
}

// items reads a page's data: an array, or nothing.
func items(raw json.RawMessage) ([]json.RawMessage, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var out []json.RawMessage
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("data is not a list: %w", err)
	}
	return out, nil
}

// v1All reads every page of a v1 list (start and limit).
func (d *Dumper) v1All(ctx context.Context, hc *http.Client, path string, q url.Values) ([]json.RawMessage, error) {
	var all []json.RawMessage
	start := 0
	for {
		qq := url.Values{}
		for k, v := range q {
			qq[k] = v
		}
		qq.Set("start", strconv.Itoa(start))
		qq.Set("limit", strconv.Itoa(d.limit()))
		b, err := d.get(ctx, hc, "/v1"+path, qq)
		if err != nil {
			return nil, err
		}
		var p page
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("pipedrive /v1%s: %w", path, err)
		}
		xs, err := items(p.Data)
		if err != nil {
			return nil, fmt.Errorf("pipedrive /v1%s: %w", path, err)
		}
		all = append(all, xs...)
		more, next := p.AdditionalData.More, p.AdditionalData.NextStart
		if pg := p.AdditionalData.Pagination; pg != nil {
			more, next = pg.More, pg.NextStart
		}
		if !more || len(xs) == 0 {
			return all, nil
		}
		if next != nil && *next > start {
			start = *next
		} else {
			start += len(xs)
		}
	}
}

// v2All reads every page of a v2 list (cursor and limit).
func (d *Dumper) v2All(ctx context.Context, hc *http.Client, path string, q url.Values) ([]json.RawMessage, error) {
	var all []json.RawMessage
	cursor := ""
	for {
		qq := url.Values{}
		for k, v := range q {
			qq[k] = v
		}
		qq.Set("limit", strconv.Itoa(d.limit()))
		if cursor != "" {
			qq.Set("cursor", cursor)
		}
		b, err := d.get(ctx, hc, "/v2"+path, qq)
		if err != nil {
			return nil, err
		}
		var p page
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("pipedrive /v2%s: %w", path, err)
		}
		xs, err := items(p.Data)
		if err != nil {
			return nil, fmt.Errorf("pipedrive /v2%s: %w", path, err)
		}
		all = append(all, xs...)
		nc := p.AdditionalData.NextCursor
		if nc == nil || *nc == "" || *nc == cursor || len(xs) == 0 {
			return all, nil
		}
		cursor = *nc
	}
}

// writeFile writes a file through a temporary one, so a reader never sees
// half of it.
func writeFile(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".part"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(path, b)
}

// Run makes the dump.
func (d *Dumper) Run(ctx context.Context) (DumpStats, error) {
	st := DumpStats{Lists: map[string]int{}}
	if d.Token == "" {
		return st, errors.New("no Pipedrive API token")
	}
	if err := os.MkdirAll(d.Out, 0o700); err != nil {
		return st, err
	}
	hc := d.client()
	save := func(name string, xs []json.RawMessage) error {
		if xs == nil {
			xs = []json.RawMessage{}
		}
		st.Lists[name] = len(xs)
		d.logf("%s: %d", name, len(xs))
		return writeJSON(filepath.Join(d.Out, name), xs)
	}
	v1 := []struct{ file, path string }{
		{FileUsers, "/users"}, {FilePipelines, "/pipelines"}, {FileStages, "/stages"},
		{FileDealFields, "/dealFields"}, {FilePersonFields, "/personFields"}, {FileOrgFields, "/organizationFields"},
		{FileActivityFields, "/activityFields"},
		{FileActivityTypes, "/activityTypes"}, {FileCurrencies, "/currencies"}, {FileLeadLabels, "/leadLabels"},
		{FileLeadSources, "/leadSources"}, {FileFilters, "/filters"}, {FileNotes, "/notes"}, {FileLeads, "/leads"},
		{FileFiles, "/files"},
	}
	lists := map[string][]json.RawMessage{}
	for _, l := range v1 {
		xs, err := d.v1All(ctx, hc, l.path, nil)
		if err != nil {
			return st, err
		}
		lists[l.file] = xs
		if err := save(l.file, xs); err != nil {
			return st, err
		}
	}
	v2 := []struct {
		file, path string
		q          url.Values
	}{
		{FileDeals, "/deals", nil}, {FileDealsWon, "/deals", url.Values{"status": {"won"}}},
		{FileDealsLost, "/deals", url.Values{"status": {"lost"}}},
		{FilePersons, "/persons", nil}, {FileOrgs, "/organizations", nil}, {FileActivities, "/activities", nil},
	}
	for _, l := range v2 {
		xs, err := d.v2All(ctx, hc, l.path, l.q)
		if err != nil {
			return st, err
		}
		if err := save(l.file, xs); err != nil {
			return st, err
		}
	}
	threads, err := d.mailThreads(ctx, hc)
	if err != nil {
		return st, err
	}
	if err := save(FileMailThreads, threads); err != nil {
		return st, err
	}
	if err := d.mail(ctx, hc, threads, &st); err != nil {
		return st, err
	}
	if err := d.files(ctx, hc, lists[FileFiles], &st); err != nil {
		return st, err
	}
	return st, nil
}

// mailFolders are the folders the threads are listed from.
var mailFolders = []string{"inbox", "drafts", "sent", "archive"}

// mailThreads lists the threads of every folder once each.
func (d *Dumper) mailThreads(ctx context.Context, hc *http.Client) ([]json.RawMessage, error) {
	seen := map[int]bool{}
	var out []json.RawMessage
	for _, f := range mailFolders {
		xs, err := d.v1All(ctx, hc, "/mailbox/mailThreads", url.Values{"folder": {f}})
		if err != nil {
			return nil, err
		}
		for _, x := range xs {
			var t struct {
				ID Int `json:"id"`
			}
			if err := json.Unmarshal(x, &t); err != nil {
				return nil, fmt.Errorf("mail thread: %w", err)
			}
			if !seen[int(t.ID)] {
				seen[int(t.ID)] = true
				out = append(out, x)
			}
		}
	}
	return out, nil
}

// mail fetches each thread's messages and their bodies; a thread that
// fails is reported and fetched again by the next run.
func (d *Dumper) mail(ctx context.Context, hc *http.Client, threads []json.RawMessage, st *DumpStats) error {
	for i, raw := range threads {
		var t struct {
			ID Int `json:"id"`
		}
		if err := json.Unmarshal(raw, &t); err != nil {
			return err
		}
		path := filepath.Join(d.Out, DirMail, strconv.Itoa(int(t.ID))+".json")
		if b, err := os.ReadFile(path); err == nil && json.Valid(b) { //nolint:gosec // G304: a file of the dump being made
			st.ThreadsCached++
			continue
		}
		b, err := d.get(ctx, hc, "/v1/mailbox/mailThreads/"+strconv.Itoa(int(t.ID))+"/mailMessages", nil)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			st.MailFailures = append(st.MailFailures, err.Error())
			continue
		}
		var p page
		if err := json.Unmarshal(b, &p); err != nil {
			return fmt.Errorf("mail thread %d: %w", t.ID, err)
		}
		xs, err := items(p.Data)
		if err != nil {
			return fmt.Errorf("mail thread %d: %w", t.ID, err)
		}
		msgs := make([]map[string]any, 0, len(xs))
		failed := false
		for _, x := range xs {
			var m map[string]any
			if err := json.Unmarshal(x, &m); err != nil {
				return fmt.Errorf("mail thread %d: %w", t.ID, err)
			}
			if inner, ok := m["data"].(map[string]any); ok && m["object"] != nil {
				m = inner
			}
			if body, _ := m["body"].(string); body == "" && flag(m["has_body_flag"]) {
				id, _ := number(m["id"])
				bb, err := d.get(ctx, hc, "/v1/mailbox/mailMessages/"+strconv.Itoa(int(id)), url.Values{"include_body": {"1"}})
				if err != nil {
					if ctx.Err() != nil {
						return err
					}
					st.MailFailures = append(st.MailFailures, err.Error())
					failed = true
					break
				}
				var one struct {
					Data map[string]any `json:"data"`
				}
				if err := json.Unmarshal(bb, &one); err != nil {
					return fmt.Errorf("mail message %d: %w", int(id), err)
				}
				if body, ok := one.Data["body"].(string); ok {
					m["body"] = body
					st.Bodies++
				}
			}
			msgs = append(msgs, m)
		}
		if failed { // not written: the next run fetches the thread again
			continue
		}
		if err := writeJSON(path, msgs); err != nil {
			return err
		}
		st.Threads++
		if (i+1)%50 == 0 {
			d.logf("mail: %d of %d threads", i+1, len(threads))
		}
	}
	return nil
}

func flag(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x == "1" || x == "true"
	}
	return false
}

// files downloads every active file's bytes; a file Pipedrive does not
// serve (an external link, a removed upload) is reported, not fatal, and
// is fetched again by the next run.
func (d *Dumper) files(ctx context.Context, hc *http.Client, files []json.RawMessage, st *DumpStats) error {
	for i, raw := range files {
		var f PDFile
		if err := json.Unmarshal(raw, &f); err != nil {
			return fmt.Errorf("file: %w", err)
		}
		if f.ActiveFlag != nil && !*f.ActiveFlag {
			continue
		}
		path := filepath.Join(d.Out, DirBlobs, strconv.Itoa(int(f.ID)))
		if _, err := os.Stat(path); err == nil {
			st.FilesCached++
			continue
		}
		b, err := d.get(ctx, hc, "/v1/files/"+strconv.Itoa(int(f.ID))+"/download", nil)
		if err != nil {
			if ctx.Err() != nil {
				return err
			}
			st.FileFailures = append(st.FileFailures, err.Error())
			continue
		}
		if err := writeFile(path, b); err != nil {
			return err
		}
		st.Files++
		if (i+1)%100 == 0 {
			d.logf("files: %d of %d", i+1, len(files))
		}
	}
	return nil
}
