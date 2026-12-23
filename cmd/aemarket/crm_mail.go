package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/aenix-io/aemarket/internal/pdimport"
	"github.com/aenix-io/aemarket/internal/store"
	sales "github.com/aenix-io/aemarket/pkg/sales"

	"github.com/aenix-io/aeman/pkg/gitstore"
)

const mergeMailUsage = `Usage: aemarket crm merge-mail [--dry-run] [flags]
       aemarket crm merge-mail --undo [--run RUN] [--partial] [--dry-run] [flags]

Finds the conversations that are on record twice, imported from Pipedrive
and synced from Gmail, and makes one thread of each. The Gmail thread stays
and takes over the messages and files only the imported one has, its deal,
company and people, and its Pipedrive id, so a later import adds nothing. It
is shared with the team only when both were. The address of the imported
thread opens the one that stayed.

Two messages are the same when they are in the mail of the same user, have
the same sender, recipients and subject, and are at most two minutes apart.
The Gmail sync and import-pipedrive do the same for the threads they write.

--undo puts back what a run changed (the latest by default), in one commit.
It refuses when a later commit changed one of those files and lists them;
with --partial it undoes the rest.

Environment:
  AEMARKET_GIT_TOKEN   the server's credential for the data repository

Flags:
`

func parseMergeMail(args []string, env func(string) string, stderr io.Writer) (importConfig, error) {
	fs := flag.NewFlagSet("crm merge-mail", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c importConfig
	fs.BoolVar(&c.DryRun, "dry-run", false, "print what would be done, write nothing")
	fs.BoolVar(&c.Undo, "undo", false, "undo a run instead of merging")
	fs.StringVar(&c.Run, "run", "", "with --undo: the run to undo (default: the latest not undone)")
	fs.BoolVar(&c.Partial, "partial", false, "with --undo: undo what later commits did not change, keep the rest")
	fs.StringVar(&c.RepoURL, "data-repo", pickEnv(env, "AEMARKET_REPO", ""), "the private sales data repository, HTTPS clone URL (AEMARKET_REPO)")
	fs.StringVar(&c.DataDir, "data", pickEnv(env, "AEMARKET_DATA", "data"), "where the clone lives (AEMARKET_DATA)")
	committer := fs.String("committer", pickEnv(env, "AEMARKET_COMMITTER", "aemarket <aemarket@localhost>"), "the commits' committer, \"Name <email>\" (AEMARKET_COMMITTER)")
	fs.StringVar(&c.AuthorEmail, "author-email", pickEnv(env, "AEMARKET_AUTHOR_EMAIL", ""), "a commit author's address, {login} replaced (AEMARKET_AUTHOR_EMAIL)")
	fs.StringVar(&c.Options.Actor, "actor", pdimport.DefaultOwner, "the login the merge is written as")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, mergeMailUsage)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() > 0 {
		return c, fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if (c.Run != "" || c.Partial) && !c.Undo {
		return c, errors.New("--run and --partial go with --undo")
	}
	if c.RepoURL = strings.TrimSpace(c.RepoURL); c.RepoURL == "" {
		return c, errors.New("no data repository: set --data-repo or AEMARKET_REPO")
	}
	var err error
	if c.Committer, err = parseCommitter(*committer); err != nil {
		return c, err
	}
	c.GitToken = env("AEMARKET_GIT_TOKEN")
	return c, nil
}

func mergeMail(args []string, env func(string) string, stderr io.Writer) error {
	c, err := parseMergeMail(args, env, stderr)
	if err != nil {
		return err
	}
	opts := gitstore.Options{Committer: c.Committer}
	if c.AuthorEmail != "" {
		tpl := c.AuthorEmail
		opts.AuthorEmail = func(login string) string { return strings.ReplaceAll(tpl, "{login}", login) }
	}
	ctx, stop := signalContext()
	defer stop()
	openCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	st, err := store.Open(openCtx, filepath.Join(c.DataDir, "sales"), *gitAuth(c.RepoURL, c.GitToken), opts, slog.New(slog.NewTextHandler(stderr, nil)))
	if err != nil {
		return err
	}
	if c.Undo {
		u, err := pdimport.PlanMailMergeUndo(storeHistory{st}, c.Run)
		if err != nil {
			return err
		}
		return applyUndo(ctx, st, c, u, pdimport.MailMergeUndoSummary, filepath.Join(c.DataDir, "files"))
	}
	m := sales.PlanMailMerge(st.Data(), nil)
	_, _ = fmt.Fprint(stdout, mailMergeText(m))
	if c.DryRun {
		_, _ = fmt.Fprintln(stdout, "\nDry run: nothing written.")
		return nil
	}
	if m.Empty() {
		return nil
	}
	run := time.Now().UTC().Format("20060102T150405Z")
	if err := st.Apply(c.Options.Actor, pdimport.MailMergeSummary(run, len(m.DeleteThreads)), mailMergeChange(m)); err != nil {
		return err
	}
	if err := st.Sync(ctx); err != nil {
		return fmt.Errorf("written, but the push failed (the commit stays in the clone): %w", err)
	}
	_, _ = fmt.Fprintf(stdout, "\nMerged (run %s; undo with --undo --run %s).\n", run, run)
	return nil
}

func mailMergeChange(m sales.MailMerge) store.Change {
	return store.Change{CRM: store.CRMChange{Mail: m.Threads, Files: m.Files, DeleteMail: m.DeleteThreads, DeleteFiles: m.DeleteFiles}}
}

// mailMergeText is the report: counts, and the ids of the Gmail threads
// without a second record.
func mailMergeText(m sales.MailMerge) string {
	var b strings.Builder
	p := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format+"\n", args...) }
	p("Imported threads to merge into Gmail ones: %d", len(m.DeleteThreads))
	p("Gmail threads that change: %d", len(m.Threads))
	p("Messages on record twice: %d; messages only the imported threads have, moved: %d", m.Messages, m.Added)
	p("Files moved or joined: %d; second records of the same bytes, removed: %d", len(m.Files), len(m.DeleteFiles))
	p("Gmail threads without an imported record: %d", len(m.Unmatched))
	for _, id := range m.Unmatched {
		p("  %s", id)
	}
	return b.String()
}
