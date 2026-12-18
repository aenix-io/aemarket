package contentbridge

import (
	"bufio"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

// MaxPicture is the largest picture the import stores, as the editor
// takes.
const MaxPicture = 20 << 20

// StorePictures puts the pictures of the found articles into the blob
// store and fills their records; a picture that cannot be stored is
// reported and left out of its article.
func StorePictures(found []Found, blobs *blobstore.Store) []Warning {
	var warns []Warning
	for i := range found {
		a := &found[i].Article
		for name, file := range found[i].Pictures {
			im, err := storePicture(blobs, file)
			if err != nil {
				warns = append(warns, Warning{file, err.Error()})
				delete(a.Images, name)
				continue
			}
			im.Alt = a.Images[name].Alt
			a.Images[name] = im
		}
		if len(a.Images) == 0 {
			a.Images = nil
		}
	}
	return warns
}

func storePicture(blobs *blobstore.Store, file string) (content.Image, error) {
	f, err := os.Open(file) //nolint:gosec // G304: a picture the owner's article names
	if err != nil {
		return content.Image{}, err
	}
	defer func() { _ = f.Close() }()
	br := bufio.NewReaderSize(f, 512)
	head, _ := br.Peek(512)
	typ := mime.TypeByExtension(strings.ToLower(filepath.Ext(file)))
	if typ == "" {
		typ = http.DetectContentType(head)
	}
	if mt, _, err := mime.ParseMediaType(typ); err == nil {
		typ = mt
	}
	sha, size, err := blobs.Put(br, MaxPicture)
	if err != nil {
		return content.Image{}, err
	}
	return content.Image{SHA256: sha, Size: size, Type: typ}, nil
}
