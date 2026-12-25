package project

import (
	"fmt"
	"strings"
)

// Lock takes the home's lock, for a change that another package makes to a
// project folder, and returns the function that releases it.
func (h Home) Lock() (func(), error) { return h.lock() }

// Uncommitted reports whether a path of a project folder has changes that no
// commit holds. A folder that is not a git repository of its own is an error:
// nothing Forma writes there could be committed.
func Uncommitted(dir, path string) (bool, error) {
	if top, err := git(dir, "rev-parse", "--show-toplevel"); err != nil || !sameFile(top, dir) {
		return false, fmt.Errorf("the project folder %s is not a git repository of its own", dir)
	}
	out, err := quietGit(dir, "status", "--porcelain", "--untracked-files=all", "--", path)
	return strings.TrimSpace(out) != "", err
}

// CanCommit fails when git has no identity to commit in a folder with.
func CanCommit(dir string) error { return checkIdentity(dir) }

// Commit makes one commit of what is under the paths of a project folder, and
// of nothing else there. The commit runs no hook and is not signed. It does
// nothing when the paths hold no change.
func Commit(dir, message string, paths ...string) error {
	changed := false
	for _, p := range paths {
		dirty, err := Uncommitted(dir, p)
		if err != nil {
			return err
		}
		changed = changed || dirty
	}
	if !changed {
		return nil
	}
	defer holdSignals()()
	return commit(dir, message, paths...)
}
