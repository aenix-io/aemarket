// Command aemarket serves standalone account-based outreach over a git repository.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/aenix-io/aemarket/internal/pipedrive"
	"github.com/aenix-io/aemarket/internal/portal"
	"github.com/aenix-io/aemarket/internal/secretbox"
	"github.com/aenix-io/aemarket/internal/server"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/platform/assistant"
	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	portalmodel "github.com/aenix-io/aemarket/pkg/portal"
	"github.com/aenix-io/aemarket/web"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

var version = "dev"

func main() {
	if err := run(os.Args[1:], os.Getenv, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "aemarket:", err)
		os.Exit(1)
	}
}

func usage(w io.Writer) {
	_, _ = fmt.Fprint(w, `aemarket — standalone account-based outreach

Usage:
  aemarket serve [flags]    serve the UI, the API and MCP
  aemarket crm <command>    import Pipedrive, load forms: the CRM tools
  aemarket gdpr <command>   rewrite the data history without erased people or visitors' IPs
  aemarket data repair      rewrite the data files an earlier version wrote wrong
  aemarket content <command>  import the articles, sync them with the project folders
  aemarket strategy <command> check a year's strategy plan, import it with its text
  aemarket version          print the version

Run "aemarket serve -h" for the flags and the environment.
`)
}

func run(args []string, env func(string) string, stderr io.Writer) error {
	if len(args) == 0 {
		usage(stderr)
		return nil
	}
	switch args[0] {
	case "serve":
		cfg, err := parseServe(args[1:], env, stderr)
		if err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil
			}
			return err
		}
		return serve(cfg)
	case "crm":
		return runCRM(args[1:], env, stderr)
	case "gdpr":
		return runGDPR(args[1:], stderr)
	case "data":
		return runData(args[1:], stderr)
	case "content":
		return runContentCmd(args[1:], env, stderr)
	case "strategy":
		return runStrategy(args[1:], stderr)
	case "version", "--version", "-v":
		_, _ = fmt.Fprintln(stderr, version)
		return nil
	case "help", "-h", "--help":
		usage(stderr)
		return nil
	default:
		usage(stderr)
		return fmt.Errorf("unknown command %q", args[0])
	}
}

// serveConfig is everything serve needs, flags and environment read.
type serveConfig struct {
	Listen  string
	RepoURL string
	DataDir string
	// FilesDir holds the CRM's file bytes, addressed by SHA-256.
	FilesDir string
	// TmpDir is where uploads larger than the memory limit are spooled
	// while they are read: a writable volume, since the root file system
	// of the container is read-only.
	TmpDir    string
	DevLogin  string
	GitToken  string
	Auth      server.Config
	Committer gitstore.Identity
	// AuthorEmail is a template with {login}: a commit's author address.
	AuthorEmail       string
	PipedriveToken    string
	PipedriveDomain   string
	PipedriveReadOnly bool
	Location          *time.Location
	SyncInterval      time.Duration
	// v3: the connectors, the sealing key and the sequence executor.
	ApolloKey          string
	ClayKey            string
	MailReachKey       string
	MailReachWorkspace string
	GoogleClientID     string
	GoogleClientSecret string
	SecretKey          string
	PublicURL          string
	HookUser           string
	HookPassword       string
	SequenceInterval   time.Duration
	// DevFakeConnectors puts the fakes in place of every outside service:
	// a local demo, loopback only.
	DevFakeConnectors bool
	// Campaigns: the newsletter's relay, unsubscribe secret and SNS topics.
	Campaigns campaignConfig
	// Portals are the connections to the client and partner portals.
	Portals map[portalmodel.Face]portal.LinkConfig
	// Content: the publisher's OAuth clients and the browser worker.
	Content contentConfig
	// OpsToken authenticates the backup job's reports to POST /hooks/backup.
	OpsToken string
}

// parseServe reads the flags, falling back to the environment; the
// secrets come from the environment only, kept out of `ps`.
// serveUsage heads `aemarket serve -h`: the environment, then the flags.
const serveUsage = `Usage: aemarket serve [flags]

Environment (secrets are read from the environment only):
  AEMARKET_GIT_TOKEN     the server's credential for the data repository
  AEMARKET_SESSION_KEY         encrypts sign-in sessions
  AEMARKET_PIPEDRIVE_TOKEN     Pipedrive API token (optional)
  AEMARKET_PIPEDRIVE_DOMAIN    Pipedrive company domain, e.g. acme for acme.pipedrive.com
  AEMARKET_PIPEDRIVE_READONLY  any value but empty, 0, false or no: read Pipedrive, refuse the hand-over
  AEMARKET_TZ                  the IANA time zone "today" is read in (default: the system's)
  AEMARKET_APOLLO_KEY          Apollo API key: enrichment (optional)
  AEMARKET_CLAY_KEY            Clay API key: enrichment through Clay routines (optional)
  AEMARKET_GOOGLE_CLIENT_ID    the Google OAuth client mailboxes sign in with (optional)
  AEMARKET_GOOGLE_CLIENT_SECRET
  AEMARKET_SECRET_KEY    seals the mailboxes' tokens in the data repository (64 hex digits)
  AEMARKET_MAILREACH_KEY       MailReach API key: mailbox warm-up (optional)
  AEMARKET_MAILREACH_WORKSPACE MailReach email workspace id the mailboxes are imported into
  AEMARKET_PUBLIC_URL          the public aemarket HTTPS origin for callbacks and CSRF
  AEMARKET_GITHUB_CLIENT_ID, AEMARKET_GITHUB_CLIENT_SECRET
                            sign-in with GitHub (optional)
  AEMARKET_OIDC_ISSUER, AEMARKET_OIDC_CLIENT_ID, AEMARKET_OIDC_CLIENT_SECRET
                            sign-in with an OpenID Connect provider, e.g. https://accounts.google.com
  AEMARKET_OIDC_NAME           the sign-in button's label (default Google)
  AEMARKET_OIDC_HOSTED_DOMAIN  admit only verified emails of this domain
  AEMARKET_ADMINS              principals that are admins with any policy, e.g. github:tym83,oidc:timur@aenix.eu
  AEMARKET_AEMAN_URL           aeman's address, for a link in the header (optional)
  AEMARKET_PRODUCTS            sibling products in the sidebar, a JSON list of
                            {"id","label","icon","url","access"}; each is shown to visitors its
                            access URL (its GET /api/access) gives a role (optional)
  AEMARKET_CORS_ORIGINS        sibling products' origins, comma-separated, whose browser UI may read
                            GET /api/access and GET /api/crm/... with the visitor's session (optional)
  AEMARKET_PIPEDRIVE_WEBHOOK_USER, AEMARKET_PIPEDRIVE_WEBHOOK_PASSWORD
                            the basic auth of Pipedrive's webhooks to POST /hooks/pipedrive
  AEMARKET_FORMS_KEY           signs the public forms' tokens (default: derived from AEMARKET_SESSION_KEY)
  AEMARKET_TURNSTILE_SITE_KEY, AEMARKET_TURNSTILE_SECRET
                            Cloudflare Turnstile in every public form (optional)
  AEMARKET_TRUSTED_PROXIES     the networks of our own proxies (the ingress), comma-separated CIDRs; only
                            behind them the forms read X-Forwarded-For (default: trust no proxy)
  AEMARKET_SMTP_HOST, AEMARKET_SMTP_PORT (default 587), AEMARKET_SMTP_USER, AEMARKET_SMTP_PASSWORD
                            the relay campaigns are sent through, e.g. Amazon SES (optional)
  AEMARKET_UNSUBSCRIBE_SECRET  signs the unsubscribe links, 32 characters or more
                            (default: derived from AEMARKET_SECRET_KEY)
  AEMARKET_OPS_TOKEN           the backup job's bearer token for POST /hooks/backup (optional)
  AEMARKET_TMP                 where uploads are spooled while read; default <files-dir>/tmp
  AEMARKET_SES_TOPIC_ARNS      the SNS topics of the relay's bounces and complaints, comma-separated;
                            switches POST /hooks/ses on
` + portalUsage + contentUsage + `
Flags:
`

func parseServe(args []string, env func(string) string, stderr io.Writer) (serveConfig, error) {
	c, committer, err := parseServeFlags(args, env, stderr)
	if err != nil {
		return c, err
	}
	if c.FilesDir = strings.TrimSpace(c.FilesDir); c.FilesDir == "" {
		c.FilesDir = filepath.Join(c.DataDir, "files")
	}
	if c.TmpDir = strings.TrimSpace(env("AEMARKET_TMP")); c.TmpDir == "" {
		c.TmpDir = filepath.Join(c.FilesDir, "tmp")
	}
	if c.Committer, err = parseCommitter(committer); err != nil {
		return c, err
	}
	c.RepoURL = strings.TrimSpace(c.RepoURL)
	if c.RepoURL == "" {
		return c, errors.New("no data repository: set --data-repo or AEMARKET_REPO")
	}
	c.DevLogin = strings.TrimSpace(c.DevLogin)
	if c.DevLogin != "" && !server.IsLoopback(c.Listen) {
		return c, server.ErrNotLoopback
	}
	if err := parseSignIn(&c, env); err != nil {
		return c, err
	}
	if err := parseOutside(&c, env); err != nil {
		return c, err
	}
	if c.Auth.Products, err = parseProducts(env("AEMARKET_PRODUCTS")); err != nil {
		return c, err
	}
	if c.Auth.CORSOrigins, err = parseCORSOrigins(env("AEMARKET_CORS_ORIGINS")); err != nil {
		return c, err
	}
	if c.Campaigns, err = parseCampaigns(env, c.SecretKey); err != nil {
		return c, err
	}
	if c.Portals, err = parsePortals(env); err != nil {
		return c, err
	}
	c.Content = parseContent(env, c.DataDir)
	c.Location = time.Local
	if tz := strings.TrimSpace(env("AEMARKET_TZ")); tz != "" {
		if c.Location, err = time.LoadLocation(tz); err != nil {
			return c, fmt.Errorf("AEMARKET_TZ: %w", err)
		}
	}
	return c, nil
}

// parseServeFlags reads the command line, each flag falling back to its
// environment variable; it returns the committer still unparsed.
func parseServeFlags(args []string, env func(string) string, stderr io.Writer) (serveConfig, string, error) {
	pick := func(k, def string) string {
		if v := strings.TrimSpace(env(k)); v != "" {
			return v
		}
		return def
	}
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c serveConfig
	fs.StringVar(&c.Listen, "listen", pick("AEMARKET_LISTEN", "127.0.0.1:8790"), "address to listen on (AEMARKET_LISTEN)")
	fs.StringVar(&c.RepoURL, "data-repo", pick("AEMARKET_REPO", ""), "the private sales data repository, HTTPS clone URL (AEMARKET_REPO)")
	fs.StringVar(&c.DataDir, "data", pick("AEMARKET_DATA", "data"), "where the clone lives (AEMARKET_DATA)")
	fs.StringVar(&c.FilesDir, "files-dir", pick("AEMARKET_FILES_DIR", ""), "where the CRM's file bytes live, by SHA-256; default <data>/files (AEMARKET_FILES_DIR)")
	fs.StringVar(&c.DevLogin, "dev-login", "", "skip sign-in and grant this login admin access (loopback --listen only; a local demo)")
	committer := fs.String("committer", pick("AEMARKET_COMMITTER", "aemarket <aemarket@localhost>"), "the commits' committer, \"Name <email>\" (AEMARKET_COMMITTER)")
	fs.StringVar(&c.AuthorEmail, "author-email", pick("AEMARKET_AUTHOR_EMAIL", ""), "a commit author's address, {login} replaced (AEMARKET_AUTHOR_EMAIL)")
	fs.DurationVar(&c.SyncInterval, "sync-interval", time.Minute, "how often to push and fetch")
	seqDefault := 5 * time.Minute
	if v, err := time.ParseDuration(pick("AEMARKET_SEQUENCE_INTERVAL", "")); err == nil && v > 0 {
		seqDefault = v
	}
	fs.DurationVar(&c.SequenceInterval, "sequence-interval", seqDefault, "how often the sequences run: replies read, drafts made, approved mail sent (AEMARKET_SEQUENCE_INTERVAL)")
	fs.BoolVar(&c.DevFakeConnectors, "dev-fake-connectors", false, "fakes in place of Apollo, Clay, Gmail, MailReach and Pipedrive (loopback --listen only; a local demo)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, serveUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return c, "", err
	}
	if fs.NArg() > 0 {
		return c, "", fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return c, *committer, nil
}

// parseSignIn reads the data repository's credential and the sign-in
// providers from the environment.
func parseSignIn(c *serveConfig, env func(string) string) error {
	c.GitToken = env("AEMARKET_GIT_TOKEN")
	c.Auth = server.Config{
		GitHubClientID: env("AEMARKET_GITHUB_CLIENT_ID"), GitHubClientSecret: env("AEMARKET_GITHUB_CLIENT_SECRET"),
		OIDCIssuer: env("AEMARKET_OIDC_ISSUER"), OIDCClientID: env("AEMARKET_OIDC_CLIENT_ID"), OIDCClientSecret: env("AEMARKET_OIDC_CLIENT_SECRET"),
		OIDCName: env("AEMARKET_OIDC_NAME"), OIDCHostedDomain: env("AEMARKET_OIDC_HOSTED_DOMAIN"),
		SessionKey: env("AEMARKET_SESSION_KEY"), SessionFile: filepath.Join(c.DataDir, "sessions.enc"),
		Admins: strings.Split(env("AEMARKET_ADMINS"), ","), AemanURL: env("AEMARKET_AEMAN_URL"),
	}
	if c.DevLogin == "" && (c.Auth.SessionKey == "" || (c.Auth.GitHubClientID == "" && c.Auth.OIDCClientID == "")) {
		return errors.New("configure a sign-in provider and AEMARKET_SESSION_KEY")
	}
	if (c.Auth.GitHubClientID == "") != (c.Auth.GitHubClientSecret == "") {
		return errors.New("configure both GitHub client credentials")
	}
	if c.Auth.OIDCClientID != "" && (c.Auth.OIDCClientSecret == "" || c.Auth.OIDCIssuer == "") {
		return errors.New("configure OIDC issuer and client credentials")
	}
	return nil
}

// parseOutside reads the outside services (Pipedrive, the connectors,
// Google, the webhooks, the forms' protection) and the sealing key.
func parseOutside(c *serveConfig, env func(string) string) error {
	c.PipedriveToken = env("AEMARKET_PIPEDRIVE_TOKEN")
	c.PipedriveDomain = env("AEMARKET_PIPEDRIVE_DOMAIN")
	c.PipedriveReadOnly = yes(env("AEMARKET_PIPEDRIVE_READONLY"))
	if c.DevFakeConnectors && !server.IsLoopback(c.Listen) {
		return errors.New("--dev-fake-connectors stands fakes in for every outside service; it is refused unless --listen is a loopback address")
	}
	c.ApolloKey, c.ClayKey, c.MailReachKey = env("AEMARKET_APOLLO_KEY"), env("AEMARKET_CLAY_KEY"), env("AEMARKET_MAILREACH_KEY")
	c.MailReachWorkspace = env("AEMARKET_MAILREACH_WORKSPACE")
	c.GoogleClientID, c.GoogleClientSecret = env("AEMARKET_GOOGLE_CLIENT_ID"), env("AEMARKET_GOOGLE_CLIENT_SECRET")
	c.SecretKey, c.PublicURL = env("AEMARKET_SECRET_KEY"), strings.TrimSpace(env("AEMARKET_PUBLIC_URL"))
	if c.DevLogin == "" {
		u, err := url.Parse(c.PublicURL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("AEMARKET_PUBLIC_URL must be an HTTPS origin")
		}
		c.PublicURL = strings.TrimRight(c.PublicURL, "/")
	}
	c.HookUser, c.HookPassword = env("AEMARKET_PIPEDRIVE_WEBHOOK_USER"), env("AEMARKET_PIPEDRIVE_WEBHOOK_PASSWORD")
	c.OpsToken = strings.TrimSpace(env("AEMARKET_OPS_TOKEN"))
	c.Auth.FormsKey = env("AEMARKET_FORMS_KEY")
	c.Auth.TurnstileSiteKey, c.Auth.TurnstileSecret = strings.TrimSpace(env("AEMARKET_TURNSTILE_SITE_KEY")), env("AEMARKET_TURNSTILE_SECRET")
	if (c.Auth.TurnstileSiteKey == "") != (c.Auth.TurnstileSecret == "") {
		return errors.New("set both AEMARKET_TURNSTILE_SITE_KEY and AEMARKET_TURNSTILE_SECRET, or neither")
	}
	proxies, err := server.ParseTrustedProxies(env("AEMARKET_TRUSTED_PROXIES"))
	if err != nil {
		return err
	}
	c.Auth.TrustedProxies = proxies
	if c.SecretKey != "" {
		if _, err := secretbox.New(c.SecretKey); err != nil {
			return err
		}
	}
	if (c.GoogleClientID == "") != (c.GoogleClientSecret == "") {
		return errors.New("set both AEMARKET_GOOGLE_CLIENT_ID and AEMARKET_GOOGLE_CLIENT_SECRET, or neither")
	}
	return nil
}

// yes reads a yes/no environment value.
func yes(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v != "" && v != "0" && v != "false" && v != "no"
}

// parseCommitter reads "Name <email>".
func parseCommitter(s string) (gitstore.Identity, error) {
	name, rest, ok := strings.Cut(s, "<")
	email := strings.TrimSuffix(strings.TrimSpace(rest), ">")
	name = strings.TrimSpace(name)
	if !ok || name == "" || email == "" || strings.ContainsAny(email, "<> ") {
		return gitstore.Identity{}, fmt.Errorf("committer %q: want \"Name <email>\"", s)
	}
	return gitstore.Identity{Name: name, Email: email}, nil
}

// gitAuth is the server's credential for the data repository: the
// password of the user each forge takes a token as.
func gitAuth(repoURL, token string) *gitstore.Remote {
	r := &gitstore.Remote{URL: repoURL}
	if token == "" {
		return r
	}
	user := "x-access-token" // GitHub
	if h := strings.ToLower(repoURL); !strings.Contains(h, "github") {
		user = "oauth2" // GitLab
	}
	r.Auth = basicAuth(user, token)
	return r
}

// useTmpDir makes dir the process's temporary directory: Go's multipart
// parser spools large parts to os.TempDir, which reads TMPDIR. The
// directory must be writable, checked by a file written and removed.
func useTmpDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("AEMARKET_TMP: %w", err)
	}
	f, err := os.CreateTemp(dir, "probe-*")
	if err != nil {
		return fmt.Errorf("AEMARKET_TMP %s is not writable: %w", dir, err)
	}
	_ = f.Close()
	_ = os.Remove(f.Name())
	return os.Setenv("TMPDIR", dir)
}

func serve(c serveConfig) error {
	// The store's reports of files that do not decode reach the status.
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)
	if err := useTmpDir(c.TmpDir); err != nil {
		return err
	}
	st, svc, err := openService(c, log)
	if err != nil {
		return err
	}
	portals, err := openPortal(c, st, svc, log)
	if err != nil {
		return err
	}
	c.Auth.Portal = portals
	srv, err := newServer(c, st, svc, log)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	waitLoops := runLoops(ctx, c, st, svc, portals)

	ln, err := net.Listen("tcp", c.Listen)
	if err != nil {
		return err
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- hs.Serve(ln) }()
	if c.DevLogin != "" {
		log.Warn("dev login: every visitor is " + c.DevLogin + " with read and write")
	}
	if c.DevFakeConnectors {
		log.Warn("dev fake connectors: no outside service is called; mail goes nowhere")
	}
	log.Info("aemarket listening", "addr", "http://"+ln.Addr().String()+"/", "repo", c.RepoURL, "version", version)
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	srv.SetDraining()
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = hs.Shutdown(shutCtx)
	waitLoops()
	// Push what the other loops wrote after the sync loop's own last push.
	if err := st.Sync(shutCtx); err != nil {
		log.Warn("the last push failed; the commits stay in the clone", "err", err)
	}
	return nil
}

// openService opens the data repository and wires the service with every
// connector the configuration names.
func openService(c serveConfig, log *slog.Logger) (*store.Store, *service.Service, error) {
	opts := gitstore.Options{Committer: c.Committer}
	if c.AuthorEmail != "" {
		tpl := c.AuthorEmail
		opts.AuthorEmail = func(login string) string { return strings.ReplaceAll(tpl, "{login}", login) }
	}
	openCtx, cancelOpen := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancelOpen()
	st, err := store.Open(openCtx, filepath.Join(c.DataDir, "sales"), *gitAuth(c.RepoURL, c.GitToken), opts, log)
	if err != nil {
		return nil, nil, err
	}
	var pd service.Pipedrive
	if c.PipedriveToken != "" {
		pd = pipedrive.New(c.PipedriveToken, c.PipedriveDomain)
	}
	svc := service.NewService(st, pd)
	svc.Location = c.Location
	if svc.Files, err = blobstore.New(c.FilesDir); err != nil {
		return nil, nil, err
	}
	svc.PipedriveReadOnly = c.PipedriveReadOnly
	svc.PublicURL = c.PublicURL
	svc.StateDir = filepath.Join(c.DataDir, "state")
	svc.Ops = service.OpsDeps{Token: c.OpsToken, Admins: c.Auth.Admins}
	if c.DevLogin != "" {
		// The local demo's one user may do everything, whatever the policy.
		svc.Ops.Admins = append(slices.Clone(svc.Ops.Admins), "github:"+c.DevLogin)
	}
	if err := wireV3(c, svc, st, pd, log); err != nil {
		return nil, nil, err
	}
	wireCampaigns(c, svc, log)
	wireContent(c, svc, log)
	return st, svc, nil
}

// newServer builds the HTTP server over the service: the UI, the health
// and the sign-in configuration.
func newServer(c serveConfig, st *store.Store, svc *service.Service, log *slog.Logger) (*server.Server, error) {
	ui, err := web.DistFS()
	if err != nil {
		return nil, err
	}
	c.Auth.DevLogin, c.Auth.UI, c.Auth.Health, c.Auth.Logger = c.DevLogin, ui, st.Err, log
	c.Auth.BrokenFiles = func() []string {
		var out []string
		for _, b := range st.BrokenFiles() {
			out = append(out, b.Path)
		}
		return out
	}
	c.Auth.Damaged = func() bool { return st.DB().Health().Degraded() }
	c.Auth.PublicURL, c.Auth.HookUser, c.Auth.HookPassword = c.PublicURL, c.HookUser, c.HookPassword
	c.Auth.Assistant = server.AssistantConfig{
		Spaces: &assistant.GitSpaces{DB: st.DB()},
		Dir:    filepath.Join(c.FilesDir, "assistant"),
	}
	return server.New(c.Auth, svc), nil
}

// runLoops starts the background loops (sync, sequences, campaigns,
// content, status, reminders, portals) and returns a wait for all of them to end
// once ctx is done.
func runLoops(ctx context.Context, c serveConfig, st *store.Store, svc *service.Service, portals *portal.Module) func() {
	syncDone := make(chan struct{})
	go func() {
		defer close(syncDone)
		st.Run(ctx, c.SyncInterval)
	}()
	seqDone := make(chan struct{})
	go func() {
		defer close(seqDone)
		svc.V3.Exec.Run(ctx, c.SequenceInterval)
	}()
	campaignsDone := runCampaigns(ctx, c, svc)
	contentDone := runContent(ctx, svc)

	statusDone := make(chan struct{})
	go func() {
		defer close(statusDone)
		svc.RunStatus(ctx, 15*time.Second)
	}()
	remindDone := make(chan struct{})
	go func() {
		defer close(remindDone)
		svc.RunReminders(ctx, time.Minute)
	}()

	portalsDone := make(chan struct{})
	go func() {
		defer close(portalsDone)
		portals.Run(ctx)
	}()

	return func() {
		<-portalsDone
		<-statusDone
		<-syncDone
		<-seqDone
		<-remindDone
		<-campaignsDone
		<-contentDone
	}
}
