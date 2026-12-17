package contentbridge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/content"
)

// SyncState is what both sides looked like at the last sync, per article
// and language: the sync tells which side changed since.
type SyncState struct {
	Versions map[string]Seen `json:"versions"`
}

// Seen is the hashes of one version at the last sync; "" is absent.
type Seen struct {
	Server string `json:"server"`
	Local  string `json:"local"`
}

// LoadState reads the state file; a missing one is an empty state.
func LoadState(p string) (SyncState, error) {
	st := SyncState{Versions: map[string]Seen{}}
	raw, err := os.ReadFile(p) //nolint:gosec // G304: the bridge's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return st, fmt.Errorf("%s: %w", p, err)
	}
	if st.Versions == nil {
		st.Versions = map[string]Seen{}
	}
	return st, nil
}

// Save writes the state file atomically.
func (st SyncState) Save(p string) error {
	raw, err := json.MarshalIndent(st, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return writeAtomic(p, raw, 0o600)
}

func writeAtomic(p string, data []byte, mode os.FileMode) error {
	p = filepath.Clean(p)
	tmp := p + ".aemarket-tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Action is one thing the sync did.
type Action struct {
	Article string `json:"article"`
	Lang    string `json:"lang"`
	File    string `json:"file"`
	// What is pulled (aemarket → file), pushed (file → aemarket),
	// conflict (both changed: the file's version kept aside) or a
	// picture's move.
	What   string `json:"what"`
	Detail string `json:"detail,omitempty"`
}

// Syncer mirrors the articles' versions between aemarket and the files
// their Local paths name.
type Syncer struct {
	Client *Client
	// ProjectsDir holds the project folders: a mirror file that is gone is
	// looked for one folder deeper there (Relocate), and the article's
	// path is moved to where it was found. "" looks nowhere.
	ProjectsDir string
	// Now names the conflict copies; tests pin it.
	Now func() time.Time
}

// Run does one round: for every article with mirrored files, a version
// changed only in aemarket is written to its file, one changed only in
// the file is saved to aemarket with the base hash, and when both changed
// the file's version is kept as <name>.local-<time>.md, aemarket's is
// written to the file and the article gets a comment naming the conflict.
// Nothing is deleted on either side.
func (s Syncer) Run(ctx context.Context, st *SyncState) ([]Action, error) {
	list, err := s.Client.Articles(ctx)
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	var acts []Action
	var errs []error
	for _, a := range list {
		if len(a.Local) == 0 {
			continue
		}
		var doc *ArticleDoc
		load := func() (*ArticleDoc, error) {
			if doc == nil {
				d, err := s.Client.Article(ctx, a.ID)
				if err != nil {
					return nil, err
				}
				doc = &d
			}
			return doc, nil
		}
		langs := make([]string, 0, len(a.Local))
		for l := range a.Local {
			langs = append(langs, l)
		}
		sort.Strings(langs)
		for _, lang := range langs {
			act, err := s.version(ctx, st, a, lang, load)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s %s: %w", a.ID, lang, err))
				continue
			}
			acts = append(acts, act...)
		}
	}
	return acts, errors.Join(errs...)
}

func (s Syncer) version(ctx context.Context, st *SyncState, a Summary, lang string, load func() (*ArticleDoc, error)) ([]Action, error) {
	file := a.Local[lang]
	if !isFile(file) {
		if moved := Relocate(s.ProjectsDir, file); moved != "" && moved != file {
			if err := s.Client.SetLocal(ctx, a.ID, lang, moved); err != nil {
				return nil, err
			}
			file = moved
		}
	}
	key := a.ID + "/" + lang
	v := versionSync{a: a, lang: lang, file: file, hs: a.Hash[lang], load: load}
	raw, err := os.ReadFile(file) //nolint:gosec // G304: the article's mirror file
	switch {
	case err == nil:
		v.local, v.hl = string(raw), content.Hash(string(raw))
	case !errors.Is(err, fs.ErrNotExist):
		return nil, err
	}
	seen, known := st.Versions[key]
	v.record = func(server, loc string) { st.Versions[key] = Seen{Server: server, Local: loc} }
	if v.hs == v.hl {
		v.record(v.hs, v.hl)
		return nil, nil
	}
	serverChanged, localChanged := v.hs != seen.Server, v.hl != seen.Local
	if !known {
		serverChanged, localChanged = v.hs != "", v.hl != ""
	}
	switch {
	case serverChanged && !localChanged:
		return s.pullVersion(ctx, v)
	case localChanged && !serverChanged:
		return s.pushVersion(ctx, v)
	}
	return s.resolveVersion(ctx, v)
}

// versionSync is one version of an article being synced: its file, the
// server's and the file's hashes and texts, and how to record the outcome.
type versionSync struct {
	a      Summary
	lang   string
	file   string
	hs, hl string
	local  string
	load   func() (*ArticleDoc, error)
	record func(server, loc string)
}

func (v versionSync) action() Action { return Action{Article: v.a.ID, Lang: v.lang, File: v.file} }

// pullVersion writes the server's text to the file: only aemarket changed.
func (s Syncer) pullVersion(ctx context.Context, v versionSync) ([]Action, error) {
	if v.hs == "" {
		v.record(v.hs, v.hl) // removed in aemarket: the file stays
		return nil, nil
	}
	d, err := v.load()
	if err != nil {
		return nil, err
	}
	text := d.Texts[v.lang].Text
	if err := s.writeLocal(v.file, text); err != nil {
		return nil, err
	}
	pics, err := s.pullPictures(ctx, d, v.file, text)
	v.record(d.Texts[v.lang].Hash, content.Hash(text))
	act := v.action()
	act.What = "pulled"
	return append([]Action{act}, pics...), err
}

// pushVersion sends the file's text to aemarket: only the file changed.
func (s Syncer) pushVersion(ctx context.Context, v versionSync) ([]Action, error) {
	if v.hl == "" {
		v.record(v.hs, v.hl) // the file was removed: aemarket keeps its text
		return nil, nil
	}
	d, err := v.load()
	if err != nil {
		return nil, err
	}
	pics, err := s.pushPictures(ctx, d, v.file, v.local)
	if err != nil {
		return pics, err
	}
	h, err := s.Client.PutText(ctx, v.a.ID, v.lang, v.local, v.hs)
	if IsConflict(err) {
		return pics, nil // aemarket moved meanwhile; the next round sees both changed
	}
	if err != nil {
		return pics, err
	}
	v.record(h, v.hl)
	act := v.action()
	act.What = "pushed"
	return append(pics, act), nil
}

// resolveVersion handles a version changed on both sides: aemarket wins,
// the file's text is kept next to it and a comment asks to compare.
func (s Syncer) resolveVersion(ctx context.Context, v versionSync) ([]Action, error) {
	d, err := v.load()
	if err != nil {
		return nil, err
	}
	text := d.Texts[v.lang].Text
	kept := ""
	if v.hl != "" {
		kept = conflictName(v.file, s.now())
		if err := writeAtomic(kept, []byte(v.local), 0o644); err != nil {
			return nil, err
		}
	}
	act := v.action()
	if v.hs == "" {
		// removed in aemarket, changed in the file: the file's text goes back
		h, err := s.Client.PutText(ctx, v.a.ID, v.lang, v.local, "")
		if err != nil && !IsConflict(err) {
			return nil, err
		}
		v.record(h, v.hl)
		act.What, act.Detail = "pushed", "the version was removed in aemarket and changed in the file"
		return []Action{act}, nil
	}
	if err := s.writeLocal(v.file, text); err != nil {
		return nil, err
	}
	pics, perr := s.pullPictures(ctx, d, v.file, text)
	v.record(d.Texts[v.lang].Hash, content.Hash(text))
	act.What = "conflict"
	if kept != "" {
		act.Detail = "the file's version is kept as " + kept
		if err := s.noteConflict(ctx, v, text, kept); err != nil {
			return append([]Action{act}, pics...), err
		}
	}
	return append([]Action{act}, pics...), perr
}

// noteConflict leaves a comment on the text that says where the file's
// version was saved.
func (s Syncer) noteConflict(ctx context.Context, v versionSync, text, kept string) error {
	quote := content.TitleOf(text)
	if quote == "" {
		quote = strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	}
	if quote == "" {
		return nil
	}
	note := fmt.Sprintf("The local file %s and this text changed at the same time. The text in aemarket was kept and written to the file; "+
		"the local version is saved as %s. Compare the two and carry over what is missing.", v.file, kept)
	return s.Client.Comment(ctx, v.a.ID, v.lang, quote, note)
}

func (s Syncer) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// conflictName is where the file's side of a conflict is kept:
// article.ru.md becomes article.ru.local-20261217-2105.md.
func conflictName(file string, at time.Time) string {
	base := strings.TrimSuffix(file, ".md")
	return base + ".local-" + at.Format("20060102-150405") + ".md"
}

func (s Syncer) writeLocal(file, text string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { //nolint:gosec // G301: the owner's project folder
		return err
	}
	return writeAtomic(file, []byte(text), 0o644)
}

// pullPictures writes the pictures a text names that the folder lacks.
func (s Syncer) pullPictures(ctx context.Context, d *ArticleDoc, file, text string) ([]Action, error) {
	var acts []Action
	for _, im := range content.Images(text) {
		name := content.CleanImageName(im.Src)
		if !content.LocalImage(im.Src) || name == "" {
			continue
		}
		if _, ok := d.Images[name]; !ok {
			continue
		}
		dst := filepath.Join(filepath.Dir(file), filepath.FromSlash(name))
		if isFile(dst) {
			continue
		}
		var buf bytes.Buffer
		if err := s.Client.Picture(ctx, d.ID, name, &buf); err != nil {
			return acts, err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: the owner's project folder
			return acts, err
		}
		if err := writeAtomic(dst, buf.Bytes(), 0o644); err != nil {
			return acts, err
		}
		acts = append(acts, Action{Article: d.ID, File: dst, What: "picture pulled", Detail: name})
	}
	return acts, nil
}

// pushPictures uploads the pictures a file's text names that aemarket
// lacks.
func (s Syncer) pushPictures(ctx context.Context, d *ArticleDoc, file, text string) ([]Action, error) {
	var acts []Action
	for _, im := range content.Images(text) {
		name := content.CleanImageName(im.Src)
		if !content.LocalImage(im.Src) || name == "" {
			continue
		}
		if _, ok := d.Images[name]; ok {
			continue
		}
		src := filepath.Join(filepath.Dir(file), filepath.FromSlash(name))
		if !isFile(src) {
			continue
		}
		if err := s.Client.UploadPicture(ctx, d.ID, name, im.Alt, src); err != nil {
			return acts, err
		}
		if d.Images == nil {
			d.Images = map[string]content.Image{}
		}
		d.Images[name] = content.Image{Alt: im.Alt}
		acts = append(acts, Action{Article: d.ID, File: src, What: "picture pushed", Detail: name})
	}
	return acts, nil
}
