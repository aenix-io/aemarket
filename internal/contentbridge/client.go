package contentbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/content"
)

// Client calls a running aemarket's Content routes with a bearer token
// from aemarket's OAuth, as an MCP client does.
type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

// APIError is a refusal of the server with its problem code.
type APIError struct {
	Status int
	Code   string
	Detail string
}

func (e *APIError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Detail)
	}
	return fmt.Sprintf("%d %s", e.Status, http.StatusText(e.Status))
}

// IsConflict reports a refused save of a text that changed meanwhile.
func IsConflict(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.Status == http.StatusConflict
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 2 * time.Minute}
}

func (c *Client) do(ctx context.Context, method, p string, body io.Reader, ctype string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+p, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 300 {
		var pr struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
		_ = json.Unmarshal(raw, &pr)
		return &APIError{Status: resp.StatusCode, Code: pr.Code, Detail: pr.Detail}
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if w, ok := out.(io.Writer); ok {
		_, err = io.Copy(w, resp.Body)
		return err
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) json(ctx context.Context, method, p string, in, out any) error {
	var body io.Reader
	ctype := ""
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, ctype = bytes.NewReader(raw), "application/json"
	}
	return c.do(ctx, method, p, body, ctype, out)
}

// Summary is what the sync reads of an article in the list.
type Summary struct {
	ID    string            `json:"id"`
	Title string            `json:"title"`
	Hash  map[string]string `json:"hash"`
	Local map[string]string `json:"local"`
}

// ArticleDoc is what the sync reads of one article.
type ArticleDoc struct {
	ID     string                   `json:"id"`
	Images map[string]content.Image `json:"images"`
	Texts  map[string]struct {
		Text string `json:"text"`
		Hash string `json:"hash"`
	} `json:"texts"`
}

func esc(s string) string { return url.PathEscape(s) }

// Articles lists the articles.
func (c *Client) Articles(ctx context.Context) ([]Summary, error) {
	var out []Summary
	return out, c.json(ctx, http.MethodGet, "/api/content/articles", nil, &out)
}

// Article reads one article with its texts.
func (c *Client) Article(ctx context.Context, id string) (ArticleDoc, error) {
	var out ArticleDoc
	return out, c.json(ctx, http.MethodGet, "/api/content/articles/"+esc(id), nil, &out)
}

// PutText saves a version from base; a conflict is an APIError 409.
func (c *Client) PutText(ctx context.Context, id, lang, text, base string) (string, error) {
	var out struct {
		Hash string `json:"hash"`
	}
	err := c.json(ctx, http.MethodPut, "/api/content/articles/"+esc(id)+"/texts/"+esc(lang), map[string]string{"text": text, "base": base}, &out)
	return out.Hash, err
}

// SetLocal changes the file a version is mirrored to.
func (c *Client) SetLocal(ctx context.Context, id, lang, file string) error {
	return c.json(ctx, http.MethodPatch, "/api/content/articles/"+esc(id), map[string]any{"local": map[string]string{lang: file}}, nil)
}

// Comment leaves a comment on a fragment.
func (c *Client) Comment(ctx context.Context, id, lang, quote, text string) error {
	return c.json(ctx, http.MethodPost, "/api/content/articles/"+esc(id)+"/comments", map[string]string{"lang": lang, "quote": quote, "text": text}, nil)
}

// imagePath is a picture's address; the name goes in the query, where a
// "../" survives.
func imagePath(id, name string) string {
	return "/api/content/articles/" + esc(id) + "/image?name=" + url.QueryEscape(name)
}

// Picture writes a picture's bytes to w.
func (c *Client) Picture(ctx context.Context, id, name string, w io.Writer) error {
	return c.do(ctx, http.MethodGet, imagePath(id, name), nil, "", w)
}

// UploadPicture stores a file as the article's picture under name.
func (c *Client) UploadPicture(ctx context.Context, id, name, alt, file string) error {
	f, err := os.Open(file) //nolint:gosec // G304: a picture the owner's article names
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("name", name)
	_ = mw.WriteField("alt", alt)
	fw, err := mw.CreateFormFile("file", path.Base(name))
	if err != nil {
		return err
	}
	if _, err := io.Copy(fw, io.LimitReader(f, 21<<20)); err != nil {
		return err
	}
	if err := mw.Close(); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, "/api/content/articles/"+esc(id)+"/images", &body, mw.FormDataContentType(), nil)
}
