package content

import (
	"strings"
	"testing"
	"time"
)

var checkNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

func img(name, typ string, size int64, alt string) Media {
	return Media{SHA: strings.Repeat("a", 64), Name: name, Type: typ, Size: size, Alt: alt, Width: 1200, Height: 800}
}

func vid(name string, size int64, dur float64) Media {
	return Media{SHA: strings.Repeat("b", 64), Name: name, Type: "video/mp4", Size: size, Duration: dur, Width: 1920, Height: 1080}
}

// checkCase is one variant and the codes it must and must not raise, with
// the level of each expected code.
type checkCase struct {
	name string
	v    Variant
	env  CheckEnv
	// want: code → level; none: codes that must not appear.
	want map[string]string
	none []string
}

func runCases(t *testing.T, cases []checkCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if c.env.Now.IsZero() {
				c.env.Now = checkNow
			}
			if c.v.AccountID == "" && c.env.Account == nil {
				if info, ok := Info(c.v.Destination); ok && info.Auth != AuthNone {
					c.v.AccountID = "acct"
				}
			}
			got := Run(c.v, c.env)
			levels := map[string]string{}
			for _, x := range got {
				if x.Message == "" {
					t.Errorf("check %s has no message", x.Code)
				}
				if strings.Contains(x.Message, "!") {
					t.Errorf("check %s message has an exclamation mark: %s", x.Code, x.Message)
				}
				if levels[x.Code] != LevelError {
					levels[x.Code] = x.Level
				}
			}
			for code, level := range c.want {
				if levels[code] != level {
					t.Errorf("want %s %s, got %q (all: %v)", level, code, levels[code], codes(got))
				}
			}
			for _, code := range c.none {
				if _, ok := levels[code]; ok {
					t.Errorf("did not want %s (all: %v)", code, codes(got))
				}
			}
		})
	}
}

const E, W = LevelError, LevelWarning

func text(s string) []Part { return []Part{{Text: s}} }

func TestCommonChecks(t *testing.T) {
	expired := &Account{Name: "Ænix", Destination: DestX, ExpiresAt: "2026-12-01T00:00:00Z"}
	mastodon := &Account{Name: "m", Destination: DestMastodon}
	runCases(t, []checkCase{
		{name: "unknown destination", v: Variant{Destination: "myspace", Parts: text("x")}, want: map[string]string{"unknown_destination": E}},
		{name: "empty", v: Variant{Destination: DestX, Parts: text("  ")}, want: map[string]string{"empty": E}},
		{name: "youtube needs no text", v: Variant{Destination: DestYouTube}, none: []string{"empty"}},
		{name: "empty part of a thread", v: Variant{Destination: DestX, Parts: []Part{{Text: "a"}, {Text: ""}}}, want: map[string]string{"empty_part": E}},
		{name: "not a thread", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a"}, {Text: "b"}}}, want: map[string]string{"not_a_thread": E}},
		{name: "no account", v: Variant{Destination: DestX, Parts: text("a")}, env: CheckEnv{Account: nil}, want: map[string]string{}},
		{name: "account of another destination", v: Variant{Destination: DestX, AccountID: "m", Parts: text("a")}, env: CheckEnv{Account: mastodon}, want: map[string]string{"account_mismatch": E}},
		{name: "expired account", v: Variant{Destination: DestX, AccountID: "x", Parts: text("a")}, env: CheckEnv{Account: expired}, want: map[string]string{"account_unusable": E}},
		{name: "schedule in the past", v: Variant{Destination: DestX, Parts: text("a"), Status: StatusDraft, ScheduledAt: "2026-12-16T00:00:00Z"}, want: map[string]string{"schedule_past": W}},
		{name: "schedule not a time", v: Variant{Destination: DestX, Parts: text("a"), ScheduledAt: "tomorrow"}, want: map[string]string{"schedule_invalid": E}},
		{name: "alt missing on a network", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Media: []Media{img("a.png", "image/png", 10, "")}}}}, want: map[string]string{"alt_missing": W}},
		{name: "alt missing on a blog", v: Variant{Destination: DestAenixBlog, Parts: []Part{{Text: "## Hi\n\ntext", Media: []Media{img("a.png", "image/png", 10, "")}}}}, want: map[string]string{"alt_missing": E}},
		{name: "k8s hold blocks a long post", v: Variant{Destination: DestDevTo, ArticleID: "a1", Parts: text("short")}, env: CheckEnv{HoldK8s: true}, want: map[string]string{"k8s_hold": E}},
		{name: "k8s hold blocks a long network post", v: Variant{Destination: DestLinkedInProfile, ArticleID: "a1", Parts: text(strings.Repeat("word ", 70))}, env: CheckEnv{HoldK8s: true}, want: map[string]string{"k8s_hold": E}},
		{name: "k8s hold lets a short announcement pass", v: Variant{Destination: DestX, ArticleID: "a1", Parts: text("New post: https://aenix.io/blog/x")}, env: CheckEnv{HoldK8s: true}, none: []string{"k8s_hold"}},
		{name: "k8s hold does not apply to the k8s blog", v: Variant{Destination: DestK8sBlog, ArticleID: "a1", Parts: text("body")}, env: CheckEnv{HoldK8s: true}, none: []string{"k8s_hold"}},
	})
	// no_account is raised when nothing is chosen.
	got := Run(Variant{Destination: DestX, Parts: text("a")}, CheckEnv{Now: checkNow})
	if !strings.Contains(strings.Join(codes(got), ","), "no_account") {
		t.Errorf("want no_account, got %v", codes(got))
	}
	if got := Run(Variant{Destination: DestHN, Fields: map[string]string{"title": "A tool", "url": "https://x.org/a"}}, CheckEnv{Now: checkNow}); len(Blocking(got)) != 0 {
		t.Errorf("a handoff needs no account: %v", codes(got))
	}
}

func TestXChecks(t *testing.T) {
	other := Variant{ID: "p2", Destination: DestX, AccountID: "personal", Parts: text("We released Cozystack 1.9 today with a new storage layer and faster upgrades for every tenant cluster")}
	runCases(t, []checkCase{
		{name: "two parts with links", v: Variant{Destination: DestX, Parts: []Part{{Text: "a https://a.io"}, {Text: "b https://b.io"}}}, want: map[string]string{"x_links": W}},
		{name: "one link", v: Variant{Destination: DestX, Parts: []Part{{Text: "a"}, {Text: "b https://b.io"}}}, none: []string{"x_links"}},
		{name: "gif with an image", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{img("a.gif", "image/gif", 1, "x"), img("b.png", "image/png", 1, "x")}}}}, want: map[string]string{"x_media_mix": E}},
		{name: "five images", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 1, "x"), img("2", "image/png", 1, "x"), img("3", "image/png", 1, "x"), img("4", "image/png", 1, "x"), img("5", "image/png", 1, "x")}}}}, want: map[string]string{"x_many_images": W}},
		{name: "image over 5 MB", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{img("big.png", "image/png", 6*mb, "x")}}}}, want: map[string]string{"media_too_large": E}},
		{name: "gif under 15 MB", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{img("a.gif", "image/gif", 10*mb, "x")}}}}, none: []string{"media_too_large"}},
		{name: "video too long", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{vid("v.mp4", mb, 1300)}}}}, want: map[string]string{"video_too_long": E}},
		{name: "premium video", v: Variant{Destination: DestX, Fields: map[string]string{"premium": "yes"}, Parts: []Part{{Text: "a", Media: []Media{vid("v.mp4", mb, 1300)}}}}, none: []string{"video_too_long"}},
		{name: "alt too long", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Media: []Media{img("a.png", "image/png", 1, strings.Repeat("x", 1001))}}}}, want: map[string]string{"alt_too_long": E}},
		{name: "poll with media", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"a", "b"}, Minutes: 60}, Media: []Media{img("a.png", "image/png", 1, "x")}}}}, want: map[string]string{"poll_with_media": E}},
		{name: "poll one option", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"a"}, Minutes: 60}}}}, want: map[string]string{"poll_options": E}},
		{name: "poll too long", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"a", "b"}, Minutes: 20000}}}}, want: map[string]string{"poll_duration": E}},
		{name: "poll option too long", v: Variant{Destination: DestX, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"a", strings.Repeat("b", 26)}, Minutes: 60}}}}, want: map[string]string{"poll_option_length": E}},
		{name: "duplicate across accounts", v: Variant{ID: "p1", Destination: DestX, AccountID: "company", Parts: text("We released Cozystack 1.9 today with a new storage layer and faster upgrades for every tenant cluster.")}, env: CheckEnv{Others: []Variant{other}}, want: map[string]string{"x_duplicate": E}},
		{name: "different in substance", v: Variant{ID: "p1", Destination: DestX, AccountID: "company", Parts: text("Cozystack 1.9 is out. Our team spent the autumn on storage; here is what changed and why it matters for operators.")}, env: CheckEnv{Others: []Variant{other}}, none: []string{"x_duplicate"}},
		{name: "same account is no duplicate", v: Variant{ID: "p1", Destination: DestX, AccountID: "personal", Parts: other.Parts}, env: CheckEnv{Others: []Variant{other}}, none: []string{"x_duplicate"}},
	})
}

func TestXCostAndSimilarity(t *testing.T) {
	v := Variant{Parts: []Part{{Text: "a"}, {Text: "b"}, {Text: "c https://x.io"}}}
	if got := XCost(v); got != 0.23 {
		t.Errorf("XCost = %v, want 0.23", got)
	}
	if s := Similarity("one two three four", "one two three four"); s != 1 {
		t.Errorf("Similarity same = %v", s)
	}
	if s := Similarity("", "a"); s != 0 {
		t.Errorf("Similarity empty = %v", s)
	}
}

func TestBlueskyChecks(t *testing.T) {
	big := img("big.png", "image/png", 3*mb, "x")
	runCases(t, []checkCase{
		{name: "five images", v: Variant{Destination: DestBluesky, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 1, "x"), img("2", "image/png", 1, "x"), img("3", "image/png", 1, "x"), img("4", "image/png", 1, "x"), img("5", "image/png", 1, "x")}}}}, want: map[string]string{"too_many_media": E}},
		{name: "image over 2 MB", v: Variant{Destination: DestBluesky, Parts: []Part{{Text: "a", Media: []Media{big}}}}, want: map[string]string{"media_too_large": E}},
		{name: "video and image", v: Variant{Destination: DestBluesky, Parts: []Part{{Text: "a", Media: []Media{vid("v.mp4", 1, 10), img("a", "image/png", 1, "x")}}}}, want: map[string]string{"media_mix": E}},
		{name: "video not mp4", v: Variant{Destination: DestBluesky, Parts: []Part{{Text: "a", Media: []Media{{SHA: "c", Type: "video/webm", Size: 1}}}}}, want: map[string]string{"media_type": E}},
		{name: "four languages", v: Variant{Destination: DestBluesky, Fields: map[string]string{"langs": "en, ru, de, fr"}, Parts: text("a")}, want: map[string]string{"too_many_langs": E}},
		{name: "card picture over 1 MB", v: Variant{Destination: DestBluesky, Fields: map[string]string{"card_url": "https://a.io", "card_title": "A"}, Parts: []Part{{Text: "a", Media: []Media{img("c.png", "image/png", 1500000, "x")}}}}, want: map[string]string{"card_thumb_too_large": E}},
		{name: "link without card", v: Variant{Destination: DestBluesky, Parts: text("read https://a.io/x")}, want: map[string]string{"bluesky_no_card": W}},
		{name: "link with card", v: Variant{Destination: DestBluesky, Fields: map[string]string{"card_url": "https://a.io/x", "card_title": "X"}, Parts: text("read https://a.io/x")}, none: []string{"bluesky_no_card", "card_title_missing"}},
		{name: "empty alt is a warning", v: Variant{Destination: DestBluesky, Parts: []Part{{Text: "a", Media: []Media{img("a", "image/png", 1, "")}}}}, want: map[string]string{"alt_missing": W}},
	})
}

func TestMastodonChecks(t *testing.T) {
	runCases(t, []checkCase{
		{name: "instance limit", v: Variant{Destination: DestMastodon, Parts: text(strings.Repeat("a", 600))}, env: CheckEnv{Account: &Account{Destination: DestMastodon, MaxCharacters: 500}}, want: map[string]string{"too_long": E}},
		{name: "five images", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 1, "x"), img("2", "image/png", 1, "x"), img("3", "image/png", 1, "x"), img("4", "image/png", 1, "x"), img("5", "image/png", 1, "x")}}}}, want: map[string]string{"too_many_media": E}},
		{name: "image and video", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Media: []Media{vid("v", 1, 1), img("1", "image/png", 1, "x")}}}}, want: map[string]string{"media_mix": E}},
		{name: "video over 99 MB", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Media: []Media{vid("v", 100*mb, 1)}}}}, want: map[string]string{"media_too_large": E}},
		{name: "image over 16 MB", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 17*mb, "x")}}}}, want: map[string]string{"media_too_large": E}},
		{name: "poll five options", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"1", "2", "3", "4", "5"}, Minutes: 60}}}}, want: map[string]string{"poll_options": E}},
		{name: "poll over 7 days", v: Variant{Destination: DestMastodon, Parts: []Part{{Text: "a", Poll: &Poll{Options: []string{"1", "2"}, Minutes: 7*24*60 + 1}}}}, want: map[string]string{"poll_duration": E}},
		{name: "scheduled within 5 minutes", v: Variant{Destination: DestMastodon, Parts: text("a"), ScheduledAt: checkNow.Add(2 * time.Minute).Format(time.RFC3339)}, want: map[string]string{"schedule_soon": W}},
		{name: "bad visibility", v: Variant{Destination: DestMastodon, Fields: map[string]string{"visibility": "direct"}, Parts: text("a")}, want: map[string]string{"field_invalid": E}},
	})
}

func TestLinkedInChecks(t *testing.T) {
	page := &Account{Destination: DestLinkedInPage, RemoteID: "urn:li:organization:42"}
	pdf := Media{SHA: "d", Name: "deck.pdf", Type: "application/pdf", Size: mb, Pages: 20}
	runCases(t, []checkCase{
		{name: "page without organization", v: Variant{Destination: DestLinkedInPage, Parts: text("a")}, want: map[string]string{"linkedin_no_organization": E}},
		{name: "page from account", v: Variant{Destination: DestLinkedInPage, AccountID: "p", Parts: text("a")}, env: CheckEnv{Account: page}, none: []string{"linkedin_no_organization"}},
		{name: "page from field", v: Variant{Destination: DestLinkedInPage, Fields: map[string]string{"organization": "urn:li:organization:7"}, Parts: text("a")}, none: []string{"linkedin_no_organization"}},
		{name: "no hook before see more", v: Variant{Destination: DestLinkedInProfile, Parts: text(strings.Repeat("word ", 60))}, want: map[string]string{"see_more_hook": W}},
		{name: "hook line", v: Variant{Destination: DestLinkedInProfile, Parts: text("A short hook.\n\n" + strings.Repeat("word ", 60))}, none: []string{"see_more_hook"}},
		{name: "link in body", v: Variant{Destination: DestLinkedInProfile, Parts: text("Read https://aenix.io")}, want: map[string]string{"link_in_body": W}},
		{name: "multi image of one", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"content": "multi_image"}, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 1, "x")}}}}, want: map[string]string{"linkedin_attachment": E}},
		{name: "multi image of three", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a", Media: []Media{img("1", "image/png", 1, "x"), img("2", "image/png", 1, "x"), img("3", "image/jpeg", 1, "x")}}}}, none: []string{"linkedin_attachment"}},
		{name: "webp image", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a", Media: []Media{img("1.webp", "image/webp", 1, "x")}}}}, want: map[string]string{"media_type": E}},
		{name: "too many pixels", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a", Media: []Media{{SHA: "a", Type: "image/png", Width: 7000, Height: 6000, Alt: "x"}}}}}, want: map[string]string{"image_too_large": E}},
		{name: "short video", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a", Media: []Media{vid("v.mp4", mb, 2)}}}}, want: map[string]string{"video_length": E}},
		{name: "document", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"document_title": "Deck"}, Parts: []Part{{Text: "a", Media: []Media{pdf}}}}, none: []string{"media_type", "linkedin_attachment", "field_missing"}},
		{name: "document too long", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"document_title": "Deck"}, Parts: []Part{{Text: "a", Media: []Media{{SHA: "d", Type: "application/pdf", Pages: 301}}}}}, want: map[string]string{"document_too_long": E}},
		{name: "document without title", v: Variant{Destination: DestLinkedInProfile, Parts: []Part{{Text: "a", Media: []Media{pdf}}}}, want: map[string]string{"field_missing": E}},
		{name: "card without thumbnail", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"content": "article", "article_url": "https://a.io", "article_title": "A"}, Parts: text("a")}, want: map[string]string{"linkedin_card_thumbnail": E}},
		{name: "card without url", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"content": "article"}, Parts: []Part{{Text: "a", Media: []Media{img("t", "image/png", 1, "x")}}}}, want: map[string]string{"field_missing": E}},
		{name: "none with media", v: Variant{Destination: DestLinkedInProfile, Fields: map[string]string{"content": "none"}, Parts: []Part{{Text: "a", Media: []Media{img("t", "image/png", 1, "x")}}}}, want: map[string]string{"media_unused": E}},
	})
}

func TestFacebookChecks(t *testing.T) {
	runCases(t, []checkCase{
		{name: "nothing", v: Variant{Destination: DestFacebookPage, Parts: text("")}, want: map[string]string{"empty": E}},
		{name: "link only", v: Variant{Destination: DestFacebookPage, Fields: map[string]string{"link": "https://a.io"}, Parts: text("")}, none: []string{"empty"}},
		{name: "video with photo", v: Variant{Destination: DestFacebookPage, Parts: []Part{{Text: "a", Media: []Media{vid("v", 1, 1), img("1", "image/png", 1, "x")}}}}, want: map[string]string{"media_mix": E}},
		{name: "two months ahead", v: Variant{Destination: DestFacebookPage, Parts: text("a"), ScheduledAt: checkNow.Add(60 * 24 * time.Hour).Format(time.RFC3339)}, want: map[string]string{"facebook_schedule_window": W}},
		{name: "a week ahead", v: Variant{Destination: DestFacebookPage, Parts: text("a"), ScheduledAt: checkNow.Add(7 * 24 * time.Hour).Format(time.RFC3339)}, none: []string{"facebook_schedule_window"}},
	})
}

func TestTelegramChecks(t *testing.T) {
	photo := img("p.png", "image/png", mb, "")
	runCases(t, []checkCase{
		{name: "media in a message", v: Variant{Destination: DestTelegram, Fields: map[string]string{"mode": "message"}, Parts: []Part{{Text: "a", Media: []Media{photo}}}}, want: map[string]string{"telegram_media_in_message": E}},
		{name: "photo inferred", v: Variant{Destination: DestTelegram, Parts: []Part{{Text: "a", Media: []Media{photo}}}}, none: []string{"telegram_attachment", "telegram_media_in_message"}},
		{name: "album of one", v: Variant{Destination: DestTelegram, Fields: map[string]string{"mode": "album"}, Parts: []Part{{Text: "a", Media: []Media{photo}}}}, want: map[string]string{"telegram_attachment": E}},
		{name: "album of eleven", v: Variant{Destination: DestTelegram, Fields: map[string]string{"mode": "album"}, Parts: []Part{{Text: "a", Media: []Media{photo, photo, photo, photo, photo, photo, photo, photo, photo, photo, photo}}}}, want: map[string]string{"telegram_attachment": E}},
		{name: "photo over 10 MB", v: Variant{Destination: DestTelegram, Parts: []Part{{Text: "a", Media: []Media{img("p", "image/png", 11*mb, "")}}}}, want: map[string]string{"media_too_large": E}},
		{name: "unknown mode", v: Variant{Destination: DestTelegram, Fields: map[string]string{"mode": "story"}, Parts: text("a")}, want: map[string]string{"field_invalid": E}},
		{name: "markdown in plain", v: Variant{Destination: DestTelegram, Parts: text("This is **bold**")}, want: map[string]string{"telegram_markup_plain": W}},
		{name: "unescaped dot", v: Variant{Destination: DestTelegram, Fields: map[string]string{"parse_mode": "MarkdownV2"}, Parts: text("Version 1.9 is out")}, want: map[string]string{"telegram_markdownv2_escape": E}},
		{name: "escaped markdownv2", v: Variant{Destination: DestTelegram, Fields: map[string]string{"parse_mode": "MarkdownV2"}, Parts: text("*Version 1\\.9* is out `a.b` [link](https://a.io/x.y)\n>quote")}, none: []string{"telegram_markdownv2_escape"}},
	})
}

func TestYouTubeChecks(t *testing.T) {
	base := func() *Video {
		return &Video{Title: "Cozystack in 10 minutes", File: vid("v.mp4", 10*mb, 600), Privacy: "public",
			Chapters: []Chapter{{At: "00:00", Title: "Intro"}, {At: "01:00", Title: "Install"}, {At: "05:00", Title: "Use"}}}
	}
	with := func(f func(*Video)) CheckEnv { v := base(); f(v); return CheckEnv{Video: v} }
	yt := Variant{Destination: DestYouTube}
	runCases(t, []checkCase{
		{name: "fine", v: yt, env: CheckEnv{Video: base()}, none: []string{"youtube_title_missing", "youtube_chapters", "youtube_no_video"}},
		{name: "no video", v: yt, want: map[string]string{"youtube_no_video": E}},
		{name: "no title", v: yt, env: with(func(v *Video) { v.Title = "" }), want: map[string]string{"youtube_title_missing": E}},
		{name: "long title", v: yt, env: with(func(v *Video) { v.Title = strings.Repeat("a", 101) }), want: map[string]string{"youtube_title_too_long": E}},
		{name: "angle brackets", v: yt, env: with(func(v *Video) { v.Description = "a <b>" }), want: map[string]string{"youtube_angle_brackets": E}},
		{name: "long description", v: yt, env: with(func(v *Video) { v.Description = strings.Repeat("a", 5000) }), want: map[string]string{"youtube_description_too_long": E}},
		{name: "tags", v: yt, env: with(func(v *Video) {
			for i := 0; i < 50; i++ {
				v.Tags = append(v.Tags, "tag number")
			}
		}), want: map[string]string{"youtube_tags_too_long": E}},
		{name: "two chapters", v: yt, env: with(func(v *Video) { v.Chapters = v.Chapters[:2] }), want: map[string]string{"youtube_chapters": E}},
		{name: "first chapter not zero", v: yt, env: with(func(v *Video) { v.Chapters[0].At = "00:05" }), want: map[string]string{"youtube_chapters": E}},
		{name: "chapters too close", v: yt, env: with(func(v *Video) { v.Chapters[1].At = "00:05" }), want: map[string]string{"youtube_chapters": E}},
		{name: "last chapter at the end", v: yt, env: with(func(v *Video) { v.Chapters[2].At = "09:55" }), want: map[string]string{"youtube_chapters": E}},
		{name: "bad chapter time", v: yt, env: with(func(v *Video) { v.Chapters[2].At = "five" }), want: map[string]string{"youtube_chapters": E}},
		{name: "publishAt public", v: yt, env: with(func(v *Video) { v.PublishAt = "2026-12-20T10:00:00Z" }), want: map[string]string{"youtube_publish_at_private": E}},
		{name: "publishAt private", v: yt, env: with(func(v *Video) { v.PublishAt = "2026-12-20T10:00:00Z"; v.Privacy = "private" }), none: []string{"youtube_publish_at_private"}},
		{name: "long Short", v: yt, env: with(func(v *Video) { v.Shorts = true }), want: map[string]string{"youtube_shorts_length": E, "youtube_shorts_shape": E}},
		{name: "big thumbnail", v: yt, env: with(func(v *Video) { t := img("t.png", "image/png", 51*mb, ""); v.Thumbnail = &t }), want: map[string]string{"media_too_large": E}},
		{name: "caption type", v: yt, env: with(func(v *Video) { v.Captions = []Caption{{Lang: "en", Name: "a.txt", SHA: "c"}} }), want: map[string]string{"caption_type": E}},
		{name: "caption vtt", v: yt, env: with(func(v *Video) { v.Captions = []Caption{{Lang: "en", Name: "a.vtt", SHA: "c"}} }), none: []string{"caption_type"}},
	})
	if n := TagsLength([]string{"k8s", "cloud native"}); n != 3+14+1 {
		t.Errorf("TagsLength = %d", n)
	}
}

func TestBlogChecks(t *testing.T) {
	good := map[string]string{"title": "A", "slug": "a-post", "date": "2026-12-17", "description": "d", "pr_title": "feat(blog): a", "pr_body": "## Summary"}
	f := func(over map[string]string) map[string]string {
		m := map[string]string{}
		for k, v := range good {
			m[k] = v
		}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	runCases(t, []checkCase{
		{name: "dev.to five tags", v: Variant{Destination: DestDevTo, Fields: map[string]string{"title": "A", "tags": "a,b,c,d,e"}, Parts: text("x")}, want: map[string]string{"too_many_tags": E, "canonical_missing": W}},
		{name: "dev.to tag case", v: Variant{Destination: DestDevTo, Fields: map[string]string{"title": "A", "tags": "Kubernetes"}, Parts: text("x")}, want: map[string]string{"tag_invalid": E}},
		{name: "dev.to relative image", v: Variant{Destination: DestDevTo, Fields: map[string]string{"title": "A", "canonical_url": "https://a.io"}, Parts: text("![a](img/01.png)")}, want: map[string]string{"image_not_by_url": W}},
		{name: "dev.to no title", v: Variant{Destination: DestDevTo, Parts: text("x")}, want: map[string]string{"title_missing": E}},
		{name: "hashnode six tags", v: Variant{Destination: DestHashnode, Fields: map[string]string{"title": "A", "tags": "a,b,c,d,e,f"}, Parts: text("x")}, want: map[string]string{"too_many_tags": W}},
		{name: "medium no url", v: Variant{Destination: DestMedium}, want: map[string]string{"field_missing": E}},
		{name: "medium six tags", v: Variant{Destination: DestMedium, Fields: map[string]string{"original_url": "https://a.io/x", "tags": "a,b,c,d,e,f"}}, want: map[string]string{"too_many_tags": E}},
		{name: "habr long title", v: Variant{Destination: DestHabr, Title: strings.Repeat("я", 121), Parts: text("x")}, want: map[string]string{"title_too_long": E}},
		{name: "habr title heading", v: Variant{Destination: DestHabr, Title: "# Title", Parts: text("x")}, want: map[string]string{"habr_title_heading": E}},
		{name: "habr jpg", v: Variant{Destination: DestHabr, Title: "T", Parts: []Part{{Text: "![a](img/01.jpg)", Media: []Media{img("01.jpg", "image/jpeg", 1, "x")}}}}, want: map[string]string{"habr_image_type": E}},
		{name: "habr png", v: Variant{Destination: DestHabr, Title: "T", Parts: text("![a](img/01.png)")}, none: []string{"habr_image_type"}},
		{name: "habr deep heading", v: Variant{Destination: DestHabr, Title: "T", Parts: text("# A\n## B\n### C")}, want: map[string]string{"habr_heading_depth": W}},
		{name: "linkedin article without cover", v: Variant{Destination: DestLinkedInArticle, Title: "T", Parts: text("x")}, want: map[string]string{"cover_missing": E}},
		{name: "reddit", v: Variant{Destination: DestReddit, Fields: map[string]string{"title": strings.Repeat("a", 301)}}, want: map[string]string{"field_missing": E, "title_too_long": E, "empty": E}},
		{name: "hn exclamation and caps", v: Variant{Destination: DestHN, Fields: map[string]string{"title": "HUGE NEWS from Cozystack!", "url": "https://cozystack.io/blog/x"}}, want: map[string]string{"hn_exclamation": E, "hn_caps": E, "hn_site_name": W}},
		{name: "hn plain", v: Variant{Destination: DestHN, Fields: map[string]string{"title": "Running VMs and Kubernetes on one API", "url": "https://cozystack.io/blog/x"}}, none: []string{"hn_exclamation", "hn_caps", "hn_site_name", "field_missing"}},
		{name: "hn single acronym", v: Variant{Destination: DestHN, Fields: map[string]string{"title": "A CNCF project for clouds", "url": "https://example.org"}}, none: []string{"hn_caps"}},
		{name: "hn no url", v: Variant{Destination: DestHN, Fields: map[string]string{"title": "A"}}, want: map[string]string{"field_missing": E}},
		{name: "opennet", v: Variant{Destination: DestOpenNet, Parts: text("x")}, want: map[string]string{"title_missing": E, "field_missing": E}},
		{name: "blog fine", v: Variant{Destination: DestCozystackBlog, Fields: good, Parts: text("## Intro\n\nEnglish text here.")}, none: []string{"slug_invalid", "date_invalid", "field_missing", "blog_h1", "blog_emoji", "pr_text_missing", "blog_not_english"}},
		{name: "blog bad front matter", v: Variant{Destination: DestAenixBlog, Fields: f(map[string]string{"slug": "My Post", "date": "17.12.2026", "description": ""}), Parts: text("x")}, want: map[string]string{"slug_invalid": E, "date_invalid": E, "field_missing": E}},
		{name: "blog h1", v: Variant{Destination: DestAenixBlog, Fields: good, Parts: text("# Title\n\n```\n# comment\n```")}, want: map[string]string{"blog_h1": E}},
		{name: "blog h1 in code only", v: Variant{Destination: DestAenixBlog, Fields: good, Parts: text("## A\n\n```\n# comment\n```")}, none: []string{"blog_h1"}},
		{name: "blog russian", v: Variant{Destination: DestAenixBlog, Fields: good, Parts: text("Это статья на русском языке.")}, want: map[string]string{"blog_not_english": W}},
		{name: "cozystack emoji and no PR", v: Variant{Destination: DestCozystackBlog, Fields: f(map[string]string{"pr_body": ""}), Parts: text("Released 🎉")}, want: map[string]string{"blog_emoji": E, "pr_text_missing": E}},
		{name: "aenix allows emoji", v: Variant{Destination: DestAenixBlog, Fields: good, Parts: text("Released 🎉")}, none: []string{"blog_emoji", "pr_text_missing"}},
		{name: "blog webp", v: Variant{Destination: DestAenixBlog, Fields: good, Parts: []Part{{Text: "x", Media: []Media{img("a.webp", "image/webp", 1, "x")}}}}, want: map[string]string{"media_type": E}},
	})
}

func TestRulesAndCount(t *testing.T) {
	rules := Rules()
	for _, d := range Destinations {
		if _, ok := rules[d.ID]; !ok {
			t.Errorf("no rule for %s", d.ID)
		}
		if d.ID != DestK8sBlog && TaskRules(d.ID) == "" {
			t.Errorf("no task rules for %s", d.ID)
		}
	}
	if n, l := Count(DestX, "a https://example.com", &Account{Premium: true}); n != 25 || l != 25000 {
		t.Errorf("Count x = %d/%d", n, l)
	}
	if n, l := Count(DestMastodon, "abc", &Account{MaxCharacters: 1000}); n != 3 || l != 1000 {
		t.Errorf("Count mastodon = %d/%d", n, l)
	}
	if n, l := Count(DestBluesky, "👍🏽", nil); n != 1 || l != 300 {
		t.Errorf("Count bluesky = %d/%d", n, l)
	}
	if _, l := Count(DestHabr, "x", nil); l != 0 {
		t.Errorf("Count habr limit = %d", l)
	}
	if RulesJSON() == nil {
		t.Error("RulesJSON is nil")
	}
}
