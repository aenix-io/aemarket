package mcptools

import (
	"github.com/aenix-io/aemarket/internal/service"
	pub "github.com/aenix-io/aemarket/pkg/content"
)

// The Content section: articles, pictures, variants, videos and channels.
var restContentTools = []restTool{
	{
		Name: "content_article_save", Hints: writes,
		Doc: "Create an article or change its fields (its texts are saved with content_put).",
		Args: struct {
			ArticleID string `json:"article_id,omitempty"`
			service.ArticleInput
			Canonical string            `json:"canonical,omitempty" jsonschema:"update: the canonical address"`
			Local     map[string]string `json:"local,omitempty" jsonschema:"update: the file each language version is synced with"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /content/articles", Body: "*", Doc: "an article with a title and, when given, its first text in lang"},
			{Name: "update", Route: "PATCH /content/articles/{article_id}", Body: "*", Doc: "title, slug, project, stage, note, for (the people and companies it is written for)"},
		},
	},
	{
		Name: "content_history", Hints: reads,
		Doc: "The saved versions of an article's text.",
		By:  "what",
		Args: struct {
			ArticleID string `json:"article_id"`
			Lang      string `json:"lang"`
			Commit    string `json:"commit,omitempty"`
			Limit     int    `json:"limit,omitempty"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /content/articles/{article_id}/texts/{lang}/history", Query: []string{"limit"}, Doc: "who saved it and when, newest first"},
			{Name: "version", Route: "GET /content/articles/{article_id}/texts/{lang}/history/{commit}", Doc: "the text as it was"},
		},
	},
	{
		Name: "content_publication_set", Hints: writes,
		Doc: "Record where an article is out: the destination and its URL; an empty URL removes the record. Nothing is published by this.",
		Args: struct {
			ArticleID string `json:"article_id"`
			service.PublicationInput
		}{},
		Ops: []op{{Route: "POST /content/articles/{article_id}/publications", Need: []string{"destination"}, Body: "*"}},
	},
	{
		Name: "content_task", Hints: reads,
		Doc: "One task of the Claude queue with its text.",
		Args: struct {
			TaskID string `json:"task_id"`
		}{},
		Ops: []op{{Route: "GET /content/tasks/{task_id}"}},
	},
	{
		Name: "content_task_manage", Hints: writes,
		Doc: "The Claude task queue (content_take and content_done work a task).",
		Args: struct {
			ArticleID string `json:"article_id,omitempty"`
			TaskID    string `json:"task_id,omitempty"`
			pub.TaskInput
			Note string `json:"note,omitempty"`
		}{},
		Ops: []op{
			{Name: "create", Route: "POST /content/articles/{article_id}/tasks", Need: []string{"kind"}, Body: "*", Doc: "queue a task on an article: kind comments, translate, draft, opennet, announce, variants, video_meta or sync_local"},
			{Name: "release", Route: "POST /content/tasks/{task_id}/release", Body: "*", Doc: "put a taken task back"},
			{Name: "cancel", Route: "POST /content/tasks/{task_id}/cancel", Body: "*", Doc: "cancel a task, with a note"},
		},
	},
	{
		Name: "content_image", Hints: reads,
		Doc: "Read a picture of an article (content_get lists them by name).",
		Args: struct {
			ArticleID string `json:"article_id"`
			Name      string `json:"name"`
		}{},
		Ops: []op{{Route: "GET /content/articles/{article_id}/image", Need: []string{"name"}, Query: []string{"name"}, File: true}},
	},
	{
		Name: "content_image_save", Hints: writes,
		Doc: "The pictures of an article.",
		Args: struct {
			ArticleID     string `json:"article_id"`
			Name          string `json:"name"`
			Alt           string `json:"alt,omitempty"`
			ContentBase64 string `json:"content_base64,omitempty" jsonschema:"upload: the picture, at most about 10 MB"`
			Text          string `json:"text,omitempty" jsonschema:"upload: an SVG's text, instead of content_base64"`
		}{},
		Ops: []op{
			{Name: "upload", Route: "POST /content/articles/{article_id}/images", Need: []string{"name"}, Build: multipartFile("alt"), Doc: "add a picture"},
			{Name: "alt", Route: "PATCH /content/articles/{article_id}/image", Need: []string{"name"}, Query: []string{"name"}, Body: "*", Doc: "set a picture's alt text"},
		},
	},
	{
		Name: "content_variant_info", Hints: reads,
		Doc: "Around the publication variants.",
		By:  "what",
		Args: struct {
			VariantID string `json:"variant_id,omitempty"`
			From      string `json:"from,omitempty" jsonschema:"calendar: a day"`
			To        string `json:"to,omitempty" jsonschema:"calendar: a day"`
		}{},
		Ops: []op{
			{Name: "calendar", Route: "GET /content/calendar", Query: []string{"from", "to"}, Doc: "what is scheduled and published, by day"},
			{Name: "k8s_preview", Route: "GET /content/variants/{variant_id}/k8s_preview", Doc: "a Kubernetes blog submission: the files, the checks, the commit message and the pull request's text"},
		},
	},
	{
		Name: "content_variants_create", Hints: writes,
		Doc: "Drafts of posts for several destinations at once.",
		Args: struct {
			service.BatchInput
			VariantIDs []string `json:"variant_ids,omitempty"`
		}{},
		Ops: []op{
			{Name: "drafts", Route: "POST /content/variants/batch", Need: []string{"targets"}, Body: "*", Doc: "one draft per target"},
			{Name: "write_task", Route: "POST /content/variants/write", Need: []string{"variant_ids"}, Body: "*", Doc: "queue a Claude task that writes the posts of these variants"},
		},
	},
	{
		Name: "content_variant_move", Hints: writes,
		Doc: "Move a variant through its workflow without publishing it.",
		Args: struct {
			VariantID string `json:"variant_id"`
			URL       string `json:"url,omitempty"`
		}{},
		Ops: []op{
			{Name: "submit", Route: "POST /content/variants/{variant_id}/submit", Doc: "ask for approval"},
			{Name: "unapprove", Route: "POST /content/variants/{variant_id}/unapprove", Doc: "take the approval back, so it is not published"},
			{Name: "published", Route: "POST /content/variants/{variant_id}/published", Need: []string{"url"}, Body: "*", Doc: "record that the user posted it by hand, at url"},
			{Name: "reset", Route: "POST /content/variants/{variant_id}/reset", Doc: "write the post again from its original text"},
		},
	},
	{
		Name: "content_variant_publish", Hints: sends,
		Doc: "Publish a variant outside. Show the user the exact post, the account and the time first.",
		Args: struct {
			VariantID   string `json:"variant_id"`
			Hash        string `json:"hash,omitempty" jsonschema:"approve: the hash of the text the user read (content_variants); a text changed since is refused"`
			ScheduledAt string `json:"scheduled_at,omitempty" jsonschema:"RFC 3339; empty publishes as soon as it is approved"`
		}{},
		Ops: []op{
			{Name: "approve", Route: "POST /content/variants/{variant_id}/approve", Need: []string{"hash"}, Body: "*", Admin: true, Confirm: true, Doc: "approve the exact text: it is published at once, or at its scheduled time"},
			{Name: "schedule", Route: "POST /content/variants/{variant_id}/schedule", Body: "*", Confirm: true, Doc: "move the post in time; an approval stays, so an empty scheduled_at publishes an approved post now"},
			{Name: "retry", Route: "POST /content/variants/{variant_id}/retry", Confirm: true, Doc: "try a failed post again"},
			{Name: "prepare", Route: "POST /content/variants/{variant_id}/prepare", Confirm: true, Doc: "push the branch of a post for a Git site, without opening its pull request"},
		},
	},
	{
		Name: "content_videos", Hints: reads,
		Doc: "The videos with their YouTube metadata and state.",
		By:  "what",
		Args: struct {
			VideoID string `json:"video_id,omitempty"`
		}{},
		Ops: []op{
			{Name: "list", Route: "GET /content/videos", Doc: "every video"},
			{Name: "video", Route: "GET /content/videos/{video_id}", Doc: "one video"},
		},
	},
	{
		Name: "content_video_publish", Hints: writes,
		Doc: "Make or update a video's YouTube post with its account and time. The post then waits for approval like any other (content_variant_publish).",
		Args: struct {
			VideoID     string `json:"video_id"`
			AccountID   string `json:"account_id"`
			ScheduledAt string `json:"scheduled_at,omitempty"`
		}{},
		Ops: []op{{Route: "POST /content/videos/{video_id}/publish", Body: "*"}},
	},
	{
		Name: "content_upload", Hints: writes,
		Doc: "Upload a picture or a video for posts in pieces: start, then chunk by chunk, then finish, which returns the sha a variant's media or a video refers to. Large videos are easier over REST with the same token.",
		Args: struct {
			UploadID      string `json:"upload_id,omitempty"`
			Name          string `json:"name,omitempty"`
			Type          string `json:"type,omitempty" jsonschema:"the media type, such as video/mp4"`
			Size          int64  `json:"size,omitempty" jsonschema:"the whole file's size in bytes"`
			Offset        int64  `json:"offset,omitempty" jsonschema:"chunk: where this piece starts"`
			ContentBase64 string `json:"content_base64,omitempty" jsonschema:"chunk: the piece, at most about 10 MB"`
		}{},
		Ops: []op{
			{Name: "start", Route: "POST /content/uploads", Need: []string{"name", "size"}, Body: "*", Doc: "open an upload"},
			{Name: "status", Route: "GET /content/uploads/{upload_id}", Doc: "how much has arrived"},
			{Name: "chunk", Route: "PUT /content/uploads/{upload_id}", Need: []string{"size", "content_base64"}, Build: chunk, Doc: "send one piece"},
			{Name: "finish", Route: "POST /content/uploads/{upload_id}/finish", Doc: "close it"},
		},
	},
	{
		Name: "content_media", Hints: reads,
		Doc: "Read an uploaded picture or file by its sha; at most 10 MB.",
		Args: struct {
			SHA  string `json:"sha"`
			Type string `json:"type,omitempty" jsonschema:"its media type, such as image/png"`
		}{},
		Ops: []op{{Route: "GET /content/media/{sha}", Query: []string{"type"}, File: true}},
	},
	{
		Name: "content_channels", Hints: reads,
		Doc: "Where posts can be published.",
		By:  "what",
		Args: struct {
			VariantID string `json:"variant_id,omitempty" jsonschema:"browser_jobs: of this variant"`
			AccountID string `json:"account_id,omitempty" jsonschema:"browser_jobs: of this account"`
		}{},
		Ops: []op{
			{Name: "destinations", Route: "GET /content/destinations", Doc: "every destination with its rules and fields, and which this server can connect"},
			{Name: "accounts", Route: "GET /content/accounts", Doc: "the connected accounts with their state (never their credentials)"},
			{Name: "browser_jobs", Route: "GET /content/browser/jobs", Query: []string{"variant_id", "account_id"}, Doc: "the jobs of the browser that posts where there is no API"},
			{Name: "browser_view", Route: "GET /content/browser/view", Admin: true, Doc: "the page where the user sees and drives that browser"},
		},
	},
	{
		Name: "content_account_connect", Hints: writesOut,
		Doc: "Connect an account posts go out from.",
		Args: struct {
			Destination string            `json:"destination,omitempty"`
			AccountID   string            `json:"account_id,omitempty" jsonschema:"sign_in: renew this account"`
			Instance    string            `json:"instance,omitempty" jsonschema:"sign_in: the Mastodon server"`
			Name        string            `json:"name,omitempty" jsonschema:"browser: the account's name"`
			Values      map[string]string `json:"values,omitempty" jsonschema:"token: the destination's token_fields"`
		}{},
		Ops: []op{
			{Name: "sign_in", Route: "POST /content/accounts/connect/{destination}", Body: "*", Admin: true, Doc: "returns the address of the destination's sign-in page, which the user opens in a browser where they are signed in to aemarket"},
			{Name: "token", Route: "POST /content/accounts/token/{destination}", Need: []string{"values"}, Body: "*", Admin: true, Doc: "connect with a token or an app password; it passes through this conversation, so offer the user the Channels screen instead"},
			{Name: "browser", Route: "POST /content/accounts/browser/{destination}", Body: "*", Admin: true, Doc: "file an account the browser posts from"},
			{Name: "browser_login", Route: "POST /content/accounts/{account_id}/login", Admin: true, Doc: "open the destination's login page in that browser for the user"},
			{Name: "refresh", Route: "POST /content/accounts/{account_id}/refresh", Admin: true, Doc: "renew the account's access now"},
		},
	},
	{
		Name: "content_account_update", Hints: writes,
		Doc: "Change an account's name, posting slots (weekday, time) or premium mark.",
		Args: struct {
			AccountID string `json:"account_id"`
			service.AccountInput
		}{},
		Ops: []op{{Route: "PATCH /content/accounts/{account_id}", Body: "*", Admin: true}},
	},
	{
		Name: "content_delete", Hints: destroys,
		Doc: "Delete one thing of the Content section, for good.",
		By:  "kind",
		Args: struct {
			ID        string `json:"id" jsonschema:"what to delete; for a text its language"`
			ArticleID string `json:"article_id,omitempty" jsonschema:"kinds text and comment: the article"`
			Base      string `json:"base,omitempty" jsonschema:"kind text: the hash of the version read (content_get)"`
		}{},
		Ops: []op{
			{Name: "article", Route: "DELETE /content/articles/{id}", Confirm: true, Doc: "an article with its texts"},
			{Name: "text", Route: "DELETE /content/articles/{article_id}/texts/{id}", Confirm: true, Query: []string{"base"}, Doc: "one language version"},
			{Name: "comment", Route: "DELETE /content/articles/{article_id}/comments/{id}", Confirm: true, Doc: "a comment"},
			{Name: "variant", Route: "DELETE /content/variants/{id}", Confirm: true, Doc: "a post that is not published"},
			{Name: "video", Route: "DELETE /content/videos/{id}", Confirm: true, Doc: "a video"},
			{Name: "account", Route: "DELETE /content/accounts/{id}", Confirm: true, Admin: true, Doc: "a connected account and its credentials"},
		},
	},
}
