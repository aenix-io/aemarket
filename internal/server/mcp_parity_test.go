package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aemarket/internal/api"
	"github.com/aenix-io/aemarket/internal/mcptools"
	"github.com/aenix-io/aemarket/internal/salestest"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"
	"github.com/aenix-io/aemarket/pkg/platform/access"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

// handWritten are the routes the tools written by hand stand for: they call
// the same service methods. The tools made of REST operations declare their
// routes themselves (mcptools.RESTOps).
var handWritten = map[string][]string{
	"sales_progress":               {"GET /api/progress"},
	"sales_pipeline":               {"GET /api/pipeline"},
	"sales_update_company":         {"PATCH /api/companies/{}"},
	"crm_create_deal_from_company": {"POST /api/companies/{}/deal"},
	"sales_update_person":          {"PATCH /api/people/{}", "POST /api/people/{}/move"},
	"sales_exclude_person":         {"POST /api/people/{}/exclude"},
	"sales_restore_person":         {"POST /api/people/{}/restore"},
	"sales_set_post":               {"PUT /api/people/{}/post"},
	"sales_clear_post":             {"DELETE /api/people/{}/post"},
	"sales_snooze_person":          {"POST /api/people/{}/snooze"},
	"sales_unsnooze_person":        {"POST /api/people/{}/unsnooze"},
	"sales_prepare":                {"POST /api/prepare"},
	"sales_unprepare":              {"DELETE /api/prepare"},
	"sales_log_touch":              {"POST /api/touches"},
	"sales_add_signals":            {"POST /api/signals"},
	"sales_list_events":            {"GET /api/events"},
	"sales_add_event":              {"POST /api/events"},
	"sales_update_event":           {"PATCH /api/events/{}"},
	"sales_match_event_attendees":  {"POST /api/events/{}/attendees"},
	"sales_add_integrator_links":   {"POST /api/integrator-links"},
	"sales_content":                {"GET /api/content"},
	"sales_add_content":            {"POST /api/content"},
	"sales_feedback_list":          {"GET /api/feedback"},
	"sales_feedback_reply":         {"POST /api/feedback/{}/replies"},
	"sales_connectors":             {"GET /api/connectors"},
	"sales_enrich_company":         {"POST /api/enrich/companies/{}"},
	"sales_find_people":            {"POST /api/enrich/find"},
	"sales_enrich_people":          {"POST /api/enrich/people"},
	"sales_sequence_plan":          {"GET /api/sequences/plan"},
	"sales_sequence_pause":         {"POST /api/sequences/{}/pause"},
	"sales_sequence_resume":        {"POST /api/sequences/{}/resume"},
	"sales_sequence_switch":        {"POST /api/sequences/{}/switch"},
	"sales_drafts":                 {"GET /api/drafts"},
	"crm_deals":                    {"GET /api/crm/deals"},
	"crm_deal":                     {"GET /api/crm/deals/{}"},
	"crm_create_deal":              {"POST /api/crm/deals"},
	"crm_update_deal":              {"PATCH /api/crm/deals/{}"},
	"crm_move_deal": {"POST /api/crm/deals/{}/move", "POST /api/crm/deals/{}/win", "POST /api/crm/deals/{}/lose",
		"POST /api/crm/deals/{}/reopen", "POST /api/crm/deals/{}/convert"},
	"crm_timeline":          {"GET /api/crm/timeline"},
	"crm_add_activity":      {"POST /api/crm/activities"},
	"crm_complete_activity": {"POST /api/crm/activities/{}/complete"},
	"crm_add_note":          {"POST /api/crm/notes"},
	"crm_forms":             {"GET /api/crm/forms", "GET /api/crm/forms/{}"},
	"crm_submissions":       {"GET /api/crm/submissions", "GET /api/crm/submissions/{}", "POST /api/crm/submissions/{}/status"},
	"crm_review":            {"POST /api/crm/submissions/{}/review"},
	"crm_cfp": {"POST /api/crm/submissions/{}/conflict", "DELETE /api/crm/submissions/{}/conflict", "POST /api/crm/submissions/{}/decision",
		"POST /api/crm/forms/{}/review", "GET /api/crm/forms/{}/decisions", "POST /api/crm/forms/{}/decisions/send", "POST /api/crm/forms/{}/waitlist/promote"},
	"crm_dashboard":           {"GET /api/crm/dashboard"},
	"crm_campaigns":           {"GET /api/crm/campaigns", "GET /api/crm/campaigns/{}"},
	"crm_campaign_set_blocks": {"PUT /api/crm/campaigns/{}/blocks"},
	"crm_campaign_preview":    {"GET /api/crm/campaigns/{}/preview"},
	"crm_campaign_lint":       {"GET /api/crm/campaigns/{}/lint"},
	"crm_deliverability":      {"GET /api/crm/deliverability"},
	"crm_duplicates":          {"GET /api/crm/duplicates"},
	"crm_propose_merge":       {"GET /api/crm/merge/preview"},
	"crm_mail_draft":          {"POST /api/crm/mail/draft"},
	"crm_mail_send":           {"POST /api/crm/mail/send"},
	"content_articles":        {"GET /api/content/articles"},
	"content_get":             {"GET /api/content/articles/{}"},
	"content_put":             {"PUT /api/content/articles/{}/texts/{}"},
	"content_comment":         {"POST /api/content/articles/{}/comments"},
	"content_resolve":         {"POST /api/content/articles/{}/resolve"},
	"content_tasks":           {"GET /api/content/tasks"},
	"content_take":            {"POST /api/content/tasks/{}/take"},
	"content_done":            {"POST /api/content/tasks/{}/done"},
	"content_variants":        {"GET /api/content/variants", "GET /api/content/variants/{}"},
	"content_variant_put":     {"POST /api/content/variants", "PATCH /api/content/variants/{}"},
	"content_checks":          {"POST /api/content/checks"},
	"content_video_put":       {"POST /api/content/videos", "PATCH /api/content/videos/{}"},

	"crm_portal_revoke":               {"POST /api/portal/members/{}/close"},
	"assistant_propose_portal_invite": {"POST /api/portal/companies/{}/invitations"},
	"assistant_propose_portal_extend": {"POST /api/portal/members/{}/extend"},

	"assistant_my_space":                 {"GET /api/assistant/space"},
	"assistant_alerts":                   {"GET /api/assistant/alerts"},
	"assistant_proposals":                {"GET /api/assistant/proposals"},
	"assistant_propose_dashboard":        {"PUT /api/assistant/dashboards/{}"},
	"assistant_propose_delete_dashboard": {"DELETE /api/assistant/dashboards/{}"},
	"assistant_propose_prefs":            {"PUT /api/assistant/prefs"},
	"assistant_propose_delete_rule":      {"DELETE /api/assistant/rules/{}"},
}

// noTool are the routes without an MCP tool, each with the reason.
var noTool = map[string]string{
	"/":     "the UI's static files",
	"/api/": "the 404 of an unknown API address",
	"/mcp":  "MCP itself",

	"GET /auth/login":                               "browser sign-in",
	"GET /auth/login/{}":                            "browser sign-in",
	"GET /auth/callback/{}":                         "the sign-in provider's OAuth callback",
	"POST /auth/logout":                             "ends a browser session",
	"GET /.well-known/":                             "discovery documents of the MCP sign-in",
	"GET /.well-known/oauth-authorization-server":   "discovery documents of the MCP sign-in",
	"GET /.well-known/oauth-protected-resource":     "discovery documents of the MCP sign-in",
	"GET /.well-known/oauth-protected-resource/mcp": "discovery documents of the MCP sign-in",
	"POST /oauth/register":                          "the MCP client's own sign-in",
	"GET /oauth/authorize":                          "the MCP client's own sign-in",
	"POST /oauth/token":                             "the MCP client's own sign-in; it answers with a token",
	"POST /oauth/consent":                           "the browser consent page of the MCP sign-in",
	"GET /api/mailboxes/callback":                   "Google's OAuth callback; crm_mailbox_connect starts the sign-in",
	"GET /api/content/oauth/{}/callback":            "a destination's OAuth callback; content_account_connect starts the sign-in",

	"GET /healthz":                              "the probe of the load balancer; crm_ops_status is the status",
	"GET /readyz":                               "the probe of the load balancer",
	"POST /hooks/backup":                        "the backup job reports here with its own token",
	"POST /hooks/pipedrive":                     "Pipedrive's webhook with its own password",
	"POST /hooks/ses":                           "the mail relay's notifications, signed by Amazon SNS",
	"POST /hooks/content-browser/claim":         "the browser worker's queue with its own token",
	"POST /hooks/content-browser/{}/screenshot": "the browser worker's queue with its own token",
	"POST /hooks/content-browser/{}/finish":     "the browser worker's queue with its own token",
	"GET /hooks/content-browser/media/{}":       "the browser worker's queue with its own token",
	"/content/browser-view/":                    "the noVNC page of the posting browser; content_channels gives its address",
	"GET /content-media/{}/{}":                  "signed public links the destinations fetch pictures by",
	"GET /fonts/{}":                             "static files",

	"GET /f/{}":          "the public page and script of a form, for visitors without a sign-in",
	"POST /f/{}":         "a visitor sends a form; the spam guard needs their browser",
	"OPTIONS /f/{}":      "the CORS preflight of the public forms",
	"GET /f/{}/edit/{}":  "a speaker's private link to their own submission",
	"POST /f/{}/edit/{}": "a speaker's private link to their own submission",
	"GET /u":             "a recipient's unsubscribe link",
	"GET /u/{}":          "a recipient's unsubscribe link",
	"POST /u":            "a recipient's unsubscribe link",
	"POST /u/{}":         "a recipient's unsubscribe link",
	"GET /c":             "the redirect of tracked links",
	"GET /confirm":       "a person's own double opt-in: consent only they can give",
	"POST /confirm":      "a person's own double opt-in: consent only they can give",

	"PATCH /api/portal/spaces/{}":              "whom guests see as their contact and in what language they get letters is a person's decision in the browser",
	"POST /api/portal/spaces/{}/close":         "crm_portal_revoke closes the accesses one by one; closing a whole space is a person's decision in the browser",
	"POST /api/portal/links/{}/confirm":        "an administrator's decision after one side came back from a backup: it may open accesses again",
	"POST /api/crm/exports":                    "the browser notes here that it is about to build a CSV of rows it already has; the server makes no export, and an entry written without one would falsify the audit log",
	"GET /api/dev/outbox":                      "exists only in a local demo with --dev-fake-connectors",
	"POST /api/dev/reply":                      "exists only in a local demo with --dev-fake-connectors",
	"POST /api/assistant/proposals/{}/apply":   "the user's own decision about what their Claude proposed; applying it over MCP would skip the review the proposal exists for",
	"POST /api/assistant/proposals/{}/discard": "the user's own decision, whose reason Claude reads; Claude takes a proposal back with assistant_withdraw_proposal",
	"GET /api/content/articles/{}/images/{}":   "the same handler as GET …/image?name=, which content_image uses because it takes names a path cannot hold",
	"PATCH /api/content/articles/{}/images/{}": "the same handler as PATCH …/image?name=, which content_image_save uses",
}

var pathArg = regexp.MustCompile(`\{[^}]*\}`)

// TestMCPParity: every route the server registers has an MCP tool or a
// written reason not to have one, and nothing listed is out of date. A new
// route fails here until one of the two is added.
func TestMCPParity(t *testing.T) {
	w := newMCPWorld(t)
	routes := map[string]bool{}
	for _, p := range w.s.patterns {
		actions, ok := api.ActionRoutes[p]
		if !ok {
			routes[pathArg.ReplaceAllString(p, "{}")] = true
			continue
		}
		for _, a := range actions {
			routes[pathArg.ReplaceAllString(strings.Replace(p, "{action}", a, 1), "{}")] = true
		}
	}
	for p := range api.ActionRoutes {
		if !slices.Contains(w.s.patterns, p) {
			t.Errorf("api.ActionRoutes names a route that is not registered: %s", p)
		}
	}
	tools := w.tools("root")
	covered := map[string]string{}
	cover := func(tool, route string) {
		if tools[tool] == nil {
			t.Errorf("no such tool: %s", tool)
		}
		if !routes[route] {
			t.Errorf("%s names a route that is not registered: %s", tool, route)
		}
		covered[route] = tool
	}
	for tool, rs := range handWritten {
		for _, r := range rs {
			cover(tool, r)
		}
	}
	for _, o := range mcptools.RESTOps() {
		cover(o.Tool, pathArg.ReplaceAllString(o.Route, "{}"))
	}
	for r, reason := range noTool {
		if !routes[r] || reason == "" {
			t.Errorf("the exemption of %s is out of date or has no reason", r)
		}
		if covered[r] != "" {
			t.Errorf("%s is exempt and covered by %s", r, covered[r])
		}
	}
	apiRoutes, apiCovered := 0, 0
	for r := range routes {
		if strings.Contains(r, " "+api.Prefix+"/") {
			apiRoutes++
			if covered[r] != "" {
				apiCovered++
			}
		}
		if covered[r] == "" && noTool[r] == "" {
			t.Errorf("no MCP tool for %s: add one (internal/mcptools/rest_*.go) or a reason to noTool", r)
		}
	}
	t.Logf("%d routes, %d covered, %d exempt; under /api: %d, %d covered", len(routes), len(covered), len(noTool), apiRoutes, apiCovered)
}

// TestMCPHints: every tool of the product says whether it reads, destroys
// or reaches outside, and one that needs confirmation is not marked safe.
func TestMCPHints(t *testing.T) {
	w := newMCPWorld(t)
	confirm := map[string]bool{"crm_mail_send": true}
	for _, o := range mcptools.RESTOps() {
		confirm[o.Tool] = confirm[o.Tool] || o.Confirm
		read := strings.HasPrefix(o.Route, "GET ")
		h := w.tools("root")[o.Tool].Annotations
		// An export writes the audit log, so it is a GET that is no read.
		if !read && h.ReadOnly && !strings.HasSuffix(o.Route, "/preview") && !strings.HasSuffix(o.Route, "/audience") && !strings.HasSuffix(o.Route, "/check") {
			t.Errorf("%s calls %s and says it only reads", o.Tool, o.Route)
		}
		if strings.HasPrefix(o.Route, "DELETE ") && (h.Destructive == nil || !*h.Destructive) {
			t.Errorf("%s calls %s and does not say it destroys", o.Tool, o.Route)
		}
	}
	// A delete asks for confirmation unless the Trash keeps the record.
	kept := []string{"/api/crm/deals/{id}", "/api/crm/activities/{id}", "/api/crm/notes/{id}", "/api/files/{id}", "/api/companies/{id}", "/api/people/{id}", "/api/signals/{id}"}
	for _, o := range mcptools.RESTOps() {
		if path, ok := strings.CutPrefix(o.Route, "DELETE "); ok && o.Confirm == slices.Contains(kept, path) {
			t.Errorf("%s %s: confirmation is %v", o.Tool, o.Route, o.Confirm)
		}
	}
	for name, tool := range w.tools("root") {
		h := tool.Annotations
		if strings.HasPrefix(name, "assistant_") && h == nil {
			continue // the platform's propose tools
		}
		if h == nil || !strings.HasPrefix(name, "assistant_") && (h.Destructive == nil || h.OpenWorld == nil) {
			t.Errorf("%s has no hints", name)
			continue
		}
		if confirm[name] && name != "sales_template_save" && (h.ReadOnly || !*h.Destructive) {
			t.Errorf("%s asks for confirmation and is marked harmless", name)
		}
	}
}

// Secrets planted in the data that no tool may show.
const (
	mailboxToken = "PLANTED-mailbox-token"
	accountRef   = "PLANTED-account-secret-ref"
)

// mcpWorld is a server over the fixture with an admin, an editor, a viewer
// and a reviewer, each with a bearer token.
type mcpWorld struct {
	t      *testing.T
	s      *Server
	f      *salestest.Fixture
	tokens map[string]string
	listed map[string]map[string]*mcpTool
	// sealed is the mailbox's token as the data keeps it, encrypted.
	sealed string
	// sessions are the callers of the sweeps (sweep).
	sessions map[string]*mcp.ClientSession
	// ahead moves the server's clock.
	ahead time.Duration
}

type mcpTool struct {
	Name        string `json:"name"`
	Annotations *struct {
		ReadOnly    bool  `json:"readOnlyHint"`
		Destructive *bool `json:"destructiveHint"`
		OpenWorld   *bool `json:"openWorldHint"`
	} `json:"annotations"`
	Input struct {
		Properties map[string]schemaNode `json:"properties"`
	} `json:"inputSchema"`
}

type schemaNode struct {
	Type       any                   `json:"type"`
	Types      []string              `json:"types"`
	Enum       []any                 `json:"enum"`
	Items      *schemaNode           `json:"items"`
	Properties map[string]schemaNode `json:"properties"`
	Additional json.RawMessage       `json:"additionalProperties"`
}

func newMCPWorld(t *testing.T) *mcpWorld {
	t.Helper()
	f := salestest.New(t)
	f.V3(t)
	p := access.Policy{Users: map[string]access.User{"editor": {GitHub: "editor"}, "viewer": {GitHub: "viewer"}, "rev": {GitHub: "rev"}},
		Bindings: []access.Binding{{Role: "editor", Users: []string{"editor"}}, {Role: "viewer", Users: []string{"viewer"}}, {Role: "reviewer", Users: []string{"rev"}}}}
	if err := f.Store.SetPolicy("root", p); err != nil {
		t.Fatal(err)
	}
	sealed, err := f.Svc.V3.Box.Seal(mailboxToken)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Store.Apply("root", "secrets", store.Change{
		Mailboxes: []model.Mailbox{{ID: "mb1", Email: "root@aenix.io", Owner: "root", Token: sealed}},
		Publish:   store.PublishChange{Accounts: &[]content.Account{{ID: "acc1", Destination: content.DestTelegram, Name: "Channel", SecretRef: accountRef}}},
	}); err != nil {
		t.Fatal(err)
	}
	// The form the sampled calls name, so a change of it reaches the role
	// check of the write.
	salestest.Must[service.FormView](t)(f.Svc.CreateForm("root", model.Form{Slug: "x", Title: "X", Fields: []model.FormField{
		{Key: "email", Label: "Email", Type: model.FieldEmail, MapsTo: "person.email"}}, Target: model.FormTarget{Kind: model.TargetNone}}))
	w := &mcpWorld{t: t, f: f, tokens: map[string]string{}, listed: map[string]map[string]*mcpTool{}, sealed: sealed}
	w.s = New(Config{PublicURL: "https://market.test", SessionKey: "PLANTED-session-key", Admins: []string{"github:root"}, Portal: portalModule(t, f),
		Now: func() time.Time { return time.Now().Add(w.ahead) }}, f.Svc)
	for _, login := range []string{"root", "editor", "viewer", "rev"} {
		w.tokens[login] = w.s.putSession(persistedSession{Principal: "github:" + login, Bearer: true, Created: time.Now()})
	}
	return w
}

// rpc sends one MCP request as the user and returns its result.
func (w *mcpWorld) rpc(user, method string, params any) json.RawMessage {
	w.t.Helper()
	raw, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	r := httptest.NewRequest("POST", "/mcp", strings.NewReader(string(raw)))
	r.Header.Set("Authorization", "Bearer "+w.tokens[user])
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, r)
	body := rec.Body.String()
	if _, data, ok := strings.Cut(body, "data: "); ok {
		body, _, _ = strings.Cut(data, "\n")
	}
	var out struct {
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil || rec.Code != 200 || out.Error != nil {
		w.t.Fatalf("%s %s as %s: %d %s", method, raw, user, rec.Code, rec.Body)
	}
	return out.Result
}

func (w *mcpWorld) tools(user string) map[string]*mcpTool {
	if got := w.listed[user]; got != nil {
		return got
	}
	var list struct {
		Tools []*mcpTool `json:"tools"`
	}
	if err := json.Unmarshal(w.rpc(user, "tools/list", map[string]any{}), &list); err != nil {
		w.t.Fatal(err)
	}
	out := map[string]*mcpTool{}
	for _, x := range list.Tools {
		if out[x.Name] != nil {
			w.t.Errorf("two tools are named %s", x.Name)
		}
		out[x.Name] = x
	}
	w.listed[user] = out
	return out
}

// sweep calls a tool like tool does, over one connection per user: the
// server a request to /mcp gets, built once, as a sweep over every
// operation would otherwise spend its time building servers.
func (w *mcpWorld) sweep(user, name string, in map[string]any) (text string, failed bool) {
	w.t.Helper()
	cs := w.sessions[user]
	if cs == nil {
		r := httptest.NewRequest("POST", "/mcp", nil)
		r.Header.Set("Authorization", "Bearer "+w.tokens[user])
		var srv *mcp.Server
		w.s.gate.MCP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { srv = w.s.mcpFor(r) })).ServeHTTP(httptest.NewRecorder(), r)
		client, server := mcp.NewInMemoryTransports()
		if _, err := srv.Connect(w.t.Context(), server, nil); err != nil {
			w.t.Fatal(err)
		}
		var err error
		if cs, err = mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(w.t.Context(), client, nil); err != nil {
			w.t.Fatal(err)
		}
		if w.sessions == nil {
			w.sessions = map[string]*mcp.ClientSession{}
		}
		w.sessions[user] = cs
	}
	res, err := cs.CallTool(w.t.Context(), &mcp.CallToolParams{Name: name, Arguments: in})
	if err != nil {
		w.t.Fatalf("%s %v as %s: %v", name, in, user, err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		w.t.Fatal(err)
	}
	return string(raw), res.IsError
}

// tool calls a tool; text is everything it answered.
func (w *mcpWorld) tool(user, name string, in map[string]any) (out map[string]any, text string, failed bool) {
	w.t.Helper()
	var res struct {
		IsError    bool             `json:"isError"`
		Structured map[string]any   `json:"structuredContent"`
		Content    []map[string]any `json:"content"`
	}
	raw := w.rpc(user, "tools/call", map[string]any{"name": name, "arguments": in})
	if err := json.Unmarshal(raw, &res); err != nil {
		w.t.Fatal(err)
	}
	return res.Structured, string(raw), res.IsError
}

// ok calls a tool that must succeed.
func (w *mcpWorld) ok(user, name string, in map[string]any) map[string]any {
	w.t.Helper()
	out, text, failed := w.tool(user, name, in)
	if failed {
		w.t.Fatalf("%s %v as %s: %s", name, in, user, text)
	}
	return out
}

// refused calls a tool that must fail with the text.
func (w *mcpWorld) refused(user, name string, in map[string]any, with string) {
	w.t.Helper()
	if _, text, failed := w.tool(user, name, in); !failed || !strings.Contains(text, with) {
		w.t.Fatalf("%s %v as %s: want a refusal with %q, got %s", name, in, user, with, text)
	}
}

// rest sends a REST request with a bearer token and no cookie or Origin.
func (w *mcpWorld) rest(token, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	w.s.Handler().ServeHTTP(rec, r)
	return rec
}

// sample is a value the schema of an argument accepts.
func sample(n schemaNode) any {
	types := n.Types
	switch x := n.Type.(type) {
	case string:
		types = []string{x}
	case []any:
		for _, v := range x {
			types = append(types, fmt.Sprint(v))
		}
	}
	if len(n.Enum) > 0 {
		return n.Enum[0]
	}
	for _, typ := range types {
		switch typ {
		case "string":
			return "x"
		case "integer", "number":
			return 1
		case "boolean":
			return true
		case "array":
			if n.Items != nil {
				return []any{sample(*n.Items)}
			}
			return []any{}
		case "object":
			out := map[string]any{}
			names := make([]string, 0, len(n.Properties))
			for k := range n.Properties {
				names = append(names, k)
			}
			if len(names) > 0 {
				k := slices.Min(names)
				out[k] = sample(n.Properties[k])
			}
			var more schemaNode
			if json.Unmarshal(n.Additional, &more) == nil && more.Type != nil {
				out["x"] = sample(more)
			}
			return out
		}
	}
	return "x"
}

// callOf are the least arguments that run an operation.
func (w *mcpWorld) callOf(o mcptools.RESTOp) map[string]any {
	in := map[string]any{}
	for _, n := range o.Need {
		v := sample(w.tools("root")[o.Tool].Input.Properties[n])
		if m, ok := v.(map[string]any); ok && len(m) == 0 {
			m["x"] = "x"
		}
		if n == "content_base64" {
			v = "eHg="
		}
		in[n] = v
	}
	switch o.Tool {
	case "crm_file_upload", "content_image_save":
		if o.Name != "alt" {
			in["text"] = "x"
		}
	case "sales_sequence_enrol":
		in["company_ids"] = []any{"x"}
	}
	if o.By != "" {
		in[o.By] = o.Name
	}
	if o.Confirm {
		in["confirmed"] = true
	}
	return in
}

var restDenial = regexp.MustCompile(`readOnly|adminRequired|noAccess|noSalesAccess|noStrategyAccess|strategyReadOnly`)

// TestMCPRolesFollowREST runs every operation of the tools made of REST
// operations as a viewer, an editor and an admin: a viewer changes nothing,
// an editor does nothing of an admin's, a reviewer gets no tool, every
// operation reaches its route, and no answer shows a secret.
func TestMCPRolesFollowREST(t *testing.T) {
	w := newMCPWorld(t)
	// Reads that need more than the viewer's right over REST too.
	editorReads := []string{"GET /api/crm/trash", "GET /api/crm/mail/{pending_id}", "GET /api/content/uploads/{upload_id}"}
	for _, user := range []string{"rev", "viewer", "editor", "root"} {
		for _, o := range mcptools.RESTOps() {
			text, failed := w.sweep(user, o.Tool, w.callOf(o))
			name := fmt.Sprintf("%s %s as %s", o.Tool, o.Name, user)
			for _, secret := range []string{"PLANTED", w.sealed, w.tokens["root"], w.tokens["editor"]} {
				if strings.Contains(text, secret) {
					t.Errorf("%s shows a secret", name)
				}
			}
			if user == "rev" {
				if !failed || !strings.Contains(text, "cannot read") {
					t.Errorf("%s: a reviewer has no MCP access: %s", name, text)
				}
				continue
			}
			for _, wrong := range []string{"unknownRoute", "badJSON", "badForm", "does not take", "validating", "the server answered", "(500", "give "} {
				if strings.Contains(text, wrong) && !strings.Contains(text, "(422") {
					t.Errorf("%s does not reach its route: %s", name, text)
				}
			}
			write := !strings.HasPrefix(o.Route, "GET ") && !readOnlyPost("POST", strings.TrimPrefix(o.Route, "POST ")) || slices.Contains(editorReads, o.Route)
			own := strings.Contains(o.Route, " /api/assistant/")
			denied := o.Admin && user != "root" || write && !own && user == "viewer"
			// The strategy has rights of its own, which only the admin of
			// this world has (TestStrategyRights covers the others).
			if _, path, _ := strings.Cut(o.Route, " "); strings.HasPrefix(path, "/api/strategy") {
				denied = user != "root"
			}
			if got := failed && restDenial.MatchString(text); got != denied {
				t.Errorf("%s: denied %v, want %v: %s", name, got, denied, text)
			}
		}
	}
}

// TestMCPArgumentsReachREST: every argument a tool declares is one its
// route takes, by name and by kind.
func TestMCPArgumentsReachREST(t *testing.T) {
	w := newMCPWorld(t)
	ops := map[string][]mcptools.RESTOp{}
	for _, o := range mcptools.RESTOps() {
		ops[o.Tool] = append(ops[o.Tool], o)
	}
	for tool, list := range ops {
		for arg, schema := range w.tools("root")[tool].Input.Properties {
			if arg == "confirmed" || arg == list[0].By {
				continue
			}
			var last string
			taken := false
			for _, o := range list {
				in := w.callOf(o)
				if _, ok := in[arg]; !ok {
					in[arg] = sample(schema)
				}
				if tool == "sales_sequence_enrol" && arg == "filter" {
					delete(in, "company_ids")
				}
				if arg == "content_base64" {
					delete(in, "text")
					in[arg] = "eHg="
				}
				text, failed := w.sweep("root", tool, in)
				if last = text; !failed || !strings.Contains(text, "does not take") && !strings.Contains(text, "badJSON") && !strings.Contains(text, "validating") {
					taken = true
				}
			}
			if !taken {
				t.Errorf("%s: no route takes %s: %s", tool, arg, last)
			}
		}
	}
}
