package content

// ArticleDestination is what the readiness checks know of a place an article goes
// to: the language it takes, its title limit and its headings. The posts'
// own rules (counters, threads, media) live with the variants.
type ArticleDestination struct {
	ID    string
	Label string
	// Lang is the language version it takes; "" takes any.
	Lang string
	// TitleMax is the longest title in characters; 0 is no limit.
	TitleMax int
	// Levels is how many heading levels the body may use below the title;
	// 0 is no limit.
	Levels int
	// NoH1 refuses a level-1 heading in the body: the site makes the H1 of
	// the front matter's title.
	NoH1 bool
	// MaxLevel is the deepest heading level it takes; 0 is no limit.
	MaxLevel int
	// ImageTypes are the image extensions it takes; nil takes any.
	ImageTypes []string
	// NoImages refuses pictures in the text.
	NoImages bool
	// NoEmoji refuses emoji in the text.
	NoEmoji bool
	// NoMarkdownHeadings refuses Markdown headings: the form has its own
	// markup.
	NoMarkdownHeadings bool
	// K8s turns on the Kubernetes blog's own content checks.
	K8s bool
}

// ArticleDestinations are the destinations an article text goes to whole;
// sources: docs/research/crossposting.md, docs/research/k8s-blog.md and the
// owner's rules for Habr and the cozystack.io blog.
var ArticleDestinations = []ArticleDestination{
	{ID: "habr", Label: "Habr", Lang: "ru", TitleMax: 120, Levels: 2, ImageTypes: []string{"png", "gif"}},
	{ID: "opennet", Label: "OpenNet", Lang: LangOpenNet, TitleMax: 150, NoImages: true, NoMarkdownHeadings: true},
	{ID: "aenix_blog", Label: "aenix.io blog", Lang: "en", NoH1: true, MaxLevel: 3},
	{ID: "cozystack_blog", Label: "cozystack.io blog", Lang: "en", NoH1: true, MaxLevel: 3, NoEmoji: true},
	{ID: "k8s_blog", Label: "Kubernetes blog", Lang: "en", NoH1: true, MaxLevel: 3, K8s: true},
	{ID: "devto", Label: "dev.to", Lang: "en"},
	{ID: "medium", Label: "Medium", Lang: "en"},
	{ID: "linkedin_article", Label: "LinkedIn article", Lang: "en"},
	{ID: "reddit", Label: "Reddit", TitleMax: 300},
}

// destinationLabels names every destination of the publisher, also the
// posts' ones, for task texts and the publications column.
var destinationLabels = map[string]string{
	"linkedin_page": "LinkedIn page", "linkedin_profile": "LinkedIn profile", "linkedin_article": "LinkedIn article",
	"mastodon": "Mastodon", "x": "X", "facebook_page": "Facebook page", "youtube": "YouTube", "telegram": "Telegram",
	"bluesky": "Bluesky", "devto": "dev.to", "hashnode": "Hashnode", "medium": "Medium", "habr": "Habr",
	"reddit": "Reddit", "hn": "Hacker News", "opennet": "OpenNet", "aenix_blog": "aenix.io blog",
	"cozystack_blog": "cozystack.io blog", "k8s_blog": "Kubernetes blog",
	// the dashboard's site codes, kept by the import
	"aenix": "aenix.io blog", "cozystack": "cozystack.io blog", "linkedin": "LinkedIn", "other": "Other site",
}

// DestinationLabel is a destination's name for people.
func DestinationLabel(id string) string {
	if l, ok := destinationLabels[id]; ok {
		return l
	}
	return id
}

// DashboardSite maps the dashboard's site codes to destinations.
func DashboardSite(code string) string {
	switch code {
	case "aenix":
		return "aenix_blog"
	case "cozystack":
		return "cozystack_blog"
	case "linkedin":
		return "linkedin_article"
	}
	return code
}

// DestinationsFor are the article destinations that take a language.
func DestinationsFor(lang string) []ArticleDestination {
	var out []ArticleDestination
	for _, d := range ArticleDestinations {
		if d.Lang == lang || (d.Lang == "" && lang != LangOpenNet) {
			out = append(out, d)
		}
	}
	return out
}
