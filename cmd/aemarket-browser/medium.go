package main

import (
	"context"
	"errors"
	"regexp"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// mediumSelectors is everything the Medium import script looks for.
var mediumSelectors = struct {
	Import     string
	Login      *regexp.Regexp
	URLInput   []string
	ImportBtn  []string
	SeeStory   []string
	Draft      *regexp.Regexp
	PublishBtn []string
	TagInput   []string
	PublishNow []string
	Published  *regexp.Regexp
}{
	Import:     "https://medium.com/p/import",
	Login:      regexp.MustCompile(`/m/signin|/m/callback`),
	URLInput:   []string{`input[type="url"]`, `input[placeholder*="http"]`, `input[placeholder*="URL"]`, `input[type="text"]`},
	ImportBtn:  []string{"Import"},
	SeeStory:   []string{"See your story", "Edit story"},
	Draft:      regexp.MustCompile(`medium\.com/p/[0-9a-f]+/edit`),
	PublishBtn: []string{"Publish"},
	TagInput:   []string{`[data-testid="publishTopicsInput"] [contenteditable="true"]`, `input[placeholder*="topic"]`, `[aria-label*="topic"] [contenteditable="true"]`, `.js-tagInput [contenteditable="true"]`},
	PublishNow: []string{"Publish now"},
	Published:  regexp.MustCompile(`medium\.com/(@[^/]+|p)/[^/]*-?[0-9a-f]{8,}$|medium\.com/@[^/]+/[^/?]+`),
}

// runMedium imports the published original with Medium's import tool,
// which keeps the canonical link to it, adds the tags in the publish
// dialog and either publishes or leaves the dialog open for the owner.
func runMedium(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, _ Files) (Outcome, error) {
	s := mediumSelectors
	in := job.Input
	if in.OriginalURL == "" {
		return Outcome{}, &StepError{Step: "open the import", Err: errors.New("the post has no original URL to import")}
	}
	if err := st.Do(ctx, "open the import", func() error {
		if err := p.Navigate(ctx, s.Import); err != nil {
			return err
		}
		if u, _ := p.URL(ctx); s.Login.MatchString(u) {
			return errors.New("the Medium editor asks to log in: log in to the account through the browser view, then retry")
		}
		return nil
	}); err != nil {
		return Outcome{}, err
	}
	if err := st.Do(ctx, "original URL", func() error {
		sel, err := need(ctx, p, "URL field", s.URLInput, loadTimeout)
		if err != nil {
			return err
		}
		return p.Fill(ctx, sel, in.OriginalURL)
	}); err != nil {
		return Outcome{}, err
	}
	var draft string
	if err := st.Do(ctx, "import", func() error {
		if _, err := p.ClickText(ctx, s.ImportBtn, findTimeout); err != nil {
			return errors.New("the Import button is not on the page")
		}
		if _, err := p.ClickText(ctx, s.SeeStory, loadTimeout); err != nil {
			return errors.New("the Medium import did not finish")
		}
		var err error
		draft, err = waitURL(ctx, p, s.Draft, loadTimeout)
		return err
	}); err != nil {
		return Outcome{}, err
	}
	if err := st.Do(ctx, "tags", func() error {
		if _, err := p.ClickText(ctx, s.PublishBtn, findTimeout); err != nil {
			return errors.New("the Publish button of the draft is not on the page")
		}
		if len(in.Tags) == 0 {
			return nil
		}
		sel, err := need(ctx, p, "topics field", s.TagInput, findTimeout)
		if err != nil {
			return err
		}
		for i, t := range in.Tags {
			if i == 5 {
				break // Medium takes five topics.
			}
			if err := p.Fill(ctx, sel, t); err != nil {
				return err
			}
			if err := p.Press(ctx, sel, "Enter"); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return Outcome{}, err
	}
	if !in.Publish {
		st.Snap(ctx, "draft ready")
		return Outcome{Status: pub.JobHandedOff, URL: draft}, nil
	}
	var story string
	if err := st.Do(ctx, "publish", func() error {
		if _, err := p.ClickText(ctx, s.PublishNow, findTimeout); err != nil {
			return errors.New("the Publish now button is not on the page")
		}
		var err error
		story, err = waitURL(ctx, p, s.Published, loadTimeout)
		return err
	}); err != nil {
		return Outcome{}, err
	}
	return Outcome{Status: pub.JobDone, URL: story}, nil
}
