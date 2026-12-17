package content

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// The checks of every destination (docs/research/crossposting.md, "Per
// destination"). An error is a post the destination refuses; a warning is
// a post that merely reads or costs worse.

const mb = 1 << 20

// checker collects the checks of one variant.
type checker struct{ out []Check }

func (c *checker) add(level, code string, part int, format string, a ...any) {
	c.out = append(c.out, Check{Level: level, Code: code, Part: part, Message: fmt.Sprintf(format, a...)})
}

func (c *checker) errorf(code string, part int, format string, a ...any) {
	c.add(LevelError, code, part, format, a...)
}

func (c *checker) warnf(code string, part int, format string, a ...any) {
	c.add(LevelWarning, code, part, format, a...)
}

func runChecks(v Variant, env CheckEnv) []Check {
	c := &checker{}
	info, ok := Info(v.Destination)
	if !ok {
		c.errorf("unknown_destination", 0, "The destination %q is unknown: choose one from the list.", v.Destination)
		return c.out
	}
	now := env.Now
	if now.IsZero() {
		now = time.Now()
	}
	common(c, v, info, env, now)
	c.out = append(c.out, LengthChecks(v, env.Account)...)
	switch v.Destination {
	case DestX:
		checkX(c, v, env)
	case DestBluesky:
		checkBluesky(c, v)
	case DestMastodon:
		checkMastodon(c, v, now)
	case DestLinkedInPage, DestLinkedInProfile:
		checkLinkedIn(c, v, env)
	case DestFacebookPage:
		checkFacebook(c, v, now)
	case DestTelegram:
		checkTelegram(c, v)
	case DestYouTube:
		checkYouTube(c, env.Video)
	case DestDevTo:
		checkDevTo(c, v)
	case DestHashnode:
		checkHashnode(c, v)
	case DestMedium:
		checkMedium(c, v)
	case DestHabr:
		checkHabr(c, v)
	case DestLinkedInArticle:
		checkLinkedInArticle(c, v)
	case DestReddit:
		checkReddit(c, v)
	case DestHN:
		checkHN(c, v)
	case DestOpenNet:
		checkOpenNet(c, v)
	case DestAenixBlog, DestCozystackBlog:
		checkGitBlog(c, v)
	}
	return c.out
}

// textless are the destinations whose text lives elsewhere: the video, the
// original URL, the title and link fields.
var textless = map[Destination]bool{DestYouTube: true, DestMedium: true, DestHN: true, DestReddit: true, DestFacebookPage: true}

// altWanted are the destinations that show alt text to readers; on the
// blogs a missing alt text is an error, elsewhere a warning.
var altWanted = map[Destination]string{
	DestX: LevelWarning, DestBluesky: LevelWarning, DestMastodon: LevelWarning, DestLinkedInPage: LevelWarning,
	DestLinkedInProfile: LevelWarning, DestFacebookPage: LevelWarning, DestAenixBlog: LevelError, DestCozystackBlog: LevelError,
	DestDevTo: LevelWarning, DestHashnode: LevelWarning, DestHabr: LevelWarning, DestLinkedInArticle: LevelWarning,
}

func common(c *checker, v Variant, info DestInfo, env CheckEnv, now time.Time) {
	empty := true
	for _, p := range v.Parts {
		if strings.TrimSpace(p.Text) != "" || len(p.Media) > 0 {
			empty = false
		}
	}
	if empty && !textless[v.Destination] {
		c.errorf("empty", 0, "The post has no text: write it or reset it from the original.")
	}
	if !info.Thread && len(v.Parts) > 1 {
		c.errorf("not_a_thread", 0, "%s takes one post, not a thread: join the %d parts into one.", info.Label, len(v.Parts))
	}
	if info.Thread && len(v.Parts) > 1 {
		for i, p := range v.Parts {
			if strings.TrimSpace(p.Text) == "" && len(p.Media) == 0 {
				c.errorf("empty_part", i+1, "Part %d is empty: write it or remove it.", i+1)
			}
		}
	}
	if info.Auth != AuthNone && v.AccountID == "" {
		c.errorf("no_account", 0, "Choose the %s account to publish with.", info.Label)
	}
	if a := env.Account; a != nil {
		if a.Destination != v.Destination {
			c.errorf("account_mismatch", 0, "The account %s belongs to %s, not to %s: choose a %s account.", a.Name, a.Destination, info.Label, info.Label)
		} else if !a.Usable(now) {
			c.errorf("account_unusable", 0, "The account %s is %s: reconnect it on the Channels tab.", a.Name, a.StateAt(now))
		}
	}
	if v.ScheduledAt != "" {
		at, err := time.Parse(time.RFC3339, v.ScheduledAt)
		switch {
		case err != nil:
			c.errorf("schedule_invalid", 0, "The publication time %q is not a time: pick it again.", v.ScheduledAt)
		case at.Before(now) && (v.Status == StatusDraft || v.Status == StatusNeedsApproval || v.Status == ""):
			c.warnf("schedule_past", 0, "The publication time has passed: once approved, the post goes out at once.")
		}
	}
	if level, ok := altWanted[v.Destination]; ok {
		for i, p := range v.Parts {
			for _, m := range p.Media {
				if m.IsImage() && strings.TrimSpace(m.Alt) == "" {
					c.add(level, "alt_missing", i+1, "The image %s has no alt text: describe it for readers who cannot see it.", mediaName(m))
				}
			}
		}
	}
	if env.HoldK8s && v.ArticleID != "" && v.Destination != DestK8sBlog && carriesText(v, info) {
		c.errorf("k8s_hold", 0, "The Kubernetes blog takes only posts published nowhere else: hold this post until the Kubernetes blog publishes the article, or make it a short announcement that links to it.")
	}
}

// carriesText reports a variant that republishes the article's text rather
// than announcing it: a whole article, or a part over 280 characters.
func carriesText(v Variant, info DestInfo) bool {
	if info.Long {
		return true
	}
	for _, p := range v.Parts {
		if Characters(p.Text) > 280 {
			return true
		}
	}
	return false
}

func mediaName(m Media) string {
	if m.Name != "" {
		return m.Name
	}
	if len(m.SHA) > 8 {
		return m.SHA[:8]
	}
	return "without a name"
}

// LengthChecks are the per-part length checks in each destination's own
// unit; the composer mirrors them (web/src/content/checks.ts) and both run
// the vectors of testdata/check_vectors.json.
func LengthChecks(v Variant, acct *Account) []Check {
	c := &checker{}
	switch v.Destination {
	case DestX:
		limit := XLimit(v, acct)
		for i, p := range v.Parts {
			if n := XLength(p.Text); n > limit {
				c.errorf("too_long", i+1, "Part %d is %d characters as X counts them, over the limit of %d: shorten it or split it.", i+1, n, limit)
			}
		}
		if n := XLength(v.FirstComment); n > limit {
			c.errorf("too_long", 0, "The first reply is %d characters as X counts them, over the limit of %d.", n, limit)
		}
	case DestBluesky:
		for i, p := range v.Parts {
			if n := Graphemes(p.Text); n > 300 {
				c.errorf("too_long", i+1, "Part %d is %d characters, over Bluesky's 300: shorten it or split it.", i+1, n)
			}
			if n := len(p.Text); n > 3000 {
				c.errorf("too_long_bytes", i+1, "Part %d is %d bytes, over Bluesky's 3,000.", i+1, n)
			}
		}
	case DestMastodon:
		limit := MastodonLimit(acct)
		for i, p := range v.Parts {
			if n := MastodonLength(p.Text); n > limit {
				c.errorf("too_long", i+1, "Part %d is %d characters, over the instance's limit of %d: shorten it or split it.", i+1, n, limit)
			}
		}
	case DestLinkedInPage, DestLinkedInProfile:
		if n := Characters(v.Text()); n > 3000 {
			c.errorf("too_long", 1, "The post is %d characters, over LinkedIn's 3,000: shorten it.", n)
		}
		if n := Characters(v.FirstComment); n > 1250 {
			c.errorf("too_long", 0, "The first comment is %d characters, over LinkedIn's 1,250.", n)
		}
	case DestTelegram:
		limit, unit := TelegramLimit(v)
		if n := Characters(v.Text()); n > limit {
			c.errorf("too_long", 1, "The %s is %d characters, over Telegram's %d: shorten it or choose a rich message.", unit, n, limit)
		}
	case DestFacebookPage:
		if n := Characters(v.Text()); n > 63206 {
			c.errorf("too_long", 1, "The post is %d characters, over Facebook's 63,206.", n)
		}
	}
	return c.out
}

// XLimit is a part's limit on X: 280, or 25,000 for a Premium account.
func XLimit(v Variant, acct *Account) int {
	if (acct != nil && acct.Premium) || v.Field("premium") == "yes" {
		return 25000
	}
	return 280
}

// MastodonLimit is the instance's max_characters, 500 by default.
func MastodonLimit(acct *Account) int {
	if acct != nil && acct.MaxCharacters > 0 {
		return acct.MaxCharacters
	}
	return 500
}

// TelegramMode is the variant's Telegram message type: the field, else
// from the media.
func TelegramMode(v Variant) string {
	if m := v.Field("mode"); m != "" {
		return m
	}
	n := 0
	for _, p := range v.Parts {
		n += len(p.Media)
	}
	switch {
	case n == 1:
		return "photo"
	case n > 1:
		return "album"
	}
	return "message"
}

// TelegramLimit is the text limit of the variant's message type.
func TelegramLimit(v Variant) (int, string) {
	switch TelegramMode(v) {
	case "photo", "album":
		return 1024, "caption"
	case "rich":
		return 32768, "rich message"
	}
	return 4096, "message"
}

// media counts of a part.
type mediaCount struct{ images, gifs, videos, other int }

func countMedia(ms []Media) mediaCount {
	var n mediaCount
	for _, m := range ms {
		switch {
		case m.IsGIF():
			n.gifs++
		case m.IsImage():
			n.images++
		case m.IsVideo():
			n.videos++
		default:
			n.other++
		}
	}
	return n
}

func checkPoll(c *checker, p Part, i, maxOptions, maxMinutes int, label string) {
	if p.Poll == nil {
		return
	}
	if len(p.Media) > 0 {
		c.errorf("poll_with_media", i, "%s does not take a poll and media in one post: remove one of them.", label)
	}
	if n := len(p.Poll.Options); n < 2 || n > maxOptions {
		c.errorf("poll_options", i, "A poll on %s has 2 to %d options; this one has %d.", label, maxOptions, n)
	}
	for _, o := range p.Poll.Options {
		if n := Characters(o); n < 1 || n > 25 {
			c.errorf("poll_option_length", i, "The poll option %q must be 1 to 25 characters.", o)
		}
	}
	if p.Poll.Minutes < 5 || p.Poll.Minutes > maxMinutes {
		c.errorf("poll_duration", i, "A poll on %s runs from 5 minutes to %d minutes; this one runs %d.", label, maxMinutes, p.Poll.Minutes)
	}
}

func checkX(c *checker, v Variant, env CheckEnv) {
	premium := XLimit(v, env.Account) > 280
	withURL := 0
	for i, p := range v.Parts {
		n := i + 1
		if len(URLs(p.Text)) > 0 {
			withURL++
		}
		mc := countMedia(p.Media)
		if (mc.gifs > 0 || mc.videos > 0) && len(p.Media) > 1 {
			c.errorf("x_media_mix", n, "A post on X takes one GIF or one video alone, or up to 20 photos: part %d mixes them.", n)
		}
		if mc.images > 20 {
			c.errorf("too_many_media", n, "Part %d has %d photos; X takes at most 20.", n, mc.images)
		} else if mc.images > 4 {
			c.warnf("x_many_images", n, "Part %d has %d photos; X shows more than 4 only in newer clients. Keep 4 unless the first live post shows them all.", n, mc.images)
		}
		for _, m := range p.Media {
			switch {
			case m.IsGIF() && m.Size > 15*mb:
				c.errorf("media_too_large", n, "The GIF %s is over X's 15 MB.", mediaName(m))
			case m.IsImage() && !m.IsGIF() && m.Size > 5*mb:
				c.errorf("media_too_large", n, "The image %s is over X's 5 MB.", mediaName(m))
			case m.IsVideo():
				maxSize, maxDur := int64(512*mb), 20*60.0
				if premium {
					maxSize, maxDur = 16<<30, 6*3600
				}
				if m.Size > maxSize {
					c.errorf("media_too_large", n, "The video %s is larger than X takes.", mediaName(m))
				}
				if m.Duration > maxDur {
					c.errorf("video_too_long", n, "The video %s is longer than X takes (%d minutes).", mediaName(m), int(maxDur/60))
				}
			}
			if Characters(m.Alt) > 1000 {
				c.errorf("alt_too_long", n, "The alt text of %s is over X's 1,000 characters.", mediaName(m))
			}
		}
		checkPoll(c, p, n, 4, 10080, "X")
	}
	if withURL > 1 {
		c.warnf("x_links", 0, "%d parts carry a link; X charges $0.20 for each post with a link instead of $0.015. Keep the link in one part.", withURL)
	}
	for _, o := range env.Others {
		if o.ID == v.ID || o.Destination != DestX || o.AccountID == "" || o.AccountID == v.AccountID {
			continue
		}
		if o.Status == StatusFailed {
			continue
		}
		if Similarity(v.Text(), o.Text()) >= 0.8 {
			c.errorf("x_duplicate", 0, "This post is nearly the same as post %s for another X account; X forbids near-identical posts across accounts. Rewrite one of them in substance.", o.ID)
		}
	}
}

// XCost is what X charges for the variant: $0.015 a post, $0.200 a post
// with a link, the first reply included.
func XCost(v Variant) float64 {
	cents := 0.0
	price := func(t string) float64 {
		if len(URLs(t)) > 0 {
			return 20
		}
		return 1.5
	}
	for _, p := range v.Parts {
		cents += price(p.Text)
	}
	if strings.TrimSpace(v.FirstComment) != "" {
		cents += price(v.FirstComment)
	}
	return float64(int(cents*10+0.5)) / 1000
}

var wordRe = regexp.MustCompile(`[\p{L}\p{N}]+`)

// Similarity is the Jaccard index of the two texts' word pairs (single
// words for texts under three words), links left out: X's near-identical
// posts score 0.8 and more.
func Similarity(a, b string) float64 {
	sa, sb := shingles(a), shingles(b)
	if len(sa) == 0 || len(sb) == 0 {
		return 0
	}
	inter := 0
	for k := range sa {
		if sb[k] {
			inter++
		}
	}
	union := len(sa) + len(sb) - inter
	return float64(inter) / float64(union)
}

func shingles(s string) map[string]bool {
	s = URLPattern.ReplaceAllString(strings.ToLower(s), " ")
	ws := wordRe.FindAllString(s, -1)
	out := map[string]bool{}
	if len(ws) < 3 {
		for _, w := range ws {
			out[w] = true
		}
		return out
	}
	for i := 0; i+1 < len(ws); i++ {
		out[ws[i]+" "+ws[i+1]] = true
	}
	return out
}

func checkBluesky(c *checker, v Variant) {
	for i, p := range v.Parts {
		n := i + 1
		mc := countMedia(p.Media)
		if mc.images+mc.gifs > 4 {
			c.errorf("too_many_media", n, "Part %d has %d images; Bluesky takes at most 4.", n, mc.images+mc.gifs)
		}
		if mc.videos > 1 || (mc.videos > 0 && mc.images+mc.gifs > 0) {
			c.errorf("media_mix", n, "A Bluesky post takes up to 4 images or one video, not both: part %d mixes them.", n)
		}
		for _, m := range p.Media {
			switch {
			case m.IsImage() && m.Size > 2*mb:
				c.errorf("media_too_large", n, "The image %s is over Bluesky's 2 MB.", mediaName(m))
			case m.IsVideo() && m.Type != "video/mp4":
				c.errorf("media_type", n, "Bluesky takes MP4 video only; %s is %s.", mediaName(m), m.Type)
			case m.IsVideo() && m.Size > 300*mb:
				c.errorf("media_too_large", n, "The video %s is over Bluesky's 300 MB.", mediaName(m))
			}
		}
		for _, f := range BlueskyFacets(p.Text) {
			if f.ByteStart < 0 || f.ByteEnd > len(p.Text) || f.ByteStart >= f.ByteEnd {
				c.errorf("facet_invalid", n, "A link, mention or tag in part %d has an invalid position.", n)
			}
		}
	}
	if langs := splitList(v.Field("langs")); len(langs) > 3 {
		c.errorf("too_many_langs", 0, "Bluesky takes up to 3 languages; %d are set.", len(langs))
	}
	if card := v.Field("card_url"); card != "" {
		if len(v.Parts) > 0 {
			for _, m := range v.Parts[0].Media {
				if m.IsImage() && m.Size > 1*mb {
					c.errorf("card_thumb_too_large", 1, "The first image of part 1 becomes the link card's picture, which Bluesky takes up to 1 MB; %s is larger.", mediaName(m))
				}
			}
		}
		if v.Field("card_title") == "" {
			c.warnf("card_title_missing", 0, "The link card has no title: the post will show the bare link.")
		}
	} else if len(v.Parts) > 0 && len(URLs(v.Parts[0].Text)) > 0 && len(v.Parts[0].Media) == 0 {
		c.warnf("bluesky_no_card", 1, "The first part has a link but no link card, so Bluesky shows it as a bare URL: fill the card fields.")
	}
}

func checkMastodon(c *checker, v Variant, now time.Time) {
	for i, p := range v.Parts {
		n := i + 1
		mc := countMedia(p.Media)
		if mc.images+mc.gifs > 4 {
			c.errorf("too_many_media", n, "Part %d has %d images; Mastodon takes at most 4.", n, mc.images+mc.gifs)
		}
		if mc.videos > 1 || (mc.videos > 0 && mc.images+mc.gifs > 0) {
			c.errorf("media_mix", n, "A Mastodon post takes up to 4 images or one video, not both: part %d mixes them.", n)
		}
		for _, m := range p.Media {
			switch {
			case m.IsImage() && m.Size > 16*mb:
				c.errorf("media_too_large", n, "The image %s is over Mastodon's 16 MB.", mediaName(m))
			case m.IsVideo() && m.Size > 99*mb:
				c.errorf("media_too_large", n, "The video %s is over Mastodon's 99 MB.", mediaName(m))
			}
		}
		checkPoll(c, p, n, 4, 7*24*60, "Mastodon")
	}
	if at, err := time.Parse(time.RFC3339, v.ScheduledAt); err == nil && at.After(now) && at.Before(now.Add(5*time.Minute)) {
		c.warnf("schedule_soon", 0, "Mastodon schedules posts at least 5 minutes ahead; this one will be posted directly at its time.")
	}
	if vis := v.Field("visibility"); vis != "" && vis != "public" && vis != "unlisted" && vis != "private" {
		c.errorf("field_invalid", 0, "The visibility %q is not one Mastodon takes: public, unlisted or private.", vis)
	}
}

var linkedInImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true}

var documentTypes = map[string]bool{
	"application/pdf":               true,
	"application/vnd.ms-powerpoint": true,
	"application/vnd.openxmlformats-officedocument.presentationml.presentation": true,
	"application/msword": true,
	"application/vnd.openxmlformats-officedocument.wordprocessingml.document": true,
}

// LinkedInContent is the attachment kind of a LinkedIn variant: the field,
// else from the media.
func LinkedInContent(v Variant) string {
	if k := v.Field("content"); k != "" {
		return k
	}
	var all []Media
	for _, p := range v.Parts {
		all = append(all, p.Media...)
	}
	mc := countMedia(all)
	switch {
	case len(all) == 0:
		return "none"
	case mc.videos > 0:
		return "video"
	case mc.other > 0:
		return "document"
	case len(all) > 1:
		return "multi_image"
	}
	return "image"
}

func checkLinkedIn(c *checker, v Variant, env CheckEnv) {
	var all []Media
	for _, p := range v.Parts {
		all = append(all, p.Media...)
	}
	mc := countMedia(all)
	kind := LinkedInContent(v)
	switch kind {
	case "none":
		if len(all) > 0 {
			c.errorf("media_unused", 1, "The attachment is set to none, but the post has media: choose the attachment kind or remove the media.")
		}
	case "image":
		if len(all) != 1 || mc.images+mc.gifs != 1 {
			c.errorf("linkedin_attachment", 1, "An image post on LinkedIn has exactly one image.")
		}
	case "multi_image":
		if n := mc.images + mc.gifs; n < 2 || n > 20 || len(all) != n {
			c.errorf("linkedin_attachment", 1, "A multi-image post on LinkedIn has 2 to 20 images and nothing else; this one has %d images.", n)
		}
	case "video":
		if len(all) != 1 || mc.videos != 1 {
			c.errorf("linkedin_attachment", 1, "A video post on LinkedIn has exactly one video.")
		}
	case "document":
		if len(all) != 1 || mc.other != 1 {
			c.errorf("linkedin_attachment", 1, "A document post on LinkedIn has exactly one document.")
		}
		if v.Field("document_title") == "" {
			c.errorf("field_missing", 0, "A document post needs the document title.")
		}
	case "article":
		if v.Field("article_url") == "" || v.Field("article_title") == "" {
			c.errorf("field_missing", 0, "A link card needs its URL and title: LinkedIn does not read them from the page.")
		}
		if mc.images+mc.gifs < 1 {
			c.errorf("linkedin_card_thumbnail", 1, "A link card needs an image for its picture: LinkedIn takes it only uploaded.")
		}
	default:
		c.errorf("field_invalid", 0, "The attachment kind %q is unknown.", kind)
	}
	for _, m := range all {
		switch {
		case m.IsImage():
			if !linkedInImageTypes[m.Type] {
				c.errorf("media_type", 1, "LinkedIn takes JPG, PNG and GIF images; %s is %s.", mediaName(m), m.Type)
			}
			if m.Width*m.Height >= 36152320 {
				c.errorf("image_too_large", 1, "The image %s has %d pixels; LinkedIn takes fewer than 36,152,320.", mediaName(m), m.Width*m.Height)
			}
			if Characters(m.Alt) > 4086 {
				c.errorf("alt_too_long", 1, "The alt text of %s is over LinkedIn's 4,086 characters.", mediaName(m))
			}
		case m.IsVideo():
			if m.Type != "video/mp4" {
				c.errorf("media_type", 1, "LinkedIn takes MP4 video only; %s is %s.", mediaName(m), m.Type)
			}
			if m.Duration > 0 && (m.Duration < 3 || m.Duration > 1800) {
				c.errorf("video_length", 1, "A LinkedIn video runs from 3 seconds to 30 minutes; %s runs %.0f seconds.", mediaName(m), m.Duration)
			}
			if m.Size > 500*mb {
				c.errorf("media_too_large", 1, "The video %s is over LinkedIn's 500 MB.", mediaName(m))
			}
		default:
			if !documentTypes[m.Type] {
				c.errorf("media_type", 1, "LinkedIn takes PDF, PPT, PPTX, DOC and DOCX documents; %s is %s.", mediaName(m), m.Type)
			}
			if m.Size > 100*mb {
				c.errorf("media_too_large", 1, "The document %s is over LinkedIn's 100 MB.", mediaName(m))
			}
			if m.Pages > 300 {
				c.errorf("document_too_long", 1, "The document %s has %d pages; LinkedIn takes up to 300.", mediaName(m), m.Pages)
			}
		}
	}
	if v.Destination == DestLinkedInPage {
		org := v.Field("organization")
		if org == "" && env.Account != nil && strings.HasPrefix(env.Account.RemoteID, "urn:li:organization:") {
			org = env.Account.RemoteID
		}
		if !strings.HasPrefix(org, "urn:li:organization:") {
			c.errorf("linkedin_no_organization", 0, "The page post needs the page: connect the page's account or fill the page URN (urn:li:organization:<id>).")
		}
	}
	text := v.Text()
	if shown, cut := SeeMore(text); cut && !strings.Contains(shown, "\n") {
		c.warnf("see_more_hook", 1, "LinkedIn hides the post after about 210 characters behind “see more”, and the first line runs past it: open with a short line that makes people read on.")
	}
	if kind != "article" && len(URLs(text)) > 0 {
		c.warnf("link_in_body", 1, "A link in a LinkedIn post narrows its reach: move it to the first comment.")
	}
}

func checkFacebook(c *checker, v Variant, now time.Time) {
	hasMedia := false
	var all []Media
	for _, p := range v.Parts {
		all = append(all, p.Media...)
	}
	hasMedia = len(all) > 0
	if strings.TrimSpace(v.Text()) == "" && v.Field("link") == "" && !hasMedia {
		c.errorf("empty", 0, "The post has no text, link or photo: write it or reset it from the original.")
	}
	mc := countMedia(all)
	if mc.videos > 0 && len(all) > 1 {
		c.errorf("media_mix", 1, "A Facebook post takes photos or one video, not both.")
	}
	if v.Field("link") != "" && hasMedia {
		c.warnf("link_with_media", 1, "Facebook shows the photos and drops the link preview: put the link in the text or remove the photos.")
	}
	if at, err := time.Parse(time.RFC3339, v.ScheduledAt); err == nil && at.After(now) && (at.Before(now.Add(10*time.Minute)) || at.After(now.Add(30*24*time.Hour))) {
		c.warnf("facebook_schedule_window", 0, "Facebook schedules posts from 10 minutes to 30 days ahead; aemarket will post this one itself at its time.")
	}
}

var mdV2Reserved = "#+-=|{}.!"

func checkTelegram(c *checker, v Variant) {
	mode := TelegramMode(v)
	var all []Media
	for _, p := range v.Parts {
		all = append(all, p.Media...)
	}
	switch mode {
	case "message":
		if len(all) > 0 {
			c.errorf("telegram_media_in_message", 1, "A text message carries no media: choose a photo or an album, or remove the media.")
		}
	case "photo":
		if len(all) != 1 || !all[0].IsImage() {
			c.errorf("telegram_attachment", 1, "A photo message has exactly one image.")
		}
	case "album":
		if n := len(all); n < 2 || n > 10 {
			c.errorf("telegram_attachment", 1, "An album has 2 to 10 photos or videos; this one has %d.", n)
		}
	case "rich":
		if len(all) > 50 {
			c.errorf("too_many_media", 1, "A rich message takes up to 50 media; this one has %d.", len(all))
		}
		if n := len(SplitParagraphs(v.Text())); n > 500 {
			c.errorf("too_many_blocks", 1, "A rich message takes up to 500 blocks; this one has %d.", n)
		}
	default:
		c.errorf("field_invalid", 0, "The message type %q is unknown: message, photo, album or rich.", mode)
	}
	for _, m := range all {
		if m.IsImage() && !m.IsGIF() && m.Size > 10*mb {
			c.errorf("media_too_large", 1, "The photo %s is over Telegram's 10 MB.", mediaName(m))
		} else if m.Size > 50*mb {
			c.errorf("media_too_large", 1, "The file %s is over Telegram's 50 MB.", mediaName(m))
		}
	}
	text := v.Text()
	switch v.Field("parse_mode") {
	case "", "plain":
		if mode != "rich" && hasMarkdown(text) {
			c.warnf("telegram_markup_plain", 1, "The text has Markdown marks, which a plain message shows as they are: choose MarkdownV2 or HTML, or remove them.")
		}
	case "MarkdownV2":
		if ch, ok := unescapedMarkdownV2(text); ok {
			c.errorf("telegram_markdownv2_escape", 1, "MarkdownV2 needs %q escaped with a backslash outside formatting; Telegram refuses the message otherwise.", ch)
		}
	}
}

var mdMarks = regexp.MustCompile(`\*\*[^*]+\*\*|__[^_]+__|(?m)^#{1,6} |\[[^\]]+\]\([^)]+\)`)

func hasMarkdown(s string) bool { return mdMarks.MatchString(s) }

// unescapedMarkdownV2 finds a character MarkdownV2 reserves that is not
// escaped, outside code and link targets.
func unescapedMarkdownV2(s string) (string, bool) {
	rs := []rune(s)
	inCode, inURL := false, false
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		if r == '\\' {
			i++
			continue
		}
		if r == '`' {
			inCode = !inCode
			continue
		}
		if inCode {
			continue
		}
		if inURL {
			if r == ')' {
				inURL = false
			}
			continue
		}
		if r == '(' && i > 0 && rs[i-1] == ']' {
			inURL = true
			continue
		}
		if r == '>' && (i == 0 || rs[i-1] == '\n') {
			continue // a block quotation
		}
		if strings.ContainsRune(mdV2Reserved, r) || r == '>' {
			return string(r), true
		}
	}
	return "", false
}

var captionTypes = map[string]bool{"application/x-subrip": true, "text/vtt": true}

func checkYouTube(c *checker, vid *Video) {
	if vid == nil {
		c.errorf("youtube_no_video", 0, "The YouTube post has no video: upload one on the Videos tab.")
		return
	}
	if vid.File.SHA == "" || !vid.File.IsVideo() {
		c.errorf("youtube_no_file", 0, "The video file is missing or is not a video: upload it again.")
	}
	title := strings.TrimSpace(vid.Title)
	switch n := Characters(title); {
	case n == 0:
		c.errorf("youtube_title_missing", 0, "The video needs a title.")
	case n > 100:
		c.errorf("youtube_title_too_long", 0, "The title is %d characters; YouTube takes up to 100.", n)
	}
	if strings.ContainsAny(title, "<>") {
		c.errorf("youtube_angle_brackets", 0, "YouTube refuses < and > in the title: remove them.")
	}
	desc := vid.FullDescription()
	if n := Characters(desc); n > 5000 {
		c.errorf("youtube_description_too_long", 0, "The description with its chapters is %d characters; YouTube takes up to 5,000.", n)
	}
	if strings.ContainsAny(desc, "<>") {
		c.errorf("youtube_angle_brackets", 0, "YouTube refuses < and > in the description: remove them.")
	}
	if n := TagsLength(vid.Tags); n > 500 {
		c.errorf("youtube_tags_too_long", 0, "The tags take %d characters as YouTube counts them; it takes up to 500.", n)
	}
	checkChapters(c, vid)
	switch vid.Privacy {
	case "", "public", "unlisted", "private":
	default:
		c.errorf("field_invalid", 0, "The privacy %q is unknown: public, unlisted or private.", vid.Privacy)
	}
	if vid.PublishAt != "" && vid.Privacy != "private" {
		c.errorf("youtube_publish_at_private", 0, "YouTube publishes a video at a set time only when it is uploaded as private: set the privacy to private.")
	}
	if vid.Shorts {
		if vid.File.Duration > 180 {
			c.errorf("youtube_shorts_length", 0, "A Short runs up to 3 minutes; this video runs %.0f seconds.", vid.File.Duration)
		}
		if vid.File.Width > vid.File.Height && vid.File.Height > 0 {
			c.errorf("youtube_shorts_shape", 0, "A Short is vertical or square; this video is %dx%d.", vid.File.Width, vid.File.Height)
		}
	}
	if t := vid.Thumbnail; t != nil {
		if !t.IsImage() {
			c.errorf("media_type", 0, "The thumbnail must be an image.")
		}
		if t.Size > 50*mb {
			c.errorf("media_too_large", 0, "The thumbnail is over YouTube's 50 MB.")
		}
	}
	for _, cp := range vid.Captions {
		low := strings.ToLower(cp.Name)
		if !captionTypes[cp.Type] && !strings.HasSuffix(low, ".srt") && !strings.HasSuffix(low, ".vtt") {
			c.errorf("caption_type", 0, "The caption file %s must be SRT or VTT.", cp.Name)
		}
		if cp.Lang == "" {
			c.errorf("caption_lang", 0, "The caption file %s needs its language.", cp.Name)
		}
	}
}

// TagsLength counts tags as YouTube does: a tag with a space in quotes,
// commas between them.
func TagsLength(tags []string) int {
	n := 0
	for i, t := range tags {
		t = strings.TrimSpace(t)
		n += Characters(t)
		if strings.Contains(t, " ") {
			n += 2
		}
		if i > 0 {
			n++
		}
	}
	return n
}

func checkChapters(c *checker, vid *Video) {
	chs := vid.Chapters
	if len(chs) == 0 {
		return
	}
	prev := -1
	for i, ch := range chs {
		sec, ok := ChapterSeconds(ch.At)
		if !ok {
			c.errorf("youtube_chapters", 0, "The chapter start %q is not a time like 01:30.", ch.At)
			return
		}
		if i == 0 && sec != 0 {
			c.errorf("youtube_chapters", 0, "The first chapter must start at 00:00.")
		}
		if prev >= 0 && sec-prev < 10 {
			c.errorf("youtube_chapters", 0, "Chapters run in ascending order and each lasts at least 10 seconds: %q starts too early.", ch.At)
		}
		if strings.TrimSpace(ch.Title) == "" {
			c.errorf("youtube_chapters", 0, "The chapter at %s has no title.", ch.At)
		}
		prev = sec
	}
	if len(chs) < 3 {
		c.errorf("youtube_chapters", 0, "YouTube shows chapters only when there are at least three; there are %d.", len(chs))
	}
	if d := vid.File.Duration; d > 0 && float64(prev)+10 > d {
		c.errorf("youtube_chapters", 0, "The last chapter must last at least 10 seconds before the video ends.")
	}
}

func titleOf(v Variant) string {
	if t := v.Field("title"); t != "" {
		return t
	}
	return strings.TrimSpace(v.Title)
}

func splitList(s string) []string {
	var out []string
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" {
			out = append(out, x)
		}
	}
	return out
}

var mdImage = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)`)

var devtoTag = regexp.MustCompile(`^[a-z0-9]+$`)

func checkDevTo(c *checker, v Variant) {
	if titleOf(v) == "" {
		c.errorf("title_missing", 0, "The dev.to article needs a title.")
	}
	tags := splitList(v.Field("tags"))
	if len(tags) > 4 {
		c.errorf("too_many_tags", 0, "dev.to takes up to 4 tags; there are %d.", len(tags))
	}
	for _, t := range tags {
		if !devtoTag.MatchString(t) {
			c.errorf("tag_invalid", 0, "The dev.to tag %q must be lowercase letters and digits only.", t)
		}
	}
	if v.Field("canonical_url") == "" {
		c.warnf("canonical_missing", 0, "Without a canonical URL search engines credit dev.to instead of the original: fill it.")
	}
	for _, m := range mdImage.FindAllStringSubmatch(v.Text(), -1) {
		if !strings.HasPrefix(m[1], "http://") && !strings.HasPrefix(m[1], "https://") {
			c.warnf("image_not_by_url", 1, "dev.to takes images by URL only; %s will be linked from aemarket's public address.", m[1])
		}
	}
}

func checkHashnode(c *checker, v Variant) {
	if titleOf(v) == "" {
		c.errorf("title_missing", 0, "The Hashnode article needs a title.")
	}
	if n := len(splitList(v.Field("tags"))); n > 5 {
		c.warnf("too_many_tags", 0, "Hashnode shows up to 5 tags; there are %d.", n)
	}
	if v.Field("canonical_url") == "" {
		c.warnf("canonical_missing", 0, "Without a canonical URL search engines credit Hashnode instead of the original: fill it.")
	}
}

func checkMedium(c *checker, v Variant) {
	if u := v.Field("original_url"); !isURL(u) {
		c.errorf("field_missing", 0, "Medium imports a published article: fill the original URL.")
	}
	if n := len(splitList(v.Field("tags"))); n > 5 {
		c.errorf("too_many_tags", 0, "Medium takes up to 5 tags; there are %d.", n)
	}
}

var deepHeading = regexp.MustCompile(`(?m)^#{3,6} `)

func checkHabr(c *checker, v Variant) {
	title := titleOf(v)
	switch n := Characters(title); {
	case n == 0:
		c.errorf("title_missing", 0, "The Habr article needs a title.")
	case n > 120:
		c.errorf("title_too_long", 0, "The title is %d characters; Habr takes up to 120.", n)
	}
	if strings.HasPrefix(title, "#") {
		c.errorf("habr_title_heading", 0, "The Habr title is plain text, without #.")
	}
	for _, p := range v.Parts {
		for _, m := range p.Media {
			if m.IsImage() && m.Type != "image/png" && m.Type != "image/gif" {
				c.errorf("habr_image_type", 1, "Habr gets PNG or GIF images only; %s is %s.", mediaName(m), m.Type)
			}
		}
	}
	for _, m := range mdImage.FindAllStringSubmatch(v.Text(), -1) {
		low := strings.ToLower(m[1])
		if !strings.HasSuffix(low, ".png") && !strings.HasSuffix(low, ".gif") {
			c.errorf("habr_image_type", 1, "Habr gets PNG or GIF images only; %s is neither.", m[1])
		}
	}
	if deepHeading.MatchString(stripFences(v.Text())) {
		c.warnf("habr_heading_depth", 1, "Habr articles use # for sections and ## for subsections; deeper headings read poorly.")
	}
}

func checkLinkedInArticle(c *checker, v Variant) {
	if titleOf(v) == "" {
		c.errorf("title_missing", 0, "The LinkedIn article needs a title.")
	}
	cover := false
	for _, p := range v.Parts {
		for _, m := range p.Media {
			if m.IsImage() {
				cover = true
			}
		}
	}
	if !cover {
		c.errorf("cover_missing", 1, "The LinkedIn article needs a cover image.")
	}
}

func checkReddit(c *checker, v Variant) {
	if v.Field("subreddit") == "" {
		c.errorf("field_missing", 0, "Choose the subreddit.")
	}
	switch n := Characters(titleOf(v)); {
	case n == 0:
		c.errorf("title_missing", 0, "The Reddit post needs a title.")
	case n > 300:
		c.errorf("title_too_long", 0, "The title is %d characters; Reddit takes up to 300.", n)
	}
	if u := v.Field("url"); u == "" && strings.TrimSpace(v.Text()) == "" {
		c.errorf("empty", 0, "A Reddit post needs a link or a text.")
	}
}

var capsWord = regexp.MustCompile(`^\p{Lu}{2,}$`)

func checkHN(c *checker, v Variant) {
	title := titleOf(v)
	switch n := Characters(title); {
	case n == 0:
		c.errorf("title_missing", 0, "The Hacker News submission needs a title.")
	case n > 80:
		c.errorf("title_too_long", 0, "The title is %d characters; Hacker News takes up to 80.", n)
	}
	u := v.Field("url")
	if !isURL(u) {
		c.errorf("field_missing", 0, "Hacker News wants the link to the original source.")
	}
	if strings.Contains(title, "!") {
		c.errorf("hn_exclamation", 0, "Hacker News asks for titles without exclamation marks.")
	}
	words := strings.Fields(title)
	run := 0
	for _, w := range words {
		w = strings.TrimFunc(w, func(r rune) bool { return !unicode.IsLetter(r) })
		if capsWord.MatchString(w) {
			run++
			if run >= 2 {
				c.errorf("hn_caps", 0, "Hacker News asks not to dress titles up with capitals: write the words in normal case (single acronyms are fine).")
				break
			}
		} else {
			run = 0
		}
	}
	if pu, err := url.Parse(u); err == nil && pu.Host != "" {
		host := strings.TrimPrefix(strings.ToLower(pu.Hostname()), "www.")
		name := strings.Split(host, ".")[0]
		if len(name) >= 3 && strings.Contains(strings.ToLower(title), name) {
			c.warnf("hn_site_name", 0, "Hacker News shows the site next to the title: leave %q out of it.", name)
		}
	}
}

func checkOpenNet(c *checker, v Variant) {
	if titleOf(v) == "" {
		c.errorf("title_missing", 0, "The OpenNet news item needs a title.")
	}
	if !isURL(v.Field("url")) {
		c.errorf("field_missing", 0, "The OpenNet news item needs the source link.")
	}
}

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var blogImageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/svg+xml": true}

func checkGitBlog(c *checker, v Variant) {
	if titleOf(v) == "" {
		c.errorf("title_missing", 0, "The post needs a title.")
	}
	if s := v.Field("slug"); !slugRe.MatchString(s) {
		c.errorf("slug_invalid", 0, "The slug must be lowercase words joined by hyphens, like my-post.")
	}
	if _, err := time.Parse("2006-01-02", v.Field("date")); err != nil {
		c.errorf("date_invalid", 0, "The date must be YYYY-MM-DD.")
	}
	if v.Field("description") == "" {
		c.errorf("field_missing", 0, "The post needs a description: it is the preview text of search engines and social cards.")
	}
	body := stripFences(v.Text())
	if cyrillicShare(body) > 0.3 {
		c.warnf("blog_not_english", 1, "The post reads as Russian; the blog publishes in English.")
	}
	if regexp.MustCompile(`(?m)^# `).MatchString(body) {
		c.errorf("blog_h1", 1, "The page title is the H1: start the sections at ##.")
	}
	if v.Destination == DestCozystackBlog {
		if hasEmoji(body) {
			c.errorf("blog_emoji", 1, "The cozystack.io blog publishes without emoji: remove them.")
		}
		if v.Field("pr_title") == "" || v.Field("pr_body") == "" {
			c.errorf("pr_text_missing", 0, "cozystack.io is an upstream repository: write the pull request title and text, which you approve with the post.")
		}
	}
	for _, p := range v.Parts {
		for _, m := range p.Media {
			if m.IsImage() && !blogImageTypes[m.Type] {
				c.errorf("media_type", 1, "The blog takes PNG, JPG, GIF and SVG images; %s is %s.", mediaName(m), m.Type)
			}
		}
	}
}

var fence = regexp.MustCompile("(?s)```.*?```")

func stripFences(s string) string { return fence.ReplaceAllString(s, "") }

func cyrillicShare(s string) float64 {
	letters, cyr := 0, 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			letters++
			if unicode.Is(unicode.Cyrillic, r) {
				cyr++
			}
		}
	}
	if letters == 0 {
		return 0
	}
	return float64(cyr) / float64(letters)
}

func hasEmoji(s string) bool {
	for _, r := range s {
		if (r >= 0x1F000 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) {
			return true
		}
	}
	return false
}

func isURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}
