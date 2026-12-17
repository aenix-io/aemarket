package service

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"unicode"

	"github.com/aenix-io/aemarket/internal/blobstore"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Files: the bytes go to the blob store by their SHA-256, the metadata to
// files/ in the repository. Design: docs/design/crm.md, "Storage".

// MaxFileSize is the largest file an upload takes.
const MaxFileSize = 50 << 20

// ErrFilesNotConfigured refuses an upload on a server without a blob store.
var ErrFilesNotConfigured = &Error{Status: http.StatusPreconditionFailed, Code: "filesNotConfigured",
	Detail: "files are not configured on this server: set AEMARKET_FILES_DIR"}

// FileLinks are the records a file is attached to.
type FileLinks struct {
	DealID    string   `json:"deal_id,omitempty"`
	CompanyID string   `json:"company_id,omitempty"`
	PersonIDs []string `json:"person_ids,omitempty"`
}

// cleanFileName keeps a file's base name without control characters, at
// most 200 characters.
func cleanFileName(name string) string {
	name = path.Base(strings.ReplaceAll(strings.TrimSpace(name), `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '"' {
			return -1
		}
		return r
	}, name)
	if name == "." || name == "/" || name == "" {
		name = "file"
	}
	return trimTo(name, 200)
}

// fileType is a file's MIME type: by its extension when known, else by its
// first bytes.
func fileType(name string, head []byte) string {
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(name))); t != "" {
		if mt, _, err := mime.ParseMediaType(t); err == nil {
			return mt
		}
	}
	t := http.DetectContentType(head)
	if mt, _, err := mime.ParseMediaType(t); err == nil {
		return mt
	}
	return "application/octet-stream"
}

// UploadFile stores a file's bytes (at most MaxFileSize) and records it on
// a deal, a company or people.
func (s *Service) UploadFile(actor, name string, r io.Reader, links FileLinks) (model.File, error) {
	if s.Files == nil {
		return model.File{}, ErrFilesNotConfigured
	}
	d := s.store.Data()
	f := model.File{ID: newID(s.Now()), Name: cleanFileName(name), By: actor, At: s.stamp(),
		DealID: strings.TrimSpace(links.DealID), CompanyID: strings.TrimSpace(links.CompanyID), PersonIDs: cleanStrings(links.PersonIDs)}
	if f.DealID == "" && f.CompanyID == "" && len(f.PersonIDs) == 0 {
		return f, invalid("a file is attached to a deal, a company or a person")
	}
	if err := s.links(d, f.DealID, &f.CompanyID, f.PersonIDs); err != nil {
		return f, err
	}
	br := bufio.NewReaderSize(r, 512)
	head, _ := br.Peek(512)
	f.Type = fileType(f.Name, head)
	sha, size, err := s.Files.Put(br, MaxFileSize)
	switch {
	case errors.Is(err, blobstore.ErrTooLarge):
		return f, errf(http.StatusRequestEntityTooLarge, "tooLarge", "a file is at most %d MB", MaxFileSize>>20)
	case err != nil:
		return f, err
	case size == 0:
		return f, invalid("the file is empty")
	}
	f.SHA256, f.Size = sha, size
	return f, s.store.Apply(actor, "add file "+f.Name, store.Change{CRM: store.CRMChange{Files: []model.File{f}}})
}

// File is one file's metadata.
func (s *Service) File(id string) (model.File, error) {
	for _, f := range s.store.Data().CRM.Files {
		if f.ID == id {
			return f, nil
		}
	}
	return model.File{}, NotFound("file", id)
}

// OpenFile is a file's metadata and its bytes; the caller closes them.
func (s *Service) OpenFile(id string) (model.File, *os.File, error) {
	f, err := s.File(id)
	if err != nil {
		return f, nil, err
	}
	if s.Files == nil {
		return f, nil, ErrFilesNotConfigured
	}
	r, err := s.Files.Open(f.SHA256)
	if errors.Is(err, blobstore.ErrNotFound) {
		return f, nil, errf(http.StatusNotFound, "fileBytesMissing", "the bytes of %s are not in the file store", f.Name)
	}
	return f, r, err
}

// DeleteFile removes a file's record; its bytes stay in the store, which
// another record may share.
func (s *Service) DeleteFile(actor, id string) error {
	f, err := s.File(id)
	if err != nil {
		return err
	}
	return s.applyUndoable(actor, "delete file "+f.Name, undoMeta{model.UndoDelete, "file", id, f.Name}, s.store.Data(),
		store.Change{CRM: store.CRMChange{DeleteFiles: []string{id}}})
}
