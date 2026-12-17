package content

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Bluesky writes app.bsky.feed.post records into the account's repository
// through its PDS, logged in with an app password the owner created
// ([BS-POSTS], [BS-LEX] in docs/research/crossposting.md). Facets carry the
// links, mentions and tags with UTF-8 byte offsets; a link card is built
// by the service, since the network does not fetch it.
type Bluesky struct {
	cfg BlueskyConfig
	c   Client
}

// BlueskyConfig configures the Bluesky connector.
type BlueskyConfig struct {
	HTTP *http.Client
	Now  func() time.Time
	// Service is the default PDS (https://bsky.social) for an account that
	// names none.
	Service string
}

// NewBluesky is the Bluesky connector.
func NewBluesky(cfg BlueskyConfig) *Bluesky {
	if cfg.Service == "" {
		cfg.Service = "https://bsky.social"
	}
	return &Bluesky{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is bluesky.
func (b *Bluesky) Destination() model.Destination { return model.DestBluesky }

type bsSession struct {
	DID        string `json:"did"`
	Handle     string `json:"handle"`
	AccessJwt  string `json:"accessJwt"`
	RefreshJwt string `json:"refreshJwt"`
}

func (b *Bluesky) service(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if s == "" {
		return strings.TrimRight(b.cfg.Service, "/")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	return s
}

// jwtExpiry reads the exp claim of a JWT; zero when it has none.
func jwtExpiry(tok string) time.Time {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return time.Time{}
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return time.Time{}
	}
	var c struct {
		Exp int64 `json:"exp"`
	}
	if json.Unmarshal(raw, &c) != nil || c.Exp == 0 {
		return time.Time{}
	}
	return time.Unix(c.Exp, 0).UTC()
}

// credentials keep the app password with the session: when the refresh
// token runs out, the connector logs in again, so the account never needs
// the owner (RefreshExpiresAt stays zero).
func (b *Bluesky) credentials(svc, password string, s bsSession) Credentials {
	return Credentials{AccessToken: s.AccessJwt, RefreshToken: s.RefreshJwt, ExpiresAt: jwtExpiry(s.AccessJwt),
		Values: map[string]string{"service": svc, "did": s.DID, "handle": s.Handle, "app_password": password}}
}

func (b *Bluesky) createSession(ctx context.Context, svc, ident, password string) (bsSession, error) {
	var s bsSession
	_, err := b.c.Do(ctx, Call{Service: "bluesky", Method: http.MethodPost, URL: svc + "/xrpc/com.atproto.server.createSession",
		JSON: map[string]string{"identifier": ident, "password": password}, Secrets: []string{password}}, &s)
	if f, ok := AsFailure(err); ok && f.Status == http.StatusUnauthorized {
		f.Expired = true
		f.Message = "bluesky: the handle or the app password is not accepted; create a new app password and connect again"
	}
	return s, err
}

// Connect logs in with the handle and the app password.
func (b *Bluesky) Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error) {
	handle := strings.TrimPrefix(strings.TrimSpace(values["handle"]), "@")
	pw := strings.TrimSpace(values["app_password"])
	if handle == "" || pw == "" {
		return Credentials{}, Identity{}, Permanent("bluesky: give the handle and an app password")
	}
	svc := b.service(values["service"])
	s, err := b.createSession(ctx, svc, handle, pw)
	if err != nil {
		return Credentials{}, Identity{}, err
	}
	return b.credentials(svc, pw, s), Identity{RemoteID: s.DID, Name: s.Handle, Handle: "@" + s.Handle,
		URL: "https://bsky.app/profile/" + s.Handle, Instance: svc}, nil
}

// Refresh renews the session with the refresh token, or logs in again
// with the app password when the refresh token is no longer accepted.
func (b *Bluesky) Refresh(ctx context.Context, _ model.Account, c Credentials) (Credentials, error) {
	svc := b.service(c.Value("service"))
	pw := c.Value("app_password")
	if c.RefreshToken != "" {
		var s bsSession
		_, err := b.c.Do(ctx, Call{Service: "bluesky", Method: http.MethodPost, URL: svc + "/xrpc/com.atproto.server.refreshSession",
			Header: http.Header{"Authorization": {"Bearer " + c.RefreshToken}}, Secrets: []string{c.RefreshToken, pw}}, &s)
		if err == nil {
			return b.credentials(svc, pw, s), nil
		}
		if f, ok := AsFailure(err); ok && f.Temporary {
			return c, err
		}
	}
	if pw == "" {
		return c, &Failure{Expired: true, Message: "bluesky: the session ended; connect the account again"}
	}
	ident := c.Value("did")
	if ident == "" {
		ident = c.Value("handle")
	}
	s, err := b.createSession(ctx, svc, ident, pw)
	if err != nil {
		return c, err
	}
	return b.credentials(svc, pw, s), nil
}

type bsRef struct {
	URI string `json:"uri"`
	CID string `json:"cid"`
}

// bsSessionCall runs one call with the access token, and once more after a
// refresh when the PDS says the token expired.
type bsConn struct {
	b    *Bluesky
	svc  string
	cred Credentials
	acct model.Account
}

func (k *bsConn) do(ctx context.Context, call Call, out any) error {
	for attempt := 0; ; attempt++ {
		c := call
		c.Header = http.Header{}
		for h, v := range call.Header {
			c.Header[h] = v
		}
		c.Header.Set("Authorization", "Bearer "+k.cred.AccessToken)
		c.Secrets = append(append([]string(nil), call.Secrets...), k.cred.AccessToken, k.cred.RefreshToken, k.cred.Value("app_password"))
		if call.Body != nil && attempt > 0 {
			if br, ok := call.Body.(*bytes.Reader); ok {
				_, _ = br.Seek(0, 0)
			}
		}
		resp, err := k.b.c.Do(ctx, c, out)
		if err == nil {
			return nil
		}
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(resp.Body, &e)
		expired := e.Error == "ExpiredToken" || e.Error == "InvalidToken"
		if f, ok := AsFailure(err); ok && f.Status == http.StatusUnauthorized {
			expired = true
		}
		if !expired || attempt > 0 {
			if f, ok := AsFailure(err); ok && e.Error != "" {
				f.Code = e.Error
				if expired {
					f.Expired = true
				}
			}
			return err
		}
		cred, rerr := k.b.Refresh(ctx, k.acct, k.cred)
		if rerr != nil {
			return rerr
		}
		k.cred = cred
	}
}

// Publish posts the parts as a thread, then the first comment as a reply
// to the first post.
func (b *Bluesky) Publish(ctx context.Context, r Request) (Published, error) {
	var out Published
	svc := b.service(r.Credentials.Value("service"))
	if r.Credentials.Value("service") == "" && r.Account.Instance != "" {
		svc = b.service(r.Account.Instance)
	}
	did := r.Credentials.Value("did")
	if did == "" {
		did = r.Account.RemoteID
	}
	handle := r.Credentials.Value("handle")
	if handle == "" {
		handle = strings.TrimPrefix(r.Account.Handle, "@")
	}
	if r.Credentials.AccessToken == "" && r.Credentials.Value("app_password") == "" {
		return out, &Failure{Expired: true, Message: "bluesky: the account has no session; connect it again"}
	}
	if len(r.Variant.Parts) == 0 {
		return out, Permanent("bluesky: the post has no text")
	}
	k := &bsConn{b: b, svc: svc, cred: r.Credentials, acct: r.Account}
	if k.cred.AccessToken == "" || (!k.cred.ExpiresAt.IsZero() && k.cred.ExpiresAt.Before(b.c.now().Add(time.Minute))) {
		cred, err := b.Refresh(ctx, r.Account, k.cred)
		if err != nil {
			return out, err
		}
		k.cred = cred
		if did == "" {
			did = cred.Value("did")
		}
	}
	langs := []string{}
	for _, l := range strings.Split(r.Variant.Field("langs"), ",") {
		if l = strings.TrimSpace(l); l != "" && len(langs) < 3 {
			langs = append(langs, l)
		}
	}
	if len(langs) == 0 && r.Variant.Lang != "" {
		langs = []string{r.Variant.Lang}
	}
	var root, parent *bsRef
	for i, p := range r.Variant.Parts {
		step := "part:" + strconv.Itoa(i+1)
		if v, ok := r.Done(step); ok {
			uri, cid, _ := strings.Cut(v, "|")
			ref := &bsRef{URI: uri, CID: cid}
			if root == nil {
				root = ref
			}
			parent = ref
			continue
		}
		embed, err := b.embed(ctx, k, &r, p, i == 0)
		if err != nil {
			return out, err
		}
		ref, err := b.post(ctx, k, did, p.Text, langs, embed, root, parent)
		if err != nil {
			return out, err
		}
		if err := r.Save(step, ref.URI+"|"+ref.CID); err != nil {
			return out, err
		}
		if root == nil {
			root = ref
		}
		parent = ref
	}
	if c := strings.TrimSpace(r.Variant.FirstComment); c != "" {
		if _, ok := r.Done("comment"); !ok {
			ref, err := b.post(ctx, k, did, c, langs, nil, root, root)
			if err != nil {
				return out, err
			}
			if err := r.Save("comment", ref.URI+"|"+ref.CID); err != nil {
				return out, err
			}
		}
	}
	out.RemoteID = root.URI
	out.URL = "https://bsky.app/profile/" + handle + "/post/" + root.URI[strings.LastIndex(root.URI, "/")+1:]
	return out, nil
}

// embed is a part's images, or on the first part the link card (with the
// part's first image as its thumbnail).
func (b *Bluesky) embed(ctx context.Context, k *bsConn, r *Request, p model.Part, first bool) (map[string]any, error) {
	card := r.Variant.Field("card_url")
	if first && card != "" {
		ext := map[string]any{"uri": card, "title": r.Variant.Field("card_title"), "description": r.Variant.Field("card_description")}
		if len(p.Media) > 0 && p.Media[0].IsImage() {
			blob, err := b.blob(ctx, k, r, p.Media[0], 1<<20)
			if err != nil {
				return nil, err
			}
			ext["thumb"] = blob
		}
		return map[string]any{"$type": "app.bsky.embed.external", "external": ext}, nil
	}
	var imgs []map[string]any
	for _, md := range p.Media {
		if !md.IsImage() {
			continue
		}
		blob, err := b.blob(ctx, k, r, md, 2<<20)
		if err != nil {
			return nil, err
		}
		img := map[string]any{"image": blob, "alt": md.Alt}
		if md.Width > 0 && md.Height > 0 {
			img["aspectRatio"] = map[string]int{"width": md.Width, "height": md.Height}
		}
		imgs = append(imgs, img)
	}
	if len(imgs) == 0 {
		return nil, nil
	}
	return map[string]any{"$type": "app.bsky.embed.images", "images": imgs}, nil
}

// blob uploads a file (com.atproto.repo.uploadBlob) and returns its blob
// reference.
func (b *Bluesky) blob(ctx context.Context, k *bsConn, r *Request, md model.Media, max int64) (json.RawMessage, error) {
	step := "blob:" + md.SHA
	if v, ok := r.Done(step); ok {
		return json.RawMessage(v), nil
	}
	data, err := ReadAll(r.Media, md.SHA, max)
	if err != nil {
		return nil, err
	}
	var res struct {
		Blob json.RawMessage `json:"blob"`
	}
	if err := k.do(ctx, Call{Service: "bluesky", Method: http.MethodPost, URL: k.svc + "/xrpc/com.atproto.repo.uploadBlob",
		Body: bytes.NewReader(data), ContentType: md.Type}, &res); err != nil {
		return nil, err
	}
	if len(res.Blob) == 0 {
		return nil, Permanent("bluesky: the upload answered without a blob")
	}
	if err := r.Save(step, string(res.Blob)); err != nil {
		return nil, err
	}
	return res.Blob, nil
}

// facets are the rich-text annotations of a text; a mention whose handle
// does not resolve is left as plain text.
func (b *Bluesky) facets(ctx context.Context, k *bsConn, text string) ([]map[string]any, error) {
	var out []map[string]any
	for _, f := range model.BlueskyFacets(text) {
		var feat map[string]any
		switch f.Kind {
		case "link":
			feat = map[string]any{"$type": "app.bsky.richtext.facet#link", "uri": f.Value}
		case "tag":
			feat = map[string]any{"$type": "app.bsky.richtext.facet#tag", "tag": f.Value}
		case "mention":
			var res struct {
				DID string `json:"did"`
			}
			err := k.do(ctx, Call{Service: "bluesky", Method: http.MethodGet,
				URL: k.svc + "/xrpc/com.atproto.identity.resolveHandle?handle=" + url.QueryEscape(f.Value)}, &res)
			if err != nil {
				if fl, ok := AsFailure(err); ok && (fl.Temporary || fl.Expired) {
					return nil, err
				}
				continue
			}
			if res.DID == "" {
				continue
			}
			feat = map[string]any{"$type": "app.bsky.richtext.facet#mention", "did": res.DID}
		default:
			continue
		}
		out = append(out, map[string]any{"index": map[string]int{"byteStart": f.ByteStart, "byteEnd": f.ByteEnd}, "features": []any{feat}})
	}
	return out, nil
}

func (b *Bluesky) post(ctx context.Context, k *bsConn, did, text string, langs []string, embed map[string]any, root, parent *bsRef) (*bsRef, error) {
	rec := map[string]any{"$type": "app.bsky.feed.post", "text": text, "createdAt": b.c.now().UTC().Format("2006-01-02T15:04:05.000Z")}
	if len(langs) > 0 {
		rec["langs"] = langs
	}
	fs, err := b.facets(ctx, k, text)
	if err != nil {
		return nil, err
	}
	if len(fs) > 0 {
		rec["facets"] = fs
	}
	if embed != nil {
		rec["embed"] = embed
	}
	if root != nil && parent != nil {
		rec["reply"] = map[string]any{"root": root, "parent": parent}
	}
	var ref bsRef
	if err := k.do(ctx, Call{Service: "bluesky", Method: http.MethodPost, URL: k.svc + "/xrpc/com.atproto.repo.createRecord",
		JSON: map[string]any{"repo": did, "collection": "app.bsky.feed.post", "record": rec}}, &ref); err != nil {
		return nil, err
	}
	if ref.URI == "" {
		return nil, Permanent("bluesky: the post was written without a URI in the answer")
	}
	return &ref, nil
}
