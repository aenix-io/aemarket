package content

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
)

// PublicMediaPath is where the server answers a signed media link.
const PublicMediaPath = "/content-media/"

// BlobMedia opens the variants' files from the blob store and signs the
// public links outside services fetch them from (dev.to takes images by
// URL). A link holds the SHA-256, the file name, an expiry and an HMAC of
// the three, so nothing else in the store is reachable.
type BlobMedia struct {
	Files *blobstore.Store
	// Origin is the server's public origin; empty: no public links.
	Origin string
	// Key signs the links.
	Key []byte
	// TTL is how long a link works.
	TTL time.Duration
	Now func() time.Time
}

// Open reads a blob.
func (b BlobMedia) Open(sha string) (io.ReadCloser, error) { return b.Files.Open(sha) }

func (b BlobMedia) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b BlobMedia) sign(sha, name string, exp int64) string {
	m := hmac.New(sha256.New, b.Key)
	_, _ = io.WriteString(m, sha+"\n"+name+"\n"+strconv.FormatInt(exp, 10))
	return hex.EncodeToString(m.Sum(nil))
}

// PublicURL is a signed link to a blob.
func (b BlobMedia) PublicURL(sha, name string) string {
	if b.Origin == "" || len(b.Key) == 0 || !blobstore.ValidSHA(sha) {
		return ""
	}
	ttl := b.TTL
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour
	}
	if name == "" {
		name = "file"
	}
	name = safeName(name)
	exp := b.now().Add(ttl).Unix()
	q := url.Values{"exp": {strconv.FormatInt(exp, 10)}, "sig": {b.sign(sha, name, exp)}}
	return strings.TrimRight(b.Origin, "/") + PublicMediaPath + sha + "/" + url.PathEscape(name) + "?" + q.Encode()
}

// Verify checks a signed link's parts; ok is false for a forged or
// expired one.
func (b BlobMedia) Verify(sha, name, exp, sig string) bool {
	if len(b.Key) == 0 || !blobstore.ValidSHA(sha) {
		return false
	}
	n, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || b.now().Unix() > n {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(b.sign(sha, safeName(name), n)))
}

// safeName keeps a file name to what a URL path segment carries plainly.
func safeName(name string) string {
	name = name[strings.LastIndex(name, "/")+1:]
	var sb strings.Builder
	for _, r := range name {
		if r == '-' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	if sb.Len() == 0 {
		return "file"
	}
	return sb.String()
}
