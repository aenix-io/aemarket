package pdimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakePipedrive serves a small account: v1 lists paged by start and
// limit, v2 lists paged by cursor, mail threads per folder, messages with
// bodies on request, and file downloads redirected to another host.
type fakePipedrive struct {
	mu       sync.Mutex
	t        *testing.T
	token    string
	storage  *httptest.Server
	limited  map[string]bool // paths that answer 429 once
	requests map[string]int
	leaked   bool
}

func (f *fakePipedrive) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.requests[r.URL.Path]++
	first := f.requests[r.URL.Path] == 1
	f.mu.Unlock()
	if r.Header.Get(tokenHeader) != f.token || r.URL.Query().Get("api_token") != "" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if f.limited[r.URL.Path] && first {
		w.Header().Set("Retry-After", "0")
		http.Error(w, "slow down", http.StatusTooManyRequests)
		return
	}
	q := r.URL.Query()
	p := strings.TrimPrefix(r.URL.Path, "/api")
	switch {
	case strings.HasPrefix(p, "/v1/files/") && strings.HasSuffix(p, "/download"):
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/v1/files/"), "/download")
		if id == "3" {
			http.Error(w, "gone", http.StatusNotFound)
			return
		}
		http.Redirect(w, r, f.storage.URL+"/blob/"+id, http.StatusFound)
	case strings.HasPrefix(p, "/v1/mailbox/mailThreads/") && strings.HasSuffix(p, "/mailMessages"):
		id, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(p, "/v1/mailbox/mailThreads/"), "/mailMessages"))
		msgs := []map[string]any{
			{"id": id*10 + 1, "mail_thread_id": id, "subject": "s", "has_body_flag": 1, "sent_flag": 0, "message_time": "2026-05-01T08:00:00.000Z"},
			{"id": id*10 + 2, "mail_thread_id": id, "subject": "s", "has_body_flag": 0, "sent_flag": 1, "message_time": "2026-05-02T08:00:00.000Z"},
		}
		writeData(w, msgs, nil)
	case strings.HasPrefix(p, "/v1/mailbox/mailMessages/"):
		if q.Get("include_body") != "1" {
			http.Error(w, "no body asked", http.StatusBadRequest)
			return
		}
		id := strings.TrimPrefix(p, "/v1/mailbox/mailMessages/")
		writeData(w, map[string]any{"id": id, "body": "<p>body " + id + "</p>"}, nil)
	case p == "/v1/mailbox/mailThreads":
		byFolder := map[string][]int{"inbox": {1, 2}, "sent": {2, 3}, "drafts": {}, "archive": {}}
		var xs []map[string]any
		for _, id := range byFolder[q.Get("folder")] {
			xs = append(xs, map[string]any{"id": id, "subject": "thread " + strconv.Itoa(id), "folders": []string{q.Get("folder")}})
		}
		f.v1Page(w, q, xs)
	case strings.HasPrefix(p, "/v1/"):
		n := map[string]int{"/v1/users": 1, "/v1/pipelines": 2, "/v1/stages": 5, "/v1/dealFields": 7, "/v1/personFields": 3,
			"/v1/organizationFields": 3, "/v1/activityFields": 2, "/v1/activityTypes": 6, "/v1/currencies": 2, "/v1/leadLabels": 1, "/v1/leadSources": 1,
			"/v1/filters": 0, "/v1/notes": 5, "/v1/leads": 3, "/v1/files": 3}[p]
		var xs []map[string]any
		for i := 1; i <= n; i++ {
			x := map[string]any{"id": i, "name": fmt.Sprintf("%s %d", p, i)}
			if p == "/v1/files" {
				x["active_flag"] = true
			}
			xs = append(xs, x)
		}
		if p == "/v1/leads" { // leads page with the counters at the top of additional_data
			f.v1LeadsPage(w, q, xs)
			return
		}
		f.v1Page(w, q, xs)
	case strings.HasPrefix(p, "/v2/"):
		n := map[string]int{"/v2/deals": 7, "/v2/persons": 4, "/v2/organizations": 3, "/v2/activities": 5}[p]
		var xs []map[string]any
		for i := 1; i <= n; i++ {
			status := []string{"open", "won", "lost"}[i%3]
			if s := q.Get("status"); s != "" && s != status {
				continue
			}
			xs = append(xs, map[string]any{"id": i, "status": status, "title": "x", "value": 1, "currency": "EUR"})
		}
		start := 0
		if c := q.Get("cursor"); c != "" {
			start, _ = strconv.Atoi(strings.TrimPrefix(c, "c"))
		}
		limit, _ := strconv.Atoi(q.Get("limit"))
		end := min(start+limit, len(xs))
		var next any
		if end < len(xs) {
			next = "c" + strconv.Itoa(end)
		}
		writeData(w, xs[start:end], map[string]any{"next_cursor": next})
	default:
		http.NotFound(w, r)
	}
}

func (f *fakePipedrive) v1Page(w http.ResponseWriter, q map[string][]string, xs []map[string]any) {
	start, _ := strconv.Atoi(first(q["start"]))
	limit, _ := strconv.Atoi(first(q["limit"]))
	end := min(start+limit, len(xs))
	if start > len(xs) {
		start = len(xs)
	}
	writeData(w, xs[start:end], map[string]any{"pagination": map[string]any{
		"start": start, "limit": limit, "more_items_in_collection": end < len(xs), "next_start": end}})
}

func (f *fakePipedrive) v1LeadsPage(w http.ResponseWriter, q map[string][]string, xs []map[string]any) {
	start, _ := strconv.Atoi(first(q["start"]))
	limit, _ := strconv.Atoi(first(q["limit"]))
	end := min(start+limit, len(xs))
	writeData(w, xs[start:end], map[string]any{"more_items_in_collection": end < len(xs)})
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}

func writeData(w http.ResponseWriter, data any, more map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	if data == nil {
		data = []any{}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": data, "additional_data": more})
}

func TestDumper(t *testing.T) {
	fake := &fakePipedrive{t: t, token: "secret-token", requests: map[string]int{},
		limited: map[string]bool{"/api/v1/pipelines": true, "/api/v2/persons": true}}
	fake.storage = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(tokenHeader) != "" {
			fake.mu.Lock()
			fake.leaked = true
			fake.mu.Unlock()
		}
		_, _ = w.Write([]byte("bytes of " + strings.TrimPrefix(r.URL.Path, "/blob/")))
	}))
	defer fake.storage.Close()
	srv := httptest.NewServer(fake)
	defer srv.Close()

	out := t.TempDir()
	var waits []time.Duration
	d := &Dumper{BaseURL: srv.URL + "/api", Token: "secret-token", Out: out, PageSize: 2,
		Sleep: func(_ context.Context, w time.Duration) error { waits = append(waits, w); return nil }}
	st, err := d.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if fake.leaked {
		t.Error("the token followed the redirect to the storage host")
	}
	if len(waits) != 2 || waits[0] != 0 {
		t.Errorf("429 waits: %v", waits)
	}
	want := map[string]int{FileUsers: 1, FilePipelines: 2, FileStages: 5, FileDealFields: 7, FileNotes: 5, FileLeads: 3, FileFiles: 3,
		FileDeals: 7, FileDealsWon: 3, FileDealsLost: 2, FilePersons: 4, FileOrgs: 3, FileActivities: 5, FileMailThreads: 3, FileFilters: 0}
	for k, n := range want {
		if st.Lists[k] != n {
			t.Errorf("%s: %d, want %d", k, st.Lists[k], n)
		}
	}
	if st.Threads != 3 || st.Bodies != 3 || st.Files != 2 || len(st.FileFailures) != 1 {
		t.Errorf("stats: %+v", st)
	}
	if strings.Contains(strings.Join(st.FileFailures, " "), "secret-token") {
		t.Error("the token is in an error")
	}

	dump, err := Load(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(dump.Deals) != 7 || len(dump.MailThreads) != 3 || len(dump.Mail) != 3 || len(dump.Blobs) != 2 {
		t.Errorf("loaded: deals %d threads %d mail %d blobs %d", len(dump.Deals), len(dump.MailThreads), len(dump.Mail), len(dump.Blobs))
	}
	if m := dump.Mail[2]; len(m) != 2 || string(m[0].Body) != "<p>body 21</p>" || m[1].Body != "" {
		t.Errorf("thread 2: %+v", m)
	}
	if b, _ := os.ReadFile(filepath.Join(out, DirBlobs, "1")); string(b) != "bytes of 1" {
		t.Errorf("blob 1: %q", b)
	}
	if matches, _ := filepath.Glob(filepath.Join(out, "*", "*.part")); len(matches) != 0 {
		t.Errorf("leftover temporary files: %v", matches)
	}

	// A second run resumes: the threads and files on disk are not fetched again.
	before := fake.requests["/api/v1/files/1/download"]
	st2, err := d.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if st2.ThreadsCached != 3 || st2.Threads != 0 || st2.FilesCached != 2 || fake.requests["/api/v1/files/1/download"] != before {
		t.Errorf("resume: %+v", st2)
	}
}

func TestDumperGivesUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}))
	defer srv.Close()
	d := &Dumper{BaseURL: srv.URL, Token: "t", Out: t.TempDir(), MaxRetries: 2,
		Sleep: func(context.Context, time.Duration) error { return nil }}
	_, err := d.Run(context.Background())
	var se *StatusError
	if !errors.As(err, &se) || se.Status != http.StatusBadGateway {
		t.Errorf("err = %v", err)
	}
	if _, err := (&Dumper{Out: t.TempDir()}).Run(context.Background()); err == nil {
		t.Error("no token: no error")
	}
}
