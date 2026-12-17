package content

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// DevTo publishes articles on dev.to through the Forem API v1
// (developers.forem.com/api/v1, [FOREM]) with the owner's API key. The
// API has no image upload: the images go by the service's public URL.
type DevTo struct {
	cfg DevToConfig
	c   Client
}

// DevToConfig configures the dev.to connector.
type DevToConfig struct {
	HTTP *http.Client
	Now  func() time.Time
	// BaseURL is the Forem instance (default https://dev.to).
	BaseURL string
}

// NewDevTo is the dev.to connector.
func NewDevTo(cfg DevToConfig) *DevTo {
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://dev.to"
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &DevTo{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is devto.
func (d *DevTo) Destination() model.Destination { return model.DestDevTo }

func (d *DevTo) header(key string) http.Header {
	return http.Header{"Api-Key": {key}, "Accept": {"application/vnd.forem.api-v1+json"}}
}

// Connect checks the API key and reads the user.
func (d *DevTo) Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error) {
	key := strings.TrimSpace(values["api_key"])
	if key == "" {
		return Credentials{}, Identity{}, Permanent("dev.to: give the API key")
	}
	var me struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
	}
	if _, err := d.c.Do(ctx, Call{Service: "dev.to", Method: http.MethodGet, URL: d.cfg.BaseURL + "/api/users/me", Header: d.header(key),
		Secrets: []string{key}}, &me); err != nil {
		return Credentials{}, Identity{}, err
	}
	name := me.Name
	if name == "" {
		name = me.Username
	}
	return Credentials{Values: map[string]string{"api_key": key}},
		Identity{RemoteID: strconv.FormatInt(me.ID, 10), Name: name, Handle: "@" + me.Username, URL: d.cfg.BaseURL + "/" + me.Username}, nil
}

// cPublicImages rewrites the images of a Markdown body that refer to the
// variant's files by name (img/01.png) to the service's public URLs.
func cPublicImages(service, body string, r Request) (string, string, error) {
	cover := ""
	for _, p := range r.Variant.Parts {
		for _, md := range p.Media {
			if md.Name == "" {
				continue
			}
			isCover := strings.HasPrefix(cBaseName(md.Name), "cover")
			if !strings.Contains(body, "]("+md.Name) && !isCover {
				continue
			}
			u := ""
			if r.Media != nil {
				u = r.Media.PublicURL(md.SHA, md.Name)
			}
			if u == "" {
				return "", "", Permanent("%s takes images by URL, and the service has no public address for %s: set AEMARKET_PUBLIC_URL", service, md.Name)
			}
			body = strings.ReplaceAll(body, "]("+md.Name+")", "]("+u+")")
			body = strings.ReplaceAll(body, "]("+md.Name+" ", "]("+u+" ")
			if isCover && cover == "" {
				cover = u
			}
		}
	}
	return body, cover, nil
}

// Publish creates the article, or updates the one an earlier attempt
// created, so a retry never makes a second article.
func (d *DevTo) Publish(ctx context.Context, r Request) (Published, error) {
	var out Published
	key := r.Credentials.Value("api_key")
	if key == "" {
		return out, &Failure{Expired: true, Message: "dev.to: the account has no API key; connect it again"}
	}
	body, cover, err := cPublicImages("dev.to", r.Variant.Text(), r)
	if err != nil {
		return out, err
	}
	title := r.Variant.Field("title")
	if title == "" {
		title = r.Variant.Title
	}
	art := map[string]any{"title": title, "body_markdown": body, "published": r.Variant.Field("published") == "yes"}
	if s := r.Variant.Field("series"); s != "" {
		art["series"] = s
	}
	if cover != "" {
		art["main_image"] = cover
	}
	if s := r.Variant.Field("canonical_url"); s != "" {
		art["canonical_url"] = s
	}
	if s := r.Variant.Field("description"); s != "" {
		art["description"] = s
	}
	if s := r.Variant.Field("tags"); s != "" {
		var tags []string
		for _, t := range strings.Split(s, ",") {
			if t = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "#"))); t != "" {
				tags = append(tags, t)
			}
		}
		art["tags"] = strings.Join(tags, ", ")
	}
	if s := r.Variant.Field("organization_id"); s != "" {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return out, Permanent("dev.to: the organization id %q is not a number", s)
		}
		art["organization_id"] = n
	}
	var res struct {
		ID  int64  `json:"id"`
		URL string `json:"url"`
	}
	call := Call{Service: "dev.to", Method: http.MethodPost, URL: d.cfg.BaseURL + "/api/articles", Header: d.header(key),
		JSON: map[string]any{"article": art}, Secrets: []string{key}}
	if id, ok := r.Done("article"); ok {
		call.Method, call.URL = http.MethodPut, d.cfg.BaseURL+"/api/articles/"+id
	}
	if _, err := d.c.Do(ctx, call, &res); err != nil {
		return out, err
	}
	if res.ID == 0 {
		return out, Permanent("dev.to: the article was saved without an id in the answer")
	}
	if err := r.Save("article", strconv.FormatInt(res.ID, 10)); err != nil {
		return out, err
	}
	return Published{RemoteID: strconv.FormatInt(res.ID, 10), URL: res.URL}, nil
}
