package content

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// X publishes posts and threads through the X API v2
// (docs/research/crossposting.md, "X"; [X-CREATE], [X-MEDIA], [X-PRICE]).
type X struct {
	cfg XConfig
	c   Client
}

// XConfig is the X developer app and the endpoints.
type XConfig struct {
	ClientID string
	// ClientSecret is set for a confidential client: the token calls then
	// carry HTTP basic auth.
	ClientSecret string
	// AuthURL is https://x.com/i/oauth2/authorize; APIURL https://api.x.com.
	AuthURL string
	APIURL  string
	HTTP    *http.Client
	Now     func() time.Time
	// Sleep waits between media status polls; tests make it instant.
	Sleep func(ctx context.Context, d time.Duration) error
	// MediaTimeout bounds the wait for a video's processing (default 10
	// minutes).
	MediaTimeout time.Duration
}

// xSegment is the size of a media upload segment (8 MB, [X-MEDIA]).
const xSegment = 8 * 1024 * 1024

// xScopes are the OAuth 2.0 scopes the publisher needs.
var xScopes = []string{"tweet.read", "tweet.write", "users.read", "offline.access", "media.write"}

// NewX builds the connector.
func NewX(cfg XConfig) *X {
	if cfg.AuthURL == "" {
		cfg.AuthURL = "https://x.com/i/oauth2/authorize"
	}
	if cfg.APIURL == "" {
		cfg.APIURL = "https://api.x.com"
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	if cfg.Sleep == nil {
		cfg.Sleep = xSleep
	}
	if cfg.MediaTimeout == 0 {
		cfg.MediaTimeout = 10 * time.Minute
	}
	return &X{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// xSleep waits d or until ctx ends.
func xSleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Destination is X.
func (x *X) Destination() model.Destination { return model.DestX }

// AuthURL is X's authorization page with the PKCE challenge.
func (x *X) AuthURL(_ context.Context, state, redirect, challenge, _ string) (string, error) {
	if x.cfg.ClientID == "" {
		return "", Permanent("X is not configured: set AEMARKET_X_CLIENT_ID and AEMARKET_X_CLIENT_SECRET")
	}
	if challenge == "" {
		return "", Permanent("X: the sign-in needs a PKCE challenge")
	}
	q := url.Values{
		"response_type":         {"code"},
		"client_id":             {x.cfg.ClientID},
		"redirect_uri":          {redirect},
		"scope":                 {strings.Join(xScopes, " ")},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	return x.cfg.AuthURL + "?" + q.Encode(), nil
}

type xToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

func (x *X) token(ctx context.Context, form url.Values) (xToken, error) {
	form.Set("client_id", x.cfg.ClientID)
	h := http.Header{}
	if x.cfg.ClientSecret != "" {
		req, _ := http.NewRequest(http.MethodPost, "/", nil)
		req.SetBasicAuth(url.QueryEscape(x.cfg.ClientID), url.QueryEscape(x.cfg.ClientSecret))
		h.Set("Authorization", req.Header.Get("Authorization"))
	}
	var t xToken
	secrets := []string{x.cfg.ClientSecret, form.Get("code"), form.Get("refresh_token"), form.Get("code_verifier")}
	_, err := x.c.Do(ctx, Call{Service: "X", Method: http.MethodPost, URL: x.cfg.APIURL + "/2/oauth2/token", Header: h, Form: form, Secrets: secrets}, &t)
	if err != nil {
		if f, ok := AsFailure(err); ok && (f.Status == http.StatusBadRequest || f.Status == http.StatusUnauthorized) {
			f.Expired = true
		}
		return t, err
	}
	if t.AccessToken == "" {
		return t, Permanent("X: the token answer has no access token")
	}
	return t, nil
}

func (x *X) creds(t xToken, old Credentials) Credentials {
	c := Credentials{AccessToken: t.AccessToken, RefreshToken: old.RefreshToken, Values: old.Values}
	if t.RefreshToken != "" {
		c.RefreshToken = t.RefreshToken
	}
	if t.ExpiresIn > 0 {
		c.ExpiresAt = x.c.now().Add(time.Duration(t.ExpiresIn) * time.Second).UTC()
	}
	return c
}

// Exchange trades the code (with the PKCE verifier) for tokens and reads
// the account.
func (x *X) Exchange(ctx context.Context, code, redirect, verifier, _ string) (Credentials, Identity, error) {
	t, err := x.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "code_verifier": {verifier}})
	if err != nil {
		return Credentials{}, Identity{}, err
	}
	c := x.creds(t, Credentials{})
	var me struct {
		Data struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			Username string `json:"username"`
		} `json:"data"`
	}
	if _, err := x.c.Do(ctx, Call{Service: "X", Method: http.MethodGet, URL: x.cfg.APIURL + "/2/users/me",
		Header: x.headers(c.AccessToken), Secrets: []string{c.AccessToken}}, &me); err != nil {
		return Credentials{}, Identity{}, err
	}
	if me.Data.ID == "" {
		return Credentials{}, Identity{}, Permanent("X: the account has no id")
	}
	return c, Identity{RemoteID: me.Data.ID, Name: me.Data.Name, Handle: me.Data.Username, URL: "https://x.com/" + me.Data.Username,
		Scopes: strings.Fields(t.Scope)}, nil
}

// Refresh renews the access token; X rotates the refresh token on every
// use.
func (x *X) Refresh(ctx context.Context, _ model.Account, c Credentials) (Credentials, error) {
	if c.RefreshToken == "" {
		return c, &Failure{Expired: true, Message: "X: the account has no refresh token; connect it again"}
	}
	t, err := x.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	if err != nil {
		return c, err
	}
	return x.creds(t, c), nil
}

func (x *X) headers(token string) http.Header {
	return http.Header{"Authorization": {"Bearer " + token}}
}

// xFailure puts X's refusals in plain words.
func xFailure(err error, body []byte) error {
	f, ok := AsFailure(err)
	if !ok {
		return err
	}
	s := strings.ToLower(string(body))
	switch {
	case strings.Contains(s, "duplicate content"):
		f.Temporary, f.Code, f.Message = false, "duplicate", "X refused a duplicate post"
	case f.Status == http.StatusPaymentRequired || (f.Status == http.StatusForbidden && strings.Contains(s, "credits")):
		f.Temporary, f.Code, f.Message = false, "credits", "X refused the post: the app has no API credits left; buy credits in the X developer console"
	}
	return f
}

func (x *X) call(ctx context.Context, token, method, path string, body, out any) (Response, error) {
	r, err := x.c.Do(ctx, Call{Service: "X", Method: method, URL: x.cfg.APIURL + path, Header: x.headers(token), JSON: body, Secrets: []string{token}}, out)
	if err != nil {
		return r, xFailure(err, r.Body)
	}
	return r, nil
}

// xapiCost is what a variant costs to post: each part $0.015, $0.200 when
// it carries a URL; the first comment is one more post ([X-PRICE]).
func xapiCost(v model.Variant) float64 {
	cents := 0.0
	post := func(t string) {
		if len(model.URLs(t)) > 0 {
			cents += 20
		} else {
			cents += 1.5
		}
	}
	for _, p := range v.Parts {
		post(p.Text)
	}
	if strings.TrimSpace(v.FirstComment) != "" {
		post(v.FirstComment)
	}
	return cents / 100
}

// Publish posts the parts as a thread, each a reply to the one before,
// then the first comment as a reply to the last.
func (x *X) Publish(ctx context.Context, req Request) (Published, error) {
	r := &req
	v := r.Variant
	token := r.Credentials.AccessToken
	if token == "" {
		return Published{}, &Failure{Expired: true, Message: "X: the account has no token; connect it again"}
	}
	if len(v.Parts) == 0 {
		return Published{}, Permanent("X: the post has no text")
	}
	var first, prev string
	for i, p := range v.Parts {
		step := "part:" + strconv.Itoa(i+1)
		if id, ok := r.Done(step); ok {
			if first == "" {
				first = id
			}
			prev = id
			continue
		}
		body := map[string]any{"text": p.Text}
		if len(p.Media) > 0 {
			ids := []string{}
			for _, m := range p.Media {
				id, err := x.upload(ctx, r, m)
				if err != nil {
					return Published{}, err
				}
				ids = append(ids, id)
			}
			body["media"] = map[string]any{"media_ids": ids}
		}
		if p.Poll != nil {
			body["poll"] = map[string]any{"options": p.Poll.Options, "duration_minutes": p.Poll.Minutes}
		}
		if prev != "" {
			body["reply"] = map[string]any{"in_reply_to_tweet_id": prev}
		}
		if rs := v.Field("reply_settings"); rs != "" && rs != "everyone" && i == 0 {
			body["reply_settings"] = rs
		}
		id, err := x.post(ctx, token, body)
		if err != nil {
			return Published{}, err
		}
		if err := r.Save(step, id); err != nil {
			return Published{}, err
		}
		if first == "" {
			first = id
		}
		prev = id
	}
	if c := strings.TrimSpace(v.FirstComment); c != "" {
		if _, ok := r.Done("comment"); !ok {
			id, err := x.post(ctx, token, map[string]any{"text": c, "reply": map[string]any{"in_reply_to_tweet_id": prev}})
			if err != nil {
				return Published{}, err
			}
			if err := r.Save("comment", id); err != nil {
				return Published{}, err
			}
		}
	}
	user := r.Account.Handle
	if user == "" {
		user = "i/web"
	}
	return Published{RemoteID: first, URL: "https://x.com/" + user + "/status/" + first, CostUSD: xapiCost(v)}, nil
}

func (x *X) post(ctx context.Context, token string, body map[string]any) (string, error) {
	var out struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if _, err := x.call(ctx, token, http.MethodPost, "/2/tweets", body, &out); err != nil {
		return "", err
	}
	if out.Data.ID == "" {
		return "", Permanent("X: the post was created but its id did not come back")
	}
	return out.Data.ID, nil
}

// xCategory is the media category of a file.
func xCategory(m model.Media) string {
	switch {
	case m.IsGIF():
		return "tweet_gif"
	case m.IsVideo():
		return "tweet_video"
	}
	return "tweet_image"
}

type xProcessing struct {
	State          string `json:"state"`
	CheckAfterSecs int    `json:"check_after_secs"`
	Error          *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// upload sends a file in 8 MB segments, waits for its processing and
// sets its alt text; the media id is a checkpoint.
func (x *X) upload(ctx context.Context, r *Request, m model.Media) (string, error) {
	step := "media:" + m.SHA
	if id, ok := r.Done(step); ok {
		return id, nil
	}
	token := r.Credentials.AccessToken
	data, err := ReadAll(r.Media, m.SHA, 512<<20)
	if err != nil {
		return "", err
	}
	var init struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if _, err := x.call(ctx, token, http.MethodPost, "/2/media/upload/initialize",
		map[string]any{"media_type": m.Type, "total_bytes": len(data), "media_category": xCategory(m)}, &init); err != nil {
		return "", err
	}
	id := init.Data.ID
	if id == "" {
		return "", Permanent("X: the media upload was not set up")
	}
	for seg, a := 0, 0; a < len(data); seg, a = seg+1, a+xSegment {
		b := min(a+xSegment, len(data))
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("segment_index", strconv.Itoa(seg))
		fw, _ := mw.CreateFormFile("media", "blob")
		_, _ = fw.Write(data[a:b])
		_ = mw.Close()
		if _, err := x.c.Do(ctx, Call{Service: "X", Method: http.MethodPost, URL: x.cfg.APIURL + "/2/media/upload/" + url.PathEscape(id) + "/append",
			Header: x.headers(token), Body: &buf, ContentType: mw.FormDataContentType(), Secrets: []string{token}}, nil); err != nil {
			return "", xFailure(err, nil)
		}
	}
	var fin struct {
		Data struct {
			ProcessingInfo *xProcessing `json:"processing_info"`
		} `json:"data"`
	}
	if _, err := x.call(ctx, token, http.MethodPost, "/2/media/upload/"+url.PathEscape(id)+"/finalize", nil, &fin); err != nil {
		return "", err
	}
	if err := x.wait(ctx, token, id, fin.Data.ProcessingInfo); err != nil {
		return "", err
	}
	if alt := strings.TrimSpace(m.Alt); alt != "" {
		body := map[string]any{"id": id, "metadata": map[string]any{"alt_text": map[string]any{"text": alt}}}
		if _, err := x.call(ctx, token, http.MethodPost, "/2/media/metadata", body, nil); err != nil {
			return "", err
		}
	}
	return id, r.Save(step, id)
}

// wait polls the media status while X processes it.
func (x *X) wait(ctx context.Context, token, id string, p *xProcessing) error {
	deadline := x.c.now().Add(x.cfg.MediaTimeout)
	for p != nil {
		switch p.State {
		case "succeeded", "":
			return nil
		case "failed":
			msg := "X could not process the file"
			if p.Error != nil && p.Error.Message != "" {
				msg += ": " + p.Error.Message
			}
			return Permanent("%s", msg)
		}
		if x.c.now().After(deadline) {
			return &Failure{Temporary: true, Message: "X is still processing the file; trying again later"}
		}
		after := max(p.CheckAfterSecs, 1)
		if err := x.cfg.Sleep(ctx, time.Duration(after)*time.Second); err != nil {
			return &Failure{Temporary: true, Message: "X: " + err.Error()}
		}
		var st struct {
			Data struct {
				ProcessingInfo *xProcessing `json:"processing_info"`
			} `json:"data"`
		}
		q := url.Values{"command": {"STATUS"}, "media_id": {id}}
		if _, err := x.call(ctx, token, http.MethodGet, "/2/media/upload?"+q.Encode(), nil, &st); err != nil {
			return err
		}
		p = st.Data.ProcessingInfo
	}
	return nil
}
