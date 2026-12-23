package service

import (
	"bufio"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// Files: the bytes go to the blob store by their SHA-256, the metadata to
// files/ in the repository. Design: docs/design/crm.md, "Storage".

// MaxFileSize is the largest file an upload takes.
const MaxFileSize = 50 << 20

// ErrFilesNotConfigured refuses an upload on a server without a blob store.
var ErrFilesNotConfigured = &Error{Status: http.StatusPreconditionFailed, Code: "filesNotConfigured",
	Detail: "Files cannot be stored on this server yet. An administrator needs to set up file storage.",
	Debug:  "set AEMARKET_FILES_DIR on the server"}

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
		return f, invalid("A file must belong to a deal, a company or a person.")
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
		return f, errf(http.StatusRequestEntityTooLarge, "tooLarge", "A file can be at most %d MB.", MaxFileSize>>20)
	case err != nil:
		return f, err
	case size == 0:
		return f, invalid("The file is empty.")
	}
	f.SHA256, f.Size = sha, size
	return f, s.store.Apply(actor, "add file "+f.Name, store.Change{CRM: store.CRMChange{Files: []model.File{f}}})
}

// File is one file's metadata.
func (s *Service) File(id string) (model.File, error) {
	for _, f := range s.store.Data().CRM.Files {
		if f.ID == id || slices.Contains(f.MergedIDs, id) {
			return f, nil
		}
	}
	return model.File{}, NotFound("file", id)
}

// fileThread is the thread a file came with: its ThreadID, else the
// thread whose messages carry it; "" for a file of its own.
func fileThread(d model.Dataset, f model.File) string {
	if f.ThreadID != "" {
		return f.ThreadID
	}
	for _, t := range d.CRM.Mail {
		for _, m := range t.Messages {
			if slices.Contains(m.FileIDs, f.ID) {
				return t.ID
			}
		}
	}
	return ""
}

// readableFile is a file the visitor may open: an attachment of a private
// thread is as private as the thread.
func (s *Service) readableFile(v Visitor, id string) (model.File, error) {
	f, err := s.File(id)
	if err != nil {
		return f, err
	}
	if tid := fileThread(s.store.Data(), f); tid != "" {
		if _, err := s.ReadableThread(v, tid); err != nil {
			if e, ok := AsError(err); ok && e.Status == http.StatusNotFound {
				return f, nil // the thread is gone: nothing left to keep private
			}
			return model.File{}, err
		}
	}
	return f, nil
}

// OpenFile is a file's metadata and its bytes, for a visitor who may read
// it; the caller closes them.
func (s *Service) OpenFile(v Visitor, id string) (model.File, *os.File, error) {
	f, err := s.readableFile(v, id)
	if err != nil {
		return f, nil, err
	}
	if s.Files == nil {
		return f, nil, ErrFilesNotConfigured
	}
	r, err := s.Files.Open(f.SHA256)
	if errors.Is(err, blobstore.ErrNotFound) {
		return f, nil, errf(http.StatusNotFound, "fileBytesMissing", "The file %s is listed, but its contents are missing on the server. Upload it again.", f.Name)
	}
	return f, r, err
}

// DeleteFile removes a file's record; its bytes stay in the store, which
// another record may share.
func (s *Service) DeleteFile(v Visitor, id string) error {
	f, err := s.readableFile(v, id)
	if err != nil {
		return err
	}
	return s.applyUndoable(v.Login, "delete file "+f.Name, undoMeta{model.UndoDelete, "file", id, f.Name}, s.store.Data(),
		store.Change{CRM: store.CRMChange{DeleteFiles: []string{id}}})
}
