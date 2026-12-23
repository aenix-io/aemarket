package store

import (
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	pub "github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// The publishing records of the Content section (docs/design/content.md,
// "Model"):
//
//	content/posts/<yyyy>/<mm>/<id>.yaml     a variant (a post for one destination)
//	content/videos/<id>.yaml                a video
//	content/accounts.yaml                   the connected accounts
//	content/browser/<yyyy>/<mm>/<id>.yaml   a job of the browser worker
//
// They are kept apart from the sales dataset (Data), which goes whole to
// the board; Publishing reads them.
const (
	postsDir     = contentDir + "/posts"
	videosDir    = contentDir + "/videos"
	accountsPath = contentDir + "/accounts.yaml"
	browserDir   = contentDir + "/browser"
)

// PublishData are the publishing records.
type PublishData struct {
	Variants []pub.Variant
	Videos   []pub.Video
	Accounts []pub.Account
	Jobs     []pub.BrowserJob
	// accountsExtra keeps the unknown keys of accounts.yaml.
	accountsExtra map[string]any
}

// PublishChange is a change's publishing part.
type PublishChange struct {
	Variants []pub.Variant
	Videos   []pub.Video
	// Accounts replaces the whole list when not nil.
	Accounts       *[]pub.Account
	Jobs           []pub.BrowserJob
	DeleteVariants []string
	DeleteVideos   []string
}

func (c PublishChange) empty() bool {
	return c.Accounts == nil && len(c.Variants)+len(c.Videos)+len(c.Jobs)+len(c.DeleteVariants)+len(c.DeleteVideos) == 0
}

// isPublishPath reports a file of the publishing records, which the sales
// loader must not read as a content piece.
func isPublishPath(name string) bool {
	return name == accountsPath || strings.HasPrefix(name, postsDir+"/") || strings.HasPrefix(name, videosDir+"/") ||
		strings.HasPrefix(name, browserDir+"/")
}

// loadPublish decodes one publishing file into p; it reports whether the
// file was one.
func loadPublish(p *PublishData, paths map[string]string, name, id string, raw []byte) (bool, error) {
	switch {
	case name == accountsPath:
		var f pub.AccountsFile
		err := yaml.Unmarshal(raw, &f)
		if err == nil {
			p.Accounts, p.accountsExtra = f.Accounts, f.Extra
		}
		return true, err
	case strings.HasPrefix(name, postsDir+"/"):
		var x pub.Variant
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			p.Variants = append(p.Variants, x)
			paths[pathKey(postsDir, id)] = name
		}
		return true, err
	case strings.HasPrefix(name, videosDir+"/"):
		var x pub.Video
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			p.Videos = append(p.Videos, x)
		}
		return true, err
	case strings.HasPrefix(name, browserDir+"/"):
		var x pub.BrowserJob
		err := yaml.Unmarshal(raw, &x)
		if err == nil {
			x.ID = id
			p.Jobs = append(p.Jobs, x)
			paths[pathKey(browserDir, id)] = name
		}
		return true, err
	}
	return false, nil
}

func sortPublish(p *PublishData) {
	sort.Slice(p.Variants, func(i, j int) bool { return p.Variants[i].ID < p.Variants[j].ID })
	sort.Slice(p.Videos, func(i, j int) bool { return p.Videos[i].ID < p.Videos[j].ID })
	sort.Slice(p.Jobs, func(i, j int) bool { return p.Jobs[i].ID < p.Jobs[j].ID })
}

// Publishing is a copy of the publishing records: the caller may keep and
// change it.
func (s *Store) Publishing() PublishData {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p := s.publish
	p.Variants = append([]pub.Variant(nil), p.Variants...)
	p.Videos = append([]pub.Video(nil), p.Videos...)
	p.Accounts = append([]pub.Account(nil), p.Accounts...)
	p.Jobs = append([]pub.BrowserJob(nil), p.Jobs...)
	return p
}

// writesPublish are the file writes of a change's publishing records.
func (s *Store) writesPublish(c PublishChange, newPaths map[string]string) ([]gitstore.FileWrite, error) {
	var writes []gitstore.FileWrite
	put := func(p string, v any) error {
		data, err := yamlsafe.Marshal(v)
		if err != nil {
			return err
		}
		writes = append(writes, gitstore.FileWrite{Path: p, Data: data})
		return nil
	}
	dated := func(dir, id, at string) string {
		k := pathKey(dir, id)
		if p := s.paths[k]; p != "" {
			return p
		}
		p := datedPath(dir, id, at)
		newPaths[k] = p
		return p
	}
	for _, x := range c.Variants {
		at := x.CreatedAt
		if at == "" {
			at = x.ScheduledAt
		}
		if err := put(dated(postsDir, x.ID, at), x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Videos {
		if err := put(videosDir+"/"+x.ID+".yaml", x); err != nil {
			return nil, err
		}
	}
	for _, x := range c.Jobs {
		if err := put(dated(browserDir, x.ID, x.CreatedAt), x); err != nil {
			return nil, err
		}
	}
	if c.Accounts != nil {
		accts := *c.Accounts
		if accts == nil {
			accts = []pub.Account{}
		}
		if err := put(accountsPath, pub.AccountsFile{Accounts: accts, Extra: s.publish.accountsExtra}); err != nil {
			return nil, err
		}
	}
	for _, id := range c.DeleteVariants {
		if p := s.paths[pathKey(postsDir, id)]; p != "" {
			writes = append(writes, gitstore.FileWrite{Path: p})
		}
	}
	for _, id := range c.DeleteVideos {
		writes = append(writes, gitstore.FileWrite{Path: videosDir + "/" + id + ".yaml"})
	}
	return writes, nil
}

// applyPublish mirrors a committed change in the cache.
func (s *Store) applyPublish(c PublishChange) {
	p := &s.publish
	p.Variants = upsert(p.Variants, c.Variants, func(x pub.Variant) string { return x.ID }, c.DeleteVariants)
	p.Videos = upsert(p.Videos, c.Videos, func(x pub.Video) string { return x.ID }, c.DeleteVideos)
	p.Jobs = upsert(p.Jobs, c.Jobs, func(x pub.BrowserJob) string { return x.ID }, nil)
	if c.Accounts != nil {
		p.Accounts = append([]pub.Account(nil), (*c.Accounts)...)
	}
	for _, id := range c.DeleteVariants {
		delete(s.paths, pathKey(postsDir, id))
	}
}
