package content

// Destination is where a variant is published. The list and the groups are
// those of docs/design/content.md, "Variant", and
// docs/research/crossposting.md, "What our publisher must support".
type Destination string

// The destinations.
const (
	DestLinkedInPage    Destination = "linkedin_page"
	DestLinkedInProfile Destination = "linkedin_profile"
	DestLinkedInArticle Destination = "linkedin_article"
	DestMastodon        Destination = "mastodon"
	DestX               Destination = "x"
	DestFacebookPage    Destination = "facebook_page"
	DestYouTube         Destination = "youtube"
	DestTelegram        Destination = "telegram"
	DestBluesky         Destination = "bluesky"
	DestDevTo           Destination = "devto"
	DestHashnode        Destination = "hashnode"
	DestMedium          Destination = "medium"
	DestHabr            Destination = "habr"
	DestReddit          Destination = "reddit"
	DestHN              Destination = "hn"
	DestOpenNet         Destination = "opennet"
	DestAenixBlog       Destination = "aenix_blog"
	DestCozystackBlog   Destination = "cozystack_blog"
	DestK8sBlog         Destination = "k8s_blog"
)

// ConnectorKind is how a destination is published to.
type ConnectorKind string

// The connector kinds (docs/design/content.md, "Connectors").
const (
	// ConnectorAPI: the backend publishes with stored credentials.
	ConnectorAPI ConnectorKind = "api"
	// ConnectorGit: a Hugo site in Git; the backend pushes a branch and
	// opens a pull request.
	ConnectorGit ConnectorKind = "git"
	// ConnectorBrowser: the browser worker publishes in the destination's
	// own editor.
	ConnectorBrowser ConnectorKind = "browser"
	// ConnectorHandoff: the owner posts by hand from a prefilled link and
	// pastes the URL back.
	ConnectorHandoff ConnectorKind = "handoff"
)

// Group is the publish panel's grouping of the destinations.
type Group string

// The groups.
const (
	GroupNetworks Group = "networks"
	GroupBlogs    Group = "blogs"
	GroupVideo    Group = "video"
	GroupByHand   Group = "by_hand"
)

// AuthKind is how an account of a destination is connected.
type AuthKind string

// The ways to connect an account.
const (
	// AuthOAuth: the owner signs in at the destination and is sent back.
	AuthOAuth AuthKind = "oauth"
	// AuthToken: the owner pastes a key, a bot token or an app password.
	AuthToken AuthKind = "token"
	// AuthBrowser: the owner logs in once in the service's browser.
	AuthBrowser AuthKind = "browser"
	// AuthGit: a GitHub token with access to the site repositories.
	AuthGit AuthKind = "git"
	// AuthNone: nothing to connect (the handoff destinations).
	AuthNone AuthKind = "none"
)

// DestInfo describes one destination for the publish panel, the composer
// and the connectors.
type DestInfo struct {
	ID        Destination   `json:"id"`
	Label     string        `json:"label"`
	Group     Group         `json:"group"`
	Connector ConnectorKind `json:"connector"`
	Auth      AuthKind      `json:"auth"`
	// Thread: the variant may have several parts, published as a thread.
	Thread bool `json:"thread,omitempty"`
	// FirstComment: the destination takes a first comment.
	FirstComment bool `json:"first_comment,omitempty"`
	// Long: the variant is a whole article (one part, Markdown).
	Long bool `json:"long,omitempty"`
	// Fields are the destination's own variant fields, by key, with the
	// values the composer offers (empty: free text).
	Fields []FieldInfo `json:"fields,omitempty"`
	// TokenFields are what the owner pastes to connect an AuthToken
	// account, by key.
	TokenFields []FieldInfo `json:"token_fields,omitempty"`
	// OwnerAction is the one-time action before the first post.
	OwnerAction string `json:"owner_action"`
}

// FieldInfo is one field of a destination: a variant field or a
// connection field.
type FieldInfo struct {
	Key     string   `json:"key"`
	Label   string   `json:"label"`
	Options []string `json:"options,omitempty"`
	Secret  bool     `json:"secret,omitempty"`
	Help    string   `json:"help,omitempty"`
}

// Destinations is every destination in the publish panel's order.
var Destinations = []DestInfo{
	{ID: DestLinkedInPage, Label: "LinkedIn page", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthOAuth, FirstComment: true,
		Fields: []FieldInfo{
			{Key: "content", Label: "Attachment", Options: []string{"none", "image", "multi_image", "video", "document", "article"}},
			{Key: "organization", Label: "Page URN", Help: "urn:li:organization:<id>; taken from the connected account when empty"},
			{Key: "article_url", Label: "Link card URL"},
			{Key: "article_title", Label: "Link card title"},
			{Key: "article_description", Label: "Link card description"},
			{Key: "document_title", Label: "Document title"},
		},
		OwnerAction: "Create a LinkedIn developer app with only the Community Management API, pass the Development tier review with a business email and the verified Page, then connect as a page administrator. Apply for the Standard tier within 12 months."},
	{ID: DestLinkedInProfile, Label: "LinkedIn profile", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthOAuth, FirstComment: true,
		Fields: []FieldInfo{
			{Key: "content", Label: "Attachment", Options: []string{"none", "image", "multi_image", "video", "document", "article"}},
			{Key: "article_url", Label: "Link card URL"},
			{Key: "article_title", Label: "Link card title"},
			{Key: "article_description", Label: "Link card description"},
			{Key: "document_title", Label: "Document title"},
		},
		OwnerAction: "Connect the profile. Without refresh tokens LinkedIn asks to connect again every 60 days."},
	{ID: DestX, Label: "X", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthOAuth, Thread: true, FirstComment: true,
		Fields: []FieldInfo{
			{Key: "premium", Label: "X Premium account", Options: []string{"no", "yes"}},
			{Key: "reply_settings", Label: "Who can reply", Options: []string{"everyone", "following", "mentionedUsers"}},
		},
		OwnerAction: "Create an X developer app, buy API credits, then connect the account."},
	{ID: DestMastodon, Label: "Mastodon", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthOAuth, Thread: true,
		Fields: []FieldInfo{
			{Key: "spoiler_text", Label: "Content warning"},
			{Key: "visibility", Label: "Visibility", Options: []string{"public", "unlisted", "private"}},
			{Key: "language", Label: "Language", Help: "ISO 639-1, e.g. en"},
		},
		OwnerAction: "Connect the account on its instance; the service registers itself there."},
	{ID: DestBluesky, Label: "Bluesky", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthToken, Thread: true, FirstComment: true,
		Fields: []FieldInfo{
			{Key: "langs", Label: "Languages", Help: "up to 3, comma-separated, e.g. en"},
			{Key: "card_url", Label: "Link card URL"},
			{Key: "card_title", Label: "Link card title"},
			{Key: "card_description", Label: "Link card description"},
		},
		TokenFields: []FieldInfo{
			{Key: "handle", Label: "Handle", Help: "e.g. name.bsky.social"},
			{Key: "app_password", Label: "App password", Secret: true, Help: "Settings → Privacy and security → App passwords"},
			{Key: "service", Label: "PDS address", Help: "https://bsky.social unless the account lives elsewhere"},
		},
		OwnerAction: "Create an app password in Bluesky and paste it here."},
	{ID: DestFacebookPage, Label: "Facebook page", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthOAuth, FirstComment: true,
		Fields: []FieldInfo{
			{Key: "link", Label: "Link"},
		},
		OwnerAction: "Create a Meta Business app and connect the Page as an app administrator."},
	{ID: DestTelegram, Label: "Telegram channel", Group: GroupNetworks, Connector: ConnectorAPI, Auth: AuthToken,
		Fields: []FieldInfo{
			{Key: "mode", Label: "Message type", Options: []string{"message", "photo", "album", "rich"}},
			{Key: "parse_mode", Label: "Markup", Options: []string{"plain", "HTML", "MarkdownV2"}},
			{Key: "link_preview", Label: "Link preview", Options: []string{"large", "small", "none"}},
			{Key: "silent", Label: "Without sound", Options: []string{"no", "yes"}},
		},
		TokenFields: []FieldInfo{
			{Key: "bot_token", Label: "Bot token", Secret: true, Help: "from @BotFather"},
			{Key: "chat_id", Label: "Channel", Help: "@channelname or the numeric id"},
		},
		OwnerAction: "Create a bot in @BotFather and add it to the channel as an administrator who may post."},
	{ID: DestLinkedInArticle, Label: "LinkedIn article", Group: GroupBlogs, Connector: ConnectorBrowser, Auth: AuthBrowser, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "newsletter", Label: "Newsletter", Help: "the newsletter's name; empty publishes an article"},
		},
		OwnerAction: "Log in to LinkedIn once in the service's browser view."},
	{ID: DestDevTo, Label: "dev.to", Group: GroupBlogs, Connector: ConnectorAPI, Auth: AuthToken, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "tags", Label: "Tags", Help: "up to 4, lowercase, comma-separated"},
			{Key: "series", Label: "Series"},
			{Key: "canonical_url", Label: "Canonical URL"},
			{Key: "description", Label: "Description"},
			{Key: "organization_id", Label: "Organization id"},
			{Key: "published", Label: "Publish at once", Options: []string{"no", "yes"}},
		},
		TokenFields: []FieldInfo{{Key: "api_key", Label: "API key", Secret: true, Help: "dev.to → Settings → Extensions → DEV Community API Keys"}},
		OwnerAction: "Generate a dev.to API key and paste it here."},
	{ID: DestHashnode, Label: "Hashnode", Group: GroupBlogs, Connector: ConnectorAPI, Auth: AuthToken, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "subtitle", Label: "Subtitle"},
			{Key: "tags", Label: "Tags", Help: "comma-separated slugs"},
			{Key: "canonical_url", Label: "Canonical URL"},
		},
		TokenFields: []FieldInfo{
			{Key: "token", Label: "Personal access token", Secret: true},
			{Key: "publication_id", Label: "Publication id"},
		},
		OwnerAction: "Buy Hashnode Pro, generate a personal access token and paste it with the publication id."},
	{ID: DestMedium, Label: "Medium", Group: GroupBlogs, Connector: ConnectorBrowser, Auth: AuthBrowser, Long: true,
		Fields: []FieldInfo{
			{Key: "original_url", Label: "Original URL", Help: "the published article Medium imports"},
			{Key: "tags", Label: "Tags", Help: "up to 5, comma-separated"},
			{Key: "publish", Label: "After the import", Options: []string{"draft", "publish"}},
		},
		OwnerAction: "Log in to Medium once in the service's browser view."},
	{ID: DestHabr, Label: "Habr", Group: GroupBlogs, Connector: ConnectorBrowser, Auth: AuthBrowser, Long: true,
		Fields:      []FieldInfo{{Key: "title", Label: "Title"}},
		OwnerAction: "Log in to Habr once in the service's browser view. Hubs, tags and the Publish button stay with you."},
	{ID: DestAenixBlog, Label: "aenix.io blog", Group: GroupBlogs, Connector: ConnectorGit, Auth: AuthGit, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "slug", Label: "Slug"},
			{Key: "date", Label: "Date", Help: "YYYY-MM-DD"},
			{Key: "author", Label: "Author", Options: []string{"Timur Tukaev", "Andrei Kvapil"}},
			{Key: "description", Label: "Description"},
			{Key: "pr_title", Label: "Pull request title"},
			{Key: "pr_body", Label: "Pull request text"},
		},
		TokenFields: []FieldInfo{{Key: "token", Label: "GitHub token", Secret: true, Help: "a fine-grained token with contents and pull requests: read and write on aenix-io/aenix.io"}},
		OwnerAction: "Give the service a GitHub token with access to aenix-io/aenix.io."},
	{ID: DestCozystackBlog, Label: "cozystack.io blog", Group: GroupBlogs, Connector: ConnectorGit, Auth: AuthGit, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "slug", Label: "Slug"},
			{Key: "date", Label: "Date", Help: "YYYY-MM-DD"},
			{Key: "author", Label: "Author"},
			{Key: "description", Label: "Description"},
			{Key: "pr_title", Label: "Pull request title"},
			{Key: "pr_body", Label: "Pull request text", Help: "## Summary / ## What / ## Why / ## Preview; approved with the post"},
		},
		TokenFields: []FieldInfo{{Key: "token", Label: "GitHub token", Secret: true, Help: "a fine-grained token with contents and pull requests: read and write on your fork of cozystack/website"}},
		OwnerAction: "Give the service a GitHub token with access to your fork of cozystack/website."},
	{ID: DestK8sBlog, Label: "Kubernetes blog", Group: GroupBlogs, Connector: ConnectorGit, Auth: AuthGit, Long: true,
		Fields: []FieldInfo{
			{Key: "kind", Label: "Pull request", Options: []string{"submit", "schedule"}, Help: "submit: the post as a draft; schedule: the date the editors agreed on"},
			{Key: "blog", Label: "Blog", Options: []string{"main", "contributor"}, Help: "main: kubernetes.io/blog; contributor: kubernetes.dev/blog"},
			{Key: "slug", Label: "Slug", Help: "empty: made from the title"},
			{Key: "commit_message", Label: "Commit message", Help: "your own words; the Kubernetes AI policy does not allow a generated one"},
			{Key: "pr_title", Label: "Pull request title", Help: "empty: the generated title"},
			{Key: "pr_body", Label: "Pull request text", Help: "empty: the generated text with the AI disclosure"},
			{Key: "summary", Label: "Summary", Help: "for the pull request and the pitch; empty: the first paragraph"},
			{Key: "pitch_url", Label: "Pitch thread", Help: "the Slack thread of the pitch"},
			{Key: "draft_url", Label: "Shared draft", Help: "Google Doc or HackMD for the pitch"},
			{Key: "canonical_url", Label: "Canonical URL", Help: "only for an allowed mirror"},
			{Key: "date", Label: "Date", Help: "schedule: YYYY-MM-DD HH:MM, Pacific time"},
			{Key: "original_date", Label: "Original date", Help: "schedule of a mirror: when the original came out"},
		},
		TokenFields: []FieldInfo{{Key: "token", Label: "GitHub token", Secret: true, Help: "a token with contents and pull requests: read and write on your fork of kubernetes/website"}},
		OwnerAction: "Give the service a GitHub token with access to your fork of kubernetes/website."},
	{ID: DestYouTube, Label: "YouTube", Group: GroupVideo, Connector: ConnectorAPI, Auth: AuthOAuth,
		OwnerAction: "Create a Google Cloud project and OAuth client, set the consent screen to In production, then connect the channel as its owner or manager."},
	{ID: DestReddit, Label: "Reddit", Group: GroupByHand, Connector: ConnectorHandoff, Auth: AuthNone,
		Fields: []FieldInfo{
			{Key: "subreddit", Label: "Subreddit"},
			{Key: "title", Label: "Title"},
			{Key: "url", Label: "Link", Help: "empty: a text post"},
		},
		OwnerAction: "None: you submit by hand from the prepared link."},
	{ID: DestHN, Label: "Hacker News", Group: GroupByHand, Connector: ConnectorHandoff, Auth: AuthNone,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "url", Label: "Link to the original"},
		},
		OwnerAction: "None: you submit by hand from the prepared link."},
	{ID: DestOpenNet, Label: "OpenNet", Group: GroupByHand, Connector: ConnectorBrowser, Auth: AuthBrowser, Long: true,
		Fields: []FieldInfo{
			{Key: "title", Label: "Title"},
			{Key: "url", Label: "Source link"},
		},
		OwnerAction: "None: the browser fills the news form and you send it."},
}

// Info is a destination's description; ok is false for an unknown one.
func Info(d Destination) (DestInfo, bool) {
	for _, x := range Destinations {
		if x.ID == d {
			return x, true
		}
	}
	return DestInfo{}, false
}

// Valid reports a known destination.
func (d Destination) Valid() bool { _, ok := Info(d); return ok }
