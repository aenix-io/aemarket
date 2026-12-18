package problem_test

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/aenix-io/aemarket/pkg/platform/problem"
)

func TestWriteAndJSON(t *testing.T) {
	w := httptest.NewRecorder()
	problem.WriteDebug(w, 403, "readOnly", "edit access required", "role viewer")
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != 403 || w.Header().Get("Content-Type") != "application/problem+json" || got["type"] != "about:blank" ||
		got["title"] != "Forbidden" || got["status"] != float64(403) || got["code"] != "readOnly" ||
		got["detail"] != "edit access required" || got["debug"] != "role viewer" {
		t.Fatalf("%d %v", w.Code, got)
	}
	w = httptest.NewRecorder()
	problem.Write(w, 401, "notAuthenticated", "Sign-in required.")
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	var p map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if _, has := p["debug"]; has {
		t.Fatalf("debug without one: %v", p)
	}
	w = httptest.NewRecorder()
	problem.JSON(w, 201, map[string]int{"n": 1})
	if w.Code != 201 || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Content-Type") != "application/json" || w.Body.String() != "{\"n\":1}\n" {
		t.Fatalf("%d %v %q", w.Code, w.Header(), w.Body.String())
	}
}
