// Package datarepair rewrites the files of the data repository that hold
// strings an earlier version wrote wrong (pkg/platform/yamlsafe), in one
// commit on the current branch. The server reads such files repaired, and
// each is put right when its record is next written; this does all at once.
package datarepair

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
)

// Result is what Run found and did.
type Result struct {
	// Files are the files with damage it recovered, Strings how many
	// strings in them; of those Unsure may have started with one more line
	// break, which the file no longer shows.
	Files   []string
	Strings int
	Unsure  int
	// Unread are the files that do not parse and are left as they are.
	Unread []Unread
}

// Unread is a file that does not parse.
type Unread struct {
	Path string
	Err  string
}

type file struct {
	mode, oid, path string
	data            []byte
}

func git(ctx context.Context, repo string, stdin io.Reader, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", repo}, args...)...) //nolint:gosec // git, on the repository the operator names
	var out, errb bytes.Buffer
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// Run repairs the repository's current branch: a bare clone, or a working
// copy without changes. dryRun only reports.
func Run(ctx context.Context, repo string, dryRun bool) (Result, error) {
	var res Result
	bare, err := git(ctx, repo, nil, "rev-parse", "--is-bare-repository")
	if err != nil {
		return res, err
	}
	isBare := strings.TrimSpace(string(bare)) == "true"
	if !isBare && !dryRun {
		if st, err := git(ctx, repo, nil, "status", "--porcelain"); err != nil {
			return res, err
		} else if len(st) > 0 {
			return res, errors.New("the working copy has changes: commit or discard them first")
		}
	}
	files, err := list(ctx, repo)
	if err != nil {
		return res, err
	}
	var fixes []file
	err = read(ctx, repo, files, func(f file) {
		fixed, rep := yamlsafe.Repair(f.data)
		var n yaml.Node
		if err := yaml.Unmarshal(fixed, &n); err != nil {
			res.Unread = append(res.Unread, Unread{Path: f.path, Err: err.Error()})
			return
		}
		if rep.Strings == 0 {
			return
		}
		res.Files = append(res.Files, f.path)
		res.Strings += rep.Strings
		res.Unsure += rep.Unsure
		f.data = fixed
		fixes = append(fixes, f)
	})
	if err != nil || dryRun || len(fixes) == 0 {
		return res, err
	}
	if err := commit(ctx, repo, fixes); err != nil {
		return res, err
	}
	if !isBare {
		_, err = git(ctx, repo, nil, "reset", "--hard", "--quiet", "HEAD")
	}
	return res, err
}

// list is the YAML files at the head.
func list(ctx context.Context, repo string) ([]file, error) {
	raw, err := git(ctx, repo, nil, "ls-tree", "-r", "-z", "--full-tree", "HEAD")
	if err != nil {
		return nil, err
	}
	var out []file
	for _, line := range strings.Split(string(raw), "\x00") {
		meta, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if ok && len(f) == 3 && f[1] == "blob" && strings.HasSuffix(path, ".yaml") {
			out = append(out, file{mode: f[0], oid: f[2], path: path})
		}
	}
	return out, nil
}

// read passes each file with its contents to fn.
func read(ctx context.Context, repo string, files []file, fn func(file)) error {
	var ids strings.Builder
	for _, f := range files {
		ids.WriteString(f.oid + "\n")
	}
	raw, err := git(ctx, repo, strings.NewReader(ids.String()), "cat-file", "--batch")
	if err != nil {
		return err
	}
	rd := bufio.NewReader(bytes.NewReader(raw))
	for _, f := range files {
		head, err := rd.ReadString('\n')
		if err != nil {
			return err
		}
		parts := strings.Fields(head) // <id> blob <size>
		if len(parts) != 3 {
			return fmt.Errorf("git cat-file: %s: %s", f.path, strings.TrimSpace(head))
		}
		n, err := strconv.Atoi(parts[2])
		if err != nil {
			return err
		}
		f.data = make([]byte, n+1) // and a line break
		if _, err := io.ReadFull(rd, f.data); err != nil {
			return err
		}
		f.data = f.data[:n]
		fn(f)
	}
	return nil
}

// commit writes the files as one commit on the current branch.
func commit(ctx context.Context, repo string, files []file) error {
	raw, err := git(ctx, repo, nil, "symbolic-ref", "HEAD")
	if err != nil {
		return err
	}
	ref := strings.TrimSpace(string(raw))
	msg := fmt.Sprintf("sales: repair the text of %d files\n", len(files))
	var in bytes.Buffer
	fmt.Fprintf(&in, "commit %s\ncommitter aemarket <aemarket@localhost> now\ndata %d\n%sfrom %s^0\n", ref, len(msg), msg, ref)
	for _, f := range files {
		if strings.ContainsAny(f.path, "\n\"") {
			return fmt.Errorf("the path %q cannot be written", f.path)
		}
		fmt.Fprintf(&in, "M %s inline %s\ndata %d\n", f.mode, f.path, len(f.data))
		in.Write(f.data)
		in.WriteByte('\n')
	}
	in.WriteString("done\n")
	_, err = git(ctx, repo, &in, "fast-import", "--quiet", "--done", "--date-format=now")
	return err
}
