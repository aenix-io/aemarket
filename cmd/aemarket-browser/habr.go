package main

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// habrSelectors is everything the Habr script looks for, in one place: when
// Habr changes its editor, fix it here.
var habrSelectors = struct {
	Editor        string
	Login         *regexp.Regexp
	Title         []string
	Body          []string
	MarkdownMode  []string
	ImageInput    []string
	ToSettings    []string
	SettingsReady []string
	// Forbidden are the buttons the script never presses: publishing is
	// the owner's.
	Forbidden []string
}{
	Editor: "https://habr.com/ru/article/new/",
	Login:  regexp.MustCompile(`account\.habr\.com|/auth/|/login`),
	Title: []string{
		`[data-test-id="editor-title"] textarea`, `textarea[placeholder*="Заголовок"]`, `input[placeholder*="Заголовок"]`,
		`.tm-editor-title textarea`, `[contenteditable="true"][data-placeholder*="Заголовок"]`,
	},
	Body: []string{
		`[data-test-id="editor-body"] [contenteditable="true"]`, `.tm-article-editor [contenteditable="true"]`,
		`.ProseMirror[contenteditable="true"]`, `.ce-redactor [contenteditable="true"]`, `textarea[name="text"]`,
	},
	MarkdownMode:  []string{"Markdown", "Разметка Markdown"},
	ImageInput:    []string{`input[type="file"][accept*="image"]`, `input[type="file"]`},
	ToSettings:    []string{"Далее к настройкам", "К настройкам публикации", "Далее"},
	SettingsReady: []string{`[data-test-id="publication-settings"]`, `.tm-publication-settings`, `input[placeholder*="хаб"]`, `input[placeholder*="Хаб"]`},
	Forbidden:     []string{"Опубликовать", "Отправить на модерацию", "Publish"},
}

// runHabr fills Habr's editor and stops at the publication settings: the
// owner chooses hubs and tags and presses Publish himself, in the same
// browser through the browser view.
func runHabr(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, files Files) (Outcome, error) {
	s := habrSelectors
	in := job.Input
	if err := st.Do(ctx, "open the editor", func() error {
		if err := p.Navigate(ctx, s.Editor); err != nil {
			return err
		}
		if u, _ := p.URL(ctx); s.Login.MatchString(u) {
			return errors.New("Habr asks to log in: log in to the account through the browser view, then retry")
		}
		return nil
	}); err != nil {
		return Outcome{}, err
	}
	if err := st.Do(ctx, "title", func() error {
		sel, err := need(ctx, p, "title field", s.Title, loadTimeout)
		if err != nil {
			return err
		}
		return p.Fill(ctx, sel, in.Title)
	}); err != nil {
		return Outcome{}, err
	}
	if err := st.Do(ctx, "body", func() error {
		// The Markdown mode takes the owner's markup as it is; without it
		// the editor converts the pasted Markdown itself.
		if p.HasText(ctx, s.MarkdownMode) {
			if _, err := p.ClickText(ctx, s.MarkdownMode, findTimeout); err != nil {
				return err
			}
		}
		sel, err := need(ctx, p, "text editor", s.Body, findTimeout)
		if err != nil {
			return err
		}
		return p.Paste(ctx, sel, withoutImages(in.Body))
	}); err != nil {
		return Outcome{}, err
	}
	for i, img := range files.Images(job) {
		name := "image " + itoa(i+1)
		if err := st.Do(ctx, name, func() error {
			if !strings.HasSuffix(strings.ToLower(img), ".png") && !strings.HasSuffix(strings.ToLower(img), ".gif") {
				return errors.New("Habr takes only PNG and GIF images")
			}
			sel, err := need(ctx, p, "image upload", s.ImageInput, findTimeout)
			if err != nil {
				return err
			}
			if err := p.Upload(ctx, sel, []string{img}); err != nil {
				return err
			}
			time.Sleep(uploadSettle)
			return nil
		}); err != nil {
			return Outcome{}, err
		}
	}
	var at string
	if err := st.Do(ctx, "publication settings", func() error {
		if _, err := p.ClickText(ctx, s.ToSettings, findTimeout); err != nil {
			return errors.New("the button to the publication settings is not on the page")
		}
		if _, err := need(ctx, p, "publication settings screen", s.SettingsReady, loadTimeout); err != nil {
			return err
		}
		var err error
		at, err = p.URL(ctx)
		return err
	}); err != nil {
		return Outcome{}, err
	}
	st.Snap(ctx, "stopped at the settings")
	return Outcome{Status: pub.JobHandedOff, URL: at}, nil
}

// uploadSettle is how long an editor gets to take an uploaded file.
var uploadSettle = 3 * time.Second

func itoa(n int) string {
	if n < 10 {
		return string(rune('0' + n))
	}
	return itoa(n/10) + string(rune('0'+n%10))
}
