package gitdb

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// go-git's own ways to the files of a commit hide a failed read: the
// iterator of Tree.Files ends, as if after the last file, at a directory it
// cannot read, and Commit.File answers "file not found" for a file whose
// objects are missing. A repository with a hole then looks like a smaller
// one. WalkFiles and File report the failure.

// WalkFiles calls fn for every file under the tree, with File.Name set to
// its path from there, and stops at the first error, its own or fn's.
func WalkFiles(tree *object.Tree, fn func(*object.File) error) error {
	return walkFiles(tree, "", fn)
}

func walkFiles(tree *object.Tree, base string, fn func(*object.File) error) error {
	for i := range tree.Entries {
		e := &tree.Entries[i]
		name := base + e.Name
		switch e.Mode {
		case filemode.Submodule:
		case filemode.Dir:
			sub, err := subtree(tree, e, name)
			if err != nil {
				return err
			}
			if err := walkFiles(sub, name+"/", fn); err != nil {
				return err
			}
		default:
			f, err := tree.TreeEntryFile(e)
			if err != nil {
				return fmt.Errorf("read the file %s (%s): %w", name, e.Hash, err)
			}
			f.Name = name
			if err := fn(f); err != nil {
				return err
			}
		}
	}
	return nil
}

// File is the file at the slash-separated path p in the commit. The error
// is object.ErrFileNotFound only when the commit has no such file.
func File(c *object.Commit, p string) (*object.File, error) {
	tree, err := c.Tree()
	if err != nil {
		return nil, err
	}
	name := p
	for {
		part, rest, more := strings.Cut(name, "/")
		// Looking up one name reads no object, so a failure here is a name
		// that is not in the tree.
		e, err := tree.FindEntry(part)
		if err != nil || more != (e.Mode == filemode.Dir) || e.Mode == filemode.Submodule {
			return nil, object.ErrFileNotFound
		}
		if !more {
			f, err := tree.TreeEntryFile(e)
			if err != nil {
				return nil, fmt.Errorf("read the file %s (%s): %w", p, e.Hash, err)
			}
			f.Name = p
			return f, nil
		}
		if tree, err = subtree(tree, e, p[:len(p)-len(rest)-1]); err != nil {
			return nil, err
		}
		name = rest
	}
}

// subtree reads the directory e of tree; name is its path, for the error.
func subtree(tree *object.Tree, e *object.TreeEntry, name string) (*object.Tree, error) {
	sub, err := tree.Tree(e.Name)
	if errors.Is(err, object.ErrDirectoryNotFound) {
		// The entry is there, so it is the object that is missing.
		err = plumbing.ErrObjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read the directory %s (%s): %w", name, e.Hash, err)
	}
	return sub, nil
}
