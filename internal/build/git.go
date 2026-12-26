package build

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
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

func (r Repo) command(args ...string) (string, int, error) { return r.fed("", args...) }

// fed is command with input on git's standard input.
func (r Repo) fed(input string, args ...string) (string, int, error) {
	cmd := project.GitCommand(r.Dir, append([]string{"-c", "core.fsmonitor=false"}, args...)...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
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
	// The build branches that hold what is checked out, and their commits.
	out, err := r.git("for-each-ref", "--contains="+head, "--format=%(refname:strip=2) %(objectname)", "refs/heads/"+BranchPrefix+"*")
	if err != nil {
		return "", "", err
	}
	commit, latest := head, 0
	for _, line := range strings.Split(out, "\n") {
		name, tip, _ := strings.Cut(line, " ")
		if n, err := strconv.Atoi(strings.TrimPrefix(name, BranchPrefix)); err == nil && n > latest && tip != head {
			commit, from, latest = tip, name, n
		}
	}
	return commit, from, nil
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
	StateUnknown = "unknown" // its repository cannot be read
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

// Whole reports whether the history of tip goes back to commits that have no
// parent: of one that stops short, as in a shallow clone, what was built before
// cannot be told. git takes the last commit of a shallow clone for one with no
// parent; the commit itself still names its parent.
func (r Repo) Whole(tip string) (bool, error) {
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

// What a tree holds at a path is its mode and object, or "" for nothing.
type change struct{ path, before, after string }

// held is a mode and object as git writes them, or "" when the mode says that
// there is none.
func held(mode, object string) string {
	if strings.Trim(mode, "0") == "" {
		return ""
	}
	return mode + " " + object
}

// changes reads, in one git process, what each first commit of the lines
// changed of the second, in git's order. A line with one commit is of a commit
// with no parent, which changed the empty tree.
func (r Repo) changes(lines []string) (map[string][]change, error) {
	out, _, err := r.fed(strings.Join(lines, "\n")+"\n", "diff-tree", "--stdin", "--always", "--root", "-r", "-z", "--no-renames")
	if err != nil {
		return nil, err
	}
	// Each commit's name, NUL; then for each path ":<mode> <mode> <object>
	// <object> <letter>", NUL, the path, NUL.
	of, commit := map[string][]change{}, ""
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		if fields := strings.Fields(strings.TrimPrefix(parts[i], ":")); strings.HasPrefix(parts[i], ":") && len(fields) == 5 && i+1 < len(parts) {
			i++
			of[commit] = append(of[commit], change{parts[i], held(fields[0], fields[2]), held(fields[1], fields[3])})
		} else if parts[i] != "" {
			commit = strings.TrimSpace(parts[i])
		}
	}
	return of, nil
}

// tree reads, in one git process, what a commit holds at each path.
func (r Repo) tree(commit string) (map[string]string, error) {
	out, err := r.git("ls-tree", "-r", "-z", "--full-tree", commit)
	if err != nil {
		return nil, err
	}
	at := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		// "<mode> <type> <object>", a tab, the path.
		about, path, _ := strings.Cut(entry, "\t")
		if fields := strings.Fields(about); len(fields) == 3 {
			at[path] = held(fields[0], fields[2])
		}
	}
	return at, nil
}

// wrote sets, of the records of units, every file their builds added, changed
// or removed, and those of them whose change is gone at tip, or is as it was
// before. What the latest build of a file did is what counts, and a change that
// was gone already when the unit was last built is not held against it. parents
// is the first parent of each commit that built a unit, or "".
func (r Repo) wrote(records map[string]Built, parents map[string]string, tip string) error {
	if len(records) == 0 {
		return nil
	}
	var lines []string
	for _, commit := range slices.Sorted(maps.Keys(parents)) {
		lines = append(lines, strings.TrimSpace(commit+" "+parents[commit]))
	}
	made, err := r.changes(lines)
	if err != nil {
		return err
	}
	now, err := r.tree(tip)
	if err != nil {
		return err
	}
	// How the latest commit of each unit that was built before differs from tip.
	var again []string
	for _, b := range records {
		if len(b.earlier) > 0 {
			again = append(again, b.Commit+" "+tip)
		}
	}
	since := map[string][]change{}
	if len(again) > 0 {
		slices.Sort(again)
		if since, err = r.changes(again); err != nil {
			return err
		}
	}
	for unit, b := range records {
		// What the latest commit holds: as tip does, but where they differ.
		differs := map[string]string{}
		for _, c := range since[b.Commit] {
			differs[c.path] = c.after
		}
		seen := map[string]bool{}
		for i, commit := range append([]string{b.Commit}, b.earlier...) {
			for _, c := range made[commit] {
				if seen[c.path] {
					continue
				}
				seen[c.path] = true
				b.Files = append(b.Files, c.path)
				if c.after == "" {
					continue
				}
				if i > 0 {
					latest, ok := differs[c.path]
					if !ok {
						latest = now[c.path]
					}
					if latest == "" || latest == c.before {
						continue
					}
				}
				if is := now[c.path]; is == "" || is == c.before {
					b.Undone = append(b.Undone, c.path)
				}
			}
		}
		records[unit] = b
	}
	return nil
}

// Records reads, by unit ID, the builds of each unit in the history of a
// commit, and what of them is undone there. It starts git a few times, however
// many units were built. The history must be whole: see Whole.
func (r Repo) Records(tip string) (map[string]Built, error) {
	out, err := r.git("log", "--no-show-signature", "--grep=^"+unitTrailer, "--format=%x1e%H %T %P%n%B", tip, "--")
	if err != nil {
		return nil, err
	}
	records, parents := map[string]Built{}, map[string]string{}
	for _, entry := range strings.Split(out, "\x1e") {
		lines := strings.Split(entry, "\n")
		var commit, tree, parent string
		if first := strings.Fields(lines[0]); len(first) > 1 {
			commit, tree = first[0], first[1]
			if len(first) > 2 {
				parent = first[2]
			}
		}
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
		if unit == "" {
			continue
		}
		parents[b.Commit] = parent
		if latest, newer := records[unit]; newer {
			latest.earlier = append(latest.earlier, b.Commit)
			records[unit] = latest
		} else {
			records[unit] = b
		}
	}
	return records, r.wrote(records, parents, tip)
}
