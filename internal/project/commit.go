package project

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
)

// Forma commits what it writes in a project folder, and nothing else that is
// there. These commits run no hook and are not signed, so that neither can
// stop or hang a command.

// quietGit runs git in a project folder with no hook or signing. The identity is the configured one: git may not guess it.
func quietGit(dir string, args ...string) (string, error) {
	return git(dir, append([]string{
		"-c", "user.useConfigOnly=true",
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "commit.gpgsign=false",
		"-c", "maintenance.auto=false",
		"-c", "gc.auto=0",
	}, args...)...)
}

// holdSignals keeps an interrupt from stopping the program between a write and
// its commit and the record of its path: the command finishes instead. git runs
// in a process group of its own, so a terminal's interrupt does not reach it.
func holdSignals() (release func()) {
	held := make(chan os.Signal, 1)
	signal.Notify(held, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	return func() { signal.Stop(held) }
}

// checkCommitted fails when the manifest names a repository that its last
// commit does not: a write that was stopped before its commit, or a person's
// edit. A folder with no committed manifest has nothing to compare with.
func (p stored) checkCommitted(name string) error {
	if top, err := git(p.dir, "rev-parse", "--show-toplevel"); err != nil || !sameFile(top, p.dir) {
		return nil
	}
	src, err := quietGit(p.dir, "cat-file", "blob", "HEAD:"+ManifestFile)
	if err != nil {
		return nil
	}
	var head manifest
	if json.Unmarshal([]byte(src), &head) != nil || (stored{p.dir, head}).has(name) {
		return nil
	}
	return fmt.Errorf("%s names the repository %s in a change that is not committed: commit or restore it, then run the command again",
		filepath.Join(p.dir, ManifestFile), name)
}

// checkIdentity fails when git in dir has no identity to commit with.
func checkIdentity(dir string) error {
	for _, v := range []string{"GIT_AUTHOR_IDENT", "GIT_COMMITTER_IDENT"} {
		if _, err := quietGit(dir, "var", v); err != nil {
			return fmt.Errorf("git has no identity to commit with. Set one with\n"+
				"  git config --global user.name \"Your Name\"\n"+
				"  git config --global user.email you@example.com\n%w", err)
		}
	}
	return nil
}

// commit makes one commit of the files, which are relative to dir. What else
// is changed or staged there stays as it is.
func commit(dir, message string, files ...string) error {
	// -f: the person's ignore patterns do not apply to what Forma writes.
	if _, err := quietGit(dir, append([]string{"add", "-f", "--"}, files...)...); err != nil {
		return err
	}
	_, err := quietGit(dir, append([]string{"commit", "--quiet", "--no-verify", "--no-gpg-sign", "-m", message, "--"}, files...)...)
	return err
}

// unstage puts the index entry of a file back to that of HEAD.
func unstage(dir, file string) error {
	_, err := quietGit(dir, "reset", "--quiet", "HEAD", "--", file)
	return err
}

// readyToCommit fails when a change of file in the project folder cannot be
// committed alone: the folder is not a repository of its own, the file holds a
// change of someone else's, staged or not, or git has no identity.
func readyToCommit(dir, file string) error {
	// Without this, git would commit to a repository around the home.
	if top, err := git(dir, "rev-parse", "--show-toplevel"); err != nil || !sameFile(top, dir) {
		return fmt.Errorf("the project folder %s is not a git repository of its own", dir)
	}
	head, err := quietGit(dir, "rev-parse", "--verify", "--quiet", "HEAD:"+file)
	clean := err == nil
	if clean {
		now, err := quietGit(dir, "hash-object", "--", file)
		if err != nil {
			return err
		}
		_, staged := quietGit(dir, "diff", "--cached", "--quiet", "HEAD", "--", file)
		clean = now == head && staged == nil
	}
	if !clean {
		return fmt.Errorf("%s has changes that are not committed: commit or restore it, then run the command again", filepath.Join(dir, file))
	}
	return checkIdentity(dir)
}
