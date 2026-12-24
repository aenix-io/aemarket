package portal

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// LinkConfig is how the CRM reaches one face. Every face has an address and
// a key of its own.
type LinkConfig struct {
	// URL is the portal's internal address, https://host[:port].
	URL string
	// KeyFile holds the CRM's key for this face. It is read at every call,
	// so a replaced key needs no restart.
	KeyFile string
	// CAFile holds the certificate authority of the portal's internal
	// address (PEM). Without it the system's authorities are trusted; the
	// certificate is verified either way.
	CAFile string
	// PublicURL is the address guests open, shown to employees.
	PublicURL string
}

const (
	apiPrefix    = "/internal/v1/"
	callTimeout  = 15 * time.Second
	maxReply     = 16 << 20
	maxErrorText = 4 << 10
)

// client calls the internal listener of one face.
type client struct {
	base string
	key  func() (string, error)
	http *http.Client
}

func newClient(c LinkConfig) (*client, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Host == "" || u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" {
		return nil, errors.New("the portal's internal address must be https://host or https://host:port")
	}
	if u.Scheme != "https" {
		return nil, errors.New("the portal's internal address must start with https://, because the key travels with every call")
	}
	if c.KeyFile == "" {
		return nil, errors.New("the file with the portal's key is not set")
	}
	conf := &tls.Config{MinVersion: tls.VersionTLS13}
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return nil, fmt.Errorf("the portal's certificate authority: %w", err)
		}
		conf.RootCAs = x509.NewCertPool()
		if !conf.RootCAs.AppendCertsFromPEM(pem) {
			return nil, errors.New("the portal's certificate authority has no certificate")
		}
	}
	return &client{
		base: u.Scheme + "://" + u.Host + apiPrefix,
		key: func() (string, error) {
			raw, err := os.ReadFile(c.KeyFile)
			if err != nil {
				return "", fmt.Errorf("the portal's key: %w", err)
			}
			return strings.TrimSpace(string(raw)), nil
		},
		http: &http.Client{
			Timeout:   callTimeout,
			Transport: &http.Transport{TLSClientConfig: conf, ForceAttemptHTTP2: true, IdleConnTimeout: 90 * time.Second},
			// The key must not follow a redirect to another address.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// replyError is a refusal of the portal.
type replyError struct {
	Status int
	Code   string
	Detail string
}

func (e *replyError) Error() string {
	return fmt.Sprintf("the portal answered %d %s: %s", e.Status, e.Code, e.Detail)
}

// refusedWith reports a refusal with one of the portal's codes.
func refusedWith(err error, code string) bool {
	var e *replyError
	return errors.As(err, &e) && e.Code == code
}

func (c *client) call(ctx context.Context, method, path string, in, out any) error {
	key, err := c.key()
	if err != nil {
		return err
	}
	var body io.Reader = http.NoBody
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	r, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return fmt.Errorf("request: %w", err)
	}
	r.Header.Set("Authorization", "Bearer "+key)
	if in != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(r)
	if err != nil {
		return fmt.Errorf("the portal does not answer: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		e := &replyError{Status: resp.StatusCode}
		var p struct {
			Code   string `json:"code"`
			Detail string `json:"detail"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, maxErrorText)).Decode(&p) == nil {
			e.Code, e.Detail = p.Code, p.Detail
		}
		return e
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReply)).Decode(out); err != nil {
		return fmt.Errorf("the portal's answer does not read: %w", err)
	}
	return nil
}

type statusReply struct {
	Face string `json:"face"`
	App  string `json:"app"`
}

// standing is where the portal's last complete reconciliation left it.
type standing struct {
	Mark        string `json:"mark"`
	Revision    int64  `json:"revision"`
	CompletedAt string `json:"completed_at"`
}

// held is a projection the portal holds; the version and the first sign-in
// are of memberships only.
type held struct {
	Key      string `json:"key"`
	Hash     string `json:"hash"`
	Version  int64  `json:"version"`
	JoinedAt string `json:"joined_at"`
}

type removal struct {
	Kind    string `json:"kind"`
	Key     string `json:"key"`
	Version int64  `json:"version"`
}

type revocation struct {
	Membership string `json:"membership"`
	Version    int64  `json:"version"`
}

// delivery is one reconciliation: the differences, and what the portal must
// hold once they are applied. The portal applies it in one transaction and
// only on top of the mark it was computed for. A record it cannot read is
// left out and named in the answer; the others are applied.
type delivery struct {
	Base     string            `json:"base"`
	Mark     string            `json:"mark"`
	Revision int64             `json:"revision"`
	Put      []projection      `json:"put"`
	Remove   []removal         `json:"remove"`
	Expect   map[string]string `json:"expect"`
}

// delivered is the portal's answer to a delivery: the records it did not
// take. It keeps the earlier copy of such a record, if it has one.
type delivered struct {
	Refused []struct {
		Kind   string `json:"kind"`
		Key    string `json:"key"`
		Reason string `json:"reason"`
	} `json:"refused"`
}

func (c *client) status(ctx context.Context) (out statusReply, err error) {
	return out, c.call(ctx, http.MethodGet, "status", nil, &out)
}

func (c *client) standing(ctx context.Context) (out standing, err error) {
	return out, c.call(ctx, http.MethodGet, "reconciliations", nil, &out)
}

func (c *client) organizations(ctx context.Context) (out []held, err error) {
	return out, c.call(ctx, http.MethodGet, "projections/"+kindOrganization, nil, &out)
}

func (c *client) members(ctx context.Context) (out []held, err error) {
	return out, c.call(ctx, http.MethodGet, "members", nil, &out)
}

func (c *client) revocations(ctx context.Context) (out []revocation, err error) {
	return out, c.call(ctx, http.MethodGet, "revocations", nil, &out)
}

func (c *client) member(ctx context.Context, key string) (out memberRecord, err error) {
	return out, c.call(ctx, http.MethodGet, "projections/"+kindMember+"/"+url.PathEscape(key), nil, &out)
}

func (c *client) deliver(ctx context.Context, d delivery) (out delivered, err error) {
	return out, c.call(ctx, http.MethodPost, "reconciliations", d, &out)
}

func (c *client) revoke(ctx context.Context, r revocation) error {
	return c.call(ctx, http.MethodPost, "revocations", r, nil)
}
