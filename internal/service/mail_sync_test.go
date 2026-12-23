package service_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors/gmail"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const quotaRefusal = `{"error":{"code":403,"message":"Quota exceeded for quota metric 'Total Query Cost' and limit 'Units per minute per user' of service 'gmail.googleapis.com' for consumer 'project_number:123456789'.","errors":[{"reason":"rateLimitExceeded"}],"status":"PERMISSION_DENIED"}}`

// longMailbox is a world whose first read has n messages, every 50th from
// Anna, and a pace that does not slow the tests.
func longMailbox(t *testing.T, n int) *mailWorld {
	t.Helper()
	w := newMailWorld(t)
	w.f.Svc.V3.Reg.Mail.(*gmail.Provider).Pace = gmail.Pace{UnitsPerSecond: 1e9, Burst: 1e9, RetryBase: time.Microsecond}
	w.f.Svc.StateDir = t.TempDir()
	for i := range n {
		from := fmt.Sprintf("news%d@random.org", i)
		if i%50 == 0 {
			from = "anna@acme.com"
		}
		w.g.add(gmailMsg{id: fmt.Sprintf("m%d", i), thread: fmt.Sprintf("t%d", i), from: from, to: "tim@aenix.io", subject: "s", msgID: fmt.Sprintf("<%d@x>", i), html: "<p>secret words</p>"})
	}
	return w
}

// messageID is the message an API call reads; "" for another call.
func messageID(r *http.Request) string {
	id, ok := strings.CutPrefix(r.URL.Path, "/me/messages/")
	if !ok || strings.Contains(id, "/") {
		return ""
	}
	return id
}

func syncView(svc *service.Service) service.MailboxSyncView { return svc.CRMMailboxes("tim")[0].Sync }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("timed out: %s", what)
		}
	}
}

// A first read stopped by the quota goes on, in another server process,
// from the message it stopped at; what arrived meanwhile is read too.
func TestFirstReadResumesAfterRestart(t *testing.T) {
	w := longMailbox(t, 450)
	ctx := context.Background()
	var mu sync.Mutex
	reads, refuse := map[string]int{}, true
	w.g.gate = func(rw http.ResponseWriter, r *http.Request) bool {
		id := messageID(r)
		if id == "" {
			return false
		}
		mu.Lock()
		defer mu.Unlock()
		if refuse && len(reads) == 270 {
			rw.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(rw, quotaRefusal)
			return true
		}
		reads[id]++
		if len(reads) == 300 && reads["late"] == 0 {
			w.g.add(gmailMsg{id: "late", thread: "tlate", from: "anna@acme.com", to: "tim@aenix.io", subject: "late", msgID: "<late@x>", html: "<p>hi</p>"})
		}
		return false
	}

	err := w.f.Svc.SyncMail(ctx, "tim")
	if err == nil {
		t.Fatal("the quota is reported")
	}
	st := syncView(w.f.Svc)
	for _, text := range []string{err.Error(), st.Error} {
		if !strings.Contains(text, "Gmail limits how fast") || len(text) > 120 || strings.ContainsAny(text, "/'") {
			t.Fatalf("error for the user: %q", text)
		}
	}
	if st.Backfill == nil || st.Backfill.Done != 270 || st.Backfill.Total != 450 || st.BackfilledAt != "" {
		t.Fatalf("progress: %+v", st.Backfill)
	}
	if n := len(w.f.Store.Data().CRM.Mail); n != 6 {
		t.Fatalf("the threads read so far are kept: %d", n)
	}
	file := filepath.Join(w.f.Svc.StateDir, "mailsync", "mb1.json")
	raw, err := os.ReadFile(file)
	if err != nil || strings.Contains(string(raw), "@") || strings.Contains(string(raw), "secret") {
		t.Fatalf("the checkpoint holds ids only: %s %v", raw, err)
	}

	mu.Lock()
	refuse = false
	mu.Unlock()
	svc := restarted(w)
	svc.StateDir = w.f.Svc.StateDir
	if err := svc.SyncMail(ctx, "tim"); err != nil {
		t.Fatal(err)
	}
	if len(reads) != 451 || len(w.g.queries) != 1 {
		t.Fatalf("read %d messages, listed %d times", len(reads), len(w.g.queries))
	}
	for id, n := range reads {
		if n != 1 {
			t.Fatalf("%s was read %d times", id, n)
		}
	}
	st = syncView(svc)
	if st.Backfill != nil || st.BackfilledAt == "" || st.Error != "" || st.Threads != 10 || len(w.f.Store.Data().CRM.Mail) != 10 {
		t.Fatalf("finished: %+v, %d threads", st, len(w.f.Store.Data().CRM.Mail))
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("the checkpoint is removed: %v", err)
	}
}

// A long first read holds up neither another mailbox nor the user who
// asks for a sync; it outlives the request and ends with the server.
func TestFirstReadDoesNotBlockOthers(t *testing.T) {
	w := longMailbox(t, 30)
	svc := w.f.Svc
	svc.CRMMail.SyncWait = 200 * time.Millisecond
	tok, err := svc.V3.Box.Seal("refresh")
	if err != nil {
		t.Fatal(err)
	}
	second := model.Mailbox{ID: "mb3", Email: "ann@aenix.io", Provider: "gmail", Token: tok, Owner: "ann", Scopes: []string{model.ScopeGmailModify}}
	if err := w.f.Store.Apply("ann", "mailbox", store.Change{Mailboxes: []model.Mailbox{second}}); err != nil {
		t.Fatal(err)
	}
	// The first reader of m5 is held; the other mailbox reads it freely.
	release, held := make(chan struct{}), make(chan struct{})
	var once sync.Once
	w.g.gate = func(_ http.ResponseWriter, r *http.Request) bool {
		if messageID(r) == "m5" {
			first := false
			once.Do(func() { first = true })
			if first {
				close(held)
				select {
				case <-release:
				case <-r.Context().Done():
				}
			}
		}
		return false
	}
	views := func() (busy, finished int) {
		for _, v := range svc.CRMMailboxes("tim") {
			if v.Sync.Backfill != nil {
				busy++
			}
			if v.Sync.BackfilledAt != "" {
				finished++
			}
		}
		return busy, finished
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		svc.RunMailSync(ctx, 20*time.Millisecond)
		close(stopped)
	}()
	<-held
	waitFor(t, "the other mailbox is read, this one in progress", func() bool { busy, n := views(); return n == 1 && busy == 1 })
	req, done := context.WithCancel(context.Background())
	start := time.Now()
	if err := svc.SyncMail(req, ""); err != nil || time.Since(start) > 5*time.Second {
		t.Fatalf("sync now: %v after %s", err, time.Since(start))
	}
	done()
	close(release)
	waitFor(t, "the long read is finished", func() bool { _, n := views(); return n == 2 })
	cancel()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("the sync did not stop")
	}
	if err := svc.SyncMail(context.Background(), ""); err != nil {
		t.Fatalf("nothing starts after the stop: %v", err)
	}
}

// Stopping the server in a first read records no error.
func TestFirstReadStopsWithTheServer(t *testing.T) {
	w := longMailbox(t, 30)
	ctx, cancel := context.WithCancel(context.Background())
	w.g.gate = func(_ http.ResponseWriter, r *http.Request) bool {
		if messageID(r) == "m10" {
			cancel()
			<-r.Context().Done()
		}
		return false
	}
	w.f.Svc.RunMailSync(ctx, time.Hour)
	st := syncView(w.f.Svc)
	if st.Error != "" || st.Backfill == nil || st.Backfill.Done != 10 || len(w.f.Store.Data().CRM.Mail) != 1 {
		t.Fatalf("after the stop: %+v %+v", st, st.Backfill)
	}
}

// A message deleted between the listing and its read is left out, and
// what is written into a thread while it is read is kept.
func TestFirstReadWithChangesMeanwhile(t *testing.T) {
	w := longMailbox(t, 1)
	svc, ctx := w.f.Svc, context.Background()
	if err := svc.SyncMail(ctx, "tim"); err != nil {
		t.Fatal(err)
	}
	thread := w.f.Store.Data().CRM.Mail[0]
	w.g.add(gmailMsg{id: "x1", thread: "t0", from: "anna@acme.com", to: "tim@aenix.io", subject: "s", msgID: "<x1@x>", html: "<p>one</p>"})
	w.g.add(gmailMsg{id: "x2", thread: "t0", from: "anna@acme.com", to: "tim@aenix.io", subject: "s", msgID: "<x2@x>", html: "<p>two</p>"})
	w.g.gone = map[string]bool{"x1": true}
	w.g.gate = func(_ http.ResponseWriter, r *http.Request) bool {
		if messageID(r) == "x2" {
			c := thread
			c.Shared = true
			c.Messages = append([]model.MailMessage{}, thread.Messages...)
			c.Messages = append(c.Messages, model.MailMessage{From: "tim@aenix.io", At: "2026-12-02T10:00:00Z", MessageID: "<crm@x>", Sent: true})
			if err := w.f.Store.Apply("tim", "write", store.Change{CRM: store.CRMChange{Mail: []model.MailThread{c}}}); err != nil {
				t.Error(err)
			}
		}
		return false
	}
	if err := svc.SyncMail(ctx, "tim"); err != nil {
		t.Fatal(err)
	}
	got, err := svc.MailThread(thread.ID)
	if err != nil || len(got.Messages) != 3 || !got.Shared || got.Messages[2].MessageID != "<crm@x>" {
		t.Fatalf("thread: %+v %v", got, err)
	}
}

// commits counts the commits of the data repository.
func commits(t *testing.T, st *store.Store) int {
	t.Helper()
	n := 0
	if err := st.History(func(store.Commit) (bool, error) { n++; return true, nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

// Rounds that bring no mail for the CRM make no commit, a restart goes on
// from the cursor they reached, and a server restored without the state
// directory reads again from the committed one and adds nothing twice.
func TestQuietRoundsMakeNoCommit(t *testing.T) {
	w := longMailbox(t, 3)
	svc, ctx := w.f.Svc, context.Background()
	now := svc.Now()
	svc.Now = func() time.Time { return now }
	sync := func(svc *service.Service) {
		t.Helper()
		if err := svc.SyncMail(ctx, "tim"); err != nil {
			t.Fatal(err)
		}
	}
	from := func(id string) gmailMsg {
		return gmailMsg{id: id, thread: "t0", from: "anna@acme.com", to: "tim@aenix.io", subject: "s", msgID: "<" + id + "@x>", html: "<p>hi</p>"}
	}
	messages := func() int {
		n := 0
		for _, th := range w.f.Store.Data().CRM.Mail {
			n += len(th.Messages)
		}
		return n
	}
	reads := map[string]int{}
	var starts []string
	w.g.gate = func(_ http.ResponseWriter, r *http.Request) bool {
		if id := messageID(r); id != "" {
			reads[id]++
		}
		if s := r.URL.Query().Get("startHistoryId"); s != "" {
			starts = append(starts, s)
		}
		return false
	}
	sync(svc)
	before := commits(t, w.f.Store)
	for i := range 100 {
		now = now.Add(2 * time.Minute)
		if i%10 == 0 {
			w.g.add(gmailMsg{id: fmt.Sprintf("n%d", i), thread: fmt.Sprintf("n%d", i), from: "news@random.org", to: "tim@aenix.io", subject: "s", msgID: fmt.Sprintf("<n%d@x>", i), html: "<p>hi</p>"})
		}
		sync(svc)
	}
	if n := commits(t, w.f.Store); n != before {
		t.Fatalf("%d commits in 100 rounds without mail", n-before)
	}
	st := syncView(svc)
	if st.SyncedAt != now.UTC().Format(time.RFC3339) || st.BackfilledAt == "" || st.Threads != 1 {
		t.Fatalf("the state is shown: %+v", st)
	}

	// A failed round commits nothing either, and is shown after a restart.
	gate := w.g.gate
	w.g.gate = func(rw http.ResponseWriter, _ *http.Request) bool { rw.WriteHeader(http.StatusForbidden); return true }
	if err := svc.SyncMail(ctx, "tim"); err == nil {
		t.Fatal("the failure is reported")
	}
	w.g.gate = gate
	again := restarted(w)
	again.StateDir = svc.StateDir
	if v := syncView(again); v.Error == "" || v.SyncedAt != st.SyncedAt || commits(t, w.f.Store) != before {
		t.Fatalf("after a failure and a restart: %+v", v)
	}
	starts = nil
	sync(again)
	if len(starts) != 1 || starts[0] != "13" || syncView(again).Error != "" || commits(t, w.f.Store) != before {
		t.Fatalf("a restart goes on from the last cursor: %v", starts)
	}

	// Mail commits the cursor with it.
	w.g.add(from("a1"))
	sync(again)
	if messages() != 2 || commits(t, w.f.Store) != before+1 || w.f.Store.Data().CRM.MailSync[0].Cursor != "14" {
		t.Fatalf("mail is committed with the cursor: %d messages, %+v", messages(), w.f.Store.Data().CRM.MailSync)
	}

	// Restored without the state directory: from the committed cursor.
	w.g.add(gmailMsg{id: "n200", thread: "n200", from: "news@random.org", to: "tim@aenix.io", subject: "s", msgID: "<n200@x>", html: "<p>hi</p>"})
	sync(again)
	w.g.add(from("a2"))
	restored := restarted(w)
	restored.StateDir = t.TempDir()
	starts = nil
	sync(restored)
	if len(starts) != 1 || starts[0] != "14" || messages() != 3 || reads["a1"] != 1 {
		t.Fatalf("restored: from %v, %d messages, a1 read %d times", starts, messages(), reads["a1"])
	}

	// The same when Gmail no longer keeps that cursor: a first read.
	w.g.add(from("a3"))
	w.g.expired = w.f.Store.Data().CRM.MailSync[0].Cursor
	restored = restarted(w)
	restored.StateDir = t.TempDir()
	sync(restored)
	if messages() != 4 || len(w.f.Store.Data().CRM.Mail) != 1 || reads["a1"] != 1 || reads["a2"] != 1 || len(w.g.queries) != 2 {
		t.Fatalf("restored with an expired cursor: %d messages in %d threads, reads %v", messages(), len(w.f.Store.Data().CRM.Mail), reads)
	}

	// A state directory older or newer than the repository does not count.
	w.g.add(from("a4"))
	sync(again)
	if messages() != 5 {
		t.Fatalf("a stale state directory: %d messages", messages())
	}
}
