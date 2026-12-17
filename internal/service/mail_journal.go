package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The journal of held messages: each message written in the CRM is put on
// disk (one JSON file per message, written to a temporary file, synced and
// renamed) before SendMail answers, and every change of its state is
// written the same way. On start the server reads the journal back:
//
//   - a message still pending is held until its send_at and then sent, so
//     a restart or a deploy neither loses it nor cuts its undo window;
//   - a message that was being handed to Gmail when the server stopped is
//     marked failed with the reason and not sent again (it may have gone);
//   - a finished message stays ten minutes, so the sender's status poll still
//     reads what became of it, and is then removed.
//
// On shutdown the held messages stay held (StopMail): the next instance
// sends them on time, and Undo keeps working across a deploy.

// mailSending is the journal state of a message being handed to Gmail.
const mailSending = "sending"

// journalKeep is how long a finished message stays known, in memory and
// in the journal, for the sender's status poll.
const journalKeep = 10 * time.Minute

// mailInterruptedSend is the error of a message a stopped server was
// sending.
const mailInterruptedSend = "the server stopped while this email was being sent, so it may have gone: check your Sent folder before sending it again"

type journalEntry struct {
	PendingMail
	Done string `json:"done,omitempty"`
}

func (s *Service) journalPath(id string) string {
	if s.CRMMail.JournalDir == "" || strings.ContainsAny(id, `/\.`) {
		return ""
	}
	return filepath.Join(s.CRMMail.JournalDir, id+".json")
}

// journal writes a held message's state durably; with no journal
// configured it does nothing.
func (s *Service) journal(p *pendingMail) error {
	path := s.journalPath(p.ID)
	if path == "" {
		return nil
	}
	e := journalEntry{PendingMail: p.PendingMail}
	if !p.done.IsZero() {
		e.Done = p.done.UTC().Format(time.RFC3339)
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return writeDurably(path, raw)
}

// writeDurably replaces a file with data so that a crash leaves either
// the old or the new content: a synced temporary file renamed over it,
// then the directory synced.
func writeDurably(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// RecoverMail reads the journal on start: pending messages are held until
// their time and then sent, interrupted ones are marked failed, finished
// ones older than a day are removed. It reports how many it scheduled.
func (s *Service) RecoverMail() (int, error) {
	dir := s.CRMMail.JournalDir
	if dir == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("mail journal: %w", err)
	}
	now := s.Now()
	st := &s.mail
	scheduled := 0
	var errs []error
	for _, de := range entries {
		name := de.Name()
		if strings.HasPrefix(name, ".tmp-") {
			_ = os.Remove(filepath.Join(dir, name))
			continue
		}
		if de.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		var e journalEntry
		if err := json.Unmarshal(raw, &e); err != nil || e.ID == "" {
			errs = append(errs, fmt.Errorf("mail journal: %s does not decode: %w", name, err))
			continue
		}
		p := &pendingMail{PendingMail: e.PendingMail}
		if e.Done != "" {
			if t, err := time.Parse(time.RFC3339, e.Done); err == nil {
				p.done = t
			}
		}
		switch p.Status {
		case MailPending:
			at, err := time.Parse(time.RFC3339, p.SendAt)
			delay := at.Sub(now)
			if err != nil || delay < 0 {
				delay = 0
			}
			id := p.ID
			st.mu.Lock()
			if st.pending == nil {
				st.pending = map[string]*pendingMail{}
			}
			st.pending[id] = p
			p.timer = time.AfterFunc(delay, func() { s.deliverPending(id) })
			st.mu.Unlock()
			scheduled++
			continue
		case mailSending:
			p.Status, p.Error, p.done = MailFailed, mailInterruptedSend, now
			if err := s.journal(p); err != nil {
				errs = append(errs, err)
			}
			s.mailLog().Warn("mail: a message was being sent when the server stopped; marked failed, not sent again", "by", p.By, "pending_id", p.ID)
		}
		if !p.done.IsZero() && now.Sub(p.done) > journalKeep {
			_ = os.Remove(filepath.Join(dir, name))
			continue
		}
		st.mu.Lock()
		if st.pending == nil {
			st.pending = map[string]*pendingMail{}
		}
		st.pending[p.ID] = p
		st.mu.Unlock()
	}
	if scheduled > 0 {
		s.mailLog().Info("mail: held messages from before the restart are scheduled", "count", scheduled)
	}
	return scheduled, errors.Join(errs...)
}

// StopMail stops the timers of the held messages on shutdown and leaves
// them held in the journal: the next instance sends them on time. A
// message being handed to Gmail right now is waited for, up to wait.
// Without a journal there is nowhere to keep them, so they are sent now
// instead.
func (s *Service) StopMail(wait time.Duration) {
	if s.CRMMail.JournalDir == "" {
		s.FlushMail()
		return
	}
	st := &s.mail
	st.mu.Lock()
	n := 0
	for _, p := range st.pending {
		if p.Status == MailPending && p.timer != nil && p.timer.Stop() {
			n++
		}
	}
	st.stopped = true
	st.mu.Unlock()
	if n > 0 {
		s.mailLog().Info("mail: held messages stay held for the next start", "count", n)
	}
	done := make(chan struct{})
	go func() {
		st.inflight.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(wait):
		s.mailLog().Warn("mail: a message was still being sent at shutdown; the next start marks it failed")
	}
}

// forget drops finished messages older than journalKeep from memory and
// the journal; the caller holds st.mu.
func (s *Service) forget(now time.Time) {
	st := &s.mail
	for k, x := range st.pending {
		if !x.done.IsZero() && now.Sub(x.done) > journalKeep {
			delete(st.pending, k)
			if p := s.journalPath(k); p != "" {
				_ = os.Remove(p)
			}
		}
	}
}
