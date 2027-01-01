package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/patch"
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

// AtHead reads a file as the last commit of a project folder holds it, and
// gives patch.Sum of it. The sum is patch.None when the commit does not hold the
// file, or the folder has no commit yet.
func AtHead(dir, file string) (content []byte, sum string, err error) {
	if !hasCommit(dir) {
		return nil, patch.None, nil
	}
	entry, err := quietGit(dir, "ls-tree", "HEAD", "--", file)
	if err != nil || entry == "" {
		return nil, patch.None, err
	}
	// not git(), which trims the line ends of what it reads
	if content, err = GitCommand(dir, "cat-file", "blob", "HEAD:"+file).Output(); err != nil {
		return nil, "", fmt.Errorf("git in %s: read %s of the last commit: %w", dir, file, err)
	}
	return content, patch.Sum(content), nil
}

// WasCommitted reports whether a commit behind the last one brought a file to
// this content, or removed it for patch.None.
func WasCommitted(dir, file, sum string) bool {
	find := "--find-object=" + sum
	if sum == patch.None {
		find = "--diff-filter=D"
	}
	// git refuses to look for an object that the repository never held
	out, err := quietGit(dir, "log", "-1", "--format=%H", "--no-renames", find, "HEAD", "--", file)
	return err == nil && out != ""
}

func hasCommit(dir string) bool {
	_, err := quietGit(dir, "rev-parse", "--quiet", "--verify", "HEAD")
	return err == nil
}

// Differs reports whether a file of a project folder is not as the last commit
// holds it: changed, added or removed. No ignore pattern hides it.
func Differs(dir, file string) (bool, error) {
	var entry string
	if hasCommit(dir) {
		var err error
		if entry, err = quietGit(dir, "ls-tree", "HEAD", "--", file); err != nil {
			return false, err
		}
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

// Differing are the files that Differs reports of, with the same few git
// processes however many there are.
func Differing(dir string, files []string) ([]string, error) {
	held := map[string]string{} // by name: the hash in the last commit
	if hasCommit(dir) {
		list, err := quietGit(dir, "ls-tree", "-r", "-z", "HEAD")
		if err != nil {
			return nil, err
		}
		for _, entry := range strings.Split(list, "\x00") {
			about, file, found := strings.Cut(entry, "\t")
			if fields := strings.Fields(about); found && len(fields) == 3 {
				held[file] = fields[2]
			}
		}
	}
	var changed, both []string // both: on disk and in the commit
	for _, file := range files {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(file)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			if held[file] != "" {
				changed = append(changed, file)
			}
		case err != nil:
			return nil, err
		case held[file] == "":
			changed = append(changed, file)
		case strings.ContainsAny(file, "\n\""):
			// Not a name to give git on a line of its own.
			differs, err := Differs(dir, file)
			if err != nil {
				return nil, err
			}
			if differs {
				changed = append(changed, file)
			}
		default:
			both = append(both, file)
		}
	}
	if len(both) == 0 {
		return changed, nil
	}
	cmd := GitCommand(dir, "-c", "core.fsmonitor=false", "hash-object", "--stdin-paths")
	cmd.Stdin = strings.NewReader(strings.Join(both, "\n") + "\n")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git in %s: read what is on disk: %w", dir, err)
	}
	now := strings.Fields(string(out))
	if len(now) != len(both) {
		return nil, fmt.Errorf("git in %s: read what is on disk: %d answers for %d files", dir, len(now), len(both))
	}
	for i, file := range both {
		if now[i] != held[file] {
			changed = append(changed, file)
		}
	}
	return changed, nil
}

// StagedVersions are the files under a path of a folder of which the index holds
// a version that neither the last commit nor the disk does, with that version.
func StagedVersions(dir, path string) (map[string][]byte, error) {
	out, err := GitCommand(dir, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=no", "--", path).Output()
	if err != nil {
		return nil, fmt.Errorf("git in %s: list what is staged: %w", dir, err)
	}
	staged := map[string][]byte{}
	for _, entry := range strings.Split(string(out), "\x00") {
		// the index against the commit, then the disk against the index
		if len(entry) > 3 && strings.IndexByte("AM", entry[0]) >= 0 && strings.IndexByte("MD", entry[1]) >= 0 {
			file := entry[3:]
			if staged[file], err = GitCommand(dir, "cat-file", "blob", ":"+file).Output(); err != nil {
				return nil, fmt.Errorf("git in %s: read what is staged of %s: %w", dir, file, err)
			}
		}
	}
	return staged, nil
}

// CommitFiles makes one commit of exactly these files of a project folder, each
// named as it is, whatever an ignore file says of it, and fails unless the
// commit then holds every one of them as it is on disk. It does nothing when
// none differs.
func CommitFiles(dir, message string, files ...string) error {
	if err := ownRepository(dir); err != nil {
		return err
	}
	changed, err := Differing(dir, files)
	if err != nil {
		return err
	}
	var there, gone []string
	for _, f := range changed {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			there = append(there, f)
		} else {
			gone = append(gone, f)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	if err := InProgress(dir); err != nil {
		return err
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
	if left, err := Differing(dir, changed); err != nil {
		return err
	} else if len(left) > 0 {
		return fmt.Errorf("the commit in %s does not hold %s", dir, left[0])
	}
	return nil
}

// HoldSignals keeps an interrupt from stopping the program between a write of
// another package and its commit, until the function it returns is called.
func HoldSignals() (release func()) { return holdSignals() }

// InProgress fails while a merge, a cherry-pick or a revert is in progress in a
// folder: git commits no chosen files then, and what is staged would go into the
// person's own commit.
func InProgress(dir string) error {
	for ref, what := range map[string]string{"MERGE_HEAD": "a merge", "CHERRY_PICK_HEAD": "a cherry-pick", "REVERT_HEAD": "a revert"} {
		if _, err := quietGit(dir, "rev-parse", "--quiet", "--verify", ref); err == nil {
			return fmt.Errorf("%s is in progress in %s: finish it first (resolve what conflicts, then git commit)", what, dir)
		}
	}
	return nil
}

// UncommittedFiles are the files under a path of a folder that the last commit
// does not hold as they are: changed, added or removed.
func UncommittedFiles(dir, path string) ([]string, error) {
	out, err := GitCommand(dir, "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all", "--ignored", "--", path).Output()
	if err != nil {
		return nil, fmt.Errorf("git in %s: list what is not committed: %w", dir, err)
	}
	var files []string
	for _, entry := range strings.Split(string(out), "\x00") {
		if len(entry) > 3 {
			files = append(files, entry[3:])
		}
	}
	return files, nil
}

// CommitsOf are the last commits that changed a file or folder, the latest
// first, at most limit.
func CommitsOf(dir, path string, limit int) ([]string, error) {
	if !hasCommit(dir) {
		return nil, nil
	}
	out, err := quietGit(dir, "--literal-pathspecs", "log", fmt.Sprintf("-%d", limit), "--format=%H", "--no-renames", "HEAD", "--", path)
	return strings.Fields(out), err
}

// LastCommitOf is the last commit that changed a file or folder, "" when none
// did.
func LastCommitOf(dir, path string) (string, error) {
	if !hasCommit(dir) {
		return "", nil
	}
	return quietGit(dir, "--literal-pathspecs", "log", "-1", "--format=%H", "--no-renames", "HEAD", "--", path)
}
