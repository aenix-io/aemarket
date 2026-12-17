package content

import (
	"context"
	"net/url"
	"strings"

	model "github.com/aenix-io/aemarket/pkg/content"
)

// Handoff prepares a post the owner submits by hand: Reddit (its API needs
// Reddit's approval) and Hacker News (its rules forbid automated posting).
// Publish returns the prefilled submit link; the owner submits and pastes
// the URL back, which marks the variant published.
type Handoff struct {
	dest model.Destination
}

// NewHandoff is the handoff connector of reddit or hn.
func NewHandoff(d model.Destination) *Handoff { return &Handoff{dest: d} }

// Destination is reddit or hn.
func (h *Handoff) Destination() model.Destination { return h.dest }

// Publish builds the prefilled link.
func (h *Handoff) Publish(_ context.Context, r Request) (Published, error) {
	link, err := HandoffLink(r.Variant)
	if err != nil {
		return Published{}, err
	}
	return Published{HandedOff: true, Handoff: link}, nil
}

// HandoffLink is the prefilled submit link of a Reddit or Hacker News
// variant.
func HandoffLink(v model.Variant) (string, error) {
	title := v.Field("title")
	if title == "" {
		title = v.Title
	}
	link := v.Field("url")
	switch v.Destination {
	case model.DestReddit:
		sub := strings.TrimSpace(v.Field("subreddit"))
		sub = strings.TrimPrefix(strings.TrimPrefix(sub, "/"), "r/")
		if sub == "" {
			return "", Permanent("reddit: name the subreddit")
		}
		if title == "" {
			return "", Permanent("reddit: the post needs a title")
		}
		q := url.Values{}
		q.Set("title", title)
		if link != "" {
			q.Set("url", link)
		} else {
			q.Set("text", v.Text())
			q.Set("type", "TEXT")
		}
		return "https://www.reddit.com/r/" + url.PathEscape(sub) + "/submit?" + q.Encode(), nil
	case model.DestHN:
		if link == "" || title == "" {
			return "", Permanent("hacker news: the submission needs a title and the link to the original")
		}
		q := url.Values{}
		q.Set("u", link)
		q.Set("t", title)
		return "https://news.ycombinator.com/submitlink?" + q.Encode(), nil
	}
	return "", Permanent("%s is not posted by hand", v.Destination)
}
