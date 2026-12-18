package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/pkg/platform/access"
)

func TestBearerToolVerbs(t *testing.T) {
	f := salestest.New(t)
	p := access.Policy{Users: map[string]access.User{"reader": {GitHub: "reader"}, "writer": {GitHub: "writer"}}, Bindings: []access.Binding{{Role: "viewer", Users: []string{"reader"}}, {Role: "editor", Users: []string{"writer"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	s := New(Config{PublicURL: "https://market.test"}, f.Svc)
	for _, tc := range []struct {
		user, tool string
		allowed    bool
	}{{"reader", "sales_today", true}, {"reader", "sales_log_touch", false}, {"reader", "sales_connectors", false}, {"writer", "sales_today", true}} {
		token := s.gate.IssueSession("github:"+tc.user, nil, nil, true)
		raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tc.tool, "arguments": map[string]any{}}})
		r := httptest.NewRequest("POST", "/mcp", strings.NewReader(string(raw)))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		failed := strings.Contains(w.Body.String(), `"isError":true`) || strings.Contains(w.Body.String(), `"error":`)
		if w.Code != 200 || failed == tc.allowed {
			t.Errorf("%+v: %d %s", tc, w.Code, w.Body.String())
		}
	}
}
