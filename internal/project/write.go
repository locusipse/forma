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
	var changed []string // git refuses a path that it does not hold and that is not there
	for _, p := range paths {
		dirty, err := Uncommitted(dir, p)
		if err != nil {
			return err
		}
		if dirty {
			changed = append(changed, p)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	defer holdSignals()()
	return commit(dir, message, changed...)
}

// HoldSignals keeps an interrupt from stopping the program between a write of
// another package and its commit, until the function it returns is called.
func HoldSignals() (release func()) { return holdSignals() }
