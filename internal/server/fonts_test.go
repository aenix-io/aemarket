package server_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
)

// The fonts are served without a session: public form pages load them.
func TestFontsArePublic(t *testing.T) {
	f := salestest.New(t)
	ui := fstest.MapFS{"index.html": {Data: []byte("app")}, "fonts/Lato-Regular.woff2": {Data: []byte("wOF2")}, "fonts/Lato-Bold-latin.woff2": {Data: []byte("wOF2")}, "fonts/OFL.txt": {Data: []byte("x")},
		"secret.txt": {Data: []byte("no")}}
	srv := httptest.NewServer(server.New(server.Config{UI: ui, SessionKey: "a session key"}, f.Svc).Handler())
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string) (*http.Response, string) {
		resp, err := client.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	if resp, body := get("/fonts/Lato-Regular.woff2"); resp.StatusCode != http.StatusOK || body != "wOF2" || resp.Header.Get("Content-Type") != "font/woff2" ||
		resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("the font: %d %v %q", resp.StatusCode, resp.Header, body)
	}
	if resp, _ := get("/fonts/Lato-Bold-latin.woff2"); resp.StatusCode != http.StatusOK {
		t.Fatalf("the Latin part of the font: %d", resp.StatusCode)
	}
	for _, p := range []string{"/fonts/OFL.txt", "/fonts/Lato-Black.woff2", "/fonts/Lato-Bold-greek.woff2", "/fonts/..%2Fsecret.txt"} {
		if resp, _ := get(p); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", p, resp.StatusCode)
		}
	}
	if resp, _ := get("/"); resp.StatusCode != http.StatusFound {
		t.Fatalf("the interface still asks to sign in: %d", resp.StatusCode)
	}
}
