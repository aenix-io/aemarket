package content

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// YouTube uploads a video to a channel through the YouTube Data API v3
// (docs/research/crossposting.md, "YouTube"; [YT-INSERT], [YT-VIDEOS],
// [YT-QUOTA]): a resumable upload, then the thumbnail, the captions and
// the playlist. The channel's refresh token belongs to the service.
type YouTube struct {
	cfg YouTubeConfig
	c   Client
}

// YouTubeConfig is the Google OAuth client and the endpoints.
type YouTubeConfig struct {
	ClientID     string
	ClientSecret string
	// AuthURL is https://accounts.google.com/o/oauth2/v2/auth; TokenURL
	// https://oauth2.googleapis.com/token; APIURL
	// https://www.googleapis.com (the upload endpoints live under
	// /upload on it).
	AuthURL  string
	TokenURL string
	APIURL   string
	HTTP     *http.Client
	Now      func() time.Time
	// ChunkSize of the resumable upload, a multiple of 256 KiB; default
	// 8 MiB.
	ChunkSize int64
	// Sleep waits between processing polls; ProcessingTimeout bounds the
	// wait (default 15 minutes), after which the thumbnail is set anyway.
	Sleep             func(ctx context.Context, d time.Duration) error
	ProcessingTimeout time.Duration
	PollEvery         time.Duration
}

// youtubeScopes are the scopes of the upload and the captions.
var youtubeScopes = []string{"https://www.googleapis.com/auth/youtube.upload", "https://www.googleapis.com/auth/youtube.force-ssl"}

const youtubeChunkUnit = 256 * 1024

// NewYouTube builds the connector.
func NewYouTube(cfg YouTubeConfig) *YouTube {
	if cfg.AuthURL == "" {
		cfg.AuthURL = "https://accounts.google.com/o/oauth2/v2/auth"
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = "https://oauth2.googleapis.com/token"
	}
	if cfg.APIURL == "" {
		cfg.APIURL = "https://www.googleapis.com"
	}
	cfg.APIURL = strings.TrimRight(cfg.APIURL, "/")
	if cfg.ChunkSize <= 0 {
		cfg.ChunkSize = 8 << 20
	}
	if cfg.ChunkSize%youtubeChunkUnit != 0 {
		cfg.ChunkSize = (cfg.ChunkSize/youtubeChunkUnit + 1) * youtubeChunkUnit
	}
	if cfg.Sleep == nil {
		cfg.Sleep = xSleep
	}
	if cfg.ProcessingTimeout == 0 {
		cfg.ProcessingTimeout = 15 * time.Minute
	}
	if cfg.PollEvery == 0 {
		cfg.PollEvery = 15 * time.Second
	}
	return &YouTube{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is YouTube.
func (y *YouTube) Destination() model.Destination { return model.DestYouTube }

// AuthURL is Google's consent page, asking for a refresh token.
func (y *YouTube) AuthURL(_ context.Context, state, redirect, _, _ string) (string, error) {
	if y.cfg.ClientID == "" {
		return "", Permanent("YouTube is not configured: set AEMARKET_YOUTUBE_CLIENT_ID and AEMARKET_YOUTUBE_CLIENT_SECRET")
	}
	q := url.Values{
		"client_id":              {y.cfg.ClientID},
		"redirect_uri":           {redirect},
		"response_type":          {"code"},
		"scope":                  {strings.Join(youtubeScopes, " ")},
		"access_type":            {"offline"},
		"prompt":                 {"consent"},
		"include_granted_scopes": {"true"},
		"state":                  {state},
	}
	return y.cfg.AuthURL + "?" + q.Encode(), nil
}

type youtubeToken struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int64  `json:"expires_in"`
	Scope        string `json:"scope"`
}

func (y *YouTube) token(ctx context.Context, form url.Values) (youtubeToken, error) {
	form.Set("client_id", y.cfg.ClientID)
	form.Set("client_secret", y.cfg.ClientSecret)
	var t youtubeToken
	secrets := []string{y.cfg.ClientSecret, form.Get("code"), form.Get("refresh_token")}
	_, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPost, URL: y.cfg.TokenURL, Form: form, Secrets: secrets}, &t)
	if err != nil {
		// invalid_grant: the refresh token was revoked, or expired after
		// seven days while the consent screen was in Testing.
		if f, ok := AsFailure(err); ok && (f.Status == http.StatusBadRequest || f.Status == http.StatusUnauthorized) {
			f.Expired = true
		}
		return t, err
	}
	if t.AccessToken == "" {
		return t, Permanent("YouTube: the token answer has no access token")
	}
	return t, nil
}

func (y *YouTube) creds(t youtubeToken, old Credentials) Credentials {
	c := Credentials{AccessToken: t.AccessToken, RefreshToken: old.RefreshToken, Values: old.Values}
	if t.RefreshToken != "" {
		c.RefreshToken = t.RefreshToken
	}
	if t.ExpiresIn > 0 {
		c.ExpiresAt = y.c.now().Add(time.Duration(t.ExpiresIn) * time.Second).UTC()
	}
	return c
}

// Exchange trades the code for tokens and reads the channel.
func (y *YouTube) Exchange(ctx context.Context, code, redirect, _, _ string) (Credentials, Identity, error) {
	t, err := y.token(ctx, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}})
	if err != nil {
		return Credentials{}, Identity{}, err
	}
	c := y.creds(t, Credentials{})
	if c.RefreshToken == "" {
		return Credentials{}, Identity{}, Permanent("YouTube: Google gave no refresh token; remove the app's access in the Google account and connect again")
	}
	var out struct {
		Items []struct {
			ID      string `json:"id"`
			Snippet struct {
				Title     string `json:"title"`
				CustomURL string `json:"customUrl"`
			} `json:"snippet"`
		} `json:"items"`
	}
	q := url.Values{"part": {"snippet"}, "mine": {"true"}}
	if err := y.get(ctx, c.AccessToken, "/youtube/v3/channels?"+q.Encode(), &out); err != nil {
		return Credentials{}, Identity{}, err
	}
	if len(out.Items) == 0 {
		return Credentials{}, Identity{}, Permanent("YouTube: the Google account that signed in has no channel")
	}
	ch := out.Items[0]
	id := Identity{RemoteID: ch.ID, Name: ch.Snippet.Title, Handle: ch.Snippet.CustomURL, URL: "https://www.youtube.com/channel/" + ch.ID,
		Scopes: strings.Fields(t.Scope)}
	if ch.Snippet.CustomURL != "" {
		id.URL = "https://www.youtube.com/" + ch.Snippet.CustomURL
	}
	return c, id, nil
}

// Refresh renews the access token; Google keeps the refresh token.
func (y *YouTube) Refresh(ctx context.Context, _ model.Account, c Credentials) (Credentials, error) {
	if c.RefreshToken == "" {
		return c, &Failure{Expired: true, Message: "YouTube: the channel has no refresh token; connect it again"}
	}
	t, err := y.token(ctx, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {c.RefreshToken}})
	if err != nil {
		return c, err
	}
	return y.creds(t, c), nil
}

// youtubeFailure reads the Data API's error reasons: the daily quota and
// the upload limit wait for the next quota day (midnight Pacific).
func (y *YouTube) failure(err error, body []byte) error {
	f, ok := AsFailure(err)
	if !ok {
		return err
	}
	var e struct {
		Error struct {
			Message string `json:"message"`
			Errors  []struct {
				Reason string `json:"reason"`
			} `json:"errors"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil || len(e.Error.Errors) == 0 {
		return f
	}
	f.Code = e.Error.Errors[0].Reason
	switch f.Code {
	case "quotaExceeded", "dailyLimitExceeded":
		f.Temporary, f.Expired = true, false
		f.RetryAfter = youtubeNextQuotaDay(y.c.now())
		f.Message = "YouTube: the daily API quota is used up; the upload is tried again after midnight Pacific time"
	case "uploadLimitExceeded":
		f.Temporary, f.Expired = true, false
		f.RetryAfter = youtubeNextQuotaDay(y.c.now())
		f.Message = "YouTube: the channel reached its upload limit for today; the upload is tried again tomorrow"
	case "rateLimitExceeded", "userRateLimitExceeded", "backendError":
		f.Temporary = true
	case "authError", "invalidCredentials":
		f.Expired = true
	case "forbidden", "insufficientPermissions":
		f.Message = "YouTube refused the request: the connected account may not manage this channel (" + e.Error.Message + ")"
	}
	return f
}

// youtubeNextQuotaDay is the wait until the quota resets at midnight
// Pacific time.
func youtubeNextQuotaDay(now time.Time) time.Duration {
	loc, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		loc = time.FixedZone("PST", -8*3600)
	}
	t := now.In(loc)
	next := time.Date(t.Year(), t.Month(), t.Day()+1, 0, 5, 0, 0, loc)
	return next.Sub(now)
}

func (y *YouTube) get(ctx context.Context, token, path string, out any) error {
	r, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodGet, URL: y.cfg.APIURL + path,
		Header: http.Header{"Authorization": {"Bearer " + token}}, Secrets: []string{token}}, out)
	if err != nil {
		return y.failure(err, r.Body)
	}
	return nil
}

// Publish uploads the variant's video and sets its thumbnail, captions and
// playlist; each is a checkpoint.
func (y *YouTube) Publish(ctx context.Context, req Request) (Published, error) {
	r := &req
	v := r.Video
	if v == nil {
		return Published{}, Permanent("YouTube: the post has no video")
	}
	token := r.Credentials.AccessToken
	if token == "" {
		return Published{}, &Failure{Expired: true, Message: "YouTube: the channel has no token; connect it again"}
	}
	id, ok := r.Done("video")
	if !ok {
		var err error
		if id, err = y.upload(ctx, r, *v); err != nil {
			return Published{}, err
		}
		if err := r.Save("video", id); err != nil {
			return Published{}, err
		}
	}
	if v.Thumbnail != nil || len(v.Captions) > 0 {
		if err := y.waitProcessed(ctx, token, id); err != nil {
			return Published{}, err
		}
	}
	if v.Thumbnail != nil {
		if _, ok := r.Done("thumbnail"); !ok {
			data, err := ReadAll(r.Media, v.Thumbnail.SHA, 50<<20)
			if err != nil {
				return Published{}, err
			}
			q := url.Values{"videoId": {id}, "uploadType": {"media"}}
			resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPost, URL: y.cfg.APIURL + "/upload/youtube/v3/thumbnails/set?" + q.Encode(),
				Header: http.Header{"Authorization": {"Bearer " + token}}, Body: bytes.NewReader(data), ContentType: v.Thumbnail.Type, Secrets: []string{token}}, nil)
			if err != nil {
				return Published{}, y.failure(err, resp.Body)
			}
			if err := r.Save("thumbnail", v.Thumbnail.SHA); err != nil {
				return Published{}, err
			}
		}
	}
	for _, c := range v.Captions {
		step := "caption:" + c.Lang
		if _, ok := r.Done(step); ok {
			continue
		}
		cid, err := y.caption(ctx, r, id, c)
		if err != nil {
			return Published{}, err
		}
		if err := r.Save(step, cid); err != nil {
			return Published{}, err
		}
	}
	if pl := strings.TrimSpace(v.Playlist); pl != "" {
		if _, ok := r.Done("playlist"); !ok {
			var out struct {
				ID string `json:"id"`
			}
			body := map[string]any{"snippet": map[string]any{"playlistId": pl, "resourceId": map[string]any{"kind": "youtube#video", "videoId": id}}}
			resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPost, URL: y.cfg.APIURL + "/youtube/v3/playlistItems?part=snippet",
				Header: http.Header{"Authorization": {"Bearer " + token}}, JSON: body, Secrets: []string{token}}, &out)
			if err != nil {
				return Published{}, y.failure(err, resp.Body)
			}
			if err := r.Save("playlist", out.ID); err != nil {
				return Published{}, err
			}
		}
	}
	u := "https://www.youtube.com/watch?v=" + id
	if v.Shorts {
		u = "https://www.youtube.com/shorts/" + id
	}
	return Published{RemoteID: id, URL: u}, nil
}

// youtubeResource is the video resource of the upload.
func youtubeResource(v model.Video) map[string]any {
	snippet := map[string]any{"title": v.Title, "description": v.FullDescription()}
	if len(v.Tags) > 0 {
		snippet["tags"] = v.Tags
	}
	cat := v.Category
	if cat == "" {
		cat = "28"
	}
	snippet["categoryId"] = cat
	if v.Lang != "" {
		snippet["defaultLanguage"] = v.Lang
		snippet["defaultAudioLanguage"] = v.Lang
	}
	privacy := v.Privacy
	status := map[string]any{"selfDeclaredMadeForKids": v.ForKids, "containsSyntheticMedia": v.Synthetic}
	if v.PublishAt != "" {
		// publishAt works only on a private video that was never public.
		privacy = "private"
		status["publishAt"] = v.PublishAt
	}
	if privacy == "" {
		privacy = "public"
	}
	status["privacyStatus"] = privacy
	return map[string]any{"snippet": snippet, "status": status}
}

// upload runs the resumable upload: a session (kept as a checkpoint), the
// bytes in chunks, and on a later attempt the session's offset first.
func (y *YouTube) upload(ctx context.Context, r *Request, v model.Video) (string, error) {
	token := r.Credentials.AccessToken
	size := v.File.Size
	if size <= 0 {
		n, err := youtubeSize(r.Media, v.File.SHA)
		if err != nil {
			return "", err
		}
		size = n
	}
	ctype := v.File.Type
	if ctype == "" {
		ctype = "video/*"
	}
	session, resumed := r.Done("upload_session")
	offset := int64(0)
	if resumed {
		off, id, err := y.query(ctx, token, session, size)
		switch {
		case err != nil:
			return "", err
		case id != "":
			return id, nil
		case off < 0: // the session is gone: start again
			resumed = false
		default:
			offset = off
		}
	}
	if !resumed {
		h := http.Header{
			"Authorization":           {"Bearer " + token},
			"X-Upload-Content-Length": {strconv.FormatInt(size, 10)},
			"X-Upload-Content-Type":   {ctype},
		}
		raw, _ := json.Marshal(youtubeResource(v))
		q := url.Values{"uploadType": {"resumable"}, "part": {"snippet,status"}}
		resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPost, URL: y.cfg.APIURL + "/upload/youtube/v3/videos?" + q.Encode(),
			Header: h, Body: bytes.NewReader(raw), ContentType: "application/json; charset=UTF-8", Secrets: []string{token}}, nil)
		if err != nil {
			return "", y.failure(err, resp.Body)
		}
		session = resp.Header.Get("Location")
		if session == "" {
			return "", Permanent("YouTube: the upload session was not opened")
		}
		if err := r.Save("upload_session", session); err != nil {
			return "", err
		}
	}
	rc, err := youtubeOpenAt(r.Media, v.File.SHA, offset)
	if err != nil {
		return "", err
	}
	defer func() { _ = rc.Close() }()
	buf := make([]byte, y.cfg.ChunkSize)
	for offset < size {
		n, err := io.ReadFull(rc, buf[:min(int64(len(buf)), size-offset)])
		if err != nil {
			return "", Permanent("YouTube: reading the video file: %v", err)
		}
		end := offset + int64(n) - 1
		h := http.Header{"Authorization": {"Bearer " + token}, "Content-Range": {fmt.Sprintf("bytes %d-%d/%d", offset, end, size)}}
		var out struct {
			ID string `json:"id"`
		}
		resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPut, URL: session, Header: h, Body: bytes.NewReader(buf[:n]),
			ContentType: ctype, Secrets: []string{token}}, &out)
		switch {
		case resp.Status == http.StatusPermanentRedirect:
			offset = youtubeRangeEnd(resp.Header.Get("Range")) + 1
			if offset <= 0 {
				return "", &Failure{Temporary: true, Message: "YouTube took none of the chunk; the upload is resumed later"}
			}
			if offset != end+1 {
				// YouTube kept less than was sent: reread the file from
				// its offset.
				_ = rc.Close()
				if rc, err = youtubeOpenAt(r.Media, v.File.SHA, offset); err != nil {
					return "", err
				}
			}
		case err != nil:
			return "", y.failure(err, resp.Body)
		default:
			if out.ID == "" {
				return "", Permanent("YouTube: the upload finished but the video id did not come back")
			}
			return out.ID, nil
		}
	}
	// Everything was sent but no final answer came: ask the session.
	_, id, err := y.query(ctx, token, session, size)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", &Failure{Temporary: true, Message: "YouTube has not confirmed the upload yet"}
	}
	return id, nil
}

// query asks a resumable session how far it got: the next offset, or the
// video id when it is complete; offset -1 when the session is gone.
func (y *YouTube) query(ctx context.Context, token, session string, size int64) (int64, string, error) {
	h := http.Header{"Authorization": {"Bearer " + token}, "Content-Range": {fmt.Sprintf("bytes */%d", size)}}
	var out struct {
		ID string `json:"id"`
	}
	resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPut, URL: session, Header: h, Body: bytes.NewReader(nil), Secrets: []string{token}}, &out)
	switch {
	case resp.Status == http.StatusPermanentRedirect:
		return youtubeRangeEnd(resp.Header.Get("Range")) + 1, "", nil
	case resp.Status == http.StatusNotFound || resp.Status == http.StatusGone:
		return -1, "", nil
	case err != nil:
		return 0, "", y.failure(err, resp.Body)
	}
	return size, out.ID, nil
}

// youtubeRangeEnd reads "bytes=0-N"; -1 when absent.
func youtubeRangeEnd(h string) int64 {
	_, after, ok := strings.Cut(h, "-")
	if !ok {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(after), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

// youtubeOpenAt opens a blob and skips to offset.
func youtubeOpenAt(m MediaSource, sha string, offset int64) (io.ReadCloser, error) {
	rc, err := m.Open(sha)
	if err != nil {
		return nil, Permanent("the video %s is not in the file store: %v", short(sha), err)
	}
	if offset > 0 {
		if _, err := io.CopyN(io.Discard, rc, offset); err != nil {
			_ = rc.Close()
			return nil, Permanent("YouTube: the video file is shorter than the uploaded part: %v", err)
		}
	}
	return rc, nil
}

// youtubeSize counts a blob's bytes.
func youtubeSize(m MediaSource, sha string) (int64, error) {
	rc, err := m.Open(sha)
	if err != nil {
		return 0, Permanent("the video %s is not in the file store: %v", short(sha), err)
	}
	defer func() { _ = rc.Close() }()
	return io.Copy(io.Discard, rc)
}

// waitProcessed polls the video until YouTube finished processing it, at
// most ProcessingTimeout.
func (y *YouTube) waitProcessed(ctx context.Context, token, id string) error {
	deadline := y.c.now().Add(y.cfg.ProcessingTimeout)
	for {
		var out struct {
			Items []struct {
				ProcessingDetails struct {
					ProcessingStatus        string `json:"processingStatus"`
					ProcessingFailureReason string `json:"processingFailureReason"`
				} `json:"processingDetails"`
			} `json:"items"`
		}
		q := url.Values{"part": {"processingDetails,status"}, "id": {id}}
		if err := y.get(ctx, token, "/youtube/v3/videos?"+q.Encode(), &out); err != nil {
			return err
		}
		if len(out.Items) > 0 {
			switch st := out.Items[0].ProcessingDetails; st.ProcessingStatus {
			case "succeeded":
				return nil
			case "failed", "terminated":
				return Permanent("YouTube could not process the video: %s", st.ProcessingFailureReason)
			}
		}
		if !y.c.now().Before(deadline) {
			return nil
		}
		if err := y.cfg.Sleep(ctx, y.cfg.PollEvery); err != nil {
			return &Failure{Temporary: true, Message: "YouTube: " + err.Error()}
		}
	}
}

// caption uploads one caption track as a multipart/related request.
func (y *YouTube) caption(ctx context.Context, r *Request, videoID string, c model.Caption) (string, error) {
	token := r.Credentials.AccessToken
	data, err := ReadAll(r.Media, c.SHA, 100<<20)
	if err != nil {
		return "", err
	}
	name := c.Name
	if name == "" {
		name = c.Lang
	}
	meta, _ := json.Marshal(map[string]any{"snippet": map[string]any{"videoId": videoID, "language": c.Lang, "name": name, "isDraft": false}})
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	pw, _ := mw.CreatePart(textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}})
	_, _ = pw.Write(meta)
	ctype := c.Type
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	pw, _ = mw.CreatePart(textproto.MIMEHeader{"Content-Type": {ctype}})
	_, _ = pw.Write(data)
	_ = mw.Close()
	var out struct {
		ID string `json:"id"`
	}
	q := url.Values{"uploadType": {"multipart"}, "part": {"snippet"}}
	resp, err := y.c.Do(ctx, Call{Service: "YouTube", Method: http.MethodPost, URL: y.cfg.APIURL + "/upload/youtube/v3/captions?" + q.Encode(),
		Header: http.Header{"Authorization": {"Bearer " + token}}, Body: &buf, ContentType: "multipart/related; boundary=" + mw.Boundary(), Secrets: []string{token}}, &out)
	if err != nil {
		return "", y.failure(err, resp.Body)
	}
	return out.ID, nil
}
