package content

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// LinkedIn publishes to a company page and to a member's profile through
// the Posts API (docs/research/crossposting.md, "LinkedIn"; [LI-POSTS],
// [LI-IMG], [LI-MULTI], [LI-VID], [LI-DOC], [LI-REFRESH]).
//
// One connector serves both destinations. The OAuth flow tells them apart
// by its instance argument: empty connects the member's profile; "page",
// or an organization id or URN, connects a page the member administers
// (the matching one, else the first).
type LinkedIn struct {
	cfg LinkedInConfig
	c   Client
}

// LinkedInConfig is the LinkedIn developer app and the endpoints.
type LinkedInConfig struct {
	ClientID     string
	ClientSecret string
	// Version is the Linkedin-Version header, YYYYMM; default
	// LinkedInVersion. Each version sunsets after about a year.
	Version string
	// AuthURL is https://www.linkedin.com/oauth/v2 (authorization and
	// accessToken live under it); APIURL is https://api.linkedin.com.
	AuthURL string
	APIURL  string
	HTTP    *http.Client
	Now     func() time.Time
}

// LinkedInVersion is the pinned API version.
const LinkedInVersion = "202611"

// linkedInPartSize is the size of a video upload part (4 MB, [LI-VID]).
const linkedInPartSize = 4 * 1024 * 1024

// NewLinkedIn builds the connector.
func NewLinkedIn(cfg LinkedInConfig) *LinkedIn {
	if cfg.Version == "" {
		cfg.Version = LinkedInVersion
	}
	if cfg.AuthURL == "" {
		cfg.AuthURL = "https://www.linkedin.com/oauth/v2"
	}
	if cfg.APIURL == "" {
		cfg.APIURL = "https://api.linkedin.com"
	}
	cfg.AuthURL = strings.TrimRight(cfg.AuthURL, "/")
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	return &LinkedIn{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is the profile; the registry adds the page too.
func (l *LinkedIn) Destination() model.Destination { return model.DestLinkedInProfile }

func (l *LinkedIn) now() time.Time { return l.c.now() }

// linkedInPage reports an instance argument that asks for a page.
func linkedInPage(instance string) bool { return strings.TrimSpace(instance) != "" }

// AuthURL is LinkedIn's authorization page.
func (l *LinkedIn) AuthURL(_ context.Context, state, redirect, _, instance string) (string, error) {
	if l.cfg.ClientID == "" {
		return "", Permanent("LinkedIn is not configured: set AEMARKET_LINKEDIN_CLIENT_ID and AEMARKET_LINKEDIN_CLIENT_SECRET")
	}
	scopes := []string{"openid", "profile", "w_member_social"}
	if linkedInPage(instance) {
		scopes = append(scopes, "w_organization_social", "r_organization_admin")
	}
	q := url.Values{
		"response_type": {"code"},
		"client_id":     {l.cfg.ClientID},
		"redirect_uri":  {redirect},
		"state":         {state},
		"scope":         {strings.Join(scopes, " ")},
	}
	return l.cfg.AuthURL + "/authorization?" + q.Encode(), nil
}

type linkedInToken struct {
	AccessToken           string `json:"access_token"`
	ExpiresIn             int64  `json:"expires_in"`
	RefreshToken          string `json:"refresh_token"`
	RefreshTokenExpiresIn int64  `json:"refresh_token_expires_in"`
	Scope                 string `json:"scope"`
}

func (l *LinkedIn) token(ctx context.Context, form url.Values) (linkedInToken, error) {
	form.Set("client_id", l.cfg.ClientID)
	form.Set("client_secret", l.cfg.ClientSecret)
	var t linkedInToken
	secrets := []string{l.cfg.ClientSecret, form.Get("code"), form.Get("refresh_token")}
	_, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodPost, URL: l.cfg.AuthURL + "/accessToken", Form: form, Secrets: secrets}, &t)
	if err != nil {
		if f, ok := AsFailure(err); ok && (f.Status == http.StatusBadRequest || f.Status == http.StatusUnauthorized) {
			f.Expired = true
		}
		return t, err
	}
	if t.AccessToken == "" {
		return t, Permanent("LinkedIn: the token answer has no access token")
	}
	return t, nil
}

func (l *LinkedIn) creds(t linkedInToken, old Credentials) Credentials {
	now := l.now()
	c := Credentials{AccessToken: t.AccessToken, RefreshToken: old.RefreshToken, RefreshExpiresAt: old.RefreshExpiresAt, Values: old.Values}
	if t.ExpiresIn > 0 {
		c.ExpiresAt = now.Add(time.Duration(t.ExpiresIn) * time.Second).UTC()
	}
	if t.RefreshToken != "" {
		c.RefreshToken = t.RefreshToken
		if t.RefreshTokenExpiresIn > 0 {
			c.RefreshExpiresAt = now.Add(time.Duration(t.RefreshTokenExpiresIn) * time.Second).UTC()
		}
	}
	return c
}

// Exchange trades the code for a token and reads the member, or the page
// they administer.
func (l *LinkedIn) Exchange(ctx context.Context, code, redirect, _, instance string) (Credentials, Identity, error) {
	t, err := l.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}})
	if err != nil {
		return Credentials{}, Identity{}, err
	}
	c := l.creds(t, Credentials{})
	var me struct {
		Sub  string `json:"sub"`
		Name string `json:"name"`
	}
	if _, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodGet, URL: l.cfg.APIURL + "/v2/userinfo",
		Header: http.Header{"Authorization": {"Bearer " + c.AccessToken}}, Secrets: []string{c.AccessToken}}, &me); err != nil {
		return Credentials{}, Identity{}, err
	}
	if me.Sub == "" {
		return Credentials{}, Identity{}, Permanent("LinkedIn: the member has no id")
	}
	id := Identity{RemoteID: "urn:li:person:" + me.Sub, Name: me.Name, Scopes: strings.FieldsFunc(t.Scope, func(r rune) bool { return r == ',' || r == ' ' })}
	if !linkedInPage(instance) {
		return c, id, nil
	}
	org, err := l.page(ctx, c.AccessToken, instance)
	if err != nil {
		return Credentials{}, Identity{}, err
	}
	org.Scopes = id.Scopes
	return c, org, nil
}

// page finds the organization the member administers.
func (l *LinkedIn) page(ctx context.Context, token, instance string) (Identity, error) {
	want := strings.TrimPrefix(strings.TrimSpace(instance), "urn:li:organization:")
	if want == "page" {
		want = ""
	}
	q := url.Values{"q": {"roleAssignee"}, "role": {"ADMINISTRATOR"}, "state": {"APPROVED"}}
	var acls struct {
		Elements []struct {
			Organization string `json:"organization"`
		} `json:"elements"`
	}
	if _, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodGet, URL: l.cfg.APIURL + "/rest/organizationAcls?" + q.Encode(),
		Header: l.headers(token), Secrets: []string{token}}, &acls); err != nil {
		return Identity{}, err
	}
	urn := ""
	for _, e := range acls.Elements {
		if want == "" || strings.TrimPrefix(e.Organization, "urn:li:organization:") == want {
			urn = e.Organization
			break
		}
	}
	if urn == "" {
		if want != "" {
			return Identity{}, Permanent("LinkedIn: this member does not administer the page %s", want)
		}
		return Identity{}, Permanent("LinkedIn: this member administers no page")
	}
	orgID := strings.TrimPrefix(urn, "urn:li:organization:")
	var org struct {
		LocalizedName string `json:"localizedName"`
		VanityName    string `json:"vanityName"`
	}
	if _, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodGet, URL: l.cfg.APIURL + "/rest/organizations/" + url.PathEscape(orgID),
		Header: l.headers(token), Secrets: []string{token}}, &org); err != nil {
		return Identity{}, err
	}
	id := Identity{RemoteID: urn, Name: org.LocalizedName, Handle: org.VanityName}
	if org.VanityName != "" {
		id.URL = "https://www.linkedin.com/company/" + org.VanityName + "/"
	}
	return id, nil
}

// Refresh renews the access token with the refresh token, which LinkedIn
// issues only to approved partners; without one the owner reconnects.
func (l *LinkedIn) Refresh(ctx context.Context, _ model.Account, c Credentials) (Credentials, error) {
	if c.RefreshToken == "" {
		return c, &Failure{Expired: true, Message: "LinkedIn issues no refresh token to this app: connect the account again"}
	}
	t, err := l.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	if err != nil {
		return c, err
	}
	return l.creds(t, c), nil
}

func (l *LinkedIn) headers(token string) http.Header {
	return http.Header{
		"Authorization":             {"Bearer " + token},
		"Linkedin-Version":          {l.cfg.Version},
		"X-Restli-Protocol-Version": {"2.0.0"},
	}
}

// linkedInFailure puts LinkedIn's codes in plain words.
func linkedInFailure(err error, body []byte) error {
	f, ok := AsFailure(err)
	if !ok {
		return err
	}
	s := string(body)
	switch {
	case strings.Contains(s, "FIELD_LENGTH_TOO_LONG"):
		f.Code, f.Message = "FIELD_LENGTH_TOO_LONG", "LinkedIn refused the post: the text is longer than LinkedIn allows"
	case strings.Contains(s, "DUPLICATE_POST") || strings.Contains(s, "Content is a duplicate"):
		f.Code, f.Message = "DUPLICATE_POST", "LinkedIn refused a duplicate post"
	case f.Status == http.StatusForbidden:
		f.Message = "LinkedIn refused the post: the account lacks the right to post here (" + f.Message + ")"
	}
	return f
}

// call is a JSON call of the REST API.
func (l *LinkedIn) call(ctx context.Context, token, method, path string, body, out any) (Response, error) {
	r, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: method, URL: l.cfg.APIURL + path, Header: l.headers(token), JSON: body, Secrets: []string{token}}, out)
	if err != nil {
		return r, linkedInFailure(err, r.Body)
	}
	return r, nil
}

// Publish posts the variant's first part with its attachment, then the
// first comment.
func (l *LinkedIn) Publish(ctx context.Context, req Request) (Published, error) {
	r := &req
	v := r.Variant
	token := r.Credentials.AccessToken
	if token == "" {
		return Published{}, &Failure{Expired: true, Message: "LinkedIn: the account has no token; connect it again"}
	}
	if len(v.Parts) == 0 {
		return Published{}, Permanent("LinkedIn: the post has no text")
	}
	author := r.Account.RemoteID
	if v.Destination == model.DestLinkedInPage {
		if o := v.Field("organization"); o != "" {
			if !strings.HasPrefix(o, "urn:") {
				o = "urn:li:organization:" + o
			}
			author = o
		}
		if !strings.HasPrefix(author, "urn:li:organization:") {
			return Published{}, Permanent("LinkedIn: the page account has no organization URN; connect the page again")
		}
	} else if !strings.HasPrefix(author, "urn:li:person:") {
		return Published{}, Permanent("LinkedIn: the profile account has no member URN; connect it again")
	}
	part := v.Parts[0]
	urn, ok := r.Done("post")
	if !ok {
		content, err := l.content(ctx, r, author, part)
		if err != nil {
			return Published{}, err
		}
		body := map[string]any{
			"author":     author,
			"commentary": model.EscapeLinkedIn(part.Text),
			"visibility": "PUBLIC",
			"distribution": map[string]any{
				"feedDistribution":               "MAIN_FEED",
				"targetEntities":                 []any{},
				"thirdPartyDistributionChannels": []any{},
			},
			"lifecycleState":            "PUBLISHED",
			"isReshareDisabledByAuthor": false,
		}
		if content != nil {
			body["content"] = content
		}
		resp, err := l.call(ctx, token, http.MethodPost, "/rest/posts", body, nil)
		if err != nil {
			return Published{}, err
		}
		urn = resp.Header.Get("X-Restli-Id")
		if urn == "" {
			urn = resp.Header.Get("X-Linkedin-Id")
		}
		if urn == "" {
			return Published{}, Permanent("LinkedIn: the post was created but its id did not come back")
		}
		if err := r.Save("post", urn); err != nil {
			return Published{}, err
		}
	}
	pub := Published{RemoteID: urn, URL: "https://www.linkedin.com/feed/update/" + urn + "/"}
	if c := strings.TrimSpace(v.FirstComment); c != "" {
		if _, ok := r.Done("comment"); !ok {
			var out struct {
				ID  string `json:"id"`
				URN string `json:"$URN"`
			}
			body := map[string]any{"actor": author, "object": urn, "message": map[string]any{"text": model.EscapeLinkedIn(c)}}
			resp, err := l.call(ctx, token, http.MethodPost, "/rest/socialActions/"+url.QueryEscape(urn)+"/comments", body, &out)
			if err != nil {
				return pub, err
			}
			id := resp.Header.Get("X-Restli-Id")
			if id == "" {
				id = out.ID
			}
			if id == "" {
				id = "done"
			}
			if err := r.Save("comment", id); err != nil {
				return pub, err
			}
		}
	}
	return pub, nil
}

// linkedInKind is the attachment: the field, else what the media are.
func linkedInKind(v model.Variant, p model.Part) string {
	if k := v.Field("content"); k != "" {
		return k
	}
	switch {
	case p.Poll != nil:
		return "poll"
	case len(p.Media) == 0:
		if v.Field("article_url") != "" {
			return "article"
		}
		return "none"
	case p.Media[0].IsVideo():
		return "video"
	case p.Media[0].IsImage() && len(p.Media) > 1:
		return "multi_image"
	case p.Media[0].IsImage():
		return "image"
	}
	return "document"
}

// content uploads the attachment and returns the post's content object.
func (l *LinkedIn) content(ctx context.Context, r *Request, author string, p model.Part) (map[string]any, error) {
	v := r.Variant
	switch kind := linkedInKind(v, p); kind {
	case "none", "":
		return nil, nil
	case "image":
		if len(p.Media) != 1 {
			return nil, Permanent("LinkedIn: an image post takes one image; choose multi-image for %d", len(p.Media))
		}
		id, err := l.upload(ctx, r, author, "images", p.Media[0])
		if err != nil {
			return nil, err
		}
		return map[string]any{"media": map[string]any{"id": id, "altText": p.Media[0].Alt}}, nil
	case "multi_image":
		if len(p.Media) < 2 || len(p.Media) > 20 {
			return nil, Permanent("LinkedIn: a multi-image post takes 2 to 20 images, not %d", len(p.Media))
		}
		imgs := []any{}
		for _, m := range p.Media {
			id, err := l.upload(ctx, r, author, "images", m)
			if err != nil {
				return nil, err
			}
			imgs = append(imgs, map[string]any{"id": id, "altText": m.Alt})
		}
		return map[string]any{"multiImage": map[string]any{"images": imgs}}, nil
	case "video":
		if len(p.Media) != 1 {
			return nil, Permanent("LinkedIn: a video post takes one video")
		}
		id, err := l.uploadVideo(ctx, r, author, p.Media[0])
		if err != nil {
			return nil, err
		}
		title := v.Title
		if title == "" {
			title = p.Media[0].Name
		}
		return map[string]any{"media": map[string]any{"title": title, "id": id}}, nil
	case "document":
		if len(p.Media) != 1 {
			return nil, Permanent("LinkedIn: a document post takes one document")
		}
		id, err := l.upload(ctx, r, author, "documents", p.Media[0])
		if err != nil {
			return nil, err
		}
		title := v.Field("document_title")
		if title == "" {
			title = p.Media[0].Name
		}
		return map[string]any{"media": map[string]any{"title": title, "id": id}}, nil
	case "article":
		src := v.Field("article_url")
		if src == "" {
			return nil, Permanent("LinkedIn: a link card needs its URL")
		}
		art := map[string]any{"source": src, "title": v.Field("article_title")}
		if d := v.Field("article_description"); d != "" {
			art["description"] = d
		}
		if len(p.Media) > 0 {
			id, err := l.upload(ctx, r, author, "images", p.Media[0])
			if err != nil {
				return nil, err
			}
			art["thumbnail"] = id
		}
		return map[string]any{"article": art}, nil
	case "poll":
		if p.Poll == nil || len(p.Poll.Options) < 2 {
			return nil, Permanent("LinkedIn: a poll needs two options or more")
		}
		opts := []any{}
		for _, o := range p.Poll.Options {
			opts = append(opts, map[string]any{"text": o})
		}
		q := v.Field("poll_question")
		if q == "" {
			q = strings.TrimSpace(strings.SplitN(p.Text, "\n", 2)[0])
		}
		return map[string]any{"poll": map[string]any{"question": q, "options": opts, "settings": map[string]any{"duration": linkedInPollDuration(p.Poll.Minutes)}}}, nil
	default:
		return nil, Permanent("LinkedIn: unknown attachment %q", kind)
	}
}

// linkedInPollDuration rounds minutes up to LinkedIn's durations.
func linkedInPollDuration(min int) string {
	switch {
	case min <= 24*60:
		return "ONE_DAY"
	case min <= 3*24*60:
		return "THREE_DAYS"
	case min <= 7*24*60:
		return "SEVEN_DAYS"
	}
	return "FOURTEEN_DAYS"
}

// upload sends an image or a document through its initializeUpload flow;
// the URN is a checkpoint.
func (l *LinkedIn) upload(ctx context.Context, r *Request, author, api string, m model.Media) (string, error) {
	step := "media:" + m.SHA
	if id, ok := r.Done(step); ok {
		return id, nil
	}
	token := r.Credentials.AccessToken
	data, err := ReadAll(r.Media, m.SHA, 100<<20)
	if err != nil {
		return "", err
	}
	var out struct {
		Value struct {
			UploadURL string `json:"uploadUrl"`
			Image     string `json:"image"`
			Document  string `json:"document"`
		} `json:"value"`
	}
	body := map[string]any{"initializeUploadRequest": map[string]any{"owner": author}}
	if _, err := l.call(ctx, token, http.MethodPost, "/rest/"+api+"?action=initializeUpload", body, &out); err != nil {
		return "", err
	}
	urn := out.Value.Image
	if api == "documents" {
		urn = out.Value.Document
	}
	if out.Value.UploadURL == "" || urn == "" {
		return "", Permanent("LinkedIn: the upload was not set up")
	}
	if _, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodPut, URL: out.Value.UploadURL,
		Header: http.Header{"Authorization": {"Bearer " + token}}, Body: bytes.NewReader(data), ContentType: "application/octet-stream",
		Secrets: []string{token}}, nil); err != nil {
		return "", err
	}
	return urn, r.Save(step, urn)
}

// uploadVideo sends a video in the parts LinkedIn asks for and finalizes
// it with their ETags.
func (l *LinkedIn) uploadVideo(ctx context.Context, r *Request, author string, m model.Media) (string, error) {
	step := "media:" + m.SHA
	if id, ok := r.Done(step); ok {
		return id, nil
	}
	token := r.Credentials.AccessToken
	data, err := ReadAll(r.Media, m.SHA, 5<<30)
	if err != nil {
		return "", err
	}
	var out struct {
		Value struct {
			Video              string `json:"video"`
			UploadToken        string `json:"uploadToken"`
			UploadInstructions []struct {
				UploadURL string `json:"uploadUrl"`
				FirstByte int64  `json:"firstByte"`
				LastByte  int64  `json:"lastByte"`
			} `json:"uploadInstructions"`
		} `json:"value"`
	}
	body := map[string]any{"initializeUploadRequest": map[string]any{
		"owner": author, "fileSizeBytes": len(data), "uploadCaptions": false, "uploadThumbnail": false,
	}}
	if _, err := l.call(ctx, token, http.MethodPost, "/rest/videos?action=initializeUpload", body, &out); err != nil {
		return "", err
	}
	if out.Value.Video == "" || len(out.Value.UploadInstructions) == 0 {
		return "", Permanent("LinkedIn: the video upload was not set up")
	}
	etags := []string{}
	for _, in := range out.Value.UploadInstructions {
		if in.FirstByte < 0 || in.LastByte >= int64(len(data)) || in.FirstByte > in.LastByte {
			return "", Permanent("LinkedIn: an upload part %d-%d is outside the file", in.FirstByte, in.LastByte)
		}
		resp, err := l.c.Do(ctx, Call{Service: "LinkedIn", Method: http.MethodPut, URL: in.UploadURL,
			Header: http.Header{"Authorization": {"Bearer " + token}}, Body: bytes.NewReader(data[in.FirstByte : in.LastByte+1]),
			ContentType: "application/octet-stream", Secrets: []string{token}}, nil)
		if err != nil {
			return "", err
		}
		etags = append(etags, resp.Header.Get("Etag"))
	}
	fin := map[string]any{"finalizeUploadRequest": map[string]any{
		"video": out.Value.Video, "uploadToken": out.Value.UploadToken, "uploadedPartIds": etags,
	}}
	if _, err := l.call(ctx, token, http.MethodPost, "/rest/videos?action=finalizeUpload", fin, nil); err != nil {
		return "", err
	}
	return out.Value.Video, r.Save(step, out.Value.Video)
}
