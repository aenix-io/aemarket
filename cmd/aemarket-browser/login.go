package main

import (
	"context"
	"errors"
	"regexp"
	"time"

	pub "github.com/aenix-io/aemarket/pkg/content"
)

// loginMarkers tell, per destination, that the profile is logged in: an
// element only a signed-in page has, or an address only a signed-in
// visitor reaches.
var loginMarkers = map[pub.Destination]struct {
	Elements []string
	URL      *regexp.Regexp
}{
	pub.DestHabr:   {Elements: []string{`.tm-header-user-menu`, `[data-test-id="menu-toggle-user"]`, `.tm-header-user-menu__toggle`}},
	pub.DestMedium: {Elements: []string{`[data-testid="headerUserIcon"]`, `button[aria-label="user options menu"]`, `img[data-testid="headerUserIcon"]`}},
	pub.DestLinkedInArticle: {Elements: []string{`.global-nav__me`, `img.global-nav__me-photo`, `.global-nav__primary-link-me-menu-trigger`},
		URL: regexp.MustCompile(`linkedin\.com/feed`)},
}

// runLogin opens the login page in the account's profile and waits while
// the owner logs in through the browser view.
func runLogin(ctx context.Context, p Page, st *Steps, job pub.BrowserJob, _ Files) (Outcome, error) {
	m, ok := loginMarkers[job.Destination]
	if !ok {
		return Outcome{}, &StepError{Step: "open the login page", Err: errors.New("no login is known for " + string(job.Destination))}
	}
	if err := st.Do(ctx, "open the login page", func() error { return p.Navigate(ctx, job.Input.LoginURL) }); err != nil {
		return Outcome{}, err
	}
	st.Snap(ctx, "waiting for the login")
	deadline := time.Now().Add(loginTimeout)
	for {
		u, _ := p.URL(ctx)
		if p.Exists(ctx, m.Elements) || (m.URL != nil && m.URL.MatchString(u)) {
			st.Snap(ctx, "logged in")
			return Outcome{Status: pub.JobDone, URL: u}, nil
		}
		if time.Now().After(deadline) {
			st.Snap(ctx, "login timed out")
			return Outcome{}, &StepError{Step: "wait for the login", Err: errors.New("nobody logged in within " + loginTimeout.String() + "; start the login again from the Channels tab")}
		}
		select {
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		case <-time.After(loginPoll):
		}
	}
}
