package build

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

// BranchPrefix starts the name of every branch a build writes.
const BranchPrefix = "forma/build-"

// A Repo is a code repository on this machine, by the folder of its main
// working tree. What git does here runs no hook and signs nothing.
type Repo struct{ Dir string }

// A ConflictError is work that does not merge with what the branch holds.
type ConflictError struct{ Files []string }

func (e *ConflictError) Error() string {
	return "it does not merge with what the branch holds: " + strings.Join(e.Files, ", ")
}

func (r Repo) command(dir string, env []string, args ...string) (string, int, error) {
	cmd := project.GitCommandOf(r.Dir, dir, append([]string{
		"-c", "user.useConfigOnly=true",
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "commit.gpgsign=false",
		"-c", "maintenance.auto=false",
		"-c", "gc.auto=0",
	}, args...)...)
	cmd.Env = append(cmd.Env, env...)
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	err := cmd.Run()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		if msg := strings.TrimSpace(said.String()); msg != "" {
			err = errors.New(msg)
		}
		err = fmt.Errorf("git %s in %s: %w", args[0], dir, err)
	}
	return strings.TrimRight(out.String(), "\r\n"), code, err
}

func (r Repo) git(args ...string) (string, error) {
	out, _, err := r.command(r.Dir, nil, args...)
	return out, err
}

// Commit is the commit a name stands for.
func (r Repo) Commit(name string) (string, error) {
	return r.git("rev-parse", "--verify", name+"^{commit}")
}

// Head is the commit that is checked out in the person's working tree.
func (r Repo) Head() (string, error) { return r.git("rev-parse", "--verify", "HEAD^{commit}") }

// Changed is how many files of the person's working tree are not committed.
func (r Repo) Changed() (int, error) {
	out, err := r.git("status", "--porcelain", "--untracked-files=normal")
	if err != nil || out == "" {
		return 0, err
	}
	return len(strings.Split(out, "\n")), nil
}

// CanCommit fails when git has no identity to commit with.
func (r Repo) CanCommit() error { return project.CanCommit(r.Dir) }

// Tip is the commit of a branch, or "" when there is none.
func (r Repo) Tip(branch string) (string, error) {
	out, code, err := r.command(r.Dir, nil, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if code == 1 {
		return "", nil
	}
	return out, err
}

// Contains reports whether the commit of is in the history of in.
func (r Repo) Contains(in, of string) (bool, error) {
	_, code, err := r.command(r.Dir, nil, "merge-base", "--is-ancestor", of, in)
	if code == 1 {
		return false, nil
	}
	return err == nil, err
}

// Left is the latest build branch when it holds commits that what is checked
// out lacks and a build does not go on from, or "".
func (r Repo) Left(last int, from string) (string, error) {
	if last == 0 || from != "" {
		return "", nil
	}
	name := BranchPrefix + strconv.Itoa(last)
	head, err := r.Head()
	if err != nil {
		return "", err
	}
	tip, err := r.Tip(name)
	if err != nil || tip == "" {
		return "", err
	}
	held, err := r.Contains(head, tip)
	if err != nil || held {
		return "", err
	}
	return name, nil
}

// numbers is the numbers of the build branches, the lowest first.
func (r Repo) numbers() ([]int, error) {
	out, err := r.git("for-each-ref", "--format=%(refname:strip=2)", "refs/heads/"+BranchPrefix+"*")
	if err != nil {
		return nil, err
	}
	var numbers []int
	for _, name := range strings.Fields(out) {
		if n, err := strconv.Atoi(strings.TrimPrefix(name, BranchPrefix)); err == nil && n > 0 {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	return numbers, nil
}

// Last is the highest number of a build branch, or 0.
func (r Repo) Last() (int, error) {
	numbers, err := r.numbers()
	if err != nil || len(numbers) == 0 {
		return 0, err
	}
	return numbers[len(numbers)-1], nil
}

// Base is the commit a new build branch starts from: the latest build branch
// that holds all that is checked out, so that what was built and is not merged
// yet is built on, and HEAD otherwise. from is that branch, or "". last is the
// highest number of a build branch.
func (r Repo) Base() (commit, from string, last int, err error) {
	head, err := r.Head()
	if err != nil {
		return "", "", 0, err
	}
	numbers, err := r.numbers()
	if err != nil {
		return "", "", 0, err
	}
	if len(numbers) == 0 {
		return head, "", 0, nil
	}
	last = numbers[len(numbers)-1]
	for i := len(numbers) - 1; i >= 0; i-- {
		name := BranchPrefix + strconv.Itoa(numbers[i])
		tip, err := r.Tip(name)
		if err != nil {
			return "", "", 0, err
		}
		if ok, err := r.Contains(tip, head); err != nil {
			return "", "", 0, err
		} else if ok && tip != head {
			return tip, name, last, nil
		}
	}
	return head, "", last, nil
}

// A Built is what the commits that built a unit say of it. Key, Commit and
// Results are of the latest.
type Built struct {
	Key     string         `json:"-"`
	Commit  string         `json:"commit"`
	Amended bool           `json:"amended"` // the latest commit's tree is not the one the build committed
	Files   []string       `json:"files"`   // every file a build of the unit added, changed or removed
	Read    []string       `json:"read"`    // what the judge of the latest was given, by name
	Undone  []string       `json:"undone"`  // files of those whose change is gone again
	Results []store.Result `json:"results"` // pass and skip
	earlier []string       // the commits of its builds before, the latest first
}

// NoBuild is the record of a unit that no commit built.
func NoBuild() Built {
	return Built{Files: []string{}, Read: []string{}, Undone: []string{}, Results: []store.Result{}}
}

// How a unit stands against the commits that built it.
const (
	StateBuilt   = "built"
	StateChanged = "changed" // it was built as it no longer is
	StateUndone  = "undone"  // its code was removed or reverted
	StateNever   = "never"
)

// State says how u stands against the records Records read.
func (u *Unit) State(records map[string]Built) string {
	switch r, had := records[u.ID]; {
	case had && r.Key == u.Key && len(r.Undone) == 0:
		return StateBuilt
	case had && r.Key == u.Key:
		return StateUndone
	case had:
		return StateChanged
	}
	return StateNever
}

// The trailers of a build's commit.
const (
	unitTrailer = "Forma-Unit: "
	keyTrailer  = "Forma-Key: "
	evalTrailer = "Forma-Eval: "
	treeTrailer = "Forma-Tree: "
	readTrailer = "Forma-Judged: " // a quoted name of a file the judge was given
)

// Tree is the tree of a commit.
func (r Repo) Tree(commit string) (string, error) {
	return r.git("rev-parse", "--verify", commit+"^{tree}")
}

// Diff is the files that differ between two commits or trees, each with git's
// letter for how: A, M, D or T.
func (r Repo) Diff(from, to string) (map[string]string, error) {
	list, err := r.diff(from, to)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, c := range list {
		out[c.path] = c.status
	}
	return out, nil
}

type change struct{ path, mode, status string }

func (r Repo) diff(from, to string) ([]change, error) {
	out, err := r.git("diff-tree", "-r", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, err
	}
	// ":<mode> <mode> <object> <object> <letter>", NUL, the name, NUL.
	parts := strings.Split(out, "\x00")
	var list []change
	for i := 0; i+1 < len(parts); i += 2 {
		if fields := strings.Fields(parts[i]); len(fields) == 5 {
			list = append(list, change{path: parts[i+1], mode: fields[1], status: fields[4]})
		}
	}
	return list, nil
}

// wrote reads the commits that built a unit, the latest first: every file they
// added, changed or removed, and those of them whose change is gone at tip, or
// is as it was before. What the latest build of a file did is what counts, and
// a change that was gone already when the unit was last built is not held
// against it.
func (r Repo) wrote(commits []string, tip string) (files, undone []string, err error) {
	seen := map[string]bool{}
	for i, commit := range commits {
		made, err := r.diff(commit+"^", commit)
		if err != nil {
			return nil, nil, err
		}
		since, err := r.Diff(commit, tip)
		if err != nil {
			return nil, nil, err
		}
		before, err := r.Diff(commit+"^", tip)
		if err != nil {
			return nil, nil, err
		}
		var atLatest, beforeAtLatest map[string]string
		if i > 0 {
			if atLatest, err = r.Diff(commit, commits[0]); err != nil {
				return nil, nil, err
			}
			if beforeAtLatest, err = r.Diff(commit+"^", commits[0]); err != nil {
				return nil, nil, err
			}
		}
		for _, c := range made {
			if seen[c.path] {
				continue
			}
			seen[c.path] = true
			files = append(files, c.path)
			if c.status == "D" || i > 0 && (atLatest[c.path] == "D" || beforeAtLatest[c.path] == "") {
				continue
			}
			if how, ok := since[c.path]; ok && (how == "D" || before[c.path] == "") {
				undone = append(undone, c.path)
			}
		}
	}
	return files, undone, nil
}

// Records reads, by unit ID, the builds of each unit in the history of a
// commit, and what of them is undone there.
func (r Repo) Records(tip string) (map[string]Built, error) {
	out, err := r.git("log", "--no-show-signature", "--grep=^"+unitTrailer, "--format=%x1e%H %T%n%B", tip, "--")
	if err != nil {
		return nil, err
	}
	records := map[string]Built{}
	for _, entry := range strings.Split(out, "\x1e") {
		lines := strings.Split(entry, "\n")
		commit, tree, _ := strings.Cut(lines[0], " ")
		b, unit, built := NoBuild(), "", ""
		b.Commit = commit
		for _, l := range lines[1:] {
			if v, ok := strings.CutPrefix(l, unitTrailer); ok {
				unit = v
			} else if v, ok := strings.CutPrefix(l, keyTrailer); ok {
				b.Key = v
			} else if v, ok := strings.CutPrefix(l, treeTrailer); ok {
				built = v
			} else if v, ok := strings.CutPrefix(l, readTrailer); ok {
				if name, err := strconv.Unquote(v); err == nil {
					b.Read = append(b.Read, name)
				}
			} else if v, ok := strings.CutPrefix(l, evalTrailer); ok {
				id, status, _ := strings.Cut(v, " ")
				if status == store.StatusPass || status == store.StatusSkip {
					b.Results = append(b.Results, store.Result{ID: id, Status: status})
				}
			}
		}
		b.Amended = built != tree
		if latest, newer := records[unit]; newer {
			latest.earlier = append(latest.earlier, b.Commit)
			records[unit] = latest
		} else if unit != "" {
			records[unit] = b
		}
	}
	for unit, b := range records {
		files, undone, err := r.wrote(append([]string{b.Commit}, b.earlier...), tip)
		if err != nil {
			return nil, err
		}
		b.Files, b.Undone = append(b.Files, files...), append(b.Undone, undone...)
		records[unit] = b
	}
	return records, nil
}

// A Worktree is one working tree of a repository.
type Worktree struct {
	Path   string
	Head   string // the commit that is checked out
	Branch string // "" when detached
	Main   bool
}

// Worktrees lists the working trees, the person's first.
func (r Repo) Worktrees() ([]Worktree, error) {
	out, err := r.git("worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	var list []Worktree
	for _, l := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			list = append(list, Worktree{Path: p, Main: len(list) == 0})
		} else if h, ok := strings.CutPrefix(l, "HEAD "); ok && len(list) > 0 {
			list[len(list)-1].Head = h
		} else if b, ok := strings.CutPrefix(l, "branch refs/heads/"); ok && len(list) > 0 {
			list[len(list)-1].Branch = b
		}
	}
	return list, nil
}

// Linked is the working tree at dir that is not the person's and holds no
// branch.
func (r Repo) Linked(dir string) (Worktree, error) {
	list, err := r.Worktrees()
	if err != nil {
		return Worktree{}, err
	}
	want, err := os.Stat(dir)
	if err != nil {
		return Worktree{}, err
	}
	for _, w := range list {
		if have, err := os.Stat(w.Path); err == nil && os.SameFile(want, have) {
			if w.Main || w.Branch != "" {
				break
			}
			return w, nil
		}
	}
	return Worktree{}, fmt.Errorf("%s is no detached worktree of %s", dir, r.Dir)
}

// Branch makes the build branch at base when there is none, and returns its
// tip. A branch that is checked out, or that does not continue base, is
// refused.
func (r Repo) Branch(name, base string) (string, error) {
	list, err := r.Worktrees()
	if err != nil {
		return "", err
	}
	for _, w := range list {
		if w.Branch == name {
			return "", fmt.Errorf("%s is checked out in %s: check out another branch there", name, w.Path)
		}
	}
	tip, err := r.Tip(name)
	if err != nil {
		return "", err
	}
	if tip == "" {
		// The empty old value: only when there is no such branch.
		if _, err := r.git("update-ref", "refs/heads/"+name, base, ""); err != nil {
			return "", err
		}
		return base, nil
	}
	if ok, err := r.Contains(tip, base); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("%s is there already and does not continue %s", name, base)
	}
	return tip, nil
}

// AddWorktree checks a commit out, detached, in a new folder.
func (r Repo) AddWorktree(dir, commit string) error {
	r.RemoveWorktree(dir)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		return err
	}
	_, err := r.git("worktree", "add", "--quiet", "--force", "--detach", dir, commit)
	return err
}

// RemoveWorktree removes a working tree a build made, with what is in it. One
// that is not there is no error.
func (r Repo) RemoveWorktree(dir string) error {
	// Twice forced: one that was cut off while it was added is locked.
	_, _ = r.git("worktree", "remove", "--force", "--force", dir)
	return os.RemoveAll(dir)
}

// Snapshot writes the files of a working tree as a tree object: base with what
// is changed, added and removed there. Ignored files are left out. The index is
// a file of its own, and the .git of the folder is not read. files are those
// that differ from base.
func (r Repo) Snapshot(dir, base string) (tree string, files []string, err error) {
	common, err := r.git("rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", nil, err
	}
	temp, err := os.MkdirTemp("", "forma-build-*")
	if err != nil {
		return "", nil, err
	}
	defer os.RemoveAll(temp)
	env := []string{"GIT_INDEX_FILE=" + filepath.Join(temp, "index")}
	in := func(args ...string) (string, error) {
		out, _, err := r.command(dir, env, append([]string{"--git-dir=" + common, "--work-tree=" + dir}, args...)...)
		return out, err
	}
	if _, err := in("read-tree", base); err != nil {
		return "", nil, err
	}
	if _, err := in("add", "-A"); err != nil {
		return "", nil, err
	}
	if tree, err = in("write-tree"); err != nil {
		return "", nil, err
	}
	list, err := r.diff(base, tree)
	if err != nil {
		return "", nil, err
	}
	files = []string{}
	for _, c := range list {
		if c.mode == "160000" {
			return "", nil, fmt.Errorf("%s is a repository inside the repository, which a build does not commit", c.path)
		}
		files = append(files, c.path)
	}
	return tree, files, nil
}

// Merge is the tree of the branch's tip with the change from base to tree.
func (r Repo) Merge(base, tip, tree string) (string, error) {
	if tip == base {
		return tree, nil
	}
	theirs, err := r.git("commit-tree", tree, "-p", base, "-m", "work")
	if err != nil {
		return "", err
	}
	out, code, err := r.command(r.Dir, nil, "merge-tree", "--write-tree", "--name-only", "--no-messages", "-z", "--merge-base="+base, tip, theirs)
	// The tree, then the names of what conflicts, each ended by a NUL.
	parts := strings.Split(strings.TrimRight(out, "\x00"), "\x00")
	if code == 1 {
		return "", &ConflictError{Files: parts[1:]}
	}
	return parts[0], err
}

// CommitTree makes a commit that no branch names yet.
func (r Repo) CommitTree(tree, parent, message string) (string, error) {
	return r.git("commit-tree", tree, "-p", parent, "-m", message)
}

// Move sets a branch from one commit to another in one step.
func (r Repo) Move(branch, to, from string) error {
	_, err := r.git("update-ref", "refs/heads/"+branch, to, from)
	return err
}

// Message is the message of the commit that holds a unit that passed. An empty
// change is committed too: the commit is what says the unit is built. tree is
// the tree the commit is made of, and read what the judge was given.
func Message(u *Unit, results []store.Result, tree string, read []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Build: %s\n\n%s%s\n%s%s\n%s%s\n", u.Unit, unitTrailer, u.ID, keyTrailer, u.Key, treeTrailer, tree)
	for _, r := range results {
		fmt.Fprintf(&b, "%s%s %s\n", evalTrailer, r.ID, r.Status)
	}
	for _, name := range slices.Compact(slices.Sorted(slices.Values(read))) {
		fmt.Fprintf(&b, "%s%s\n", readTrailer, strconv.Quote(name))
	}
	return b.String()
}
