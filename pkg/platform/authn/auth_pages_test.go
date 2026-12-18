package authn

import (
	"bytes"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLoginPages(t *testing.T) {
	for _, tc := range []struct {
		name             string
		cfg              Config
		denied           bool
		status           int
		contains, absent string
	}{
		{"providers", Config{GitHubClientID: "gh", OIDCClientID: "oidc", OIDCIssuer: "https://accounts.google.com", OIDCName: "Workspace"}, false, 200, "Continue with Workspace", "<script"},
		{"generic", Config{GitHubClientID: "gh", OIDCClientID: "oidc", OIDCName: "Company <SSO>"}, false, 200, "Company &lt;SSO&gt;", "#4285f4"},
		{"single", Config{GitHubClientID: "gh"}, false, 302, "", "<main>"},
		{"denied", Config{GitHubClientID: "gh"}, true, 403, "This account has no access to aemarket. Ask an administrator.", "<script"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTest(tc.cfg)
			w := httptest.NewRecorder()
			s.renderLogin(w, httptest.NewRequest("GET", "/auth/login?return=%2Fpeople", nil), tc.denied)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.contains) || strings.Contains(w.Body.String(), tc.absent) {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			if tc.status != 302 && (!strings.Contains(w.Body.String(), "<style>") || !strings.Contains(w.Body.String(), githubMark)) {
				t.Fatal("missing style or GitHub mark")
			}
			if tc.name == "providers" && !strings.Contains(w.Body.String(), googleMark) {
				t.Fatal("missing Google mark")
			}
		})
	}
}

func TestConsentPageEscapesClient(t *testing.T) {
	var out bytes.Buffer
	err := consentPage.Execute(&out, map[string]string{"Product": "aemarket", "Client": "<script>alert(1)</script>", "Redirect": "https://client.test/callback", "Key": "request-key"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<style>", "aemarket", "&lt;script&gt;", `method="post"`, `value="request-key"`, `value="allow"`, `value="deny"`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s", want)
		}
	}
	if strings.Contains(out.String(), "<script>") {
		t.Fatal("unescaped client")
	}
}
