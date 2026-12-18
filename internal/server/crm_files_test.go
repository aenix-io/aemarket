package server_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// An upload goes past the 16 MB body limit of the other routes, up to the
// file limit.
func TestAFileUploadTakesMoreThanTheBodyLimit(t *testing.T) {
	f := salestest.New(t)
	bs, err := blobstore.New(filepath.Join(t.TempDir(), "files"))
	if err != nil {
		t.Fatal(err)
	}
	f.Svc.Files = bs
	co := salestest.Must[model.Company](t)(f.Svc.CreateCompany("tim", service.CompanyInput{Name: salestest.Str("Acme")}))
	srv := httptest.NewServer(server.New(server.Config{DevLogin: "tim", UI: fstest.MapFS{"index.html": {Data: []byte("x")}}}, f.Svc).Handler())
	t.Cleanup(srv.Close)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("company_id", co.ID)
	part, _ := mw.CreateFormFile("file", "big.bin")
	_, _ = part.Write(make([]byte, 20<<20))
	_ = mw.Close()
	resp, err := http.Post(srv.URL+"/api/files", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	var out model.File
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusCreated || out.Size != 20<<20 {
		t.Fatalf("a 20 MB file: %d %s", resp.StatusCode, raw)
	}

	// With a temporary directory that cannot be written (the container's
	// read-only root without AEMARKET_TMP), a large upload is refused as
	// the server's failure, without the server's paths in the answer.
	ro := filepath.Join(t.TempDir(), "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", ro)
	buf.Reset()
	mw = multipart.NewWriter(&buf)
	part, _ = mw.CreateFormFile("file", "big.bin")
	_, _ = part.Write(make([]byte, 9<<20))
	_ = mw.Close()
	resp, err = http.Post(srv.URL+"/api/files", mw.FormDataContentType(), &buf)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || bytes.Contains(raw, []byte(ro)) || !bytes.Contains(raw, []byte("uploadNotStored")) {
		t.Fatalf("an unwritable temporary directory: %d %s", resp.StatusCode, raw)
	}
}
