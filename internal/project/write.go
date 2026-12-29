package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Lock takes the home's lock, for a change that another package makes to a
// project folder, and returns the function that releases it.
func (h Home) Lock() (func(), error) { return h.lock() }

// Uncommitted reports whether a path of a project folder has changes that no
// commit holds. A folder that is not a git repository of its own is an error:
// nothing Forma writes there could be committed.
func Uncommitted(dir, path string) (bool, error) {
	if err := ownRepository(dir); err != nil {
		return false, err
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

// AtHead returns a file as the last commit of a project folder holds it, and
// whether it holds it.
func AtHead(dir, file string) (string, bool, error) {
	entry, err := quietGit(dir, "ls-tree", "HEAD", "--", file)
	if err != nil || entry == "" {
		return "", false, err
	}
	content, err := quietGit(dir, "cat-file", "blob", "HEAD:"+file)
	return content, err == nil, err
}

// Differs reports whether a file of a project folder is not as the last commit
// holds it: changed, added or removed. No ignore pattern hides it.
func Differs(dir, file string) (bool, error) {
	entry, err := quietGit(dir, "ls-tree", "HEAD", "--", file)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(file))); errors.Is(err, fs.ErrNotExist) {
		return entry != "", nil
	} else if err != nil {
		return false, err
	}
	if entry == "" {
		return true, nil
	}
	now, err := quietGit(dir, "hash-object", "--", file)
	held := strings.Fields(entry) // mode, type, hash, name
	return err == nil && (len(held) < 3 || held[2] != now), err
}

// CommitFiles makes one commit of exactly these files of a project folder, each
// named as it is, whatever an ignore file says of it, and fails unless the
// commit then holds every one of them as it is on disk. It does nothing when
// none differs.
func CommitFiles(dir, message string, files ...string) error {
	if err := ownRepository(dir); err != nil {
		return err
	}
	var changed, there, gone []string
	for _, f := range files {
		differs, err := Differs(dir, f)
		if err != nil {
			return err
		}
		if !differs {
			continue
		}
		changed = append(changed, f)
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			there = append(there, f)
		} else {
			gone = append(gone, f)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	// git commits no chosen files then, and what is staged would go into the
	// person's own commit.
	for ref, what := range map[string]string{"MERGE_HEAD": "a merge", "CHERRY_PICK_HEAD": "a cherry-pick"} {
		if _, err := quietGit(dir, "rev-parse", "--quiet", "--verify", ref); err == nil {
			return fmt.Errorf("%s is in progress in %s: finish it first (resolve what conflicts, then git commit)", what, dir)
		}
	}
	defer holdSignals()()
	if len(gone) > 0 {
		if _, err := quietGit(dir, append([]string{"rm", "--cached", "--quiet", "--ignore-unmatch", "--"}, gone...)...); err != nil {
			return err
		}
	}
	if len(there) > 0 {
		if _, err := quietGit(dir, append([]string{"add", "-f", "--"}, there...)...); err != nil {
			return err
		}
	}
	if _, err := quietGit(dir, append([]string{"commit", "--quiet", "--no-verify", "--no-gpg-sign", "-m", message, "--"}, changed...)...); err != nil {
		return err
	}
	for _, f := range changed {
		if differs, err := Differs(dir, f); err != nil {
			return err
		} else if differs {
			return fmt.Errorf("the commit in %s does not hold %s", dir, f)
		}
	}
	return nil
}

// HoldSignals keeps an interrupt from stopping the program between a write of
// another package and its commit, until the function it returns is called.
func HoldSignals() (release func()) { return holdSignals() }
