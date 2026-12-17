package content

// JobStatus is where a browser job is.
type JobStatus string

// The browser job statuses.
const (
	JobQueued JobStatus = "queued"
	JobTaken  JobStatus = "taken"
	// JobHandedOff: the script stopped where the owner finishes in the
	// browser view (Habr's settings, OpenNet's send button).
	JobHandedOff JobStatus = "handed_off"
	JobDone      JobStatus = "done"
	JobFailed    JobStatus = "failed"
)

// The browser scripts.
const (
	ScriptHabr            = "habr"
	ScriptMediumImport    = "medium_import"
	ScriptLinkedInArticle = "linkedin_article"
	ScriptOpenNet         = "opennet"
	// ScriptLogin opens the destination's login page in the account's
	// profile, for the owner to log in through the browser view.
	ScriptLogin = "login"
)

// BrowserJob is one task for the browser worker
// (content/browser/<yyyy>/<mm>/<id>.yaml): the script, the account whose
// persistent profile it runs in, and everything the script needs, so the
// worker never reads the data repository.
type BrowserJob struct {
	ID          string      `yaml:"-" json:"id"`
	VariantID   string      `yaml:"variant_id,omitempty" json:"variant_id,omitempty"`
	AccountID   string      `yaml:"account_id" json:"account_id"`
	Destination Destination `yaml:"destination" json:"destination"`
	Script      string      `yaml:"script" json:"script"`
	// Input is the script's input: title, body (Markdown or HTML), tags,
	// the original URL, and the images by file name.
	Input  BrowserInput `yaml:"input" json:"input"`
	Status JobStatus    `yaml:"status" json:"status"`
	// TakenBy is the worker's name; TakenAt when; the job goes back to the
	// queue when a worker holds it longer than the lease.
	TakenBy string `yaml:"taken_by,omitempty" json:"taken_by,omitempty"`
	TakenAt string `yaml:"taken_at,omitempty" json:"taken_at,omitempty"`
	// Steps are the screenshots, one per step.
	Steps []Screenshot `yaml:"steps,omitempty" json:"steps,omitempty"`
	// URL is where the result is: the published post, the draft, or the
	// page where the owner finishes.
	URL       string         `yaml:"url,omitempty" json:"url,omitempty"`
	Error     string         `yaml:"error,omitempty" json:"error,omitempty"`
	Attempts  int            `yaml:"attempts,omitempty" json:"attempts,omitempty"`
	CreatedAt string         `yaml:"created_at" json:"created_at"`
	DoneAt    string         `yaml:"done_at,omitempty" json:"done_at,omitempty"`
	Extra     map[string]any `yaml:",inline" json:"-"`
}

// BrowserInput is what a browser script fills in.
type BrowserInput struct {
	Title string `yaml:"title,omitempty" json:"title,omitempty"`
	// Body is the text in the destination's markup: Markdown for Habr's
	// Markdown mode, HTML for LinkedIn's editor, plain text for OpenNet.
	Body        string   `yaml:"body,omitempty" json:"body,omitempty"`
	BodyHTML    string   `yaml:"body_html,omitempty" json:"body_html,omitempty"`
	Tags        []string `yaml:"tags,omitempty" json:"tags,omitempty"`
	OriginalURL string   `yaml:"original_url,omitempty" json:"original_url,omitempty"`
	Newsletter  string   `yaml:"newsletter,omitempty" json:"newsletter,omitempty"`
	Publish     bool     `yaml:"publish,omitempty" json:"publish,omitempty"`
	// Images are the files the script uploads in the editor, by the name
	// the body refers to them with.
	Images []Media `yaml:"images,omitempty" json:"images,omitempty"`
	Cover  *Media  `yaml:"cover,omitempty" json:"cover,omitempty"`
	// LoginURL is the page the login script opens.
	LoginURL string `yaml:"login_url,omitempty" json:"login_url,omitempty"`
}
