package build

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/store"
)

// BranchPrefix starts the name of every branch a builder writes.
const BranchPrefix = "forma/build-"

// A Repo is a code repository on this machine, by the folder of its main
// working tree. It is only read.
type Repo struct{ Dir string }

func (r Repo) command(args ...string) (string, int, error) {
	cmd := project.GitCommand(r.Dir, append([]string{"-c", "core.fsmonitor=false"}, args...)...)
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
		err = fmt.Errorf("git %s in %s: %w", args[0], r.Dir, err)
	}
	return strings.TrimRight(out.String(), "\r\n"), code, err
}

func (r Repo) git(args ...string) (string, error) {
	out, _, err := r.command(args...)
	return out, err
}

// Head is the commit that is checked out in the person's working tree.
func (r Repo) Head() (string, error) { return r.git("rev-parse", "--verify", "HEAD^{commit}") }

// Commit is the commit a name stands for.
func (r Repo) Commit(name string) (string, error) {
	return r.git("rev-parse", "--verify", name+"^{commit}")
}

// tip is the commit of a branch, or "" when there is none.
func (r Repo) tip(branch string) (string, error) {
	out, code, err := r.command("rev-parse", "--verify", "--quiet", "refs/heads/"+branch+"^{commit}")
	if code == 1 {
		return "", nil
	}
	return out, err
}

// contains reports whether the commit of is in the history of in.
func (r Repo) contains(in, of string) (bool, error) {
	_, code, err := r.command("merge-base", "--is-ancestor", of, in)
	if code == 1 {
		return false, nil
	}
	return err == nil, err
}

// Left is the latest build branch when it holds commits that what is checked
// out lacks and a build does not go on from, or "". last and from are as Base
// gave them.
func (r Repo) Left(last int, from string) (string, error) {
	if last == 0 || from != "" {
		return "", nil
	}
	name := BranchPrefix + strconv.Itoa(last)
	head, err := r.Head()
	if err != nil {
		return "", err
	}
	tip, err := r.tip(name)
	if err != nil || tip == "" {
		return "", err
	}
	held, err := r.contains(head, tip)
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

// Last is the highest number of a build branch, or 0. It needs no commit to be
// checked out.
func (r Repo) Last() (int, error) {
	numbers, err := r.numbers()
	if err != nil || len(numbers) == 0 {
		return 0, err
	}
	return numbers[len(numbers)-1], nil
}

// Base is the commit a new build branch starts from: the latest build branch
// that holds all that is checked out, so that what was built and is not merged
// yet is built on, and HEAD otherwise. from is that branch, or "".
func (r Repo) Base() (commit, from string, err error) {
	head, err := r.Head()
	if err != nil {
		return "", "", err
	}
	numbers, err := r.numbers()
	if err != nil {
		return "", "", err
	}
	for i := len(numbers) - 1; i >= 0; i-- {
		name := BranchPrefix + strconv.Itoa(numbers[i])
		tip, err := r.tip(name)
		if err != nil {
			return "", "", err
		}
		if ok, err := r.contains(tip, head); err != nil {
			return "", "", err
		} else if ok && tip != head {
			return tip, name, nil
		}
	}
	return head, "", nil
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

// diff is the files that differ between two commits, each with git's letter
// for how: A, M, D or T.
func (r Repo) diff(from, to string) (map[string]string, []string, error) {
	out, err := r.git("diff-tree", "-r", "-z", "--no-renames", from, to)
	if err != nil {
		return nil, nil, err
	}
	// ":<mode> <mode> <object> <object> <letter>", NUL, the name, NUL.
	parts := strings.Split(out, "\x00")
	how, names := map[string]string{}, []string{}
	for i := 0; i+1 < len(parts); i += 2 {
		if fields := strings.Fields(parts[i]); len(fields) == 5 {
			how[parts[i+1]] = fields[4]
			names = append(names, parts[i+1])
		}
	}
	return how, names, nil
}

// ErrCutShort is what Records gives of a history that stops short of its first
// commits, as in a shallow clone: what was built before cannot be told.
var ErrCutShort = errors.New("its history is cut short")

// whole reports whether the history of tip goes back to commits that have no
// parent. git takes the last commit of a shallow clone for one of those; the
// commit itself still names its parent.
func (r Repo) whole(tip string) (bool, error) {
	out, err := r.git("rev-list", "--max-parents=0", tip, "--")
	if err != nil {
		return false, err
	}
	for _, commit := range strings.Fields(out) {
		raw, err := r.git("cat-file", "commit", commit)
		if err != nil {
			return false, err
		}
		header, _, _ := strings.Cut(raw, "\n\n")
		if strings.Contains(header, "\nparent ") {
			return false, nil
		}
	}
	return true, nil
}

// parent is the first parent of a commit, or the empty tree when it has none.
func (r Repo) parent(commit string) (string, error) {
	out, err := r.git("rev-list", "--parents", "-n", "1", commit, "--")
	if err != nil {
		return "", err
	}
	if fields := strings.Fields(out); len(fields) > 1 {
		return fields[1], nil
	}
	// git is given nothing on its standard input.
	return r.git("hash-object", "-t", "tree", "--stdin")
}

// wrote reads the commits that built a unit, the latest first: every file they
// added, changed or removed, and those of them whose change is gone at tip, or
// is as it was before. What the latest build of a file did is what counts, and
// a change that was gone already when the unit was last built is not held
// against it.
func (r Repo) wrote(commits []string, tip string) (files, undone []string, err error) {
	seen := map[string]bool{}
	for i, commit := range commits {
		parent, err := r.parent(commit)
		if err != nil {
			return nil, nil, err
		}
		made, names, err := r.diff(parent, commit)
		if err != nil {
			return nil, nil, err
		}
		since, _, err := r.diff(commit, tip)
		if err != nil {
			return nil, nil, err
		}
		before, _, err := r.diff(parent, tip)
		if err != nil {
			return nil, nil, err
		}
		var atLatest, beforeAtLatest map[string]string
		if i > 0 {
			if atLatest, _, err = r.diff(commit, commits[0]); err != nil {
				return nil, nil, err
			}
			if beforeAtLatest, _, err = r.diff(parent, commits[0]); err != nil {
				return nil, nil, err
			}
		}
		for _, path := range names {
			if seen[path] {
				continue
			}
			seen[path] = true
			files = append(files, path)
			if made[path] == "D" || i > 0 && (atLatest[path] == "D" || beforeAtLatest[path] == "") {
				continue
			}
			if how, ok := since[path]; ok && (how == "D" || before[path] == "") {
				undone = append(undone, path)
			}
		}
	}
	return files, undone, nil
}

// Records reads, by unit ID, the builds of each unit in the history of a
// commit, and what of them is undone there.
func (r Repo) Records(tip string) (map[string]Built, error) {
	if whole, err := r.whole(tip); err != nil {
		return nil, err
	} else if !whole {
		return nil, ErrCutShort
	}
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
