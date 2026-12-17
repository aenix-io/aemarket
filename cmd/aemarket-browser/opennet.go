package main

import (
	"context"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// openNetSelectors is the news form of OpenNet
// (https://www.opennet.ru/announce_news.shtml?c=f, form
// /cgi-bin/opennet/announce_news.cgi).
var openNetSelectors = struct {
	Form    string
	Title   []string
	Text    []string
	Link    []string
	Captcha []string
	// Submit is the button the script never presses: the owner enters
	// the code from the picture and sends the form himself.
	Submit []string
}{
	Form:    "https://www.opennet.ru/announce_news.shtml?c=f",
	Title:   []string{`form[name="comment"] input[name="title"]`, `input[name="title"]`},
	Text:    []string{`form[name="comment"] textarea[name="memo"]`, `textarea[name="memo"]`},
	Link:    []string{`form[name="comment"] input[name="home_url"]`, `input[name="home_url"]`},
	Captcha: []string{`input[name="ec"]`},
	Submit:  []string{"Добавить новость"},
}

// runOpenNet fills OpenNet's news form and stops before sending it.
func runOpenNet(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, _ Files) (Outcome, error) {
	s := openNetSelectors
	in := job.Input
	if err := st.Do(ctx, "open the form", func() error { return p.Navigate(ctx, s.Form) }); err != nil {
		return Outcome{}, err
	}
	fill := func(what string, sels []string, text string) error {
		sel, err := need(ctx, p, what, sels, loadTimeout)
		if err != nil {
			return err
		}
		return p.Fill(ctx, sel, text)
	}
	if err := st.Do(ctx, "fill the form", func() error {
		if err := fill("title field", s.Title, in.Title); err != nil {
			return err
		}
		if err := fill("text field", s.Text, in.Body); err != nil {
			return err
		}
		if in.OriginalURL != "" {
			return fill("link field", s.Link, in.OriginalURL)
		}
		return nil
	}); err != nil {
		return Outcome{}, err
	}
	var at string
	if err := st.Do(ctx, "ready to send", func() error {
		sel, err := need(ctx, p, "code field", s.Captcha, findTimeout)
		if err != nil {
			return err
		}
		if err := p.Click(ctx, sel); err != nil {
			return err
		}
		at, err = p.URL(ctx)
		return err
	}); err != nil {
		return Outcome{}, err
	}
	return Outcome{Status: pub.JobHandedOff, URL: at}, nil
}
