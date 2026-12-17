package contentbridge

import (
	"path/filepath"
	"strings"
)

// Relocate finds a file the data names that is no longer where it was:
// a project folder moved into a group folder (~/projects/aenix-content
// became ~/projects/aenix-marketing/aenix-content), so the same path one
// folder deeper under projectsDir is the file. It returns p when p is a
// file, the one match one level deeper when there is exactly one, and ""
// otherwise (no match, several, or p outside projectsDir).
func Relocate(projectsDir, p string) string {
	if p == "" {
		return ""
	}
	if isFile(p) {
		return p
	}
	if projectsDir == "" {
		return ""
	}
	rel, err := filepath.Rel(projectsDir, p)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return ""
	}
	matches, err := filepath.Glob(filepath.Join(projectsDir, "*", globEscape(rel)))
	if err != nil {
		return ""
	}
	var files []string
	for _, m := range matches {
		if isFile(m) {
			files = append(files, m)
		}
	}
	if len(files) != 1 {
		return ""
	}
	return files[0]
}

// globEscape makes a path match itself in filepath.Glob.
func globEscape(p string) string {
	r := strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`)
	return r.Replace(p)
}
