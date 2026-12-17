package service

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// ---- score history ----

// History replays a company's or a person's warmth and interest over the
// last weeks (model.HistoryWeeks when weeks is 0).
func (s *Service) History(companyID, personID string, weeks int) ([]model.ScorePoint, error) {
	d := s.store.Data()
	switch {
	case personID != "":
		if _, err := s.person(d, personID); err != nil {
			return nil, err
		}
		companyID = ""
	case companyID != "":
		if _, err := s.company(d, companyID); err != nil {
			return nil, err
		}
	default:
		return nil, invalid("Choose a company or a person.")
	}
	if weeks < 1 || weeks > 52 {
		weeks = model.HistoryWeeks
	}
	return model.ScoreHistory(d, s.Today(), companyID, personID, weeks), nil
}

// ---- content made for targets ----

// ContentInput is a content piece's editable fields; nil leaves a field as
// it is.
type ContentInput struct {
	Title       *string   `json:"title,omitempty"`
	Kind        *string   `json:"kind,omitempty" jsonschema:"article, post, episode, webinar or video"`
	URL         *string   `json:"url,omitempty"`
	PublishedAt *string   `json:"published_at,omitempty" jsonschema:"YYYY-MM-DD; empty while not published"`
	Channel     *string   `json:"channel,omitempty" jsonschema:"habr, blog, linkedin, youtube or podcast"`
	PersonIDs   *[]string `json:"person_ids,omitempty" jsonschema:"the people it was made for"`
	CompanyIDs  *[]string `json:"company_ids,omitempty" jsonschema:"the companies it was made for"`
	Notes       *string   `json:"notes,omitempty"`
}

func (in ContentInput) apply(c *model.Content, d model.Dataset) error {
	set := func(dst *string, v *string) {
		if v != nil {
			*dst = strings.TrimSpace(*v)
		}
	}
	set(&c.Title, in.Title)
	if in.Kind != nil {
		c.Kind = model.ContentKind(strings.TrimSpace(*in.Kind))
	}
	set(&c.URL, in.URL)
	set(&c.PublishedAt, in.PublishedAt)
	set(&c.Channel, in.Channel)
	set(&c.Notes, in.Notes)
	if in.PersonIDs != nil {
		c.PersonIDs = *in.PersonIDs
	}
	if in.CompanyIDs != nil {
		c.CompanyIDs = *in.CompanyIDs
	}
	if c.Title == "" {
		return invalid("a content piece needs a title")
	}
	kindOK := false
	for _, k := range model.ContentKinds {
		kindOK = kindOK || c.Kind == k
	}
	if !kindOK {
		return invalid("unknown content kind \"%s\" (article, post, episode, webinar, video)", c.Kind)
	}
	if c.PublishedAt != "" {
		if _, ok := model.Day(c.PublishedAt); !ok {
			return invalid("The publishing date is not a date. Pick it again.")
		}
		c.PublishedAt = c.PublishedAt[:10]
	}
	if c.Channel != "" {
		c.Channel = strings.ToLower(c.Channel)
		ok := false
		for _, ch := range model.ContentChannels {
			ok = ok || ch == c.Channel
		}
		if !ok {
			return invalid("unknown channel \"%s\" (habr, blog, linkedin, youtube, podcast)", c.Channel)
		}
	}
	known := map[string]bool{}
	for _, p := range d.People {
		known[p.ID] = true
	}
	for _, id := range c.PersonIDs {
		if !known[id] {
			return NotFound("person", id)
		}
	}
	for _, co := range d.Companies {
		known[co.ID] = true
	}
	for _, id := range c.CompanyIDs {
		if !known[id] {
			return NotFound("company", id)
		}
	}
	return nil
}

func (s *Service) content(d model.Dataset, id string) (model.Content, error) {
	for _, c := range d.Content {
		if c.ID == id {
			return c, nil
		}
	}
	return model.Content{}, NotFound("content", id)
}

// CreateContent records a piece made for people or companies.
func (s *Service) CreateContent(actor string, in ContentInput) (model.Content, error) {
	d := s.store.Data()
	c := model.Content{ID: newID(s.Now()), Kind: "article", CreatedAt: s.stamp(), CreatedBy: actor}
	if err := in.apply(&c, d); err != nil {
		return c, err
	}
	return c, s.store.Apply(actor, "add content "+c.Title, store.Change{Content: []model.Content{c}})
}

// UpdateContent edits a piece (publishing it is setting published_at).
func (s *Service) UpdateContent(actor, id string, in ContentInput) (model.Content, error) {
	d := s.store.Data()
	c, err := s.content(d, id)
	if err != nil {
		return c, err
	}
	if err := in.apply(&c, d); err != nil {
		return c, err
	}
	return c, s.store.Apply(actor, "edit content "+c.Title, store.Change{Content: []model.Content{c}})
}

// DeleteContent removes a piece; touches naming it keep the id as text.
func (s *Service) DeleteContent(actor, id string) error {
	c, err := s.content(s.store.Data(), id)
	if err != nil {
		return err
	}
	return s.store.Apply(actor, "delete content "+c.Title, store.Change{DeleteContent: []string{id}})
}

// ContentFor lists the pieces, newest first; with a target id, those made
// for it.
func (s *Service) ContentFor(target string) []model.Content {
	out := []model.Content{}
	for _, c := range s.store.Data().Content {
		if target == "" || c.Targets(target) {
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].PublishedAt > out[j].PublishedAt })
	return out
}

// ---- feedback on the interface ----

// FeedbackInput is a comment on one element of the interface, or on a
// part of its text (Quote).
type FeedbackInput struct {
	Element string `json:"element"`
	Route   string `json:"route"`
	Label   string `json:"label,omitempty"`
	Quote   string `json:"quote,omitempty"`
	Text    string `json:"text"`
}

const (
	maxFeedback = 4000
	maxQuote    = 300
)

func (s *Service) feedback(d model.Dataset, id string) (model.Feedback, error) {
	for _, f := range d.Feedback {
		if f.ID == id {
			return f, nil
		}
	}
	return model.Feedback{}, NotFound("feedback", id)
}

// CreateFeedback records a comment, open.
func (s *Service) CreateFeedback(actor string, in FeedbackInput) (model.Feedback, error) {
	f := model.Feedback{ID: newID(s.Now()), Element: strings.TrimSpace(in.Element), Route: strings.TrimSpace(in.Route),
		Label: trimTo(in.Label, 200), Quote: trimTo(in.Quote, maxQuote), Text: strings.TrimSpace(in.Text), Author: actor, At: s.stamp(),
		Status: model.FeedbackOpen, Replies: []model.FeedbackReply{}}
	switch {
	case f.Element == "":
		return f, invalid("a comment names the element")
	case f.Text == "":
		return f, invalid("a comment needs a text")
	case len(f.Text) > maxFeedback:
		return f, invalid("a comment is at most %d characters", maxFeedback)
	}
	return f, s.store.Apply(actor, "feedback on "+f.Element, store.Change{Feedback: []model.Feedback{f}})
}

// ReplyFeedback adds a reply to a comment.
func (s *Service) ReplyFeedback(actor, id, text string) (model.Feedback, error) {
	f, err := s.feedback(s.store.Data(), id)
	if err != nil {
		return f, err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return f, invalid("a reply needs a text")
	}
	f.Replies = append(f.Replies, model.FeedbackReply{By: actor, At: s.stamp(), Text: text})
	return f, s.store.Apply(actor, "reply to feedback on "+f.Element, store.Change{Feedback: []model.Feedback{f}})
}

// SetFeedbackStatus opens or closes a comment (done, wontfix), with an
// optional reply naming the change.
func (s *Service) SetFeedbackStatus(actor, id, status, reply string) (model.Feedback, error) {
	f, err := s.feedback(s.store.Data(), id)
	if err != nil {
		return f, err
	}
	switch status {
	case model.FeedbackOpen, model.FeedbackDone, model.FeedbackWontfix:
	default:
		return f, invalid("A comment is open, done or will not be done.")
	}
	f.Status = status
	if r := strings.TrimSpace(reply); r != "" {
		f.Replies = append(f.Replies, model.FeedbackReply{By: actor, At: s.stamp(), Text: r})
	}
	return f, s.store.Apply(actor, fmt.Sprintf("feedback on %s: %s", f.Element, status), store.Change{Feedback: []model.Feedback{f}})
}

// FeedbackList lists the comments, newest first, of a status ("" all).
func (s *Service) FeedbackList(status string) ([]model.Feedback, error) {
	switch status {
	case "", model.FeedbackOpen, model.FeedbackDone, model.FeedbackWontfix:
	default:
		return nil, errf(http.StatusBadRequest, "invalid", "A comment is open, done or will not be done.")
	}
	out := []model.Feedback{}
	for _, f := range s.store.Data().Feedback {
		if status == "" || f.Status == status {
			if f.Replies == nil {
				f.Replies = []model.FeedbackReply{}
			}
			out = append(out, f)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out, nil
}

func trimTo(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}
