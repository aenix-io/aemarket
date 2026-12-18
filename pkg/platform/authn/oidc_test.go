package authn

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestOIDCVerifiedIdentity(t *testing.T) {
	key, _ := rsa.GenerateKey(rand.Reader, 2048)
	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	var issuer string
	var signedToken string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"}})
	})
	enc := base64.RawURLEncoding.EncodeToString
	mux.HandleFunc("GET /keys", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "test", "n": enc(key.N.Bytes()), "e": enc(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		if r.ParseForm() != nil || r.Form.Get("code_verifier") == "" {
			t.Error("missing PKCE verifier")
		}
		writeJSON(w, 200, map[string]any{"access_token": "private", "token_type": "Bearer", "id_token": signedToken})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	issuer = srv.URL
	s := newTest(Config{OIDCIssuer: issuer, OIDCClientID: "client", OIDCHostedDomain: "example.com"})
	_, provider, err := s.provider(context.Background(), "oidc")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"valid", "signature", "audience", "nonce", "unverified", "domain", "issuer", "expired"} {
		t.Run(name, func(t *testing.T) {
			claims := map[string]any{"iss": issuer, "aud": "client", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": "nonce", "sub": "subject", "email": "Alice@Example.com", "email_verified": true, "hd": "example.com"}
			signer := key
			switch name {
			case "signature":
				signer = other
			case "audience":
				claims["aud"] = "other"
			case "nonce":
				claims["nonce"] = "wrong"
			case "unverified":
				claims["email_verified"] = false
			case "domain":
				claims["hd"] = "other.com"
			case "issuer":
				claims["iss"] = "https://evil.example"
			case "expired":
				claims["exp"] = time.Now().Add(-time.Hour).Unix()
			}
			raw, _ := json.Marshal(claims)
			head := enc([]byte(`{"alg":"RS256","kid":"test"}`)) + "." + enc(raw)
			sum := sha256.Sum256([]byte(head))
			sig, _ := rsa.SignPKCS1v15(rand.Reader, signer, crypto.SHA256, sum[:])
			jwt := head + "." + enc(sig)
			signedToken = jwt
			flow := newTest(Config{PublicURL: "https://market.test", OIDCIssuer: issuer, OIDCClientID: "client", OIDCClientSecret: "secret", OIDCHostedDomain: "example.com", Admins: []string{"oidc:alice@example.com"}})
			req := httptest.NewRequest("GET", "/auth/login/oidc", nil)
			response := httptest.NewRecorder()
			flow.handler().ServeHTTP(response, req)
			target, _ := url.Parse(response.Header().Get("Location"))
			state := target.Query().Get("state")
			if target.Query().Get("hd") != "example.com" || target.Query().Get("code_challenge_method") != "S256" || target.Query().Get("nonce") == "" {
				t.Fatal("missing OIDC protections")
			}
			flow.auth.mu.Lock()
			pending := flow.auth.pending[state]
			pending.Nonce = "nonce"
			flow.auth.pending[state] = pending
			flow.auth.mu.Unlock()
			req = httptest.NewRequest("GET", "/auth/callback/oidc?code=code&state="+state, nil)
			req.AddCookie(response.Result().Cookies()[0])
			response = httptest.NewRecorder()
			flow.handler().ServeHTTP(response, req)
			if name == "valid" {
				if response.Code != 302 || len(flow.auth.sessions) != 1 {
					t.Fatalf("OIDC callback: %d %s", response.Code, response.Body.String())
				}
			} else if response.Code != 403 || len(flow.auth.sessions) != 0 {
				t.Fatalf("invalid OIDC callback: %d", response.Code)
			}

			token := (&oauth2.Token{AccessToken: "private"}).WithExtra(map[string]any{"id_token": jwt})
			got, err := s.identify(context.Background(), loginState{Provider: "oidc", Nonce: "nonce"}, provider, token)
			if name == "valid" {
				if err != nil || got.Principal != "oidc:alice@example.com" {
					t.Fatalf("%+v %v", got, err)
				}
			} else if err == nil {
				t.Fatal("invalid identity accepted")
			}
		})
	}
}
