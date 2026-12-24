package gitdb

import (
	"bytes"
	"os"
	"path/filepath"

	"github.com/go-git/go-git/v5/config"

	"github.com/aenix-io/aemarket/pkg/platform/durable"
)

// gitSettings are what system git must do in a repository of ours: the
// deployment's git repack in the clone and the data repository, and a push
// received by git itself.
//
//   - core.fsync=all: by default git leaves loose objects and refs to the
//     file system, and a push of a few objects is unpacked into loose ones.
//   - receive.unpackLimit=1: a received push stays one pack, synced whole.
var gitSettings = []struct{ section, key, value string }{
	{"core", "fsync", "all"},
	{"receive", "unpackLimit", "1"},
}

// configureGit adds the settings to the repository's config file. One that
// is set already, to whatever value, is the operator's and stays.
func configureGit(dir string) error {
	path := filepath.Join(dir, "config")
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	raw, err := os.ReadFile(path) //nolint:gosec // the repository's own config
	if err != nil {
		return err
	}
	cfg, err := config.ReadConfig(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	var add []byte
	for _, s := range gitSettings {
		if !cfg.Raw.Section(s.section).HasOption(s.key) {
			add = append(add, "["+s.section+"]\n\t"+s.key+" = "+s.value+"\n"...)
		}
	}
	if len(add) == 0 {
		return nil
	}
	if len(raw) > 0 && raw[len(raw)-1] != '\n' {
		raw = append(raw, '\n')
	}
	return durable.WriteFile(path, append(raw, add...), fi.Mode().Perm())
}

// localRepo is the repository directory of a remote on the local disk: the
// path itself when it is bare, its .git directory otherwise; "" for a
// remote that is elsewhere.
func localRepo(url string) string {
	p := localPath(url)
	if p == "" {
		return ""
	}
	for _, dir := range []string{p, filepath.Join(p, ".git")} {
		if _, err := os.Stat(filepath.Join(dir, "config")); err == nil {
			return dir
		}
	}
	return ""
}
