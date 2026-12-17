package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// Page is what a script does in a browser tab. The chromedp
// implementation is cdpPage; the tests use a recording fake.
type Page interface {
	Navigate(ctx context.Context, url string) error
	// Find waits up to timeout for the first of the CSS selectors that
	// matches a visible element and returns it.
	Find(ctx context.Context, sels []string, timeout time.Duration) (string, error)
	// Exists reports whether any of the selectors matches now.
	Exists(ctx context.Context, sels []string) bool
	// Fill puts a text into an input, a textarea or a contenteditable.
	Fill(ctx context.Context, sel, text string) error
	// Paste pastes plain text into an editor as the clipboard would.
	Paste(ctx context.Context, sel, text string) error
	// InsertHTML inserts HTML at the caret of a contenteditable.
	InsertHTML(ctx context.Context, sel, html string) error
	// Press sends a key (Enter, Tab) to an element.
	Press(ctx context.Context, sel, key string) error
	Click(ctx context.Context, sel string) error
	// ClickText waits up to timeout for a button or a link whose text is
	// one of texts, clicks it and returns the text it matched.
	ClickText(ctx context.Context, texts []string, timeout time.Duration) (string, error)
	// HasText reports whether a button or a link with one of the texts is
	// on the page.
	HasText(ctx context.Context, texts []string) bool
	// Upload gives files to a file input.
	Upload(ctx context.Context, sel string, files []string) error
	URL(ctx context.Context) (string, error)
	Screenshot(ctx context.Context) ([]byte, error)
}

// ErrNotFound is a selector or a button that is not on the page.
var ErrNotFound = errors.New("not on the page")

// Outcome is how a script ended.
type Outcome struct {
	Status pub.JobStatus
	URL    string
}

// StepError is a step that failed: the job fails with its name.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return "step " + e.Step + ": " + e.Err.Error() }

func (e *StepError) Unwrap() error { return e.Err }

// Steps runs a script's steps and takes the screenshot of each.
type Steps struct {
	Page Page
	// Shot posts a screenshot of a step.
	Shot func(ctx context.Context, step string, png []byte) error
	// Every: a screenshot after every step; otherwise only of the step
	// that failed and of the last one.
	Every bool
	// Names are the steps run, in order.
	Names []string
}

// Do runs one step.
func (s *Steps) Do(ctx context.Context, name string, f func() error) error {
	s.Names = append(s.Names, name)
	err := f()
	if s.Every || err != nil {
		s.Snap(ctx, name)
	}
	if err != nil {
		return &StepError{Step: name, Err: err}
	}
	return nil
}

// Snap takes and posts a screenshot; a failure to do so does not stop the
// script.
func (s *Steps) Snap(ctx context.Context, name string) {
	if s.Shot == nil {
		return
	}
	png, err := s.Page.Screenshot(ctx)
	if err != nil || len(png) == 0 {
		return
	}
	_ = s.Shot(ctx, name, png)
}

// Files are a job's downloaded files: the local path by the name the body
// refers to them with, and by SHA-256.
type Files struct {
	ByName map[string]string
	BySHA  map[string]string
}

// Paths of the job's images, in order.
func (f Files) Images(job pub.BrowserJob) []string {
	var out []string
	for _, m := range job.Input.Images {
		if p := f.BySHA[m.SHA]; p != "" && m.IsImage() {
			out = append(out, p)
		}
	}
	return out
}

// Script runs one kind of job.
type Script func(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, files Files) (Outcome, error)

// scripts are the scripts by name.
var scripts = map[string]Script{
	pub.ScriptHabr:            runHabr,
	pub.ScriptMediumImport:    runMedium,
	pub.ScriptLinkedInArticle: runLinkedIn,
	pub.ScriptOpenNet:         runOpenNet,
	pub.ScriptLogin:           runLogin,
}

// Timeouts of the scripts; the tests shorten them.
var (
	findTimeout  = 30 * time.Second
	loadTimeout  = 90 * time.Second
	loginTimeout = 15 * time.Minute
	loginPoll    = 5 * time.Second
)

// need finds one of the selectors or fails the step naming what it looked
// for.
func need(ctx context.Context, p Page, what string, sels []string, timeout time.Duration) (string, error) {
	sel, err := p.Find(ctx, sels, timeout)
	if err != nil {
		return "", fmt.Errorf("the %s is not on the page (looked for %s)", what, strings.Join(sels, ", "))
	}
	return sel, nil
}

// waitURL waits until the page's address matches re.
func waitURL(ctx context.Context, p Page, re *regexp.Regexp, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for {
		u, err := p.URL(ctx)
		if err == nil && re.MatchString(u) {
			return u, nil
		}
		if time.Now().After(deadline) {
			return u, fmt.Errorf("the page did not reach %s (it is at %s)", re, u)
		}
		select {
		case <-ctx.Done():
			return u, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
}

var (
	imageLine  = regexp.MustCompile(`(?m)^[ \t]*!\[[^\]]*\]\([^)]*\)[ \t]*$`)
	blankLines = regexp.MustCompile(`\n{3,}`)
)

// withoutImages drops the image lines of a Markdown body: the images are
// uploaded through the editor, not referenced by file name.
func withoutImages(md string) string {
	return strings.TrimSpace(blankLines.ReplaceAllString(imageLine.ReplaceAllString(md, ""), "\n\n"))
}

var htmlImage = regexp.MustCompile(`(?s)<figure>\s*<img[^>]*>\s*</figure>\s*|<img[^>]*>`)

// htmlWithoutImages drops the images of the HTML body.
func htmlWithoutImages(h string) string { return strings.TrimSpace(htmlImage.ReplaceAllString(h, "")) }
