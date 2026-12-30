package project

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// ErrNoRepository is a directory that is in no Git repository.
var ErrNoRepository = errors.New("not in a git repository")

// errNoGit is git that did not run at all, so nothing is known of a folder.
var errNoGit = errors.New("git cannot be run")

// ownRepository fails unless dir is the top of a repository: without this, git
// would answer for a repository around it.
func ownRepository(dir string) error {
	top, err := git(dir, "rev-parse", "--show-toplevel")
	// git runs with LC_ALL=C, so these words are the same everywhere. Any other
	// failure says nothing of the folder.
	if err != nil && !strings.Contains(err.Error(), "not a git repository") {
		return fmt.Errorf("git failed: %w", err)
	}
	if err != nil || !sameFile(top, dir) {
		return fmt.Errorf("the project folder %s is not a git repository of its own", dir)
	}
	return nil
}

// A repository is what git says about the repository a directory is in.
type repository struct {
	root   string // its main working tree, links resolved; a bare one's folder
	common string // the Git directory its working trees share: its identity
}

// The inherited GIT_* variables that git keeps: they say who commits and
// where the configuration is. The others may name another repository or index,
// as those a hook sets do.
var keptVariables = []string{
	"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL",
	"GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM",
}

// GitCommand is git run in dir, with none of the inherited variables that
// could name another repository. It takes dir's settings of GiveGitUsers.
func GitCommand(dir string, args ...string) *exec.Cmd {
	user, ok := givenFor(dir)
	options := []string{"-C", dir}
	if ok && user.Ignore != "" {
		options = append(options, "-c", "core.excludesFile="+user.Ignore)
	}
	if ok && user.DefaultBranch != "" {
		options = append(options, "-c", "init.defaultBranch="+user.DefaultBranch)
	}
	cmd := exec.Command("git", append(options, args...)...)
	for _, v := range os.Environ() {
		if name, _, _ := strings.Cut(v, "="); !strings.HasPrefix(name, "GIT_") || slices.Contains(keptVariables, name) {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(append(cmd.Env, user.variables()...), "LC_ALL=C")
	// See holdSignals.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// git runs git in dir.
func git(dir string, args ...string) (string, error) {
	cmd := GitCommand(dir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var ran *exec.ExitError
		if !errors.As(err, &ran) {
			return "", fmt.Errorf("%w: %w", errNoGit, err)
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			err = errors.New(msg)
		}
		return "", fmt.Errorf("git in %s: %w", dir, err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// resolve returns the absolute path of a directory with links resolved.
func resolve(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs, err = filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}
	return abs, nil
}

func sameFile(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

// locate finds the repository dir is in. A linked worktree belongs to its main
// repository; a submodule is a repository of its own.
func locate(dir string) (repository, error) {
	dir, err := resolve(dir)
	if err != nil {
		return repository{}, err
	}
	out, err := git(dir, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return repository{}, fmt.Errorf("%s: %w", dir, ErrNoRepository)
		}
		return repository{}, err
	}
	gitDir, common, ok := strings.Cut(out, "\n")
	if !ok {
		return repository{}, fmt.Errorf("git in %s: unexpected answer %q", dir, out)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return repository{}, err
	}
	linked := !sameFile(gitDir, common)
	top, topErr := git(dir, "rev-parse", "--show-toplevel") // fails outside a working tree
	root := ""
	switch {
	case !linked && topErr == nil:
		root = top
	case filepath.Base(common) == ".git":
		root = filepath.Dir(common)
	default:
		if w, err := git(common, "config", "--file", filepath.Join(common, "config"), "--get", "core.worktree"); err == nil {
			if !filepath.IsAbs(w) {
				w = filepath.Join(common, w)
			}
			root = w
		} else if bare, _ := git(common, "config", "--file", filepath.Join(common, "config"), "--get", "core.bare"); bare == "true" || topErr != nil {
			root = common
		} else {
			root = top // the main working tree of a separate Git directory is not recorded
		}
	}
	root, err = resolve(root)
	if err != nil {
		return repository{}, err
	}
	return repository{root: root, common: common}, nil
}

// at returns the repository whose folder is path. ok is false when path is
// gone or is no longer the folder of a repository.
func at(path string) (repository, bool) {
	if path == "" {
		return repository{}, false
	}
	r, err := locate(path)
	if err != nil || !sameFile(r.root, path) {
		return repository{}, false
	}
	return r, true
}

func (r repository) is(other repository) bool { return sameFile(r.common, other.common) }

// name is the folder name of the repository.
func (r repository) name() string {
	base := filepath.Base(r.root)
	if base == ".git" || base == ".bare" {
		return filepath.Base(filepath.Dir(r.root))
	}
	if sameFile(r.root, r.common) { // a bare repository
		return strings.TrimSuffix(base, ".git")
	}
	return base
}

// remote is the URL of origin as a manifest may hold it, or "".
func (r repository) remote() string {
	url, err := git(r.root, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	return publicRemote(url)
}

// ReadGit runs a git command that only reads, in a repository that may
// configure anything: no program it names is started, nothing is fetched and no
// index is refreshed. It returns what git wrote, as it is.
func ReadGit(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	cmd := GitCommand(dir, append([]string{"--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false",
		"-c", "log.showSignature=false"}, args...)...)
	cmd.Env = append(cmd.Env, "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: %w", errNoGit, err)
	}
	stop := context.AfterFunc(ctx, func() { _ = cmd.Process.Kill() })
	defer stop()
	if err := cmd.Wait(); err != nil {
		return out.Bytes(), fmt.Errorf("git in %s: %w: %s", dir, err, strings.TrimSpace(said.String()))
	}
	return out.Bytes(), nil
}
