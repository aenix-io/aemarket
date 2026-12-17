package main

import (
	"context"
	"errors"
	"regexp"
	"strconv"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// linkedInSelectors is everything the LinkedIn article script looks for.
var linkedInSelectors = struct {
	Editor      string
	Login       *regexp.Regexp
	Title       []string
	Body        []string
	CoverButton []string
	CoverInput  []string
	MediaButton []string
	ImageInput  []string
	Newsletter  []string
	Next        []string
	Publish     []string
	Article     *regexp.Regexp
}{
	Editor: "https://www.linkedin.com/article/new/",
	Login:  regexp.MustCompile(`/login|/checkpoint|/authwall|/uas/`),
	Title: []string{
		`#article-editor-headline__textarea`, `textarea[placeholder="Title"]`, `textarea[placeholder*="Title"]`,
		`[contenteditable="true"][data-placeholder="Title"]`,
	},
	Body: []string{
		`.article-editor-content [contenteditable="true"]`, `div.ProseMirror[contenteditable="true"]`,
		`[contenteditable="true"][role="textbox"]`, `.ql-editor[contenteditable="true"]`,
	},
	CoverButton: []string{"Upload from computer", "Add a cover image or video to your article."},
	CoverInput:  []string{`input[type="file"][id*="cover"]`, `input[type="file"][accept*="image"]`, `input[type="file"]`},
	MediaButton: []string{"Image", "Add media"},
	ImageInput:  []string{`input[type="file"][accept*="image"]`, `input[type="file"]`},
	Newsletter:  []string{`select[id*="newsletter"]`, `[data-test-id*="newsletter"] select`},
	Next:        []string{"Next"},
	Publish:     []string{"Publish"},
	Article:     regexp.MustCompile(`linkedin\.com/pulse/[^?#]+`),
}

// runLinkedIn writes a LinkedIn article (or a newsletter edition) in
// LinkedIn's editor and publishes it.
func runLinkedIn(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, files Files) (Outcome, error) {
	s := linkedInSelectors
	in := job.Input
	if err := st.Do(ctx, "open the editor", func() error {
		if err := p.Navigate(ctx, s.Editor); err != nil {
			return err
		}
		if u, _ := p.URL(ctx); s.Login.MatchString(u) {
			return errors.New("LinkedIn asks to log in: log in to the account through the browser view, then retry")
		}
		return nil
	}); err != nil {
		return Outcome{}, err
	}
	if in.Newsletter != "" {
		if err := st.Do(ctx, "newsletter", func() error {
			if _, err := p.ClickText(ctx, []string{in.Newsletter}, findTimeout); err != nil {
				return errors.New("the newsletter " + in.Newsletter + " is not offered by the editor")
			}
			return nil
		}); err != nil {
			return Outcome{}, err
		}
	}
	if in.Cover != nil {
		if path := files.BySHA[in.Cover.SHA]; path != "" {
			if err := st.Do(ctx, "cover", func() error {
				if p.HasText(ctx, s.CoverButton) {
					if _, err := p.ClickText(ctx, s.CoverButton, findTimeout); err != nil {
						return err
					}
				}
				sel, err := need(ctx, p, "cover upload", s.CoverInput, findTimeout)
				if err != nil {
					return err
				}
				return p.Upload(ctx, sel, []string{path})
			}); err != nil {
				return Outcome{}, err
			}
		}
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
	var body string
	if err := st.Do(ctx, "body", func() error {
		var err error
		body, err = need(ctx, p, "article editor", s.Body, findTimeout)
		if err != nil {
			return err
		}
		h := htmlWithoutImages(in.BodyHTML)
		if h == "" {
			return p.Paste(ctx, body, withoutImages(in.Body))
		}
		return p.InsertHTML(ctx, body, h)
	}); err != nil {
		return Outcome{}, err
	}
	for i, img := range files.Images(job) {
		if in.Cover != nil && files.BySHA[in.Cover.SHA] == img {
			continue
		}
		if err := st.Do(ctx, "image "+strconv.Itoa(i+1), func() error {
			if _, err := p.ClickText(ctx, s.MediaButton, findTimeout); err != nil {
				return errors.New("the editor's image button is not on the page")
			}
			sel, err := need(ctx, p, "image upload", s.ImageInput, findTimeout)
			if err != nil {
				return err
			}
			return p.Upload(ctx, sel, []string{img})
		}); err != nil {
			return Outcome{}, err
		}
	}
	var link string
	if err := st.Do(ctx, "publish", func() error {
		if _, err := p.ClickText(ctx, s.Next, findTimeout); err != nil {
			return errors.New("the Next button is not on the page")
		}
		if _, err := p.ClickText(ctx, s.Publish, findTimeout); err != nil {
			return errors.New("the Publish button is not on the page")
		}
		var err error
		link, err = waitURL(ctx, p, s.Article, loadTimeout)
		return err
	}); err != nil {
		return Outcome{}, err
	}
	return Outcome{Status: pub.JobDone, URL: s.Article.FindString(link)}, nil
}
