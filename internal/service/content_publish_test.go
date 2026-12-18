package service_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	content "github.com/aenix-io/aemarket/internal/content"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// fakeConn is every connector interface at once, recording the calls.
type fakeConn struct {
	dest      pub.Destination
	calls     int
	steps     []map[string]string
	fail      []error // one per call; nil publishes
	handoff   bool
	follow    []bool
	refreshed int
	refresh   error
	fields    []map[string]string
}

func (f *fakeConn) Destination() pub.Destination { return f.dest }

func (f *fakeConn) Publish(_ context.Context, r content.Request) (content.Published, error) {
	f.calls++
	done := map[string]string{}
	for k, v := range r.Variant.Result.Steps {
		done[k] = v
	}
	f.steps = append(f.steps, done)
	f.fields = append(f.fields, r.Variant.Fields)
	for i := range r.Variant.Parts {
		step := "part:" + strconv.Itoa(i+1)
		if _, ok := r.Done(step); ok {
			continue
		}
		if err := r.Save(step, "remote-"+step); err != nil {
			return content.Published{}, err
		}
	}
	if len(f.fail) >= f.calls && f.fail[f.calls-1] != nil {
		// Fails after the parts went out (the first comment, say).
		return content.Published{}, f.fail[f.calls-1]
	}
	if f.handoff {
		return content.Published{HandedOff: true, Handoff: "https://github.com/o/r/pull/1", RemoteID: "1"}, nil
	}
	return content.Published{RemoteID: "r-1", URL: "https://example.social/@me/1"}, nil
}

func (f *fakeConn) Follow(_ context.Context, _ content.Request) (content.Published, bool, error) {
	if len(f.follow) == 0 {
		return content.Published{}, false, nil
	}
	done := f.follow[0]
	f.follow = f.follow[1:]
	return content.Published{URL: "https://aenix.io/blog/x/"}, done, nil
}

func (f *fakeConn) AuthURL(_ context.Context, state, redirect, challenge, instance string) (string, error) {
	return "https://auth.example/authorize?state=" + state + "&redirect_uri=" + redirect + "&code_challenge=" + challenge + "&instance=" + instance, nil
}

func (f *fakeConn) Exchange(_ context.Context, code, _, _, instance string) (content.Credentials, content.Identity, error) {
	return content.Credentials{AccessToken: "tok-" + code, RefreshToken: "ref", ExpiresAt: salestest.Today.Add(5 * time.Minute),
			RefreshExpiresAt: salestest.Today.Add(60 * 24 * time.Hour)},
		content.Identity{RemoteID: "u-1", Name: "Timur", Handle: "@tim", Instance: instance, MaxCharacters: 1000}, nil
}

func (f *fakeConn) Connect(_ context.Context, values map[string]string) (content.Credentials, content.Identity, error) {
	return content.Credentials{Values: values}, content.Identity{RemoteID: "k-1", Name: "Key account"}, nil
}

func (f *fakeConn) Refresh(_ context.Context, _ pub.Account, c content.Credentials) (content.Credentials, error) {
	f.refreshed++
	if f.refresh != nil {
		return c, f.refresh
	}
	c.AccessToken = "fresh"
	c.ExpiresAt = salestest.Today.Add(time.Hour)
	return c, nil
}

type publishFixture struct {
	*salestest.Fixture
	conn    *fakeConn
	secrets *content.FileSecrets
	now     *time.Time
	pubs    []service.ArticlePublication
}

func newPublish(t *testing.T, d pub.Destination) *publishFixture {
	t.Helper()
	f := salestest.New(t)
	now := salestest.Today
	pf := &publishFixture{Fixture: f, conn: &fakeConn{dest: d}, now: &now}
	f.Svc.Now = func() time.Time { return *pf.now }
	reg := content.NewRegistry()
	reg.Add(pf.conn, d)
	pf.secrets = &content.FileSecrets{Path: filepath.Join(t.TempDir(), "content-secrets.json")}
	files, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = files
	f.Svc.Publish = service.PublishDeps{Registry: reg, Secrets: pf.secrets, Media: content.BlobMedia{Files: files},
		Articles: service.ArticleHooks{Published: func(_, _ string, p service.ArticlePublication) error {
			pf.pubs = append(pf.pubs, p)
			return nil
		}}}
	return pf
}

func (pf *publishFixture) account(t *testing.T, d pub.Destination) service.AccountView {
	t.Helper()
	return salestest.Must[service.AccountView](t)(pf.Svc.ConnectToken(context.Background(), "tim", d, map[string]string{"bot_token": "k", "chat_id": "@c"}))
}

func (pf *publishFixture) approved(t *testing.T, d pub.Destination, acct string, parts ...string) service.VariantView {
	t.Helper()
	var ps []pub.Part
	for _, p := range parts {
		ps = append(ps, pub.Part{Text: p})
	}
	ds := string(d)
	v := salestest.Must[service.VariantView](t)(pf.Svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &acct, Parts: &ps, ArticleID: salestest.Str("a1")}))
	return salestest.Must[service.VariantView](t)(pf.Svc.ApproveVariant("tim", v.ID, v.Hash))
}

func (pf *publishFixture) tick(t *testing.T) service.ContentTickResult {
	t.Helper()
	return salestest.Must[service.ContentTickResult](t)(pf.Svc.ContentTick(context.Background()))
}

func (pf *publishFixture) variant(t *testing.T, id string) service.VariantView {
	t.Helper()
	return salestest.Must[service.VariantView](t)(pf.Svc.Variant(id))
}

func TestVariantApprovalCoversTheExactText(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	a := pf.account(t, pub.DestTelegram)
	ds := string(pub.DestTelegram)
	parts := []pub.Part{{Text: "Cozystack 1.9 is out."}}
	v := salestest.Must[service.VariantView](t)(pf.Svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &a.ID, Parts: &parts}))
	if v.Status != pub.StatusDraft || v.IdempotencyKey == "" || v.Hash == "" {
		t.Fatalf("draft %+v", v)
	}
	var se *service.Error
	if _, err := pf.Svc.ApproveVariant("tim", v.ID, "stale"); !errors.As(err, &se) || se.Code != "hashChanged" {
		t.Fatalf("a wrong hash is refused: %v", err)
	}
	ok := salestest.Must[service.VariantView](t)(pf.Svc.ApproveVariant("tim", v.ID, v.Hash))
	if ok.Status != pub.StatusApproved || ok.ApprovedBy != "tim" || ok.ApprovedHash != v.Hash {
		t.Fatalf("approved %+v", ok)
	}
	// Moving it in the calendar keeps the approval.
	moved := salestest.Must[service.VariantView](t)(pf.Svc.ScheduleVariant("tim", v.ID, "2026-12-03T09:00:00Z"))
	if moved.Status != pub.StatusScheduled || !moved.Approved() {
		t.Fatalf("scheduled keeps the approval %+v", moved)
	}
	// Any edit of the text drops it.
	parts[0].Text = "Cozystack 1.9 is out, with GPU sharing."
	edited := salestest.Must[service.VariantView](t)(pf.Svc.UpdateVariant("tim", v.ID, service.VariantInput{Parts: &parts}))
	if edited.Status != pub.StatusNeedsApproval || edited.ApprovedHash != "" || !edited.Edited {
		t.Fatalf("an edit drops the approval %+v", edited)
	}
	other := string(pub.DestX)
	if _, err := pf.Svc.UpdateVariant("tim", v.ID, service.VariantInput{Destination: &other}); err == nil {
		t.Fatal("changing the destination is refused")
	}
	ds2 := string(pub.DestBluesky)
	if _, err := pf.Svc.CreateVariant("tim", service.VariantInput{Destination: &ds2, AccountID: &a.ID}); err == nil {
		t.Fatal("a telegram account on a bluesky post is refused")
	}
	// An error-level check blocks the approval.
	long := []pub.Part{{Text: strings.Repeat("a", 5000)}}
	bad := salestest.Must[service.VariantView](t)(pf.Svc.CreateVariant("tim", service.VariantInput{Destination: &ds, AccountID: &a.ID, Parts: &long}))
	if _, err := pf.Svc.ApproveVariant("tim", bad.ID, bad.Hash); !errors.As(err, &se) || se.Code != "checksFailed" {
		t.Fatalf("a post over the limit is not approved: %v", err)
	}
}

func TestPublisherPublishesDueVariants(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	a := pf.account(t, pub.DestTelegram)
	v := pf.approved(t, pub.DestTelegram, a.ID, "Hello channel")
	if res := pf.tick(t); res.Published != 1 || pf.conn.calls != 1 {
		t.Fatalf("tick %+v calls %d", res, pf.conn.calls)
	}
	got := pf.variant(t, v.ID)
	if got.Status != pub.StatusPublished || got.Result.URL != "https://example.social/@me/1" || got.Result.Steps["part:1"] == "" || got.Result.Attempts != 1 {
		t.Fatalf("published %+v", got)
	}
	if len(pf.pubs) != 1 || pf.pubs[0].URL != got.Result.URL || pf.pubs[0].VariantID != v.ID {
		t.Fatalf("the article heard of it: %+v", pf.pubs)
	}
	pf.tick(t)
	if pf.conn.calls != 1 {
		t.Fatal("a published post was published again")
	}
	if _, err := pf.Svc.UpdateVariant("tim", v.ID, service.VariantInput{Title: salestest.Str("x")}); err == nil {
		t.Fatal("a published post is not edited")
	}
}

func TestPublisherWaitsForTheScheduledTime(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	a := pf.account(t, pub.DestTelegram)
	v := pf.approved(t, pub.DestTelegram, a.ID, "Later")
	salestest.Must[service.VariantView](t)(pf.Svc.ScheduleVariant("tim", v.ID, salestest.Today.Add(2*time.Hour).Format(time.RFC3339)))
	pf.tick(t)
	if pf.conn.calls != 0 {
		t.Fatal("published before its time")
	}
	*pf.now = salestest.Today.Add(2*time.Hour + time.Minute)
	pf.tick(t)
	if pf.conn.calls != 1 {
		t.Fatal("not published at its time")
	}
}

func TestPublisherRetriesTemporaryFailuresAndResumes(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	pf.Svc.Publish.MaxAttempts = 3
	a := pf.account(t, pub.DestTelegram)
	temp := &content.Failure{Temporary: true, RetryAfter: 10 * time.Minute, Message: "telegram: 429 Too Many Requests"}
	pf.conn.fail = []error{temp, temp, temp}
	v := pf.approved(t, pub.DestTelegram, a.ID, "one")
	if res := pf.tick(t); res.Retrying != 1 {
		t.Fatalf("tick %+v", res)
	}
	got := pf.variant(t, v.ID)
	want := salestest.Today.Add(10 * time.Minute).UTC().Format(time.RFC3339)
	if got.Status != pub.StatusApproved || got.Result.NextAttemptAt != want || got.Result.Steps["part:1"] == "" || !strings.Contains(got.Result.Error, "429") {
		t.Fatalf("retry follows Retry-After and keeps the steps: %+v", got.Result)
	}
	pf.tick(t)
	if pf.conn.calls != 1 {
		t.Fatal("retried before Retry-After")
	}
	*pf.now = salestest.Today.Add(11 * time.Minute)
	pf.tick(t)
	if pf.conn.calls != 2 || pf.conn.steps[1]["part:1"] == "" {
		t.Fatalf("the second attempt sees the first part's step: %+v", pf.conn.steps)
	}
	*pf.now = salestest.Today.Add(2 * time.Hour)
	res := pf.tick(t)
	got = pf.variant(t, v.ID)
	if res.Failed != 1 || got.Status != pub.StatusFailed || got.Result.Attempts != 3 || !strings.Contains(got.Result.Error, "tried 3 times") {
		t.Fatalf("after the last attempt it fails: %+v %+v", res, got.Result)
	}
	bell := pf.Svc.Notifications("tim", true).Notifications
	if len(bell) != 1 || bell[0].Kind != model.NotifyContent || bell[0].VariantID != v.ID {
		t.Fatalf("the bell tells once: %+v", bell)
	}
	pf.conn.fail = nil
	r := salestest.Must[service.VariantView](t)(pf.Svc.RetryVariant("tim", v.ID))
	if r.Status != pub.StatusApproved || r.IdempotencyKey != v.IdempotencyKey || r.Result.Steps["part:1"] == "" {
		t.Fatalf("retry %+v", r)
	}
	pf.tick(t)
	if got := pf.variant(t, v.ID); got.Status != pub.StatusPublished {
		t.Fatalf("after retry %+v", got)
	}
}

func TestPublisherStopsOnPermanentAndExpired(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	a := pf.account(t, pub.DestTelegram)
	pf.conn.fail = []error{content.Permanent("telegram: 400 chat not found")}
	v := pf.approved(t, pub.DestTelegram, a.ID, "x")
	pf.tick(t)
	got := pf.variant(t, v.ID)
	if got.Status != pub.StatusFailed || !strings.Contains(got.Result.Error, "chat not found") || got.Result.Attempts != 1 {
		t.Fatalf("a permanent failure stops at once: %+v", got)
	}

	pf.conn.fail = []error{nil, &content.Failure{Expired: true, Message: "telegram: 401 Unauthorized"}}
	w := pf.approved(t, pub.DestTelegram, a.ID, "y")
	salestest.Must[service.VariantView](t)(pf.Svc.ScheduleVariant("tim", w.ID, salestest.Today.Add(time.Minute).Format(time.RFC3339)))
	z := pf.approved(t, pub.DestTelegram, a.ID, "z")
	salestest.Must[service.VariantView](t)(pf.Svc.ScheduleVariant("tim", z.ID, salestest.Today.Add(time.Hour).Format(time.RFC3339)))
	*pf.now = salestest.Today.Add(2 * time.Minute)
	pf.tick(t)
	got = pf.variant(t, w.ID)
	accts := pf.Svc.ContentAccounts()
	if got.Status != pub.StatusFailed || got.Result.ErrorCode != "expired" || accts[0].State != pub.AccountExpired {
		t.Fatalf("an expired token fails the post and the account: %+v %+v", got.Result, accts[0])
	}
	subjects := ""
	for _, n := range pf.Svc.Notifications("tim", true).Notifications {
		subjects += n.Subject + "\n"
	}
	if !strings.Contains(subjects, "disconnected") {
		t.Fatalf("the bell says the account is disconnected:\n%s", subjects)
	}
	*pf.now = salestest.Today.Add(2 * time.Hour)
	calls := pf.conn.calls
	pf.tick(t)
	if pf.conn.calls != calls {
		t.Fatal("a post to an expired account was tried")
	}
	if got := pf.variant(t, z.ID); got.Status != pub.StatusScheduled || got.Result.Attempts != 0 {
		t.Fatalf("waits: %+v", got)
	}
}

func stateOf(u string) string {
	i := strings.Index(u, "state=") + len("state=")
	return u[i : i+strings.Index(u[i:], "&")]
}

func TestOAuthConnectRefreshAndExpiry(t *testing.T) {
	pf := newPublish(t, pub.DestMastodon)
	ctx := context.Background()
	u := salestest.Must[string](t)(pf.Svc.ConnectAccount(ctx, "tim", pub.DestMastodon, "https://am.example/cb", "mastodon.social", ""))
	if !strings.Contains(u, "instance=https://mastodon.social") || !strings.Contains(u, "code_challenge=") {
		t.Fatalf("auth url %s", u)
	}
	state := stateOf(u)
	if _, err := pf.Svc.FinishAccount(ctx, "kvaps", pub.DestMastodon, state, "c"); err == nil {
		t.Fatal("a sign-in finished by someone else is refused")
	}
	if _, err := pf.Svc.FinishAccount(ctx, "tim", pub.DestMastodon, state, "c"); err == nil {
		t.Fatal("a state is used once")
	}
	state = stateOf(salestest.Must[string](t)(pf.Svc.ConnectAccount(ctx, "tim", pub.DestMastodon, "https://am.example/cb", "https://mastodon.social", "")))
	a := salestest.Must[service.AccountView](t)(pf.Svc.FinishAccount(ctx, "tim", pub.DestMastodon, state, "code1"))
	if a.Name != "Timur" || a.Instance != "https://mastodon.social" || a.MaxCharacters != 1000 || a.SecretRef == "" || a.StateNow != pub.AccountOK {
		t.Fatalf("account %+v", a)
	}
	st, err := os.Stat(pf.secrets.Path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secrets file %v %v", st, err)
	}
	if raw, _ := os.ReadFile(pf.secrets.Path); !bytes.Contains(raw, []byte("tok-code1")) {
		t.Fatal("the token is stored in the secrets file")
	}
	if res := pf.tick(t); pf.conn.refreshed != 1 || res.Refreshed != 1 {
		t.Fatalf("refresh %d %+v", pf.conn.refreshed, res)
	}
	if c := salestest.Must[content.Credentials](t)(pf.secrets.Get(ctx, a.SecretRef)); c.AccessToken != "fresh" {
		t.Fatalf("renewed credentials %+v", c)
	}
	// Seven days before the refresh token ends the bell asks once.
	*pf.now = salestest.Today.Add(54 * 24 * time.Hour)
	pf.tick(t)
	pf.tick(t)
	n := 0
	for _, x := range pf.Svc.Notifications("tim", true).Notifications {
		if strings.HasPrefix(x.Subject, "Reconnect Timur") {
			n++
		}
	}
	if n != 1 || pf.Svc.ContentAccounts()[0].StateNow != pub.AccountExpiring {
		t.Fatalf("expiring told %d times; %+v", n, pf.Svc.ContentAccounts()[0])
	}
	if err := pf.Svc.DeleteAccount(ctx, "tim", a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pf.secrets.Get(ctx, a.SecretRef); !errors.Is(err, content.ErrNoSecret) {
		t.Fatalf("secret left behind: %v", err)
	}
}

func TestHandedOffPostIsFollowedToTheEnd(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	pf.conn.handoff = true
	pf.conn.follow = []bool{false, true}
	a := pf.account(t, pub.DestTelegram)
	v := pf.approved(t, pub.DestTelegram, a.ID, "pr")
	pf.tick(t)
	if got := pf.variant(t, v.ID); got.Status != pub.StatusHandedOff || got.Result.Handoff == "" {
		t.Fatalf("handed off %+v", got)
	}
	pf.tick(t)
	if got := pf.variant(t, v.ID); got.Status != pub.StatusPublished || got.Result.URL != "https://aenix.io/blog/x/" {
		t.Fatalf("followed %+v", got)
	}
}

func TestMarkPublishedByHand(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	ds := string(pub.DestHN)
	v := salestest.Must[service.VariantView](t)(pf.Svc.CreateVariant("tim", service.VariantInput{Destination: &ds, ArticleID: salestest.Str("a1"),
		Fields: &map[string]string{"title": "Running Kubernetes on three Raspberry Pis", "url": "https://aenix.io/blog/pi/"}}))
	if _, err := pf.Svc.MarkPublished("tim", v.ID, "https://news.ycombinator.com/item?id=1"); err == nil {
		t.Fatal("a draft is approved before it is posted")
	}
	salestest.Must[service.VariantView](t)(pf.Svc.ApproveVariant("tim", v.ID, v.Hash))
	if _, err := pf.Svc.MarkPublished("tim", v.ID, "not a url"); err == nil {
		t.Fatal("a pasted address must be a URL")
	}
	got := salestest.Must[service.VariantView](t)(pf.Svc.MarkPublished("tim", v.ID, "https://news.ycombinator.com/item?id=1"))
	if got.Status != pub.StatusPublished || len(pf.pubs) != 1 {
		t.Fatalf("marked %+v %v", got, pf.pubs)
	}
}

func TestResumableUploadIntoTheBlobStore(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.White)
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	data := buf.Bytes()
	size := int64(len(data))
	up := salestest.Must[service.UploadState](t)(pf.Svc.StartUpload("tim", "cover.png", "", size))
	if up.Type != "image/png" {
		t.Fatalf("type from the name: %+v", up)
	}
	half := len(data) / 2
	if st := salestest.Must[service.UploadState](t)(pf.Svc.PutChunk("tim", up.ID, 0, size, bytes.NewReader(data[:half]))); st.Offset != int64(half) {
		t.Fatalf("offset %d", st.Offset)
	}
	if _, err := pf.Svc.FinishUpload("tim", up.ID); err == nil {
		t.Fatal("an incomplete upload does not finish")
	}
	if _, err := pf.Svc.PutChunk("tim", up.ID, int64(half+5), size, bytes.NewReader(data[half+5:])); err == nil {
		t.Fatal("a gap is refused")
	}
	if _, err := pf.Svc.UploadOffset("kvaps", up.ID); err == nil {
		t.Fatal("another user's upload is not theirs")
	}
	if st := salestest.Must[service.UploadState](t)(pf.Svc.PutChunk("tim", up.ID, int64(half-3), size, bytes.NewReader(data[half-3:]))); st.Offset != size {
		t.Fatalf("a resent chunk is merged: offset %d", st.Offset)
	}
	m := salestest.Must[pub.Media](t)(pf.Svc.FinishUpload("tim", up.ID))
	if !blobstore.ValidSHA(m.SHA) || m.Width != 40 || m.Height != 30 || m.Size != size || !pf.Svc.Files.Has(m.SHA) {
		t.Fatalf("media %+v", m)
	}
}

func TestVideoPublishMakesAYouTubeVariant(t *testing.T) {
	pf := newPublish(t, pub.DestYouTube)
	a := pf.account(t, pub.DestYouTube)
	v := salestest.Must[pub.Video](t)(pf.Svc.CreateVideo("tim", service.VideoInput{File: &pub.Media{SHA: strings.Repeat("a", 64), Name: "talk.mp4", Type: "video/mp4"},
		Description: salestest.Str("A talk."), Chapters: &[]pub.Chapter{{At: "0:00", Title: "Intro"}, {At: "1:00", Title: "Body"}, {At: "2:30", Title: "End"}}}))
	if v.Title != "talk" || v.Privacy != "private" || v.Category != "28" {
		t.Fatalf("defaults %+v", v)
	}
	x := salestest.Must[service.VariantView](t)(pf.Svc.PublishVideo("tim", v.ID, a.ID, ""))
	if x.Destination != pub.DestYouTube || x.VideoID != v.ID || x.Title != "talk" || !strings.Contains(x.Parts[0].Text, "00:00 Intro") {
		t.Fatalf("variant %+v", x)
	}
	if ok := salestest.Must[service.VariantView](t)(pf.Svc.ApproveVariant("tim", x.ID, x.Hash)); !ok.Approved() {
		t.Fatalf("approved %+v", ok)
	}
	salestest.Must[pub.Video](t)(pf.Svc.UpdateVideo("tim", v.ID, service.VideoInput{Title: salestest.Str("The talk")}))
	if again := pf.variant(t, x.ID); again.Approved() || again.Status != pub.StatusNeedsApproval || again.Title != "The talk" {
		t.Fatalf("editing the video drops the approval: %+v", again)
	}
}

func TestCalendarBatchAndTheClaudeTask(t *testing.T) {
	pf := newPublish(t, pub.DestTelegram)
	a := pf.account(t, pub.DestTelegram)
	salestest.Must[service.AccountView](t)(pf.Svc.UpdateAccount("tim", a.ID, service.AccountInput{Slots: &[]pub.Slot{{Weekday: 2, Time: "09:30"}}}))
	if _, err := pf.Svc.UpdateAccount("tim", a.ID, service.AccountInput{Slots: &[]pub.Slot{{Weekday: 9, Time: "25:00"}}}); err == nil {
		t.Fatal("a bad slot is refused")
	}
	vs := salestest.Must[[]service.VariantView](t)(pf.Svc.CreateVariants("tim", service.BatchInput{ArticleID: "a1", Lang: "en",
		Original: "First paragraph.\n\nSecond paragraph.", Targets: []service.BatchTarget{{Destination: "telegram"}, {Destination: "bluesky"}, {Destination: "hn"}}}))
	// A short article fits one Bluesky post: the title as the hook and the
	// lead under it (pub.SeedFor), not one post per paragraph.
	if len(vs) != 3 || vs[0].AccountID != a.ID || len(vs[1].Parts) != 1 || vs[1].Parts[0].Text != "First paragraph.\n\nSecond paragraph." || len(vs[0].Parts) != 1 || vs[0].ID == vs[1].ID {
		t.Fatalf("batch %+v", vs)
	}
	salestest.Must[service.VariantView](t)(pf.Svc.ScheduleVariant("tim", vs[0].ID, "2026-12-04T10:00:00Z"))
	c := salestest.Must[service.Calendar](t)(pf.Svc.Calendar("2026-12-01", "2026-12-07"))
	if len(c.Days) != 7 || len(c.Slots) != 1 || c.Slots[0].Time != "09:30" {
		t.Fatalf("calendar %+v", c)
	}
	if len(c.Days[3].Variants) != 1 || c.Days[3].Variants[0].ID != vs[0].ID {
		t.Fatalf("the 4th holds the scheduled post: %+v", c.Days[3])
	}
	if _, err := pf.Svc.Calendar("2026-12-01", "2027-03-01"); err == nil {
		t.Fatal("more than two months is refused")
	}
	if _, err := pf.Svc.WriteVariants("tim", "a1", []string{vs[0].ID}); err == nil {
		t.Fatal("without the task queue the write is refused in plain words")
	}
	var lines []string
	pf.Svc.Publish.Articles.VariantsTask = func(_, _ string, _ []string, l []string) (string, error) {
		lines = l
		return "task-1", nil
	}
	id := salestest.Must[string](t)(pf.Svc.WriteVariants("tim", "a1", []string{vs[0].ID, vs[1].ID}))
	if id != "task-1" || len(lines) != 2 || !strings.Contains(lines[1], "Bluesky") {
		t.Fatalf("task %s %v", id, lines)
	}
	// The article changed since: the variant says so.
	pf.Svc.Publish.Articles.Text = func(string, string) (string, string, bool) { return "new text", "h2", true }
	vs2 := salestest.Must[[]service.VariantView](t)(pf.Svc.CreateVariants("tim", service.BatchInput{ArticleID: "a1", Targets: []service.BatchTarget{{Destination: "telegram"}}}))
	if vs2[0].Original != "new text" || vs2[0].Stale {
		t.Fatalf("fresh from the article %+v", vs2[0])
	}
	pf.Svc.Publish.Articles.Text = func(string, string) (string, string, bool) { return "newer", "h3", true }
	if v := pf.variant(t, vs2[0].ID); !v.Stale {
		t.Fatal("stale after the article changed")
	}
	reset := salestest.Must[service.VariantView](t)(pf.Svc.ResetVariant("tim", vs2[0].ID))
	if reset.Stale || reset.Parts[0].Text != "newer" {
		t.Fatalf("reset %+v", reset)
	}
}
