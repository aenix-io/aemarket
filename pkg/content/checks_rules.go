package content

// Rule is the limits table of one destination, as the composer and the
// publish panel show them (GET /api/content/destinations).
type Rule struct {
	// Unit is what the counter counts: weighted (X), graphemes (Bluesky),
	// characters (with links as 23 for Mastodon), or none.
	Unit string `json:"unit"`
	// Limit per part in Unit; 0: no limit the publisher checks.
	Limit int `json:"limit,omitempty"`
	// PremiumLimit is X Premium's limit.
	PremiumLimit int `json:"premium_limit,omitempty"`
	// URLLength is what a link counts as.
	URLLength int `json:"url_length,omitempty"`
	// ByteLimit per part (Bluesky).
	ByteLimit int `json:"byte_limit,omitempty"`
	MaxImages int `json:"max_images,omitempty"`
	MaxVideos int `json:"max_videos,omitempty"`
	// ImageMB, GIFMB, VideoMB are the largest files, in MB.
	ImageMB float64 `json:"image_mb,omitempty"`
	GIFMB   float64 `json:"gif_mb,omitempty"`
	VideoMB float64 `json:"video_mb,omitempty"`
	AltMax  int     `json:"alt_max,omitempty"`
	// Crops are the aspect ratios the composer previews images in.
	Crops []string `json:"crops,omitempty"`
	// TitleLimit is the title's limit, where the destination has a title.
	TitleLimit int `json:"title_limit,omitempty"`
	MaxTags    int `json:"max_tags,omitempty"`
	// SeeMore is where LinkedIn's feed cuts the post.
	SeeMore int `json:"see_more,omitempty"`
	// Modes are Telegram's message types with their limits.
	Modes map[string]int `json:"modes,omitempty"`
	// CostUSD is X's price per post and per post with a link.
	CostUSD    float64 `json:"cost_usd,omitempty"`
	CostURLUSD float64 `json:"cost_url_usd,omitempty"`
	// Notes are the rest of the rules in plain words.
	Notes []string `json:"notes,omitempty"`
}

// RulesJSON is the limits table of every destination, by destination id.
func RulesJSON() any { return Rules() }

// Rules is the limits table of every destination.
func Rules() map[Destination]Rule {
	return map[Destination]Rule{
		DestX: {Unit: "weighted", Limit: 280, PremiumLimit: 25000, URLLength: ShortURLLength, MaxImages: 4, MaxVideos: 1,
			ImageMB: 5, GIFMB: 15, VideoMB: 512, AltMax: 1000, Crops: []string{"16:9"}, CostUSD: 0.015, CostURLUSD: 0.2,
			Notes: []string{"At most one part with a link.", "One GIF or one video alone, or photos.", "Poll: 2–4 options of 1–25 characters, 5 minutes to 7 days, without media.", "No near-identical posts across accounts."}},
		DestBluesky: {Unit: "graphemes", Limit: 300, ByteLimit: 3000, MaxImages: 4, MaxVideos: 1, ImageMB: 2, VideoMB: 300, Crops: []string{"16:9", "1:1"},
			Notes: []string{"Up to 3 languages.", "The link card's picture is the first image of part 1, up to 1 MB."}},
		DestMastodon: {Unit: "characters", Limit: 500, URLLength: ShortURLLength, MaxImages: 4, MaxVideos: 1, ImageMB: 16, VideoMB: 99, AltMax: 1500, Crops: []string{"16:9"},
			Notes: []string{"The limit is the instance's max_characters.", "A mention counts by its username only.", "Up to 4 images or one video, not both; a poll goes without media."}},
		DestLinkedInPage: {Unit: "characters", Limit: 3000, MaxImages: 20, MaxVideos: 1, VideoMB: 500, AltMax: 4086, SeeMore: SeeMoreCut, Crops: []string{"1.91:1", "4:5"},
			Notes: []string{"Images under 36,152,320 pixels, JPG, PNG or GIF.", "Video MP4, 3 seconds to 30 minutes.", "Document PDF, PPT, PPTX, DOC or DOCX, up to 100 MB and 300 pages.", "Reserved characters are escaped by the publisher."}},
		DestLinkedInProfile: {Unit: "characters", Limit: 3000, MaxImages: 20, MaxVideos: 1, VideoMB: 500, AltMax: 4086, SeeMore: SeeMoreCut, Crops: []string{"1.91:1", "4:5"}},
		DestFacebookPage:    {Unit: "characters", Limit: 63206, Crops: []string{"1.91:1", "4:5"}, Notes: []string{"Scheduled posts: 10 minutes to 30 days ahead."}},
		DestTelegram: {Unit: "characters", Limit: 4096, ImageMB: 10, VideoMB: 50,
			Modes: map[string]int{"message": 4096, "photo": 1024, "album": 1024, "rich": 32768},
			Notes: []string{"An album has 2 to 10 items.", "A rich message: up to 500 blocks and 50 media."}},
		DestYouTube: {Unit: "characters", Limit: 5000, TitleLimit: 100,
			Notes: []string{"No < or > in the title or description.", "Tags up to 500 characters in total.", "Chapters start at 00:00, at least three, 10 seconds each.", "Shorts: up to 3 minutes, vertical or square.", "Thumbnail up to 50 MB."}},
		DestDevTo:           {Unit: "none", MaxTags: 4, Notes: []string{"Tags lowercase letters and digits.", "Images by URL.", "Set the canonical URL to the original."}},
		DestHashnode:        {Unit: "none", MaxTags: 5, Notes: []string{"Set the canonical URL to the original."}},
		DestMedium:          {Unit: "none", MaxTags: 5, Notes: []string{"Medium imports the published original by its URL."}},
		DestHabr:            {Unit: "none", TitleLimit: 120, Notes: []string{"Images PNG or GIF only.", "Sections #, subsections ##.", "Hubs, tags and Publish stay with the owner."}},
		DestLinkedInArticle: {Unit: "none", Notes: []string{"A title and a cover image."}},
		DestReddit:          {Unit: "none", TitleLimit: 300},
		DestHN:              {Unit: "none", TitleLimit: 80, Notes: []string{"Link the original source.", "No capitals or exclamation marks for emphasis, no site name in the title.", "Written by a person, submitted by hand."}},
		DestOpenNet:         {Unit: "none", Notes: []string{"A title and the source link; the owner sends the form."}},
		DestAenixBlog:       {Unit: "none", Notes: []string{"English, sections from ##.", "Front matter: title, slug, date, author, description."}},
		DestCozystackBlog:   {Unit: "none", Notes: []string{"English, sections from ##, no emoji.", "The pull request text is approved with the post."}},
		DestK8sBlog:         {Unit: "none"},
	}
}

// Count is the counter of a text in the destination's own unit, and its
// limit (0: none).
func Count(d Destination, text string, acct *Account) (n, limit int) {
	switch d {
	case DestX:
		limit = 280
		if acct != nil && acct.Premium {
			limit = 25000
		}
		return XLength(text), limit
	case DestBluesky:
		return Graphemes(text), 300
	case DestMastodon:
		return MastodonLength(text), MastodonLimit(acct)
	case DestLinkedInPage, DestLinkedInProfile:
		return Characters(text), 3000
	case DestTelegram:
		return Characters(text), 4096
	case DestFacebookPage:
		return Characters(text), 63206
	case DestYouTube:
		return Characters(text), 5000
	}
	return Characters(text), 0
}

// taskRules are the native formats in plain words, from
// docs/research/crossposting.md.
var taskRules = map[Destination]string{
	DestLinkedInPage:    "LinkedIn page post: text first, up to 3,000 characters. The first two lines are the hook, because the feed cuts the post after about 210 characters behind “see more”. Short paragraphs, a few hashtags at the end, media uploaded rather than a link card; keep an outside link out of the body and put it in the first comment. Plain text: no Markdown.",
	DestLinkedInProfile: "LinkedIn profile post: written in the first person, up to 3,000 characters, with a hook in the first two lines before “see more” (about 210 characters). Short paragraphs, a few hashtags at the end, the link in the first comment, no Markdown.",
	DestLinkedInArticle: "LinkedIn article: a long-form article with a title and a cover image; headings and paragraphs as in a blog post, images placed in the text.",
	DestX:               "X: a thread of short posts of up to 280 characters each (a link counts as 23, an emoji as 2). No link in the first post; one link in the whole thread, because a post with a link costs $0.20 instead of $0.015. Uploaded media with alt text. When the company and the personal account both post, the two texts must differ in substance.",
	DestMastodon:        "Mastodon: plain text without markup, up to the instance's limit (500 by default; a link counts as 23). Hashtags in CamelCase so screen readers read them word by word, alt text on every image, a thread for longer material, a content warning only where the community expects one.",
	DestBluesky:         "Bluesky: a thread of posts of up to 300 characters each, alt text on images, a link card in the first post (fill its URL, title and description), up to 3 languages.",
	DestFacebookPage:    "Facebook page: a text post with uploaded photos or a native video; a link post shows the page's own preview.",
	DestTelegram:        "Telegram channel: for an announcement, plain text up to 4,096 characters with ━━━━ between sections and • bullets with a dash; a photo caption takes up to 1,024. A whole article goes as a rich message with headings and lists, up to 32,768 characters.",
	DestYouTube:         "YouTube: a title up to 100 characters, a description up to 5,000 with chapters as timestamps starting at 00:00 (at least three, 10 seconds each), tags up to 500 characters in total, no < or > anywhere.",
	DestDevTo:           "dev.to: the article in Markdown with four lowercase tags, a cover image and the canonical URL of the original.",
	DestHashnode:        "Hashnode: the article in Markdown with a subtitle, tags and the canonical URL of the original.",
	DestMedium:          "Medium: imported from the published original by its URL, with up to five tags.",
	DestHabr:            "Habr: the title as a plain first line without #, at most 120 characters; sections #, subsections ##; images PNG or GIF only.",
	DestReddit:          "Reddit: a plain title up to 300 characters that says what the link is, for one subreddit whose rules on self-promotion allow it.",
	DestHN:              "Hacker News: the original title or a plain description of the link, up to 80 characters, without capitals or exclamation marks for emphasis and without the site name. The owner submits it himself.",
	DestOpenNet:         "OpenNet: a news item in Russian in the site's neutral news style, with the source link.",
	DestAenixBlog:       "aenix.io blog: in English, Hugo front matter (title, slug, date, author, description), sections ## and ###, no H1.",
	DestCozystackBlog:   "cozystack.io blog: in English, without emoji, Hugo front matter (title, slug, date, author, description), sections ## and ###, no H1, ending with a “Join the community” section; the pull request text has Summary, What, Why and Preview.",
	DestK8sBlog:         "Kubernetes blog: follows docs/research/k8s-blog.md.",
}

// TaskRules is the destination's native format in plain English, for the
// text of a `variants` task.
func TaskRules(d Destination) string { return taskRules[d] }
