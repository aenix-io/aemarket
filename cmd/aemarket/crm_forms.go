package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

// stdout receives the commands' reports; a variable for the tests.
var stdout io.Writer = os.Stdout

const crmUsage = `Usage: aemarket crm <command> [flags]

Commands:
  load-forms   load form definitions (YAML) into the data repository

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

const loadFormsUsage = `Usage: aemarket crm load-forms --dir DIR [--dry-run] [flags]

Reads every *.yaml form definition in DIR (as in docs/design/crm.md,
"Forms and submissions"), checks each against the CRM's pipelines, fields
and lists, and writes the valid ones in one commit: a form whose slug is on
record is updated in place, a new slug is added. Every problem is
reported; with any invalid form the command fails after writing the rest.

Environment:
  AEMARKET_GIT_TOKEN   the server's credential for the data repository

Flags:
`

// ErrInvalidForms says some forms were not loaded.
var ErrInvalidForms = errors.New("some forms are invalid and were not loaded")

// readForms reads the form definitions of a directory, by file name.
func readForms(dir string) ([]model.Form, []string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		return nil, nil, err
	}
	yml, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
	paths = append(paths, yml...)
	sort.Strings(paths)
	if len(paths) == 0 {
		return nil, nil, fmt.Errorf("no *.yaml form definitions in %s", dir)
	}
	var fs []model.Form
	var names []string
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, nil, err
		}
		var f model.Form
		dec := yaml.NewDecoder(bytes.NewReader(raw))
		if err := dec.Decode(&f); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
		fs = append(fs, f)
		names = append(names, filepath.Base(p))
	}
	return fs, names, nil
}

func loadForms(args []string, env func(string) string, stderr io.Writer) error {
	fl := flag.NewFlagSet("crm load-forms", flag.ContinueOnError)
	fl.SetOutput(stderr)
	pick := func(k, def string) string {
		if v := strings.TrimSpace(env(k)); v != "" {
			return v
		}
		return def
	}
	dir := fl.String("dir", "", "the directory of form definitions, one *.yaml file per form")
	dryRun := fl.Bool("dry-run", false, "check and report, write nothing")
	repoURL := fl.String("data-repo", pick("AEMARKET_REPO", ""), "the private sales data repository, HTTPS clone URL (AEMARKET_REPO)")
	dataDir := fl.String("data", pick("AEMARKET_DATA", "data"), "where the clone lives (AEMARKET_DATA)")
	committer := fl.String("committer", pick("AEMARKET_COMMITTER", "aemarket <aemarket@localhost>"), "the commits' committer, \"Name <email>\" (AEMARKET_COMMITTER)")
	authorEmail := fl.String("author-email", pick("AEMARKET_AUTHOR_EMAIL", ""), "a commit author's address, {login} replaced (AEMARKET_AUTHOR_EMAIL)")
	actor := fl.String("actor", "tym83", "the login the forms are written as")
	fl.Usage = func() {
		_, _ = fmt.Fprint(stderr, loadFormsUsage)
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fl.Args())
	}
	if *dir == "" {
		return errors.New("--dir is required")
	}
	if strings.TrimSpace(*repoURL) == "" {
		return errors.New("no data repository: set --data-repo or AEMARKET_REPO")
	}
	id, err := parseCommitter(*committer)
	if err != nil {
		return err
	}
	fs, names, err := readForms(*dir)
	if err != nil {
		return err
	}
	opts := gitstore.Options{Committer: id}
	if *authorEmail != "" {
		tpl := *authorEmail
		opts.AuthorEmail = func(login string) string { return strings.ReplaceAll(tpl, "{login}", login) }
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	openCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	st, err := store.Open(openCtx, filepath.Join(*dataDir, "sales"), *gitAuth(strings.TrimSpace(*repoURL), env("AEMARKET_GIT_TOKEN")), opts,
		slog.New(slog.NewTextHandler(stderr, nil)))
	if err != nil {
		return err
	}
	return loadFormsInto(ctx, st, strings.TrimSpace(*actor), fs, names, *dryRun)
}

// loadFormsInto loads the forms through the service, prints the report and
// pushes what it wrote.
func loadFormsInto(ctx context.Context, st *store.Store, actor string, fs []model.Form, names []string, dryRun bool) error {
	svc := service.NewService(st, nil)
	report, err := svc.LoadForms(actor, fs, names, dryRun)
	if err != nil {
		return err
	}
	bad := 0
	for _, r := range report {
		_, _ = fmt.Fprintf(stdout, "%-10s %-48s %s\n", r.Action, r.Slug, r.File)
		if r.Problem != "" {
			bad++
			for _, line := range strings.Split(r.Problem, "\n") {
				_, _ = fmt.Fprintf(stdout, "           %s\n", line)
			}
		}
	}
	if dryRun {
		_, _ = fmt.Fprintln(stdout, "\nDry run: nothing written.")
	} else if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("written, but the push failed (the commits stay in the clone): %w", err)
	}
	if bad > 0 {
		return fmt.Errorf("%w: %d of %d", ErrInvalidForms, bad, len(report))
	}
	return nil
}
