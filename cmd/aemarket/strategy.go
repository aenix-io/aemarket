package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/aenix-io/aemarket/internal/store"
	model "github.com/aenix-io/aemarket/pkg/sales"
)

const strategyUsage = `aemarket strategy — the company's strategy for a year

Usage:
  aemarket strategy check --plan <plan.yaml>
  aemarket strategy import --repo <path> --plan <plan.yaml> [--text <strategy.md>] [--actor <login>]

check reads a plan file and lists its problems with their lines.

import writes a year's plan and its text into a clone of the data repository
as one commit, after checking the plan; the year is the plan's own. Run it on
a clone and push; the server may stay up:

  git clone <data repository URL> data
  aemarket strategy import --repo data --plan plan.yaml --text strategy.md --actor <login>
  git -C data push

An administrator can do the same on the Plan tab of the Strategy section.
`

func runStrategy(args []string, stderr io.Writer) error {
	if len(args) == 0 || (args[0] != "import" && args[0] != "check") {
		_, _ = fmt.Fprint(stderr, strategyUsage)
		if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
			return nil
		}
		return fmt.Errorf("unknown strategy command %q", args[0])
	}
	fs := flag.NewFlagSet("strategy "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	planFile := fs.String("plan", "", "the plan file, YAML")
	repo, textFile, actor := new(string), new(string), new(string)
	if args[0] == "import" {
		repo = fs.String("repo", "", "a clone of the data repository: bare, or a working copy without changes")
		textFile = fs.String("text", "", "the strategy's text, Markdown")
		actor = fs.String("actor", "", "the login the commit is made by")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if *planFile == "" {
		return errors.New("--plan is required")
	}
	raw, err := os.ReadFile(*planFile) //nolint:gosec // the file the operator names
	if err != nil {
		return err
	}
	plan, err := model.ParseStrategyPlan(raw)
	if e, bad := model.AsStrategyInvalid(err); bad {
		for _, p := range e.Problems {
			at := p.Path
			if p.Line > 0 {
				at = fmt.Sprintf("line %d, %s", p.Line, p.Path)
			}
			_, _ = fmt.Fprintf(stderr, "%s: %s\n", at, p.Detail)
		}
		return fmt.Errorf("the plan has %d problems; nothing is written", len(e.Problems))
	} else if err != nil {
		return err
	}
	if args[0] == "check" {
		_, _ = fmt.Fprintf(stderr, "the plan of %d reads without problems\n", plan.Year)
		return nil
	}
	if *repo == "" {
		return errors.New("--repo is required")
	}
	files := map[string][]byte{store.StrategyPath(plan.Year, store.StrategyPlanFile): raw}
	if *textFile != "" {
		text, err := os.ReadFile(*textFile) //nolint:gosec // the file the operator names
		if err != nil {
			return err
		}
		files[store.StrategyPath(plan.Year, store.StrategyTextFile)] = text
	}
	if err := commitFiles(context.Background(), *repo, fmt.Sprintf("strategy %d: import the plan and the text", plan.Year), *actor, files); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stderr, "the strategy of %d is written in one commit; push it\n", plan.Year)
	return nil
}

func gitIn(ctx context.Context, repo string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...) //nolint:gosec // git, on the repository the operator names
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// commitFiles writes files as one commit on the repository's current
// branch, with the actor trailer the server's own commits carry.
func commitFiles(ctx context.Context, repo, summary, actor string, files map[string][]byte) error {
	bare, err := gitIn(ctx, repo, nil, "rev-parse", "--is-bare-repository")
	if err != nil {
		return err
	}
	isBare := strings.TrimSpace(string(bare)) == "true"
	if !isBare {
		if st, err := gitIn(ctx, repo, nil, "status", "--porcelain"); err != nil {
			return err
		} else if len(st) > 0 {
			return errors.New("the working copy has changes: commit or discard them first")
		}
	}
	raw, err := gitIn(ctx, repo, nil, "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	ref := strings.TrimSpace(string(raw))
	from := ""
	if _, err := gitIn(ctx, repo, nil, "rev-parse", "--verify", "--quiet", ref); err == nil {
		from = "from " + ref + "^0\n"
	}
	msg := "sales: " + summary + "\n\nAeman-Action: sales\n"
	if actor = strings.TrimSpace(actor); actor != "" {
		if strings.ContainsAny(actor, "\r\n") {
			return errors.New("the actor is one line")
		}
		msg += "Aeman-Actor: " + actor + "\n"
	}
	var in bytes.Buffer
	fmt.Fprintf(&in, "commit %s\ncommitter aemarket <aemarket@localhost> now\ndata %d\n%s%s", ref, len(msg), msg, from)
	for p, data := range files {
		if strings.ContainsAny(p, "\n\"") {
			return fmt.Errorf("the path %q cannot be written", p)
		}
		fmt.Fprintf(&in, "M 100644 inline %s\ndata %d\n", p, len(data))
		in.Write(data)
		in.WriteByte('\n')
	}
	in.WriteString("done\n")
	if _, err := gitIn(ctx, repo, &in, "fast-import", "--quiet", "--done", "--date-format=now"); err != nil {
		return err
	}
	if !isBare {
		_, err = gitIn(ctx, repo, nil, "reset", "--hard", "--quiet", "HEAD")
	}
	return err
}
