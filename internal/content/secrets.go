package content

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// SecretStore keeps the accounts' credentials, by the account's
// SecretRef. They never go to the data repository.
type SecretStore interface {
	Get(ctx context.Context, ref string) (Credentials, error)
	Put(ctx context.Context, ref string, c Credentials) error
	Delete(ctx context.Context, ref string) error
	// Where names the store for the Channels tab.
	Where() string
}

// ErrNoSecret is a reference with nothing stored under it.
var ErrNoSecret = errors.New("no credentials are stored for this account: connect it again")

// FileSecrets keeps the credentials in one JSON file, mode 0600: the local
// fallback when the service runs outside Kubernetes.
type FileSecrets struct {
	Path string
	mu   sync.Mutex
}

// Where is the file.
func (f *FileSecrets) Where() string { return "file " + f.Path }

func (f *FileSecrets) read() (map[string]Credentials, error) {
	m := map[string]Credentials{}
	raw, err := os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("the secrets file %s does not decode: %w", f.Path, err)
	}
	return m, nil
}

func (f *FileSecrets) write(m map[string]Credentials) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.Path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(f.Path), ".content-secrets-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), f.Path)
}

// Get reads one entry.
func (f *FileSecrets) Get(_ context.Context, ref string) (Credentials, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return Credentials{}, err
	}
	c, ok := m[ref]
	if !ok {
		return Credentials{}, ErrNoSecret
	}
	return c, nil
}

// Put writes one entry.
func (f *FileSecrets) Put(_ context.Context, ref string, c Credentials) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	m[ref] = c
	return f.write(m)
}

// Delete removes one entry.
func (f *FileSecrets) Delete(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m, err := f.read()
	if err != nil {
		return err
	}
	delete(m, ref)
	return f.write(m)
}

// The in-cluster service account files.
const (
	saDir       = "/var/run/secrets/kubernetes.io/serviceaccount"
	SecretName  = "aemarket-content"
	secretField = "credentials-"
)

// KubeSecrets keeps the credentials in the Secret aemarket-content of the
// service's namespace, one data key per account, through the Kubernetes
// API with the pod's service account.
type KubeSecrets struct {
	// API is the API server's address (https://kubernetes.default.svc).
	API       string
	Namespace string
	Name      string
	// Token reads the service account token (it rotates).
	Token func() (string, error)
	HTTP  *http.Client
	mu    sync.Mutex
}

// InCluster is the store of the pod the service runs in; ok is false
// outside Kubernetes.
func InCluster() (*KubeSecrets, bool) {
	host, port := os.Getenv("KUBERNETES_SERVICE_HOST"), os.Getenv("KUBERNETES_SERVICE_PORT")
	ns, err := os.ReadFile(filepath.Join(saDir, "namespace"))
	if host == "" || port == "" || err != nil {
		return nil, false
	}
	ca, err := os.ReadFile(filepath.Join(saDir, "ca.crt"))
	if err != nil {
		return nil, false
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	hc := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return &KubeSecrets{
		API: "https://" + host + ":" + port, Namespace: strings.TrimSpace(string(ns)), Name: SecretName, HTTP: hc,
		Token: func() (string, error) {
			b, err := os.ReadFile(filepath.Join(saDir, "token"))
			return strings.TrimSpace(string(b)), err
		},
	}, true
}

// Where is the Secret.
func (k *KubeSecrets) Where() string { return "Kubernetes Secret " + k.Namespace + "/" + k.Name }

type kubeSecret struct {
	APIVersion string            `json:"apiVersion"`
	Kind       string            `json:"kind"`
	Metadata   kubeMeta          `json:"metadata"`
	Type       string            `json:"type,omitempty"`
	Data       map[string]string `json:"data,omitempty"`
}

type kubeMeta struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace,omitempty"`
	ResourceVersion string            `json:"resourceVersion,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
}

func (k *KubeSecrets) url(name bool) string {
	u := k.API + "/api/v1/namespaces/" + k.Namespace + "/secrets"
	if name {
		u += "/" + k.Name
	}
	return u
}

func (k *KubeSecrets) do(ctx context.Context, method, url string, body any) (int, []byte, error) {
	var rd io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return 0, nil, err
	}
	tok, err := k.Token()
	if err != nil {
		return 0, nil, fmt.Errorf("the service account token: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := k.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, raw, err
}

// load reads the Secret; a missing one is empty.
func (k *KubeSecrets) load(ctx context.Context) (kubeSecret, bool, error) {
	status, raw, err := k.do(ctx, http.MethodGet, k.url(true), nil)
	if err != nil {
		return kubeSecret{}, false, err
	}
	switch status {
	case http.StatusOK:
		var s kubeSecret
		if err := json.Unmarshal(raw, &s); err != nil {
			return kubeSecret{}, false, err
		}
		return s, true, nil
	case http.StatusNotFound:
		return kubeSecret{APIVersion: "v1", Kind: "Secret", Type: "Opaque",
			Metadata: kubeMeta{Name: k.Name, Namespace: k.Namespace, Labels: map[string]string{"app.kubernetes.io/name": "aemarket"}}}, false, nil
	}
	return kubeSecret{}, false, fmt.Errorf("reading the Secret %s/%s: %d %s", k.Namespace, k.Name, status, strings.TrimSpace(string(raw)))
}

// save writes the Secret; a conflict (someone else wrote it in between)
// is reported so the caller retries from a fresh read.
func (k *KubeSecrets) save(ctx context.Context, s kubeSecret, exists bool) (bool, error) {
	method, url := http.MethodPut, k.url(true)
	if !exists {
		method, url = http.MethodPost, k.url(false)
	}
	status, raw, err := k.do(ctx, method, url, s)
	if err != nil {
		return false, err
	}
	switch {
	case status == http.StatusConflict:
		return true, nil
	case status < 200 || status > 299:
		return false, fmt.Errorf("writing the Secret %s/%s: %d %s", k.Namespace, k.Name, status, strings.TrimSpace(string(raw)))
	}
	return false, nil
}

func secretKey(ref string) string {
	var b strings.Builder
	for _, r := range ref {
		if r == '-' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return secretField + b.String()
}

// Get reads one entry.
func (k *KubeSecrets) Get(ctx context.Context, ref string) (Credentials, error) {
	s, _, err := k.load(ctx)
	if err != nil {
		return Credentials{}, err
	}
	enc, ok := s.Data[secretKey(ref)]
	if !ok {
		return Credentials{}, ErrNoSecret
	}
	raw, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return Credentials{}, err
	}
	var c Credentials
	return c, json.Unmarshal(raw, &c)
}

// change applies a change to the Secret, retrying on a conflict.
func (k *KubeSecrets) change(ctx context.Context, f func(data map[string]string)) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	for range 5 {
		s, exists, err := k.load(ctx)
		if err != nil {
			return err
		}
		if s.Data == nil {
			s.Data = map[string]string{}
		}
		f(s.Data)
		conflict, err := k.save(ctx, s, exists)
		if err != nil || !conflict {
			return err
		}
	}
	return fmt.Errorf("writing the Secret %s/%s: it kept changing under us", k.Namespace, k.Name)
}

// Put writes one entry.
func (k *KubeSecrets) Put(ctx context.Context, ref string, c Credentials) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return k.change(ctx, func(d map[string]string) { d[secretKey(ref)] = base64.StdEncoding.EncodeToString(raw) })
}

// Delete removes one entry.
func (k *KubeSecrets) Delete(ctx context.Context, ref string) error {
	return k.change(ctx, func(d map[string]string) { delete(d, secretKey(ref)) })
}
