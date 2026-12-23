// Package gdpr rewrites the history of the data repository after people
// were erased on a data subject request. Erasing (POST
// /api/people/{id}/erase) removes the person from the current data and
// keeps a hashed suppression with the source "erase:<id>"; the earlier
// commits still hold the old files. Purge replays every commit through
// git fast-export and fast-import: it drops the erased people's own files,
// replaces their addresses (found by the suppression hash) and names in
// every file and commit message with "[erased]", and leaves everything else
// as it was. Every commit id after the first touched one changes, so every
// clone and backup must be replaced (docs/design/crm.md, "Data subject
// requests").
package gdpr

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/aenix-io/aemarket/pkg/platform/yamlsafe"
	"github.com/aenix-io/aemarket/pkg/sales"
)

// Mark replaces an erased address or name.
const Mark = "[erased]"

// Erased is what Purge removes: the hashes of the erased addresses, the
// erased people's ids (their files go) and their names (replaced in text).
type Erased struct {
	Hashes map[string]bool
	IDs    []string
	Names  []string
}

// Empty reports nothing to purge.
func (e Erased) Empty() bool { return len(e.Hashes) == 0 && len(e.IDs) == 0 }

var emailRe = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9\-]+(?:\.[A-Za-z0-9\-]+)+`)

// Scrub replaces the erased addresses and names in a text.
func (e Erased) Scrub(b []byte) []byte {
	out := emailRe.ReplaceAllFunc(b, func(m []byte) []byte {
		if e.Hashes[sales.HashEmail(strings.ToLower(string(m)))] {
			return []byte(Mark)
		}
		return m
	})
	for _, n := range e.Names {
		if len([]rune(n)) < 4 {
			continue // too short to replace without hitting other words
		}
		out = bytes.ReplaceAll(out, []byte(n), []byte(Mark))
	}
	return out
}

// Drops reports a path of an erased person's own record.
func (e Erased) Drops(path string) bool {
	p := strings.Trim(path, `"`)
	for _, id := range e.IDs {
		if p == "people/"+id+".yaml" {
			return true
		}
	}
	return false
}

// Filter copies a git fast-export stream to w: blob and commit-message
// data scrubbed, the erased people's files dropped from the commits. It
// counts the blobs and messages it changed.
func (e Erased) Filter(r io.Reader, w io.Writer) (int, error) {
	return filter(r, w, func(_ string, data []byte) []byte { return e.Scrub(data) }, e.Drops)
}

// filter copies a git fast-export stream to w. scrub gets the data of each
// blob, with its object id when the stream has them (--show-original-ids),
// and of each message, with an empty id; drops names the files to leave out
// of the commits.
func filter(r io.Reader, w io.Writer, scrub func(oid string, data []byte) []byte, drops func(path string) bool) (int, error) {
	br := bufio.NewReaderSize(r, 1<<20)
	bw := bufio.NewWriterSize(w, 1<<20)
	changed := 0
	blob, oid := false, ""
	for {
		line, err := br.ReadString('\n')
		if err == io.EOF && line == "" {
			break
		}
		if err != nil && err != io.EOF {
			return changed, err
		}
		switch {
		case line == "blob\n":
			blob, oid = true, ""
			if _, werr := bw.WriteString(line); werr != nil {
				return changed, werr
			}
		case blob && strings.HasPrefix(line, "original-oid "):
			// fast-import has no use for it.
			oid = strings.TrimSpace(strings.TrimPrefix(line, "original-oid "))
		case strings.HasPrefix(line, "data "):
			n, perr := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "data ")))
			if perr != nil {
				return changed, fmt.Errorf("fast-export: a data line %q is not a byte count", strings.TrimSpace(line))
			}
			buf := make([]byte, n)
			if _, err := io.ReadFull(br, buf); err != nil {
				return changed, err
			}
			out := scrub(oid, buf)
			blob, oid = false, ""
			if !bytes.Equal(out, buf) {
				changed++
			}
			if _, werr := fmt.Fprintf(bw, "data %d\n", len(out)); werr != nil {
				return changed, werr
			}
			if _, werr := bw.Write(out); werr != nil {
				return changed, werr
			}
		case strings.HasPrefix(line, "M "):
			// M <mode> <dataref> <path>
			parts := strings.SplitN(strings.TrimSuffix(line, "\n"), " ", 4)
			if len(parts) == 4 && drops(parts[3]) {
				continue
			}
			if _, werr := bw.WriteString(line); werr != nil {
				return changed, werr
			}
		default:
			if _, werr := bw.WriteString(line); werr != nil {
				return changed, werr
			}
		}
		if err == io.EOF {
			break
		}
	}
	return changed, bw.Flush()
}

// suppressionsFile is crm/suppressions.yaml.
type suppressionsFile struct {
	Suppressions []sales.Suppression `yaml:"suppressions"`
}

// git runs a git command in the repository.
func git(ctx context.Context, repo string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repo
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return out.Bytes(), fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// hasObject reports whether rev names an object in the repository.
func hasObject(ctx context.Context, repo, rev string) bool {
	cmd := exec.CommandContext(ctx, "git", "cat-file", "-e", rev)
	cmd.Dir = repo
	return cmd.Run() == nil
}

// Collect reads the erased people from the repository's HEAD: the
// suppressions with the reason erased, and each person's name from the
// last version of their file in the history.
func Collect(ctx context.Context, repo string) (Erased, error) {
	e := Erased{Hashes: map[string]bool{}}
	const list = "HEAD:crm/suppressions.yaml"
	if !hasObject(ctx, repo, list) {
		return e, nil // no suppression list: nobody was erased
	}
	raw, err := git(ctx, repo, "show", list)
	if err != nil {
		return e, err
	}
	var f suppressionsFile
	if err := yamlsafe.Unmarshal(raw, &f); err != nil {
		return e, fmt.Errorf("crm/suppressions.yaml: %w", err)
	}
	for _, s := range f.Suppressions {
		if s.Reason != sales.SuppressErased || s.Hash == "" {
			continue
		}
		e.Hashes[s.Hash] = true
		id, ok := strings.CutPrefix(s.Source, "erase:")
		if !ok || id == "" || strings.ContainsAny(id, "/\\ \n") {
			continue
		}
		e.IDs = append(e.IDs, id)
		path := "people/" + id + ".yaml"
		last, err := git(ctx, repo, "rev-list", "-n", "1", "--all", "--", path)
		if err != nil || len(bytes.TrimSpace(last)) == 0 {
			continue
		}
		old, err := git(ctx, repo, "show", strings.TrimSpace(string(last))+"^:"+path)
		if err != nil {
			continue
		}
		var p struct {
			Name  string `yaml:"name"`
			Email string `yaml:"email"`
		}
		if yamlsafe.Unmarshal(old, &p) == nil {
			if n := strings.TrimSpace(p.Name); n != "" {
				e.Names = append(e.Names, n)
			}
		}
	}
	return e, nil
}

// Result is what Purge did.
type Result struct {
	People  int `json:"people"`
	Changed int `json:"changed"`
}

// Purge rewrites every ref of the repository (a bare clone or a working
// copy with no uncommitted changes) without the erased data, then expires
// the reflogs and prunes the old objects. dryRun only collects and counts.
func Purge(ctx context.Context, repo string, dryRun bool) (Result, error) {
	e, err := Collect(ctx, repo)
	if err != nil {
		return Result{}, err
	}
	res := Result{People: len(e.IDs)}
	if e.Empty() {
		return res, nil
	}
	res.Changed, err = rewrite(ctx, repo, dryRun, e.Filter)
	return res, err
}

// rewrite replays every ref of the repository through a filter of its
// fast-export stream, then expires the reflogs and prunes the old objects;
// it returns the filter's count. dryRun only runs the filter.
func rewrite(ctx context.Context, repo string, dryRun bool, filter func(io.Reader, io.Writer) (int, error)) (int, error) {
	exp := exec.CommandContext(ctx, "git", "-C", repo, "fast-export", "--all", "--signed-tags=strip", "--tag-of-filtered-object=rewrite", "--reencode=yes", "--show-original-ids")
	stream, err := exp.StdoutPipe()
	if err != nil {
		return 0, err
	}
	var expErr bytes.Buffer
	exp.Stderr = &expErr
	if err := exp.Start(); err != nil {
		return 0, err
	}
	if dryRun {
		n, ferr := filter(stream, io.Discard)
		return n, errors.Join(ferr, waitErr(exp.Wait(), &expErr))
	}
	imp := exec.CommandContext(ctx, "git", "-C", repo, "fast-import", "--force", "--quiet")
	in, err := imp.StdinPipe()
	if err != nil {
		return 0, err
	}
	var impErr bytes.Buffer
	imp.Stderr = &impErr
	if err := imp.Start(); err != nil {
		return 0, err
	}
	n, ferr := filter(stream, in)
	_ = in.Close()
	werr := exp.Wait()
	ierr := imp.Wait()
	if err := errors.Join(ferr, waitErr(werr, &expErr), waitErr(ierr, &impErr)); err != nil {
		return n, err
	}
	if _, err := git(ctx, repo, "reflog", "expire", "--expire=now", "--all"); err != nil {
		return n, err
	}
	if _, err := git(ctx, repo, "gc", "--prune=now", "--quiet"); err != nil {
		return n, err
	}
	// A working copy's files follow the rewritten HEAD.
	if out, err := git(ctx, repo, "rev-parse", "--is-bare-repository"); err == nil && strings.TrimSpace(string(out)) == "false" {
		if _, err := git(ctx, repo, "reset", "--hard", "--quiet", "HEAD"); err != nil {
			return n, err
		}
	}
	return n, nil
}

func waitErr(err error, stderr *bytes.Buffer) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
}
