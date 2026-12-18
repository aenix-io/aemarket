package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/pkg/platform/blobstore"
	"github.com/aenix-io/aemarket/internal/contentbridge"
	"github.com/aenix-io/aemarket/internal/service"
	"github.com/aenix-io/aemarket/internal/store"
	"github.com/aenix-io/aemarket/pkg/content"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

const contentCmdUsage = `Usage: aemarket content <command> [flags]

Commands:
  import   find the articles of the project folders and the projects
           dashboard and write them into the data repository
  sync     mirror the articles' texts and pictures between a running
           aemarket and the project folders

Run "aemarket content <command> -h" for the flags.
`

// runContentCmd runs the content subcommands.
func runContentCmd(args []string, env func(string) string, stderr io.Writer) error {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, contentCmdUsage)
		return nil
	}
	var err error
	switch args[0] {
	case "import":
		err = contentImport(args[1:], env, stderr)
	case "sync":
		err = contentSync(args[1:], env, stderr)
	case "help", "-h", "--help":
		_, _ = fmt.Fprint(stderr, contentCmdUsage)
		return nil
	default:
		_, _ = fmt.Fprint(stderr, contentCmdUsage)
		return fmt.Errorf("unknown content command %q", args[0])
	}
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	return err
}

const contentImportUsage = `Usage: aemarket content import [--dry-run] [flags]

Finds the articles the projects dashboard lists: those of its registry
docs.json, with their comments and publications; the open items of the
"Статьи" section of every project's BACKLOG.md, and the steps of "Дальше"
and "Ждёт" that name an article; and the article files written in the
last week that no roadmap names. The projects are the memory records with
a home: folder, less the deleted, the closed and the hidden ones. Each article keeps the
dashboard's id, its project folder, its Russian, English and OpenNet files
as its versions and mirror paths, and the pictures its texts name, stored
in the files directory. Running it again adds only what is new: versions,
pictures, comments and publications already in aemarket are kept as they
are. Everything is written in one commit.

Environment:
  AEMARKET_GIT_TOKEN   the server's credential for the data repository

Flags:
`

func contentImport(args []string, env func(string) string, stderr io.Writer) error {
	fl := flag.NewFlagSet("content import", flag.ContinueOnError)
	fl.SetOutput(stderr)
	home, _ := os.UserHomeDir()
	homeDir := fl.String("home", home, "the owner's home folder: ~ in the roadmaps means it")
	projects := fl.String("projects", "", "the project folders; default <home>/projects")
	memory := fl.String("memory", "", "the project records (project_*.md); default <home>/.claude/projects/-<home with dashes>/memory")
	registry := fl.String("registry", "", "the projects dashboard's article registry; default <home>/.claude-dashboard/docs.json, \"none\" to skip")
	dashState := fl.String("dashboard-state", "", "the projects dashboard's state, for its hidden project cards; default <home>/.claude-dashboard/state.json, \"none\" to skip")
	dryRun := fl.Bool("dry-run", false, "find and report, write nothing")
	repoURL := fl.String("data-repo", pickEnv(env, "AEMARKET_REPO", ""), "the private sales data repository, clone URL or path (AEMARKET_REPO)")
	dataDir := fl.String("data", pickEnv(env, "AEMARKET_DATA", "data"), "where the clone lives (AEMARKET_DATA)")
	filesDir := fl.String("files-dir", pickEnv(env, "AEMARKET_FILES_DIR", ""), "where the file bytes live; default <data>/files (AEMARKET_FILES_DIR)")
	committer := fl.String("committer", pickEnv(env, "AEMARKET_COMMITTER", "aemarket <aemarket@localhost>"), "the commits' committer, \"Name <email>\" (AEMARKET_COMMITTER)")
	actor := fl.String("actor", "tym83", "the login the articles are written as")
	fl.Usage = func() {
		_, _ = fmt.Fprint(stderr, contentImportUsage)
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fl.Args())
	}
	if strings.TrimSpace(*repoURL) == "" {
		return errors.New("no data repository: set --data-repo or AEMARKET_REPO")
	}
	src := contentSources(*homeDir, *projects, *memory, *registry, *dashState)
	if *filesDir == "" {
		*filesDir = filepath.Join(*dataDir, "files")
	}
	id, err := parseCommitter(*committer)
	if err != nil {
		return err
	}
	ctx, stop := signalContext()
	defer stop()
	openCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	st, err := store.Open(openCtx, filepath.Join(*dataDir, "sales"), *gitAuth(strings.TrimSpace(*repoURL), env("AEMARKET_GIT_TOKEN")),
		gitstore.Options{Committer: id}, slog.New(slog.NewTextHandler(stderr, nil)))
	if err != nil {
		return err
	}
	blobs, err := blobstore.New(*filesDir)
	if err != nil {
		return err
	}
	return importContentInto(ctx, st, blobs, src, strings.TrimSpace(*actor), *dryRun, stderr)
}

// contentSources fills the default places from the home folder.
func contentSources(home, projects, memory, registry, state string) contentbridge.Sources {
	if projects == "" {
		projects = filepath.Join(home, "projects")
	}
	if memory == "" {
		memory = filepath.Join(home, ".claude", "projects", strings.ReplaceAll(home, string(filepath.Separator), "-"), "memory")
	}
	switch registry {
	case "":
		registry = filepath.Join(home, ".claude-dashboard", "docs.json")
	case "none":
		registry = ""
	}
	switch state {
	case "":
		state = filepath.Join(home, ".claude-dashboard", "state.json")
	case "none":
		state = ""
	}
	return contentbridge.Sources{Home: home, ProjectsDir: projects, MemoryDir: memory, Registry: registry, State: state}
}

// importContentInto finds the articles, stores their pictures, writes the
// articles and pushes the commit.
func importContentInto(ctx context.Context, st *store.Store, blobs *blobstore.Store, src contentbridge.Sources, actor string, dryRun bool, stderr io.Writer) error {
	found, warns, err := src.Discover()
	if err != nil {
		return err
	}
	if !dryRun {
		warns = append(warns, contentbridge.StorePictures(found, blobs)...)
	}
	arts := make([]content.Article, 0, len(found))
	for _, f := range found {
		arts = append(arts, f.Article)
		_, _ = fmt.Fprintf(stdout, "%-16s %-9s %-24s %s\n", f.Article.ID, stageLabel(f.Article.Stage), f.Article.Project, f.Article.ShownTitle())
	}
	for _, w := range warns {
		_, _ = fmt.Fprintf(stderr, "warning: %s: %s\n", w.Where, w.What)
	}
	svc := service.NewService(st, nil)
	svc.Files = blobs
	rep, err := svc.ImportArticles(actor, arts, dryRun)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "\nFound %d articles: %d new, %d updated, %d unchanged.\n", len(arts), len(rep.Created), len(rep.Updated), len(rep.Same))
	if dryRun {
		_, _ = fmt.Fprintln(stdout, "Dry run: nothing written.")
		return nil
	}
	if len(rep.Created)+len(rep.Updated) == 0 {
		return nil
	}
	if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("written, but the push failed (the commit stays in the clone): %w", err)
	}
	return nil
}

func stageLabel(s content.Stage) string {
	if s == "" {
		return "-"
	}
	return string(s)
}

const contentSyncUsage = `Usage: aemarket content sync --url URL [--once] [flags]

Mirrors the articles of a running aemarket and their files in the project
folders. A version changed only in aemarket is written to its file; one
changed only in the file is saved to aemarket from the hash it had; when
both changed, the file's version is kept next to it as
<name>.local-<time>.md, aemarket's is written to the file, and the article
gets a comment that names the conflict. Pictures a text names are
downloaded or uploaded. Nothing is deleted on either side. The state of the
last round is kept in --state.

The token is the bearer token of aemarket's OAuth, the one MCP clients use
(aemarket-ops/login.mjs writes it to .mcp-token).

Environment:
  AEMARKET_CONTENT_TOKEN   the token, instead of --token-file

Flags:
`

func contentSync(args []string, env func(string) string, stderr io.Writer) error {
	fl := flag.NewFlagSet("content sync", flag.ContinueOnError)
	fl.SetOutput(stderr)
	home, _ := os.UserHomeDir()
	base := fl.String("url", pickEnv(env, "AEMARKET_URL", ""), "the aemarket address, e.g. https://aemarket.example.com (AEMARKET_URL)")
	tokenFile := fl.String("token-file", "", "a file with the bearer token")
	statePath := fl.String("state", filepath.Join(home, ".config", "aemarket", "content-sync.json"), "where the sync keeps what both sides looked like")
	once := fl.Bool("once", false, "do one round and exit")
	every := fl.Duration("interval", time.Minute, "the pause between rounds")
	projects := fl.String("projects", filepath.Join(home, "projects"), "the project folders, where a mirror file that moved into a group folder is looked for")
	fl.Usage = func() {
		_, _ = fmt.Fprint(stderr, contentSyncUsage)
		fl.PrintDefaults()
	}
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fl.Args())
	}
	if strings.TrimSpace(*base) == "" {
		return errors.New("no aemarket address: set --url or AEMARKET_URL")
	}
	token := strings.TrimSpace(env("AEMARKET_CONTENT_TOKEN"))
	if *tokenFile != "" {
		raw, err := os.ReadFile(*tokenFile)
		if err != nil {
			return err
		}
		token = strings.TrimSpace(string(raw))
	}
	if token == "" {
		return errors.New("no token: set --token-file or AEMARKET_CONTENT_TOKEN (log in with aemarket-ops/login.mjs)")
	}
	ctx, stop := signalContext()
	defer stop()
	sy := contentbridge.Syncer{Client: &contentbridge.Client{Base: strings.TrimSpace(*base), Token: token}, ProjectsDir: *projects}
	return syncLoop(ctx, sy, *statePath, *once, *every, stderr)
}

// syncLoop runs sync rounds until ctx ends, or one with once; a failed
// round is reported and the next one tries again.
func syncLoop(ctx context.Context, sy contentbridge.Syncer, statePath string, once bool, every time.Duration, stderr io.Writer) error {
	for {
		err := syncRound(ctx, sy, statePath)
		if once {
			return err
		}
		if err != nil {
			_, _ = fmt.Fprintln(stderr, "aemarket content sync:", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(every):
		}
	}
}

func syncRound(ctx context.Context, sy contentbridge.Syncer, statePath string) error {
	st, err := contentbridge.LoadState(statePath)
	if err != nil {
		return err
	}
	acts, runErr := sy.Run(ctx, &st)
	for _, a := range acts {
		line := fmt.Sprintf("%-16s %-8s %-15s %s", a.Article, a.Lang, a.What, a.File)
		if a.Detail != "" {
			line += " (" + a.Detail + ")"
		}
		_, _ = fmt.Fprintln(stdout, line)
	}
	if err := st.Save(statePath); err != nil {
		return errors.Join(runErr, err)
	}
	return runErr
}
