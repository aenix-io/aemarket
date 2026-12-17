package content

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Facebook publishes to a Facebook Page through the Graph API
// (docs/research/crossposting.md, "Facebook Page"; [FB-POSTS], [FB-FEED]).
//
// The account holds the Page access token derived from a long-lived user
// token, which does not expire. When the signing-in person manages several
// Pages, the instance argument of the sign-in picks one by its id; without
// it the first Page Facebook lists is connected.
type Facebook struct {
	cfg FacebookConfig
	c   Client
}

// FacebookConfig is the Meta app and the endpoints.
type FacebookConfig struct {
	AppID     string
	AppSecret string
	// Version is the Graph API version, default FacebookVersion.
	Version string
	// DialogURL is https://www.facebook.com; GraphURL
	// https://graph.facebook.com; VideoURL https://graph-video.facebook.com.
	DialogURL string
	GraphURL  string
	VideoURL  string
	HTTP      *http.Client
	Now       func() time.Time
}

// FacebookVersion is the pinned Graph API version.
const FacebookVersion = "v27.0"

// facebookScopes are the Page permissions the publisher needs.
var facebookScopes = []string{"pages_manage_posts", "pages_read_engagement", "pages_show_list", "publish_video"}

// NewFacebook builds the connector.
func NewFacebook(cfg FacebookConfig) *Facebook {
	if cfg.Version == "" {
		cfg.Version = FacebookVersion
	}
	if cfg.DialogURL == "" {
		cfg.DialogURL = "https://www.facebook.com"
	}
	if cfg.GraphURL == "" {
		cfg.GraphURL = "https://graph.facebook.com"
	}
	if cfg.VideoURL == "" {
		cfg.VideoURL = "https://graph-video.facebook.com"
	}
	for _, p := range []*string{&cfg.DialogURL, &cfg.GraphURL, &cfg.VideoURL} {
		*p = strings.TrimRight(*p, "/")
	}
	return &Facebook{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is the Facebook Page.
func (f *Facebook) Destination() model.Destination { return model.DestFacebookPage }

func (f *Facebook) graph(path string) string {
	return f.cfg.GraphURL + "/" + f.cfg.Version + path
}

// AuthURL is the Facebook Login dialog.
func (f *Facebook) AuthURL(_ context.Context, state, redirect, _, _ string) (string, error) {
	if f.cfg.AppID == "" {
		return "", Permanent("Facebook is not configured: set AEMARKET_FACEBOOK_APP_ID and AEMARKET_FACEBOOK_APP_SECRET")
	}
	q := url.Values{
		"client_id":     {f.cfg.AppID},
		"redirect_uri":  {redirect},
		"state":         {state},
		"scope":         {strings.Join(facebookScopes, ",")},
		"response_type": {"code"},
	}
	return f.cfg.DialogURL + "/" + f.cfg.Version + "/dialog/oauth?" + q.Encode(), nil
}

// facebookFailure reads the Graph API's error object: code 190 is an
// expired or revoked token; 4, 17, 32 and 613 are rate limits.
func facebookFailure(err error, body []byte) error {
	fl, ok := AsFailure(err)
	if !ok {
		return err
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
			Code    int    `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Code != 0 {
		fl.Code = strconv.Itoa(e.Error.Code)
		switch e.Error.Code {
		case 190, 102:
			fl.Expired, fl.Temporary = true, false
			fl.Message = "Facebook: the Page token is no longer valid; connect the Page again (" + e.Error.Message + ")"
		case 4, 17, 32, 613:
			fl.Temporary = true
			if fl.RetryAfter == 0 {
				fl.RetryAfter = time.Hour
			}
		case 368:
			fl.Temporary = false
			fl.Message = "Facebook blocked the post as abusive or spam: " + e.Error.Message
		}
	}
	return fl
}

func (f *Facebook) get(ctx context.Context, rawURL, token string, secrets []string, out any) error {
	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	}
	r, err := f.c.Do(ctx, Call{Service: "Facebook", Method: http.MethodGet, URL: rawURL, Header: h, Secrets: append(secrets, token)}, out)
	if err != nil {
		return facebookFailure(err, r.Body)
	}
	return nil
}

// Exchange trades the code for a user token, makes it long-lived and
// takes the Page's own token.
func (f *Facebook) Exchange(ctx context.Context, code, redirect, _, instance string) (Credentials, Identity, error) {
	secrets := []string{f.cfg.AppSecret, code}
	var short struct {
		AccessToken string `json:"access_token"`
	}
	q := url.Values{"client_id": {f.cfg.AppID}, "redirect_uri": {redirect}, "client_secret": {f.cfg.AppSecret}, "code": {code}}
	if err := f.get(ctx, f.graph("/oauth/access_token?"+q.Encode()), "", secrets, &short); err != nil {
		return Credentials{}, Identity{}, err
	}
	var long struct {
		AccessToken string `json:"access_token"`
	}
	q = url.Values{"grant_type": {"fb_exchange_token"}, "client_id": {f.cfg.AppID}, "client_secret": {f.cfg.AppSecret}, "fb_exchange_token": {short.AccessToken}}
	if err := f.get(ctx, f.graph("/oauth/access_token?"+q.Encode()), "", append(secrets, short.AccessToken), &long); err != nil {
		return Credentials{}, Identity{}, err
	}
	var pages struct {
		Data []struct {
			ID          string `json:"id"`
			Name        string `json:"name"`
			AccessToken string `json:"access_token"`
			Link        string `json:"link"`
		} `json:"data"`
	}
	q = url.Values{"fields": {"id,name,access_token,link"}}
	if err := f.get(ctx, f.graph("/me/accounts?"+q.Encode()), long.AccessToken, secrets, &pages); err != nil {
		return Credentials{}, Identity{}, err
	}
	want := strings.TrimSpace(instance)
	for _, p := range pages.Data {
		if want != "" && p.ID != want {
			continue
		}
		if p.AccessToken == "" {
			continue
		}
		link := p.Link
		if link == "" {
			link = "https://www.facebook.com/" + p.ID
		}
		return Credentials{AccessToken: p.AccessToken}, Identity{RemoteID: p.ID, Name: p.Name, URL: link, Scopes: facebookScopes}, nil
	}
	if want != "" {
		return Credentials{}, Identity{}, Permanent("Facebook: the person who signed in does not manage the Page %s", want)
	}
	return Credentials{}, Identity{}, Permanent("Facebook: the person who signed in manages no Page")
}

// form posts a form of the Graph API with the Page token.
func (f *Facebook) form(ctx context.Context, rawURL, token string, form url.Values, out any) error {
	form.Set("access_token", token)
	r, err := f.c.Do(ctx, Call{Service: "Facebook", Method: http.MethodPost, URL: rawURL, Form: form, Secrets: []string{token}}, out)
	if err != nil {
		return facebookFailure(err, r.Body)
	}
	return nil
}

// multipart posts a file with fields.
func (f *Facebook) multipart(ctx context.Context, rawURL, token string, fields map[string]string, name string, data []byte, out any) error {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("access_token", token)
	for _, k := range fbKeys(fields) {
		_ = mw.WriteField(k, fields[k])
	}
	fw, _ := mw.CreateFormFile("source", name)
	_, _ = fw.Write(data)
	_ = mw.Close()
	r, err := f.c.Do(ctx, Call{Service: "Facebook", Method: http.MethodPost, URL: rawURL, Body: &buf, ContentType: mw.FormDataContentType(), Secrets: []string{token}}, out)
	if err != nil {
		return facebookFailure(err, r.Body)
	}
	return nil
}

func fbKeys(m map[string]string) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	for i := 1; i < len(ks); i++ {
		for j := i; j > 0 && ks[j] < ks[j-1]; j-- {
			ks[j], ks[j-1] = ks[j-1], ks[j]
		}
	}
	return ks
}

// Publish posts the first part: a text or link post, one photo, several
// photos attached to one post, or a native video; then the first comment.
func (f *Facebook) Publish(ctx context.Context, req Request) (Published, error) {
	r := &req
	v := r.Variant
	token := r.Credentials.AccessToken
	page := r.Account.RemoteID
	if token == "" || page == "" {
		return Published{}, &Failure{Expired: true, Message: "Facebook: the Page is not connected; connect it again"}
	}
	if len(v.Parts) == 0 {
		return Published{}, Permanent("Facebook: the post has no text")
	}
	p := v.Parts[0]
	id, ok := r.Done("post")
	if !ok {
		var err error
		if id, err = f.post(ctx, r, page, p); err != nil {
			return Published{}, err
		}
		if err := r.Save("post", id); err != nil {
			return Published{}, err
		}
	}
	pub := Published{RemoteID: id, URL: "https://www.facebook.com/" + id}
	if c := strings.TrimSpace(v.FirstComment); c != "" {
		if _, ok := r.Done("comment"); !ok {
			var out struct {
				ID string `json:"id"`
			}
			if err := f.form(ctx, f.graph("/"+url.PathEscape(id)+"/comments"), token, url.Values{"message": {c}}, &out); err != nil {
				return pub, err
			}
			if err := r.Save("comment", out.ID); err != nil {
				return pub, err
			}
		}
	}
	return pub, nil
}

func (f *Facebook) post(ctx context.Context, r *Request, page string, p model.Part) (string, error) {
	token := r.Credentials.AccessToken
	link := r.Variant.Field("link")
	switch {
	case len(p.Media) == 1 && p.Media[0].IsVideo():
		m := p.Media[0]
		data, err := ReadAll(r.Media, m.SHA, 10<<30)
		if err != nil {
			return "", err
		}
		fields := map[string]string{"description": p.Text}
		if r.Variant.Title != "" {
			fields["title"] = r.Variant.Title
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := f.multipart(ctx, f.cfg.VideoURL+"/"+f.cfg.Version+"/"+url.PathEscape(page)+"/videos", token, fields, fbMediaName(m), data, &out); err != nil {
			return "", err
		}
		return fbID("Facebook", out.ID)
	case len(p.Media) == 1:
		m := p.Media[0]
		data, err := ReadAll(r.Media, m.SHA, 10<<20)
		if err != nil {
			return "", err
		}
		var out struct {
			ID     string `json:"id"`
			PostID string `json:"post_id"`
		}
		if err := f.multipart(ctx, f.graph("/"+url.PathEscape(page)+"/photos"), token, map[string]string{"caption": p.Text, "published": "true"}, fbMediaName(m), data, &out); err != nil {
			return "", err
		}
		if out.PostID != "" {
			return out.PostID, nil
		}
		return fbID("Facebook", out.ID)
	case len(p.Media) > 1:
		form := url.Values{"message": {p.Text}}
		for i, m := range p.Media {
			if m.IsVideo() {
				return "", Permanent("Facebook: a post takes several photos or one video, not both")
			}
			step := "photo:" + m.SHA
			fbid, ok := r.Done(step)
			if !ok {
				data, err := ReadAll(r.Media, m.SHA, 10<<20)
				if err != nil {
					return "", err
				}
				var out struct {
					ID string `json:"id"`
				}
				if err := f.multipart(ctx, f.graph("/"+url.PathEscape(page)+"/photos"), token, map[string]string{"published": "false"}, fbMediaName(m), data, &out); err != nil {
					return "", err
				}
				if fbid, err = fbID("Facebook", out.ID); err != nil {
					return "", err
				}
				if err := r.Save(step, fbid); err != nil {
					return "", err
				}
			}
			att, _ := json.Marshal(map[string]string{"media_fbid": fbid})
			form.Set("attached_media["+strconv.Itoa(i)+"]", string(att))
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := f.form(ctx, f.graph("/"+url.PathEscape(page)+"/feed"), token, form, &out); err != nil {
			return "", err
		}
		return fbID("Facebook", out.ID)
	default:
		form := url.Values{"message": {p.Text}, "published": {"true"}}
		if link != "" {
			form.Set("link", link)
		}
		var out struct {
			ID string `json:"id"`
		}
		if err := f.form(ctx, f.graph("/"+url.PathEscape(page)+"/feed"), token, form, &out); err != nil {
			return "", err
		}
		return fbID("Facebook", out.ID)
	}
}

func fbID(service, id string) (string, error) {
	if id == "" {
		return "", Permanent("%s: the post was created but its id did not come back", service)
	}
	return id, nil
}

// fbMediaName is a file name for an upload.
func fbMediaName(m model.Media) string {
	if m.Name != "" {
		return m.Name
	}
	ext := "bin"
	if i := strings.Index(m.Type, "/"); i >= 0 {
		ext = m.Type[i+1:]
	}
	return "file." + ext
}
