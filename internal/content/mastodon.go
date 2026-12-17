package content

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Mastodon publishes statuses on the account's own instance. There is no
// central developer program: the service registers itself on each
// instance (POST /api/v1/apps) when the owner connects an account there.
// Requests: docs.joinmastodon.org/methods/apps, /oauth, /statuses, /media
// and /instance ([MA-STATUS], [MA-MEDIA] in docs/research/crossposting.md).
type Mastodon struct {
	cfg MastodonConfig
	c   Client

	mu   sync.Mutex
	apps map[string]mastoApp
}

// MastodonConfig configures the Mastodon connector.
type MastodonConfig struct {
	HTTP *http.Client
	Now  func() time.Time
	// Website is the service's address the instance shows with the app.
	Website string
	// PollInterval and PollTimeout bound the wait for an attachment the
	// instance processes asynchronously (202 → GET /api/v1/media/:id).
	PollInterval time.Duration
	PollTimeout  time.Duration
}

// MastodonScopes are what the service asks of an instance.
const MastodonScopes = "read:accounts write:statuses write:media"

type mastoApp struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// NewMastodon is the Mastodon connector.
func NewMastodon(cfg MastodonConfig) *Mastodon {
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.PollTimeout <= 0 {
		cfg.PollTimeout = 5 * time.Minute
	}
	return &Mastodon{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}, apps: map[string]mastoApp{}}
}

// Destination is mastodon.
func (m *Mastodon) Destination() model.Destination { return model.DestMastodon }

// MastodonInstance normalizes an instance to its https origin.
func MastodonInstance(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", Permanent("mastodon: name the instance, e.g. mastodon.social")
	}
	if strings.HasPrefix(s, "@") || strings.Count(s, "@") == 1 && !strings.Contains(s, "://") {
		// user@instance or @user@instance: take the instance.
		s = s[strings.LastIndex(s, "@")+1:]
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", Permanent("mastodon: %q is not an instance address", s)
	}
	return u.Scheme + "://" + u.Host, nil
}

func (m *Mastodon) appKey(instance, redirect string) string { return instance + " " + redirect }

// AuthURL registers the service on the instance and returns its sign-in
// page. challenge is not used: Mastodon's flow here is the plain code
// grant with the app's secret.
func (m *Mastodon) AuthURL(ctx context.Context, state, redirect, _, instance string) (string, error) {
	inst, err := MastodonInstance(instance)
	if err != nil {
		return "", err
	}
	app, err := m.register(ctx, inst, redirect)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", app.ClientID)
	q.Set("redirect_uri", redirect)
	q.Set("scope", MastodonScopes)
	q.Set("state", state)
	return inst + "/oauth/authorize?" + q.Encode(), nil
}

func (m *Mastodon) register(ctx context.Context, inst, redirect string) (mastoApp, error) {
	m.mu.Lock()
	app, ok := m.apps[m.appKey(inst, redirect)]
	m.mu.Unlock()
	if ok {
		return app, nil
	}
	body := map[string]string{"client_name": "aemarket", "redirect_uris": redirect, "scopes": MastodonScopes}
	if m.cfg.Website != "" {
		body["website"] = m.cfg.Website
	}
	if _, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodPost, URL: inst + "/api/v1/apps", JSON: body}, &app); err != nil {
		return app, err
	}
	if app.ClientID == "" || app.ClientSecret == "" {
		return app, Permanent("mastodon: %s registered the app without a client id or secret", inst)
	}
	m.mu.Lock()
	m.apps[m.appKey(inst, redirect)] = app
	m.mu.Unlock()
	return app, nil
}

// Exchange trades the code for a token and reads the account and the
// instance's post limit.
func (m *Mastodon) Exchange(ctx context.Context, code, redirect, _, instance string) (Credentials, Identity, error) {
	var cr Credentials
	var id Identity
	inst, err := MastodonInstance(instance)
	if err != nil {
		return cr, id, err
	}
	m.mu.Lock()
	app, ok := m.apps[m.appKey(inst, redirect)]
	m.mu.Unlock()
	if !ok {
		return cr, id, Permanent("mastodon: this sign-in was started before a restart of the service; connect the account again")
	}
	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("client_id", app.ClientID)
	form.Set("client_secret", app.ClientSecret)
	form.Set("redirect_uri", redirect)
	form.Set("scope", MastodonScopes)
	var tok struct {
		AccessToken string `json:"access_token"`
		Scope       string `json:"scope"`
	}
	if _, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodPost, URL: inst + "/oauth/token", Form: form,
		Secrets: []string{app.ClientSecret, code}}, &tok); err != nil {
		return cr, id, err
	}
	if tok.AccessToken == "" {
		return cr, id, Permanent("mastodon: %s gave no access token", inst)
	}
	cr = Credentials{AccessToken: tok.AccessToken, Values: map[string]string{"client_id": app.ClientID, "client_secret": app.ClientSecret, "instance": inst}}
	auth := http.Header{"Authorization": {"Bearer " + tok.AccessToken}}
	var acct struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
		URL         string `json:"url"`
	}
	if _, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodGet, URL: inst + "/api/v1/accounts/verify_credentials", Header: auth,
		Secrets: []string{tok.AccessToken}}, &acct); err != nil {
		return cr, id, err
	}
	var info struct {
		Domain        string `json:"domain"`
		Configuration struct {
			Statuses struct {
				MaxCharacters int `json:"max_characters"`
			} `json:"statuses"`
		} `json:"configuration"`
	}
	if _, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodGet, URL: inst + "/api/v2/instance", Header: auth,
		Secrets: []string{tok.AccessToken}}, &info); err != nil {
		return cr, id, err
	}
	domain := info.Domain
	if domain == "" {
		domain = strings.TrimPrefix(strings.TrimPrefix(inst, "https://"), "http://")
	}
	name := acct.DisplayName
	if name == "" {
		name = acct.Username
	}
	scopes := strings.Fields(tok.Scope)
	if len(scopes) == 0 {
		scopes = strings.Fields(MastodonScopes)
	}
	id = Identity{RemoteID: acct.ID, Name: name, Handle: "@" + acct.Username + "@" + domain, URL: acct.URL, Instance: inst,
		MaxCharacters: info.Configuration.Statuses.MaxCharacters, Scopes: scopes}
	return cr, id, nil
}

// Publish posts the parts as a thread: each attachment uploaded with its
// alt text, each status with an Idempotency-Key of the variant and the
// part, chained by in_reply_to_id.
func (m *Mastodon) Publish(ctx context.Context, r Request) (Published, error) {
	var out Published
	inst := r.Account.Instance
	if inst == "" {
		inst = r.Credentials.Value("instance")
	}
	inst, err := MastodonInstance(inst)
	if err != nil {
		return out, err
	}
	tok := r.Credentials.AccessToken
	if tok == "" {
		return out, &Failure{Expired: true, Message: "mastodon: the account has no token; connect it again"}
	}
	if len(r.Variant.Parts) == 0 {
		return out, Permanent("mastodon: the post has no text")
	}
	auth := func() http.Header { return http.Header{"Authorization": {"Bearer " + tok}} }
	prev := ""
	for i, p := range r.Variant.Parts {
		step := "part:" + strconv.Itoa(i+1)
		if v, ok := r.Done(step); ok {
			sid, surl, _ := strings.Cut(v, "|")
			prev = sid
			if i == 0 {
				out.RemoteID, out.URL = sid, surl
			}
			continue
		}
		var mediaIDs []string
		for _, md := range p.Media {
			mid, err := m.upload(ctx, inst, tok, &r, md)
			if err != nil {
				return out, err
			}
			mediaIDs = append(mediaIDs, mid)
		}
		body := map[string]any{"status": p.Text}
		if len(mediaIDs) > 0 {
			body["media_ids"] = mediaIDs
		}
		if prev != "" {
			body["in_reply_to_id"] = prev
		}
		if s := r.Variant.Field("spoiler_text"); s != "" {
			body["spoiler_text"] = s
		}
		if s := r.Variant.Field("visibility"); s != "" {
			body["visibility"] = s
		}
		lang := r.Variant.Field("language")
		if lang == "" {
			lang = r.Variant.Lang
		}
		if lang != "" {
			body["language"] = lang
		}
		if p.Poll != nil && len(p.Poll.Options) > 0 {
			body["poll"] = map[string]any{"options": p.Poll.Options, "expires_in": p.Poll.Minutes * 60}
		}
		h := auth()
		h.Set("Idempotency-Key", r.Variant.IdempotencyKey+":"+strconv.Itoa(i+1))
		var st struct {
			ID  string `json:"id"`
			URL string `json:"url"`
		}
		if _, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodPost, URL: inst + "/api/v1/statuses", Header: h, JSON: body,
			Secrets: []string{tok}}, &st); err != nil {
			return out, err
		}
		if st.ID == "" {
			return out, Permanent("mastodon: the instance answered without a status id")
		}
		if err := r.Save(step, st.ID+"|"+st.URL); err != nil {
			return out, err
		}
		prev = st.ID
		if i == 0 {
			out.RemoteID, out.URL = st.ID, st.URL
		}
	}
	return out, nil
}

// upload sends one attachment (POST /api/v2/media) and waits until the
// instance has processed it.
func (m *Mastodon) upload(ctx context.Context, inst, tok string, r *Request, md model.Media) (string, error) {
	step := "media:" + md.SHA
	if v, ok := r.Done(step); ok {
		return v, nil
	}
	data, err := ReadAll(r.Media, md.SHA, 100<<20)
	if err != nil {
		return "", err
	}
	fields := [][2]string{}
	if md.Alt != "" {
		fields = append(fields, [2]string{"description", md.Alt})
	}
	if md.Focus != "" {
		fields = append(fields, [2]string{"focus", md.Focus})
	}
	name := md.Name
	if name == "" {
		name = "file"
	}
	body, ctype, err := cMultipart(fields, []cFile{{Field: "file", Name: cBaseName(name), Type: md.Type, Data: data}})
	if err != nil {
		return "", err
	}
	var att struct {
		ID  string  `json:"id"`
		URL *string `json:"url"`
	}
	resp, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodPost, URL: inst + "/api/v2/media",
		Header: http.Header{"Authorization": {"Bearer " + tok}}, Body: body, ContentType: ctype, Secrets: []string{tok}}, &att)
	if err != nil {
		return "", err
	}
	if att.ID == "" {
		return "", Permanent("mastodon: the instance answered the upload without an id")
	}
	if resp.Status == http.StatusAccepted {
		if err := m.waitMedia(ctx, inst, tok, att.ID); err != nil {
			return "", err
		}
	}
	if err := r.Save(step, att.ID); err != nil {
		return "", err
	}
	return att.ID, nil
}

func (m *Mastodon) waitMedia(ctx context.Context, inst, tok, id string) error {
	deadline := m.c.now().Add(m.cfg.PollTimeout)
	for {
		resp, err := m.c.Do(ctx, Call{Service: "mastodon", Method: http.MethodGet, URL: inst + "/api/v1/media/" + url.PathEscape(id),
			Header: http.Header{"Authorization": {"Bearer " + tok}}, Secrets: []string{tok}}, nil)
		if err != nil {
			return err
		}
		if resp.Status == http.StatusOK {
			return nil
		}
		if m.c.now().After(deadline) {
			return &Failure{Temporary: true, Message: "mastodon: the instance is still processing the attachment"}
		}
		select {
		case <-ctx.Done():
			return &Failure{Temporary: true, Message: "mastodon: " + ctx.Err().Error()}
		case <-time.After(m.cfg.PollInterval):
		}
	}
}

// cFile is one file of a multipart form.
type cFile struct {
	Field string
	Name  string
	Type  string
	Data  []byte
}

// cMultipart builds a multipart/form-data body: the fields in order, then
// the files.
func cMultipart(fields [][2]string, files []cFile) (io.Reader, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, "", err
		}
	}
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, f.Field, f.Name))
		ct := f.Type
		if ct == "" {
			ct = "application/octet-stream"
		}
		h.Set("Content-Type", ct)
		pw, err := w.CreatePart(h)
		if err != nil {
			return nil, "", err
		}
		if _, err := pw.Write(f.Data); err != nil {
			return nil, "", err
		}
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return &buf, w.FormDataContentType(), nil
}

// cBaseName is the last element of a slash path.
func cBaseName(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}
