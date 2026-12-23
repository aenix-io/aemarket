package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/aenix-io/aemarket/internal/datarepair"
)

const dataUsage = `aemarket data — the files of the data repository

Usage:
  aemarket data repair --repo <path> [--dry-run]

repair rewrites the files with texts that an earlier version wrote wrong
(multi-line texts that start with a space, a tab or an empty line), so that
they hold the text as it was entered. The server reads such files repaired
and lists them on the Status page; this command puts them right in the
repository, in one commit. Run it on a clone and push; the server may stay up:

  git clone <data repository URL> data
  aemarket data repair --repo data --dry-run
  aemarket data repair --repo data
  git -C data push

A file that does not read for another reason is named and left as it is.
`

func runData(args []string, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "repair" {
		_, _ = fmt.Fprint(stderr, dataUsage)
		if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
			return nil
		}
		return fmt.Errorf("unknown data command %q", args[0])
	}
	fs := flag.NewFlagSet("data repair", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "a clone of the data repository: bare, or a working copy without changes")
	dry := fs.Bool("dry-run", false, "report what would change, write nothing")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *repo == "" {
		return errors.New("--repo is required")
	}
	res, err := datarepair.Run(context.Background(), *repo, *dry)
	if err != nil {
		return err
	}
	for _, p := range res.Files {
		_, _ = fmt.Fprintln(stderr, "repaired:", p)
	}
	for _, u := range res.Unread {
		_, _ = fmt.Fprintf(stderr, "does not read: %s: %s\n", u.Path, u.Err)
	}
	what := "repaired in one commit; push it"
	switch {
	case len(res.Files) == 0:
		what = "to repair"
	case *dry:
		what = "would be repaired"
	}
	_, _ = fmt.Fprintf(stderr, "%d files with %d texts %s\n", len(res.Files), res.Strings, what)
	if res.Unsure > 0 {
		_, _ = fmt.Fprintf(stderr, "%d of the texts start with spaces and may have had one empty line before them, which the files do not show\n", res.Unsure)
	}
	if len(res.Unread) > 0 {
		return fmt.Errorf("%d files do not read and were left as they are", len(res.Unread))
	}
	return nil
}
