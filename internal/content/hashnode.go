package content

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Hashnode publishes on the owner's Hashnode publication through its
// GraphQL API (gql.hashnode.com), which needs the Pro plan since
// 2026-06-11 ([HN-CHANGELOG]).
type Hashnode struct {
	cfg HashnodeConfig
	c   Client
}

// HashnodeConfig configures the Hashnode connector.
type HashnodeConfig struct {
	HTTP *http.Client
	Now  func() time.Time
	// Endpoint is the GraphQL endpoint (default https://gql.hashnode.com).
	Endpoint string
}

// NewHashnode is the Hashnode connector.
func NewHashnode(cfg HashnodeConfig) *Hashnode {
	if cfg.Endpoint == "" {
		cfg.Endpoint = "https://gql.hashnode.com"
	}
	return &Hashnode{cfg: cfg, c: Client{HTTP: cfg.HTTP, Now: cfg.Now}}
}

// Destination is hashnode.
func (h *Hashnode) Destination() model.Destination { return model.DestHashnode }

// gql runs one GraphQL request; errors in the answer are failures:
// temporary when rate limited, expired when not authenticated.
func (h *Hashnode) gql(ctx context.Context, token, query string, vars map[string]any, out any) error {
	body := map[string]any{"query": query}
	if vars != nil {
		body["variables"] = vars
	}
	var env struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message    string `json:"message"`
			Extensions struct {
				Code string `json:"code"`
			} `json:"extensions"`
		} `json:"errors"`
	}
	resp, err := h.c.Do(ctx, Call{Service: "hashnode", Method: http.MethodPost, URL: h.cfg.Endpoint,
		Header: http.Header{"Authorization": {token}}, JSON: body, Secrets: []string{token}}, &env)
	if err != nil {
		if f, ok := AsFailure(err); ok && json.Unmarshal(resp.Body, &env) == nil && len(env.Errors) > 0 {
			f.Code = env.Errors[0].Extensions.Code
		}
		return err
	}
	if len(env.Errors) > 0 {
		e := env.Errors[0]
		f := &Failure{Code: e.Extensions.Code, Message: "hashnode: " + e.Message}
		switch e.Extensions.Code {
		case "TOO_MANY_REQUESTS", "RATE_LIMITED":
			f.Temporary = true
		case "UNAUTHENTICATED":
			f.Expired = true
		case "INTERNAL_SERVER_ERROR":
			f.Temporary = true
		}
		return f
	}
	if out != nil {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return Permanent("hashnode: the answer does not decode: %v", err)
		}
	}
	return nil
}

// Connect checks the token and the publication.
func (h *Hashnode) Connect(ctx context.Context, values map[string]string) (Credentials, Identity, error) {
	tok := strings.TrimSpace(values["token"])
	pubID := strings.TrimSpace(values["publication_id"])
	if tok == "" || pubID == "" {
		return Credentials{}, Identity{}, Permanent("hashnode: give the personal access token and the publication id")
	}
	var me struct {
		Me struct {
			ID       string `json:"id"`
			Username string `json:"username"`
		} `json:"me"`
	}
	if err := h.gql(ctx, tok, "query { me { id username } }", nil, &me); err != nil {
		return Credentials{}, Identity{}, err
	}
	var pub struct {
		Publication *struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"publication"`
	}
	if err := h.gql(ctx, tok, "query Publication($id: ObjectId!) { publication(id: $id) { id title url } }", map[string]any{"id": pubID}, &pub); err != nil {
		return Credentials{}, Identity{}, err
	}
	if pub.Publication == nil {
		return Credentials{}, Identity{}, Permanent("hashnode: there is no publication %s", pubID)
	}
	return Credentials{Values: map[string]string{"token": tok, "publication_id": pubID}},
		Identity{RemoteID: pubID, Name: pub.Publication.Title, Handle: "@" + me.Me.Username, URL: pub.Publication.URL}, nil
}

var hnSlugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify makes a URL slug of a text: lower case, words joined by "-".
func Slugify(s string) string {
	return strings.Trim(hnSlugJunk.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

const hashnodePublish = `mutation PublishPost($input: PublishPostInput!) { publishPost(input: $input) { post { id slug url } } }`

// Publish publishes the post; an attempt that already published it (a
// checkpoint) returns the post without publishing again.
func (h *Hashnode) Publish(ctx context.Context, r Request) (Published, error) {
	if v, ok := r.Done("post"); ok {
		id, u, _ := strings.Cut(v, "|")
		return Published{RemoteID: id, URL: u}, nil
	}
	tok := r.Credentials.Value("token")
	pubID := r.Credentials.Value("publication_id")
	if pubID == "" {
		pubID = r.Account.RemoteID
	}
	if tok == "" {
		return Published{}, &Failure{Expired: true, Message: "hashnode: the account has no token; connect it again"}
	}
	title := r.Variant.Field("title")
	if title == "" {
		title = r.Variant.Title
	}
	body, cover, err := cPublicImages("hashnode", r.Variant.Text(), r)
	if err != nil {
		return Published{}, err
	}
	in := map[string]any{"title": title, "contentMarkdown": body, "publicationId": pubID}
	if s := r.Variant.Field("subtitle"); s != "" {
		in["subtitle"] = s
	}
	var tags []map[string]string
	for _, t := range strings.Split(r.Variant.Field("tags"), ",") {
		t = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		if t != "" {
			tags = append(tags, map[string]string{"slug": Slugify(t), "name": t})
		}
	}
	if len(tags) > 0 {
		in["tags"] = tags
	}
	if cover != "" {
		in["coverImageOptions"] = map[string]string{"coverImageURL": cover}
	}
	if s := r.Variant.Field("canonical_url"); s != "" {
		in["originalArticleURL"] = s
	}
	var res struct {
		PublishPost struct {
			Post struct {
				ID   string `json:"id"`
				Slug string `json:"slug"`
				URL  string `json:"url"`
			} `json:"post"`
		} `json:"publishPost"`
	}
	if err := h.gql(ctx, tok, hashnodePublish, map[string]any{"input": in}, &res); err != nil {
		return Published{}, err
	}
	p := res.PublishPost.Post
	if p.ID == "" {
		return Published{}, Permanent("hashnode: the post was published without an id in the answer")
	}
	if err := r.Save("post", p.ID+"|"+p.URL); err != nil {
		return Published{}, err
	}
	return Published{RemoteID: p.ID, URL: p.URL}, nil
}
