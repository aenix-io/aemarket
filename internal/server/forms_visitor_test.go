package server_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/store"
)

// The visitor's address and browser never reach the data repository.
func TestSubmissionKeepsNoVisitorAddress(t *testing.T) {
	w := newFormWorld(t)
	code, body := w.post(t, url.Values{"_token": {w.token(t)}, "name": {"Fay"}, "email": {"fay@acme.io"}, "company": {"Acme"}, "consent": {"on"},
		"_page": {"https://aenix.io/demo"}})
	if code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	subs := w.f.Store.Data().CRM.Submissions
	if len(subs) != 1 || subs[0].Page != "https://aenix.io/demo" {
		t.Fatalf("submissions: %+v", subs)
	}
	files := 0
	err := w.f.Store.History(func(c store.Commit) (bool, error) {
		paths, err := c.Paths()
		if err != nil {
			return false, err
		}
		for _, p := range paths {
			raw, ok, err := w.f.Store.FileAt(c.Hash, p)
			if err != nil {
				return false, err
			}
			if !ok {
				continue
			}
			files++
			for _, s := range []string{"127.0.0.1", "Go-http-client", "user_agent"} {
				if strings.Contains(string(raw), s) {
					t.Errorf("%s holds %s:\n%s", p, s, raw)
				}
			}
		}
		return true, nil
	})
	if err != nil || files == 0 {
		t.Fatalf("history: %d files, %v", files, err)
	}
}
