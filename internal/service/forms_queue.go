package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/forms"
	"github.com/aenix-io/aemarket/internal/statefile"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// The queue of form submissions the store could not take: each is one
// JSON file under <state>/forms-queue, written durably before the visitor
// is thanked, and applied in order by the reminders loop once the store
// writes again; a submission applied is removed from the queue. The queued
// entry keeps the form as it was, so a form edited or removed meanwhile
// still takes its lead.

const formsQueueDir = "forms-queue"

// queuedSubmission is one entry of the queue.
type queuedSubmission struct {
	ID      string               `json:"id"`
	Form    model.Form           `json:"form"`
	Answers map[string]any       `json:"answers"`
	Meta    forms.SubmissionMeta `json:"meta"`
	// EditKey is the hash of the edit link the visitor was given; the
	// token itself is never written down.
	EditKey  string `json:"edit_key,omitempty"`
	QueuedAt string `json:"queued_at"`
	Reason   string `json:"reason"`
	Attempts int    `json:"attempts,omitempty"`
	Error    string `json:"error,omitempty"`
}

// maxQueueAttempts bounds the tries of an entry the rules refuse (not the
// store): after them it is stored as a bare submission with the error.
const maxQueueAttempts = 5

func (s *Service) queueDir() string {
	if s.StateDir == "" {
		return ""
	}
	return filepath.Join(s.StateDir, formsQueueDir)
}

func (s *Service) queueSubmission(f model.Form, answers map[string]any, meta forms.SubmissionMeta, id, editKey string, cause error) error {
	q := queuedSubmission{ID: id, Form: f, Answers: answers, Meta: meta, EditKey: editKey, QueuedAt: s.stamp(), Reason: cause.Error()}
	raw, err := json.Marshal(q)
	if err != nil {
		return err
	}
	if err := statefile.Write(filepath.Join(s.queueDir(), id+".json"), raw); err != nil {
		return err
	}
	slog.Warn("forms: the store could not take a submission; it is queued and applied when writing works again",
		"form", f.Slug, "submission", id, "err", cause)
	return nil
}

// QueuedSubmissions is how many submissions wait in the queue.
func (s *Service) QueuedSubmissions() int {
	dir := s.queueDir()
	if dir == "" {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".") {
			n++
		}
	}
	return n
}

// DrainFormQueue applies the queued submissions, oldest first, and stops
// at the first one the store still cannot take. It returns how many were
// applied.
func (s *Service) DrainFormQueue() (int, error) {
	dir := s.queueDir()
	if dir == "" {
		return 0, nil
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".json") && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	applied := 0
	for _, name := range names {
		path := filepath.Join(dir, name)
		raw, err := os.ReadFile(path)
		if err != nil {
			return applied, err
		}
		var q queuedSubmission
		if err := json.Unmarshal(raw, &q); err != nil || q.ID == "" {
			return applied, fmt.Errorf("forms queue: %s does not decode: %w", name, err)
		}
		_, err = s.submit(q.Form, q.Answers, q.Meta, q.ID, q.EditKey)
		var we writeFailed
		switch {
		case err == nil:
		case errors.As(err, &we):
			return applied, fmt.Errorf("forms queue: the store still cannot write: %w", err)
		case q.Attempts+1 < maxQueueAttempts:
			q.Attempts++
			q.Error = err.Error()
			if raw, merr := json.Marshal(q); merr == nil {
				_ = statefile.Write(path, raw)
			}
			slog.Warn("forms queue: a queued submission was refused; will retry", "submission", q.ID, "attempt", q.Attempts, "err", err)
			continue
		default:
			// The rules keep refusing it (the form changed beyond use): the
			// answers are kept as a bare submission, so no lead is lost.
			q.Meta.Note = strings.TrimSpace(q.Meta.Note + " Queued while the store could not write; applying it failed: " + err.Error())
			bare := q.Form
			bare.Target = model.FormTarget{Kind: model.TargetNone}
			if _, err := s.submit(bare, q.Answers, q.Meta, q.ID, q.EditKey); err != nil {
				return applied, err
			}
		}
		if err := os.Remove(path); err != nil {
			return applied, err
		}
		applied++
	}
	if applied > 0 {
		slog.Info("forms queue: queued submissions applied", "count", applied)
	}
	return applied, nil
}

// drainFormQueueQuietly is the reminders loop's call: a store that still
// cannot write is logged once per tick, nothing more.
func (s *Service) drainFormQueueQuietly() {
	if n, err := s.DrainFormQueue(); err != nil {
		slog.Warn("forms queue: not applied yet", "applied", n, "waiting", s.QueuedSubmissions(), "err", err)
	}
}
