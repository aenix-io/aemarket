package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// Browsers opens a tab in an account's persistent browser profile.
type Browsers interface {
	// Open is a tab of the account's browser; release closes the tab,
	// unless keep asks to leave it for the owner (a handed-off or failed
	// job, which the owner finishes or inspects in the browser view).
	Open(ctx context.Context, accountID string) (p Page, release func(keep bool), err error)
}

// worker runs the jobs of the queue.
type worker struct {
	api      *client
	browsers Browsers
	name     string
	every    bool
	tmp      string
	log      *slog.Logger
}

// once claims and runs one job; it reports whether there was one.
func (w *worker) once(ctx context.Context) (bool, error) {
	job, err := w.api.claim(ctx, w.name)
	if err != nil || job == nil {
		return false, err
	}
	w.log.Info("browser job", "id", job.ID, "script", job.Script, "account", job.AccountID)
	out, runErr := w.run(ctx, *job)
	status, link, msg := out.Status, out.URL, ""
	if runErr != nil {
		status, msg = pub.JobFailed, runErr.Error()
		w.log.Warn("browser job failed", "id", job.ID, "err", runErr)
	}
	finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	if err := w.api.finish(finishCtx, job.ID, status, link, msg); err != nil {
		return true, fmt.Errorf("reporting the job %s: %w", job.ID, err)
	}
	return true, nil
}

// run downloads the job's files and runs its script.
func (w *worker) run(ctx context.Context, job pub.BrowserJob) (out Outcome, err error) {
	script, ok := scripts[job.Script]
	if !ok {
		return Outcome{}, fmt.Errorf("this worker has no script %q", job.Script)
	}
	dir, err := os.MkdirTemp(w.tmp, "job-"+safe(job.ID)+"-")
	if err != nil {
		return Outcome{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	files, err := w.download(ctx, job, dir)
	if err != nil {
		return Outcome{}, &StepError{Step: "download the files", Err: err}
	}
	page, release, err := w.browsers.Open(ctx, job.AccountID)
	if err != nil {
		return Outcome{}, &StepError{Step: "start the browser", Err: err}
	}
	keep := true
	defer func() { release(keep) }()
	st := &Steps{Page: page, Every: w.every, Shot: func(ctx context.Context, step string, png []byte) error {
		return w.api.screenshot(ctx, job.ID, step, png)
	}}
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("the script stopped: %v", r)
		}
	}()
	out, err = script(ctx, page, st, job, files)
	if err == nil && out.Status == "" {
		out.Status = pub.JobDone
	}
	if err == nil && !w.every {
		st.Snap(ctx, "end")
	}
	keep = err != nil || out.Status == pub.JobHandedOff || job.Script == pub.ScriptLogin
	return out, err
}

// download fetches the images and the cover into dir.
func (w *worker) download(ctx context.Context, job pub.BrowserJob, dir string) (Files, error) {
	f := Files{ByName: map[string]string{}, BySHA: map[string]string{}}
	ms := append([]pub.Media(nil), job.Input.Images...)
	if job.Input.Cover != nil {
		ms = append(ms, *job.Input.Cover)
	}
	for i, m := range ms {
		if _, done := f.BySHA[m.SHA]; done {
			continue
		}
		var buf bytes.Buffer
		if err := w.api.media(ctx, m.SHA, &buf); err != nil {
			return f, fmt.Errorf("the file %s: %w", m.Name, err)
		}
		name := path.Base(m.Name)
		if name == "." || name == "/" || name == "" {
			name = "file"
		}
		p := filepath.Join(dir, fmt.Sprintf("%02d-%s", i+1, safe(name)))
		if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
			return f, err
		}
		f.BySHA[m.SHA] = p
		f.ByName[m.Name] = p
	}
	return f, nil
}

func safe(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' || r == '.' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, s)
}

// loop runs jobs until ctx ends, waiting poll between empty claims.
func (w *worker) loop(ctx context.Context, poll time.Duration) {
	for {
		found, err := w.once(ctx)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return
			}
			w.log.Warn("browser worker", "err", err)
		}
		if found && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(poll):
		}
	}
}
