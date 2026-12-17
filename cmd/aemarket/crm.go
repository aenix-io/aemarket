package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aenix-io/aemarket/internal/blobstore"
	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/store"
	sales "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// stdout receives the commands' reports; a variable for the tests.
var stdout io.Writer = os.Stdout

const crmUsage = `Usage: aemarket crm <command> [flags]

Commands:
  dump-pipedrive    download a Pipedrive account into a dump directory
  import-pipedrive  import a dump into the data repository
  load-forms        load form definitions (YAML) into the data repository

Run "aemarket crm <command> -h" for the flags.
`

// runCRM runs the crm subcommands.
func runCRM(args []string, env func(string) string, stderr io.Writer) error {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, crmUsage)
		return nil
	}
	var err error
	switch args[0] {
	case "dump-pipedrive":
		err = dumpPipedrive(args[1:], env, stderr)
	case "import-pipedrive":
		err = importPipedrive(args[1:], env, stderr)
	case "load-forms":
		err = loadForms(args[1:], env, stderr)
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stderr, crmUsage)
		return nil
	default:
		_, _ = fmt.Fprint(stderr, crmUsage)
		return fmt.Errorf("unknown crm command %q", args[0])
	}
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

func pickEnv(env func(string) string, k, def string) string {
	if v := strings.TrimSpace(env(k)); v != "" {
		return v
	}
	return def
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

const dumpUsage = `Usage: aemarket crm dump-pipedrive --out DIR

Downloads the Pipedrive account into DIR: the lists as JSON, every mail
thread's messages with their bodies, every file's bytes. Run it again to
finish an interrupted dump; what is on disk is not fetched again.

Environment:
  AEMARKET_PIPEDRIVE_TOKEN   the API token
  AEMARKET_PIPEDRIVE_DOMAIN  the company domain, e.g. acme for acme.pipedrive.com

Flags:
`

func dumpPipedrive(args []string, env func(string) string, stderr io.Writer) error {
	fs := flag.NewFlagSet("crm dump-pipedrive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "the dump directory")
	api := fs.String("api", "", "the API root (default https://<domain>.pipedrive.com/api)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, dumpUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if *out == "" {
		return errors.New("--out is required")
	}
	token, domain := strings.TrimSpace(env("AEMARKET_PIPEDRIVE_TOKEN")), strings.TrimSpace(env("AEMARKET_PIPEDRIVE_DOMAIN"))
	if token == "" {
		return errors.New("set AEMARKET_PIPEDRIVE_TOKEN")
	}
	d := pdimport.NewDumper(domain, token, *out)
	if *api != "" {
		d.BaseURL = strings.TrimRight(*api, "/")
	} else if domain == "" {
		return errors.New("set AEMARKET_PIPEDRIVE_DOMAIN")
	}
	d.Log = stderr
	ctx, stop := signalContext()
	defer stop()
	st, err := d.Run(ctx)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "dump in %s: %d mail threads fetched (%d already on disk), %d bodies, %d files downloaded (%d already on disk)\n",
		*out, st.Threads, st.ThreadsCached, st.Bodies, st.Files, st.FilesCached)
	for _, f := range st.MailFailures {
		_, _ = fmt.Fprintln(stdout, "mail not fetched:", f)
	}
	for _, f := range st.FileFailures {
		_, _ = fmt.Fprintln(stdout, "file not fetched:", f)
	}
	return nil
}

const importUsage = `Usage: aemarket crm import-pipedrive --dump DIR [--dry-run] [flags]

Plans the import of a Pipedrive dump against the data repository, prints
the report and, without --dry-run, writes it: one commit per object kind.
Running it again updates what changed in Pipedrive and adds what is new.

Environment:
  AEMARKET_GIT_TOKEN   the server's credential for the data repository

Flags:
`

// importConfig is what import-pipedrive needs.
type importConfig struct {
	Dump        string
	DryRun      bool
	RepoURL     string
	DataDir     string
	FilesDir    string
	GitToken    string
	Committer   gitstore.Identity
	AuthorEmail string
	Options     pdimport.Options
}

// listFlag collects a repeated flag.
type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(v string) error { *l = append(*l, v); return nil }

// parseUserMap reads "id=login,id=login".
func parseUserMap(s string) (map[int]string, error) {
	m := map[int]string{}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, "=")
		id, err := strconv.Atoi(strings.TrimSpace(k))
		if !ok || err != nil || strings.TrimSpace(v) == "" {
			return nil, fmt.Errorf("user map %q: want id=login", part)
		}
		m[id] = strings.TrimSpace(v)
	}
	return m, nil
}

func parseImport(args []string, env func(string) string, stderr io.Writer) (importConfig, error) {
	fs := flag.NewFlagSet("crm import-pipedrive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c importConfig
	fs.StringVar(&c.Dump, "dump", "", "the dump directory made by dump-pipedrive")
	fs.BoolVar(&c.DryRun, "dry-run", false, "print the plan, write nothing")
	fs.StringVar(&c.RepoURL, "data-repo", pickEnv(env, "AEMARKET_REPO", ""), "the private sales data repository, HTTPS clone URL (AEMARKET_REPO)")
	fs.StringVar(&c.DataDir, "data", pickEnv(env, "AEMARKET_DATA", "data"), "where the clone lives (AEMARKET_DATA)")
	fs.StringVar(&c.FilesDir, "files-dir", pickEnv(env, "AEMARKET_FILES_DIR", ""), "where the CRM's file bytes live; default <data>/files (AEMARKET_FILES_DIR)")
	committer := fs.String("committer", pickEnv(env, "AEMARKET_COMMITTER", "aemarket <aemarket@localhost>"), "the commits' committer, \"Name <email>\" (AEMARKET_COMMITTER)")
	fs.StringVar(&c.AuthorEmail, "author-email", pickEnv(env, "AEMARKET_AUTHOR_EMAIL", ""), "a commit author's address, {login} replaced (AEMARKET_AUTHOR_EMAIL)")
	actor := fs.String("actor", pdimport.DefaultOwner, "the login the import is written as, and the owner of everything a Pipedrive user not mapped owned")
	users := fs.String("user-map", "", "Pipedrive user ids to logins, id=login,…")
	var formFields listFlag
	fs.Var(&formFields, "form-field", "a deal field a live web form fills, by Pipedrive key or label: kept though empty (repeatable)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, importUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if c.Dump == "" {
		return c, errors.New("--dump is required")
	}
	c.RepoURL = strings.TrimSpace(c.RepoURL)
	if c.RepoURL == "" {
		return c, errors.New("no data repository: set --data-repo or AEMARKET_REPO")
	}
	var err error
	if c.Committer, err = parseCommitter(*committer); err != nil {
		return c, err
	}
	um, err := parseUserMap(*users)
	if err != nil {
		return c, err
	}
	c.GitToken = env("AEMARKET_GIT_TOKEN")
	c.Options = pdimport.Options{UserMap: um, DefaultOwner: strings.TrimSpace(*actor), Actor: strings.TrimSpace(*actor),
		Now: time.Now().UTC().Format(time.RFC3339), FormFields: formFields}
	return c, nil
}

func importPipedrive(args []string, env func(string) string, stderr io.Writer) error {
	c, err := parseImport(args, env, stderr)
	if err != nil {
		return err
	}
	dump, err := pdimport.Load(c.Dump)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, nil))
	opts := gitstore.Options{Committer: c.Committer}
	if c.AuthorEmail != "" {
		tpl := c.AuthorEmail
		opts.AuthorEmail = func(login string) string { return strings.ReplaceAll(tpl, "{login}", login) }
	}
	ctx, stop := signalContext()
	defer stop()
	openCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	st, err := store.Open(openCtx, filepath.Join(c.DataDir, "sales"), *gitAuth(c.RepoURL, c.GitToken), opts, log)
	if err != nil {
		return err
	}
	r, err := pdimport.Plan(dump, st.Data(), c.Options)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(stdout, r.Text())
	if c.DryRun {
		_, _ = fmt.Fprintln(stdout, "\nDry run: nothing written.")
		return nil
	}
	if !r.OK() {
		return pdimport.ErrChecksFailed
	}
	filesDir := c.FilesDir
	if filesDir == "" {
		filesDir = filepath.Join(c.DataDir, "files")
	}
	w, err := newImportWriter(st, filesDir)
	if err != nil {
		return err
	}
	if err := pdimport.Apply(w, c.Options.Actor, r); err != nil {
		return err
	}
	if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("written, but the push failed (the commits stay in the clone): %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "\nWritten: %d records, %d files.\n", r.Writes(), len(r.Blobs))
	return nil
}

// newImportWriter is the store's import writer: the records go into the
// data repository, the file bytes into the blob store.
func newImportWriter(st *store.Store, filesDir string) (pdimport.Writer, error) {
	blobs, err := blobstore.New(filesDir)
	if err != nil {
		return nil, err
	}
	return importWriter{st: st, blobs: blobs}, nil
}

type importWriter struct {
	st    *store.Store
	blobs *blobstore.Store
}

// maxImportBlob is the largest file the import copies.
const maxImportBlob = 200 << 20

func (w importWriter) PutBlob(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // G304: a file of the dump the operator named
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	sha, _, err := w.blobs.Put(f, maxImportBlob)
	return sha, err
}

// ApplyImport writes the plan, one commit per object kind; the pipelines
// and the field definitions are merged into the current configuration by
// id and key, so what aemarket added stays.
func (w importWriter) ApplyImport(actor string, r pdimport.Result) error {
	cfg := w.st.Data().CRM.Config
	if len(r.Pipelines) > 0 {
		ps := append([]sales.Pipeline(nil), cfg.Pipelines...)
		for _, p := range r.Pipelines {
			found := false
			for i := range ps {
				if ps[i].ID == p.ID {
					ps[i], found = p, true
				}
			}
			if !found {
				ps = append(ps, p)
			}
		}
		if err := w.st.Apply(actor, fmt.Sprintf("import from Pipedrive: %d pipelines", len(r.Pipelines)), store.Change{CRM: store.CRMChange{Pipelines: &ps}}); err != nil {
			return err
		}
	}
	if len(r.Fields) > 0 {
		fs := append([]sales.FieldDef(nil), cfg.Fields...)
		for _, f := range r.Fields {
			found := false
			for i := range fs {
				if fs[i].Entity == f.Entity && fs[i].Key == f.Key {
					fs[i], found = f, true
				}
			}
			if !found {
				fs = append(fs, f)
			}
		}
		if err := w.st.Apply(actor, fmt.Sprintf("import from Pipedrive: %d fields", len(r.Fields)), store.Change{CRM: store.CRMChange{Fields: &fs}}); err != nil {
			return err
		}
	}
	steps := []struct {
		what string
		n    int
		c    store.Change
	}{
		{"companies", len(r.Companies), store.Change{Companies: r.Companies}},
		{"people", len(r.People), store.Change{People: r.People}},
		{"deals and leads", len(r.Deals), store.Change{CRM: store.CRMChange{Deals: r.Deals}}},
		{"activities", len(r.Activities), store.Change{CRM: store.CRMChange{Activities: r.Activities}}},
		{"notes", len(r.Notes), store.Change{CRM: store.CRMChange{Notes: r.Notes}}},
		{"mail threads", len(r.Mail), store.Change{CRM: store.CRMChange{Mail: r.Mail}}},
		{"files", len(r.Files), store.Change{CRM: store.CRMChange{Files: r.Files}}},
	}
	for _, s := range steps {
		if s.n == 0 {
			continue
		}
		if err := w.st.Apply(actor, fmt.Sprintf("import from Pipedrive: %d %s", s.n, s.what), s.c); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
	}
	return w.applyTargets(actor, r.Targets)
}

// applyTargets writes the categories' crm_targets the settings still lack
// when the import runs; one an admin set in the meantime stays.
func (w importWriter) applyTargets(actor string, targets map[string]sales.CRMTarget) error {
	st := w.st.Data().Settings
	next := map[string]sales.CRMTarget{}
	for k, t := range st.CRMTargets {
		next[k] = t
	}
	added := 0
	for k, t := range targets {
		if _, set := next[k]; !set {
			next[k] = t
			added++
		}
	}
	if added == 0 {
		return nil
	}
	st.CRMTargets = next
	if err := w.st.Apply(actor, fmt.Sprintf("import from Pipedrive: %d deal targets", added), store.Change{Settings: &st}); err != nil {
		return fmt.Errorf("deal targets: %w", err)
	}
	return nil
}
