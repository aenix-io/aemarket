package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/aenix-io/aemarket/internal/gdpr"
)

const gdprUsage = `aemarket gdpr — data subject requests on the data repository

Usage:
  aemarket gdpr purge --repo <path> [--dry-run]

purge rewrites the whole history of the data repository without the people
erased on a data subject request (the "Erase person" action, which leaves a
hashed suppression with the source erase:<id>). Their own files leave every
commit; their addresses and names become "[erased]" in every file and commit
message. Run it on a mirror clone with the server stopped:

  git clone --mirror <data repository URL> data.git
  aemarket gdpr purge --repo data.git
  git -C data.git push --force --mirror

Every commit id changes from the first commit that held the person's data.
Afterwards replace every clone (the server's --data directory included),
and delete or rewrite the backups made before the purge (bundles, the
backup repository): they still hold the erased data.
`

func runGDPR(args []string, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "purge" {
		_, _ = fmt.Fprint(stderr, gdprUsage)
		if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
			return nil
		}
		return fmt.Errorf("unknown gdpr command %q", args[0])
	}
	fs := flag.NewFlagSet("gdpr purge", flag.ContinueOnError)
	fs.SetOutput(stderr)
	repo := fs.String("repo", "", "the data repository to rewrite: a mirror clone, or a working copy without changes")
	dry := fs.Bool("dry-run", false, "count what would change, rewrite nothing")
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *repo == "" {
		return errors.New("--repo is required")
	}
	res, err := gdpr.Purge(context.Background(), *repo, *dry)
	if err != nil {
		return err
	}
	switch {
	case res.People == 0:
		_, _ = fmt.Fprintln(stderr, "nobody was erased: the history is left as it is")
	case *dry:
		_, _ = fmt.Fprintf(stderr, "%d erased people; %d blobs and commit messages would change\n", res.People, res.Changed)
	default:
		_, _ = fmt.Fprintf(stderr, "%d erased people purged; %d blobs and commit messages changed. Push with --force --mirror and replace every clone and backup.\n", res.People, res.Changed)
	}
	return nil
}
