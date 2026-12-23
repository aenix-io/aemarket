package service_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aenix-io/aemarket/internal/connectors/gmail"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// gmailMsg is a message the fake Gmail holds.
type gmailMsg struct {
	id, thread, from, to, subject, msgID, html string
	labels                                     []string
	attach                                     []byte
}

// fakeGmail is a stateful Gmail API: messages, a history cursor that
// moves with each new message, an expired cursor and the send call.
type fakeGmail struct {
	t       *testing.T
	mu      sync.Mutex
	msgs    []gmailMsg
	history int
	expired string
	sent    []string // raw messages
	queries []string
	// gate answers an API call instead of the fake when it returns true;
	// it is called without the lock. gone are deleted messages the search
	// still lists.
	gate func(w http.ResponseWriter, r *http.Request) bool
	gone map[string]bool
}

func b64url(b []byte) string { return base64.URLEncoding.EncodeToString(b) }

func (g *fakeGmail) add(m gmailMsg) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.msgs = append(g.msgs, m)
	g.history++
}

func (g *fakeGmail) serve(w http.ResponseWriter, r *http.Request) {
	if g.gate != nil && r.URL.Path != "/token" && g.gate(w, r) {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if r.URL.Path == "/token" {
		_, _ = io.WriteString(w, `{"access_token":"at","expires_in":3600,"scope":"https://www.googleapis.com/auth/gmail.modify https://www.googleapis.com/auth/gmail.compose"}`)
		return
	}
	if r.Header.Get("Authorization") != "Bearer at" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	q := r.URL.Query()
	path := strings.TrimPrefix(r.URL.Path, "/me")
	switch {
	case path == "/profile":
		fmt.Fprintf(w, `{"emailAddress":"tim@aenix.io","historyId":"%d"}`, g.history)
	case path == "/messages" && r.Method == http.MethodGet:
		g.queries = append(g.queries, q.Get("q"))
		var ids []string
		for _, m := range g.msgs {
			ids = append(ids, `{"id":"`+m.id+`"}`)
		}
		_, _ = io.WriteString(w, `{"messages":[`+strings.Join(ids, ",")+`]}`)
	case path == "/history":
		start := q.Get("startHistoryId")
		if start == g.expired {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		n, _ := strconv.Atoi(start)
		var added []string
		for i := n; i < len(g.msgs); i++ {
			added = append(added, fmt.Sprintf(`{"message":{"id":%q,"labelIds":["INBOX"]}}`, g.msgs[i].id))
		}
		fmt.Fprintf(w, `{"history":[{"messagesAdded":[%s]}],"historyId":"%d"}`, strings.Join(added, ","), g.history)
	case path == "/messages/send":
		var body struct{ Raw, ThreadID string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		raw, _ := base64.URLEncoding.DecodeString(body.Raw)
		g.sent = append(g.sent, string(raw))
		thread := body.ThreadID
		if thread == "" {
			thread = "tnew"
		}
		id := fmt.Sprintf("s%d", len(g.sent))
		g.msgs = append(g.msgs, gmailMsg{id: id, thread: thread, from: "tim@aenix.io", to: "anna@acme.com", subject: "sent", msgID: "<gmail-" + id + "@mail.gmail.com>",
			html: "<p>sent</p>", labels: []string{"SENT"}})
		g.history++
		fmt.Fprintf(w, `{"id":%q,"threadId":%q}`, id, thread)
	case strings.HasPrefix(path, "/messages/") && strings.Contains(path, "/attachments/"):
		for _, m := range g.msgs {
			if strings.HasPrefix(path, "/messages/"+m.id+"/") {
				_, _ = io.WriteString(w, `{"data":"`+b64url(m.attach)+`"}`)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case strings.HasPrefix(path, "/messages/"):
		id := strings.TrimPrefix(path, "/messages/")
		for _, m := range g.msgs {
			if m.id != id || g.gone[id] {
				continue
			}
			parts := `{"mimeType":"text/html","body":{"data":"` + b64url([]byte(m.html)) + `"}}`
			if m.attach != nil {
				parts += `,{"mimeType":"application/pdf","filename":"offer.pdf","headers":[{"name":"Content-Disposition","value":"attachment"}],"body":{"attachmentId":"a1","size":` + fmt.Sprint(len(m.attach)) + `}}`
			}
			labels, _ := json.Marshal(m.labels)
			fmt.Fprintf(w, `{"id":%q,"threadId":%q,"labelIds":%s,"internalDate":"1764583200000","payload":{"mimeType":"multipart/mixed","headers":[
				{"name":"From","value":%q},{"name":"To","value":%q},{"name":"Subject","value":%q},{"name":"Message-ID","value":%q}],"parts":[%s]}}`,
				m.id, m.thread, labels, m.from, m.to, m.subject, m.msgID, parts)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		g.t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}
}

type mailWorld struct {
	f       *salestest.Fixture
	g       *fakeGmail
	box     model.Mailbox
	anna    model.Person
	co      model.Company
	deal    model.Deal
	blobDir string
}

func newMailWorld(t *testing.T) *mailWorld {
	t.Helper()
	f := salestest.New(t)
	f.V3(t)
	g := &fakeGmail{t: t, expired: "expired"}
	srv := httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(srv.Close)
	p := gmail.New("client", "secret")
	p.TokenURL, p.APIBase = srv.URL+"/token", srv.URL+"/me"
	f.Svc.V3.Reg.Mail = p
	f.Svc.CRMMail.UndoDelay = 50 * time.Millisecond
	dir := t.TempDir()
	bs, err := blobstore.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	w := &mailWorld{f: f, g: g, blobDir: dir}
	tok, err := f.Svc.V3.Box.Seal("refresh")
	if err != nil {
		t.Fatal(err)
	}
	w.box = model.Mailbox{ID: "mb1", Email: "tim@aenix.io", Provider: "gmail", Token: tok, ConnectedBy: "tim", Owner: "tim",
		Scopes: []string{model.ScopeGmailModify, model.ScopeGmailCompose}}
	other := model.Mailbox{ID: "mb2", Email: "kvaps@aenix.io", Provider: "gmail", Token: tok, ConnectedBy: "kvaps", Scopes: []string{model.ScopeGmailSend}}
	w.co = salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme"), Domain: salestest.Str("acme.com")}))
	w.anna = salestest.Must[model.Person](t)(f.Svc.CreatePerson("tim", service.PersonInput{Name: salestest.Str("Anna"), Email: salestest.Str("anna@acme.com"), CompanyID: &w.co.ID}))
	w.deal = model.Deal{ID: "d1", Title: "Acme — Cozystack", CompanyID: w.co.ID, Status: model.DealOpen, CreatedAt: "2026-11-01T10:00:00Z"}
	if err := f.Store.Apply("tim", "setup", store.Change{Mailboxes: []model.Mailbox{w.box, other}, CRM: store.CRMChange{Deals: []model.Deal{w.deal}}}); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestMailSyncKeepsThreadsWithPeopleAndCompanies(t *testing.T) {
	w := newMailWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	w.g.add(gmailMsg{id: "m1", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Pricing", msgID: "<a1@acme.com>",
		html: `<p onclick="x()">Our <b>offer</b><script>alert(1)</script></p>`, labels: []string{"INBOX"}, attach: []byte("%PDF-1.4")})
	w.g.add(gmailMsg{id: "m2", thread: "t2", from: "newsletter@random.org", to: "tim@aenix.io", subject: "Spam", msgID: "<x@random.org>", html: "<p>hi</p>", labels: []string{"INBOX"}})
	w.g.add(gmailMsg{id: "m3", thread: "t3", from: "Zed <zed@acme.com>", to: "tim@aenix.io", subject: "Intro", msgID: "<z@acme.com>", html: "<p>Zed here</p>", labels: []string{"INBOX"}})

	views := svc.CRMMailboxes("tim")
	if len(views) != 2 || !views[0].Mine || views[0].NeedsReconsent || !views[1].NeedsReconsent || views[1].CanRead {
		t.Fatalf("mailboxes: %+v", views)
	}
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(w.g.queries) != 1 || w.g.queries[0] != "newer_than:90d" {
		t.Fatalf("the first read backfills 90 days: %v", w.g.queries)
	}
	threads := w.f.Store.Data().CRM.Mail
	if len(threads) != 2 {
		t.Fatalf("threads: %+v", threads)
	}
	var pricing, intro model.MailThread
	for _, th := range threads {
		switch th.GmailThreadID {
		case "t1":
			pricing = th
		case "t3":
			intro = th
		}
	}
	if pricing.CompanyID != w.co.ID || pricing.DealID != "d1" || len(pricing.PersonIDs) != 1 || pricing.PersonIDs[0] != w.anna.ID || pricing.MailboxID != "mb1" {
		t.Fatalf("pricing links: %+v", pricing)
	}
	// A synced thread is the mailbox owner's and private by default.
	if pricing.Owner != "tim" || pricing.Shared {
		t.Fatalf("pricing owner %q shared %v", pricing.Owner, pricing.Shared)
	}
	m := pricing.Messages[0]
	if strings.Contains(m.BodyHTML, "script") || strings.Contains(m.BodyHTML, "onclick") || !strings.Contains(m.BodyHTML, "<b>offer</b>") || !strings.Contains(m.BodyText, "Our offer") {
		t.Fatalf("sanitized body: %q / %q", m.BodyHTML, m.BodyText)
	}
	files := w.f.Store.Data().CRM.Files
	if len(m.FileIDs) != 1 || len(files) != 1 || files[0].Name != "offer.pdf" || files[0].ThreadID != pricing.ID || files[0].DealID != "d1" {
		t.Fatalf("attachment: %+v %+v", m.FileIDs, files)
	}
	if intro.CompanyID != w.co.ID || len(intro.PersonIDs) != 0 {
		t.Fatalf("a tracked company's domain keeps the thread: %+v", intro)
	}
	st := svc.CRMMailboxes("tim")[0].Sync
	if st.BackfilledAt == "" || st.Error != "" || st.Threads != 2 {
		t.Fatalf("sync state: %+v", st)
	}

	// The next read goes by history; nothing is read twice.
	w.g.add(gmailMsg{id: "m4", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Re: Pricing", msgID: "<a2@acme.com>", html: "<p>And one more</p>", labels: []string{"INBOX"}})
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(w.g.queries) != 1 {
		t.Fatalf("no second backfill: %v", w.g.queries)
	}
	th := salestest.Must[model.MailThread](t)(svc.MailThread(pricing.ID))
	if len(th.Messages) != 2 || th.Messages[1].GmailID != "m4" {
		t.Fatalf("history: %+v", th.Messages)
	}

	// A cursor Gmail no longer keeps starts a backfill again, without dupes.
	ms := w.f.Store.Data().CRM.MailSync
	ms[0].Cursor = "expired"
	if err := w.f.Store.Apply("tim", "expire", store.Change{CRM: store.CRMChange{MailSync: &ms}}); err != nil {
		t.Fatal(err)
	}
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if th := salestest.Must[model.MailThread](t)(svc.MailThread(pricing.ID)); len(w.g.queries) != 2 || len(th.Messages) != 2 {
		t.Fatalf("re-backfill: %v %d", w.g.queries, len(th.Messages))
	}

	// The user picks another deal for a thread.
	d2 := model.Deal{ID: "d2", Title: "Acme — support", CompanyID: w.co.ID, Status: model.DealOpen}
	if err := w.f.Store.Apply("tim", "deal", store.Change{CRM: store.CRMChange{Deals: []model.Deal{d2}}}); err != nil {
		t.Fatal(err)
	}
	if got := salestest.Must[model.MailThread](t)(svc.LinkThread(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, intro.ID, service.ThreadLinkInput{DealID: salestest.Str("d2"), PersonIDs: []string{w.anna.ID}})); got.DealID != "d2" || len(got.PersonIDs) != 1 {
		t.Fatalf("link: %+v", got)
	}
}

func TestMailSendWithUndo(t *testing.T) {
	w := newMailWorld(t)
	svc := w.f.Svc
	w.g.add(gmailMsg{id: "m1", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Pricing", msgID: "<a1@acme.com>", html: "<p>Offer?</p>", labels: []string{"INBOX"}})
	if err := svc.SyncMail(context.Background(), "tim"); err != nil {
		t.Fatal(err)
	}
	thread := w.f.Store.Data().CRM.Mail[0]

	if _, err := svc.SendMail("kvaps", service.MailSendInput{MailboxID: "mb1", To: []string{"anna@acme.com"}, Subject: "x", BodyText: "x"}); err == nil {
		t.Fatal("only the owner writes from a mailbox")
	}
	if _, err := svc.SendMail("kvaps", service.MailSendInput{MailboxID: "mb2", To: []string{"anna@acme.com"}, Subject: "x", BodyText: "x"}); err != nil {
		t.Fatalf("a send-only mailbox still sends: %v", err)
	}
	svc.FlushMail()
	if _, err := svc.SendMail("tim", service.MailSendInput{MailboxID: "mb1", To: []string{"not an address"}, Subject: "x", BodyText: "x"}); err == nil {
		t.Fatal("a bad address is refused")
	}

	// Undo within the delay: nothing goes.
	sentBefore := len(w.g.sent)
	p := salestest.Must[service.PendingMail](t)(svc.SendMail("tim", service.MailSendInput{MailboxID: "mb1", To: []string{"anna@acme.com"}, Subject: "Oops", BodyText: "wrong"}))
	if p.Status != service.MailPending {
		t.Fatalf("pending: %+v", p)
	}
	if _, err := svc.CancelMail("kvaps", p.ID); err == nil {
		t.Fatal("only the sender takes it back")
	}
	if got := salestest.Must[service.PendingMail](t)(svc.CancelMail("tim", p.ID)); got.Status != service.MailCancelled {
		t.Fatalf("cancel: %+v", got)
	}
	time.Sleep(120 * time.Millisecond)
	if len(w.g.sent) != sentBefore {
		t.Fatal("a cancelled message is not sent")
	}

	// A reply goes after the delay, in the thread, with the headers.
	p = salestest.Must[service.PendingMail](t)(svc.SendMail("tim", service.MailSendInput{MailboxID: "mb1", To: []string{"Anna <anna@acme.com>"},
		BodyHTML: "<p>Here is <b>the price</b><script>x</script></p>", ThreadID: thread.ID}))
	deadline := time.Now().Add(3 * time.Second)
	for {
		got := salestest.Must[service.PendingMail](t)(svc.PendingMailStatus("tim", p.ID))
		if got.Status == service.MailSent {
			break
		}
		if got.Status == service.MailFailed || time.Now().After(deadline) {
			t.Fatalf("send: %+v", got)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := svc.CancelMail("tim", p.ID); err == nil {
		t.Fatal("a sent message is not taken back")
	}
	raw := w.g.sent[len(w.g.sent)-1]
	if !strings.Contains(raw, "In-Reply-To: <a1@acme.com>") || !strings.Contains(raw, "Subject: Re: Pricing") || strings.Contains(raw, "<script>") {
		t.Fatalf("raw:\n%s", raw)
	}
	th := salestest.Must[model.MailThread](t)(svc.MailThread(thread.ID))
	last := th.Messages[len(th.Messages)-1]
	if len(th.Messages) != 2 || !last.Sent || last.MessageID != "<gmail-s2@mail.gmail.com>" || last.GmailID != "s2" {
		t.Fatalf("thread: %+v", th.Messages)
	}
	var touches []model.Touch
	for _, x := range w.f.Store.Data().Touches {
		if x.PersonID == w.anna.ID && x.Kind == model.TouchEmail {
			touches = append(touches, x)
		}
	}
	if len(touches) != 2 || touches[1].By != "tim" {
		t.Fatalf("email touches: %+v", touches)
	}

	// The next sync sees the sent message and does not add it twice.
	if err := svc.SyncMail(context.Background(), "tim"); err != nil {
		t.Fatal(err)
	}
	if th := salestest.Must[model.MailThread](t)(svc.MailThread(thread.ID)); len(th.Messages) != 2 {
		t.Fatalf("dedupe: %+v", th.Messages)
	}

	ctxDraft := salestest.Must[service.MailDraftContext](t)(svc.MailDraft(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, service.MailDraftInput{ThreadID: thread.ID, Purpose: "send the price"}))
	if len(ctxDraft.People) != 1 || ctxDraft.Deal == nil || ctxDraft.Company == nil || len(ctxDraft.Thread) != 2 || len(ctxDraft.Mailboxes) != 1 || ctxDraft.Mailboxes[0].ID != "mb1" {
		t.Fatalf("draft context: %+v", ctxDraft)
	}
	if _, err := svc.MailDraft(service.Visitor{Login: "tim", CanRead: true, CanWrite: true, CanAdmin: true}, service.MailDraftInput{}); err == nil {
		t.Fatal("a draft needs someone")
	}
}

// TestMailboxSharesThreadsByDefault: a mailbox switched to share its
// threads gives the threads synced from then on to the team.
func TestMailboxSharesThreadsByDefault(t *testing.T) {
	w := newMailWorld(t)
	svc, ctx := w.f.Svc, context.Background()
	tim := service.Visitor{Login: "tim", CanRead: true, CanWrite: true}
	if _, err := svc.UpdateMailboxAs(ctx, service.Visitor{Login: "valera", CanRead: true, CanWrite: true}, "mb1", service.MailboxInput{ShareThreads: new(true)}); err == nil {
		t.Fatal("another editor changes tim's mailbox")
	}
	if _, err := svc.UpdateMailboxAs(ctx, tim, "mb1", service.MailboxInput{ShareThreads: new(true)}); err != nil {
		t.Fatal(err)
	}
	w.g.add(gmailMsg{id: "m1", thread: "t1", from: "Anna <anna@acme.com>", to: "tim@aenix.io", subject: "Pricing", msgID: "<a1@acme.com>", html: "<p>Hi</p>", labels: []string{"INBOX"}})
	if err := svc.SyncMail(ctx, ""); err != nil {
		t.Fatal(err)
	}
	th := w.f.Store.Data().CRM.Mail
	if len(th) != 1 || th[0].Owner != "tim" || !th[0].Shared {
		t.Fatalf("threads: %+v", th)
	}
	if views := svc.CRMMailboxes("tim"); !views[0].ShareThreads {
		t.Fatalf("the mailbox view: %+v", views[0])
	}
}
