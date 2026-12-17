package service_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
)

// A write the store refuses because its file did not decode reaches the
// caller as a 409 that names the file, not as a server failure.
func TestABrokenFileRefusalIsAConflictNamingTheFile(t *testing.T) {
	err := fmt.Errorf("update deal: %w", &store.BrokenFileError{Path: "crm/pipelines.yaml", Err: "yaml: line 3: bad indentation"})
	e, ok := service.AsError(err)
	if !ok || e.Status != http.StatusConflict || e.Code != "brokenFile" || !strings.Contains(e.Detail, "crm/pipelines.yaml") {
		t.Fatalf("got %+v, %v", e, ok)
	}
}
