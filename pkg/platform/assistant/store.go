package assistant

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aeman/pkg/gitstore"

	"github.com/aenix-io/aemarket/pkg/platform/gitdb"
)

// Spaces keeps every user's space. Update runs fn on the user's space
// under a lock and stores the result in one write.
type Spaces interface {
	Get(login string) (Space, error)
	Update(login, actor, summary string, fn func(*Space) error) (Space, error)
}

// SpacePath is where a user's space lives in the data repository.
func SpacePath(login string) string {
	return "assistant/users/" + safeName(login) + ".yaml"
}

var unsafeRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// safeName turns a login (github:alice, oidc:a@b.c) into a file name that
// stays readable and cannot leave its folder.
func safeName(login string) string {
	s := unsafeRe.ReplaceAllString(strings.ToLower(login), "_")
	s = strings.Trim(s, "._")
	if s == "" {
		s = "_"
	}
	if len(s) > 80 {
		s = s[:80]
	}
	sum := sha256.Sum256([]byte(login))
	return s + "-" + hex.EncodeToString(sum[:4])
}

// GitSpaces stores spaces in the product's data repository, one file per
// user and one commit per change.
type GitSpaces struct {
	DB *gitdb.DB
	mu sync.Mutex
}

// Get reads the user's space at the head.
func (g *GitSpaces) Get(login string) (Space, error) {
	raw, err := g.DB.Repo().ReadFile(SpacePath(login))
	if errors.Is(err, gitstore.ErrNotFound) {
		return Space{}, nil
	}
	if err != nil {
		return Space{}, err
	}
	var s Space
	if err := yaml.Unmarshal(raw, &s); err != nil {
		return Space{}, fmt.Errorf("%s: %w", SpacePath(login), err)
	}
	return s, nil
}

// Update changes the space in one commit by actor.
func (g *GitSpaces) Update(login, actor, summary string, fn func(*Space) error) (Space, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s, err := g.Get(login)
	if err != nil {
		return Space{}, err
	}
	if err := fn(&s); err != nil {
		return Space{}, err
	}
	raw, err := yaml.Marshal(s)
	if err != nil {
		return Space{}, err
	}
	if err := g.DB.Commit(actor, summary, []gitstore.FileWrite{{Path: SpacePath(login), Data: raw}}, nil); err != nil {
		return Space{}, err
	}
	return s, nil
}

// MemSpaces keeps spaces in memory, for tests. It round-trips through YAML
// like GitSpaces, so tests see what the repository would hold.
type MemSpaces struct {
	mu    sync.Mutex
	files map[string][]byte
	// Commits counts the writes.
	Commits int
}

// Get implements Spaces.
func (m *MemSpaces) Get(login string) (Space, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.get(login)
}

func (m *MemSpaces) get(login string) (Space, error) {
	var s Space
	if raw, ok := m.files[login]; ok {
		if err := yaml.Unmarshal(raw, &s); err != nil {
			return s, err
		}
	}
	return s, nil
}

// Update implements Spaces.
func (m *MemSpaces) Update(login, _, _ string, fn func(*Space) error) (Space, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.get(login)
	if err != nil {
		return s, err
	}
	if err := fn(&s); err != nil {
		return Space{}, err
	}
	raw, err := yaml.Marshal(s)
	if err != nil {
		return Space{}, err
	}
	if m.files == nil {
		m.files = map[string][]byte{}
	}
	m.files[login] = raw
	m.Commits++
	return m.get(login)
}

// Conversation is one thread of questions and answers of one user.
type Conversation struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Created   string     `json:"created"`
	Updated   string     `json:"updated"`
	Turns     []Turn     `json:"turns"`
	Proposals []Proposal `json:"proposals"`
}

// ConversationBrief is a conversation in the history list.
type ConversationBrief struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Updated string `json:"updated"`
}

// Files keeps conversations and alerts as JSON files under Dir, one folder
// per user: they are personal and change with every answer, so they stay
// out of the data repository.
type Files struct {
	Dir string
	mu  sync.Mutex
	// amu serialises the read-modify-write of alert inboxes.
	amu sync.Mutex
}

func (f *Files) userDir(login string) string {
	return filepath.Join(f.Dir, "assistant", safeName(login))
}

var convIDRe = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

// ErrNotFound is a missing conversation, proposal, dashboard or change.
var ErrNotFound = errors.New("not found")

// Conversation reads one conversation.
func (f *Files) Conversation(login, id string) (Conversation, error) {
	var c Conversation
	if !convIDRe.MatchString(id) {
		return c, ErrNotFound
	}
	raw, err := os.ReadFile(f.convPath(login, id))
	if errors.Is(err, os.ErrNotExist) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal(raw, &c)
}

// SaveConversation writes a conversation whole.
func (f *Files) SaveConversation(login string, c Conversation) error {
	if !convIDRe.MatchString(c.ID) {
		return fmt.Errorf("bad conversation id %q", c.ID)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return f.write(login, "c-"+c.ID+".json", raw)
}

func (f *Files) write(login, name string, raw []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	dir := f.userDir(login)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

// convPath is a conversation's file: the id matches convIDRe and the
// login is folded into a safe directory name, so it stays under Dir.
func (f *Files) convPath(login, id string) string {
	return filepath.Clean(filepath.Join(f.userDir(login), "c-"+id+".json"))
}

// DeleteConversation removes a conversation.
func (f *Files) DeleteConversation(login, id string) error {
	if !convIDRe.MatchString(id) {
		return ErrNotFound
	}
	err := os.Remove(f.convPath(login, id))
	if errors.Is(err, os.ErrNotExist) {
		return ErrNotFound
	}
	return err
}

// Conversations lists a user's conversations, the latest first.
func (f *Files) Conversations(login string) ([]ConversationBrief, error) {
	ents, err := os.ReadDir(f.userDir(login))
	if errors.Is(err, os.ErrNotExist) {
		return []ConversationBrief{}, nil
	}
	if err != nil {
		return nil, err
	}
	out := []ConversationBrief{}
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, "c-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		c, err := f.Conversation(login, strings.TrimSuffix(strings.TrimPrefix(name, "c-"), ".json"))
		if err != nil {
			continue
		}
		out = append(out, ConversationBrief{ID: c.ID, Title: c.Title, Updated: c.Updated})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated > out[j].Updated })
	return out, nil
}

// Alerts reads a user's alert inbox.
func (f *Files) Alerts(login string) ([]Alert, error) {
	raw, err := os.ReadFile(filepath.Join(f.userDir(login), "alerts.json"))
	if errors.Is(err, os.ErrNotExist) {
		return []Alert{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Alert
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveAlerts writes a user's alert inbox.
func (f *Files) SaveAlerts(login string, a []Alert) error {
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return f.write(login, "alerts.json", raw)
}

// Subscribers are the logins with at least one alert rule.
func (f *Files) Subscribers() ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(f.Dir, "assistant", "subscribers.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	return out, json.Unmarshal(raw, &out)
}

// Subscribe adds or removes a login from the subscribers.
func (f *Files) Subscribe(login string, on bool) error {
	f.amu.Lock()
	defer f.amu.Unlock()
	list, err := f.Subscribers()
	if err != nil {
		return err
	}
	has := false
	out := list[:0:0]
	for _, l := range list {
		if l == login {
			has = true
			if !on {
				continue
			}
		}
		out = append(out, l)
	}
	if on && !has {
		out = append(out, login)
	}
	if on == has {
		return nil
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return err
	}
	dir := filepath.Join(f.Dir, "assistant")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".subscribers.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, "subscribers.json"))
}
