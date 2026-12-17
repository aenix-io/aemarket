package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/server"
)

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestServeNeedsARepositoryAndASecret(t *testing.T) {
	if _, err := parseServe(nil, envOf(map[string]string{"AEMARKET_PUBLIC_URL": "https://market.example", "AEMARKET_SESSION_KEY": "s", "AEMARKET_GITHUB_CLIENT_ID": "id", "AEMARKET_GITHUB_CLIENT_SECRET": "secret"}), io.Discard); err == nil {
		t.Fatal("no data repository must not start")
	}
	if _, err := parseServe([]string{"--data-repo", "https://github.com/acme/sales"}, envOf(nil), io.Discard); err == nil {
		t.Fatal("unconfigured sign-in must not start")
	}
	c, err := parseServe(nil, envOf(map[string]string{
		"AEMARKET_REPO": "https://github.com/acme/sales", "AEMARKET_PUBLIC_URL": "https://market.example", "AEMARKET_SESSION_KEY": "s", "AEMARKET_GITHUB_CLIENT_ID": "id", "AEMARKET_GITHUB_CLIENT_SECRET": "secret",
		"AEMARKET_PIPEDRIVE_TOKEN": "pd", "AEMARKET_PIPEDRIVE_READONLY": "1", "AEMARKET_TZ": "Europe/Prague",
	}), io.Discard)
	if err != nil || c.Listen != "127.0.0.1:8790" || c.PipedriveToken != "pd" || !c.PipedriveReadOnly || c.Location.String() != "Europe/Prague" {
		t.Fatalf("cfg %+v err %v", c, err)
	}
	if c.FilesDir != filepath.Join("data", "files") {
		t.Fatalf("the files live under the data directory by default: %s", c.FilesDir)
	}
	if c.TmpDir != filepath.Join("data", "files", "tmp") {
		t.Fatalf("uploads spool under the files directory by default: %s", c.TmpDir)
	}
	c, err = parseServe([]string{"--data-repo", "/tmp/sales.git", "--dev-login", "tim", "--files-dir", "/srv/files"}, envOf(map[string]string{"AEMARKET_FILES_DIR": "/elsewhere"}), io.Discard)
	if err != nil || c.FilesDir != "/srv/files" {
		t.Fatalf("the flag wins: %+v %v", c.FilesDir, err)
	}
	c, err = parseServe([]string{"--data-repo", "/tmp/sales.git", "--dev-login", "tim"}, envOf(map[string]string{"AEMARKET_TMP": "/scratch"}), io.Discard)
	if err != nil || c.TmpDir != "/scratch" {
		t.Fatalf("AEMARKET_TMP: %+v %v", c.TmpDir, err)
	}
	spool := filepath.Join(t.TempDir(), "spool")
	t.Setenv("TMPDIR", os.Getenv("TMPDIR")) // restored after the test
	if err := useTmpDir(spool); err != nil || !strings.HasSuffix(os.TempDir(), "spool") {
		t.Fatalf("useTmpDir: %v %s", err, os.TempDir())
	}
}

func TestDevLoginIsLoopbackOnly(t *testing.T) {
	env := envOf(map[string]string{"AEMARKET_REPO": "/tmp/sales.git"})
	for _, listen := range []string{"127.0.0.1:8791", "localhost:8791", "[::1]:8791"} {
		if _, err := parseServe([]string{"--listen", listen, "--dev-login", "tym83"}, env, io.Discard); err != nil {
			t.Errorf("%s: %v", listen, err)
		}
	}
	for _, listen := range []string{":8791", "0.0.0.0:8791", "10.0.0.5:8791", "[::]:8791"} {
		if _, err := parseServe([]string{"--listen", listen, "--dev-login", "tym83"}, env, io.Discard); !errors.Is(err, server.ErrNotLoopback) {
			t.Errorf("%s: %v, want refused", listen, err)
		}
	}
}

func TestPipedriveReadOnlyFlag(t *testing.T) {
	for v, want := range map[string]bool{"": false, "0": false, "false": false, "no": false, "1": true, "true": true, "yes": true} {
		if got := yes(v); got != want {
			t.Errorf("yes(%q) = %v", v, got)
		}
	}
}

func TestV3Configuration(t *testing.T) {
	base := map[string]string{"AEMARKET_PUBLIC_URL": "https://market.example", "AEMARKET_SESSION_KEY": "s", "AEMARKET_GITHUB_CLIENT_ID": "id", "AEMARKET_GITHUB_CLIENT_SECRET": "secret", "AEMARKET_REPO": "https://github.com/acme/sales"}
	with := func(kv ...string) func(string) string {
		m := map[string]string{}
		for k, v := range base {
			m[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return envOf(m)
	}
	if _, err := parseServe([]string{"--listen", "0.0.0.0:8080", "--dev-fake-connectors"}, with(), io.Discard); err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("the fakes are refused off loopback: %v", err)
	}
	if _, err := parseServe([]string{"--listen", "127.0.0.1:8792", "--dev-fake-connectors"}, with(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if _, err := parseServe(nil, with("AEMARKET_SECRET_KEY", "short"), io.Discard); err == nil {
		t.Fatal("a short sealing key is refused at start")
	}
	if _, err := parseServe(nil, with("AEMARKET_GOOGLE_CLIENT_ID", "id"), io.Discard); err == nil {
		t.Fatal("a client id without its secret is refused")
	}
	c, err := parseServe(nil, with("AEMARKET_APOLLO_KEY", "k", "AEMARKET_SEQUENCE_INTERVAL", "30s", "AEMARKET_PUBLIC_URL", "https://aeman.example.com"), io.Discard)
	if err != nil || c.ApolloKey != "k" || c.SequenceInterval.Seconds() != 30 || c.PublicURL != "https://aeman.example.com" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestSignInRequiresPublicHTTPSOrigin(t *testing.T) {
	for _, origin := range []string{"", "http://market.example", "https://market.example/path", "https://user:secret@market.example", "https://market.example?query=1"} {
		_, err := parseServe(nil, envOf(map[string]string{"AEMARKET_REPO": "/tmp/repo", "AEMARKET_SESSION_KEY": "key", "AEMARKET_GITHUB_CLIENT_ID": "id", "AEMARKET_GITHUB_CLIENT_SECRET": "secret", "AEMARKET_PUBLIC_URL": origin}), io.Discard)
		if err == nil {
			t.Errorf("accepted origin %q", origin)
		}
	}
}
