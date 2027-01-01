package cli

// forma spec --commit: the specs of a project folder that are missing or stale
// are written and committed, and none that holds what a person wrote.

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/units"
)

// specsAnswer is what forma spec --commit answers. Another program reads it.
type specsAnswer struct {
	Forma   string   `json:"forma"` // "specs"
	Version int      `json:"version"`
	Written []string `json:"written"`
	Removed []string `json:"removed"`
	Left    []string `json:"left"` // hold what forma did not write
	Commit  string   `json:"commit,omitempty"`
}

// ownSpecs tells whether a spec file holds what forma wrote.
type ownSpecs struct {
	folder string
	then   map[string]map[string][]byte // by commit: the specs of its graph
}

// pastGraphs is how many of the last commits of the graph a spec may be from.
const pastGraphs = 10

// wrote says whether the file holds what forma makes of the graph as it stood at
// the commit that last set the file, or at one of the last commits of the graph.
// What cannot be told is taken to be the person's.
func (o *ownSpecs) wrote(file string, disk []byte) bool {
	commits, err := project.CommitsOf(o.folder, project.GraphDir, pastGraphs)
	if err != nil {
		return false
	}
	holds := func(commit string) bool {
		want, ok := o.at(commit)[file]
		return ok && bytes.Equal(want, disk)
	}
	if slices.ContainsFunc(commits, holds) {
		return true
	}
	// Asked last: it is a git process of each file's own.
	set, err := project.LastCommitOf(o.folder, file)
	return err == nil && set != "" && holds(set)
}

func (o *ownSpecs) at(commit string) map[string][]byte {
	specs, known := o.then[commit]
	if !known {
		specs = specsAt(o.folder, commit)
		o.then[commit] = specs
	}
	return specs
}

// uncommittedDesign fails when edits of the graph that no commit holds change a
// spec: specs are made from the committed design alone.
func (o *ownSpecs) uncommittedDesign(set *units.Set) error {
	files, err := project.UncommittedFiles(o.folder, project.GraphDir)
	if err != nil || len(files) == 0 {
		return err
	}
	committed := o.at(project.Head(o.folder))
	same := committed != nil && len(committed) == len(set.Units)
	for _, u := range set.Units {
		same = same && bytes.Equal(committed[units.SpecPath(u.Name)], set.Spec(u))
	}
	if same {
		return nil
	}
	return fmt.Errorf("the specs are not written: they are made from the committed design, and edits that no commit holds "+
		"change them. Not committed: %s. Commit what is yours in %s, then run %s",
		strings.Join(files, ", "), o.folder, formaRun("spec --commit "+project.ShellWord(o.folder)))
}

// staged are the specs of which the index holds a version that a person made.
func (o *ownSpecs) staged() (map[string]bool, error) {
	versions, err := project.StagedVersions(o.folder, units.SpecDir)
	if err != nil {
		return nil, err
	}
	theirs := map[string]bool{}
	for file, version := range versions {
		theirs[file] = !o.wrote(file, version)
	}
	return theirs, nil
}

// specsAt is the specs that the graph of a commit gives, by file, or nil where
// they cannot be made.
func specsAt(folder, commit string) map[string][]byte {
	graph, err := project.FilesAt(folder, commit, project.GraphDir)
	if err != nil {
		return nil
	}
	tmp, err := os.MkdirTemp("", "forma-specs-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmp)
	for file, data := range graph {
		if err := atomicfile.Write(filepath.Join(tmp, filepath.FromSlash(file)), data); err != nil {
			return nil
		}
	}
	set, err := builtUnits(tmp)
	if err != nil {
		return nil
	}
	specs := map[string][]byte{}
	for _, u := range set.Units {
		specs[units.SpecPath(u.Name)] = set.Spec(u)
	}
	return specs
}

func commitSpecs(root string, set *units.Set, asJSON bool, out, errw io.Writer) int {
	folder, ok, err := projectFolderOf(root)
	if err != nil {
		return fail(errw, err)
	}
	if !ok {
		fmt.Fprintln(errw, "forma: --commit is for the graph of a project folder")
		return ExitUsage
	}
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	unlock, err := h.Lock()
	if err != nil {
		return fail(errw, err)
	}
	defer unlock()
	if err := canAccept(folder); err != nil {
		return fail(errw, err)
	}
	a := specsAnswer{Forma: "specs", Version: 1, Written: []string{}, Removed: []string{}, Left: []string{}}
	own := ownSpecs{folder: folder, then: map[string]map[string][]byte{}}
	// Nothing is written through a link, which could lead out of the project.
	if err := project.NoLink(folder, units.SpecDir); err != nil {
		return fail(errw, err)
	}
	if err := own.uncommittedDesign(set); err != nil {
		fmt.Fprintln(errw, "forma:", err)
		return ExitProblems
	}
	// A version that a person only staged is theirs as an edit is: a commit of
	// the file would replace it.
	staged, err := own.staged()
	if err != nil {
		return fail(errw, err)
	}
	defer project.HoldSignals()()
	var commit []string
	keep := map[string]bool{}
	for _, u := range set.Units {
		file := units.SpecPath(u.Name)
		keep[path.Base(file)] = true
		if err := project.NoLink(folder, file); err != nil {
			return fail(errw, err)
		}
		at := filepath.Join(folder, filepath.FromSlash(file))
		data := set.Spec(u)
		if staged[file] {
			a.Left = append(a.Left, file)
			continue
		}
		old, err := os.ReadFile(at)
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return fail(errw, err)
		case bytes.Equal(old, data):
			commit = append(commit, file) // written before and perhaps not committed
			continue
		case !own.wrote(file, old):
			a.Left = append(a.Left, file)
			continue
		}
		if err := atomicfile.Write(at, data); err != nil {
			return fail(errw, err)
		}
		a.Written = append(a.Written, file)
		commit = append(commit, file)
	}
	entries, err := os.ReadDir(filepath.Join(folder, filepath.FromSlash(units.SpecDir)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fail(errw, err)
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".md") || keep[e.Name()] {
			continue
		}
		file := path.Join(units.SpecDir, e.Name())
		if staged[file] {
			a.Left = append(a.Left, file)
			continue
		}
		at := filepath.Join(folder, filepath.FromSlash(file))
		old, err := os.ReadFile(at)
		if err != nil {
			return fail(errw, err)
		}
		if !own.wrote(file, old) {
			a.Left = append(a.Left, file)
			continue
		}
		if err := os.Remove(at); err != nil {
			return fail(errw, err)
		}
		a.Removed = append(a.Removed, file)
		commit = append(commit, file)
	}
	sort.Strings(commit)
	differing, err := project.Differing(folder, commit)
	if err != nil {
		return fail(errw, err)
	}
	if len(differing) > 0 {
		if err := project.CommitFiles(folder, "Specs: written from the graph", commit...); err != nil {
			return fail(errw, fmt.Errorf("the specs are written and not committed: %w; commit %s in %s", err, units.SpecDir, folder))
		}
		if a.Commit, err = project.LastCommitOf(folder, units.SpecDir); err != nil {
			return fail(errw, err)
		}
	}
	if asJSON {
		return writeAnswer(a, out, errw)
	}
	for _, file := range a.Removed {
		fmt.Fprintf(out, "removed %s\n", file)
	}
	for _, file := range a.Left {
		why := "forma did not write what it holds"
		if staged[file] {
			why = "a version of it is staged and not committed (commit it, or unstage it with git restore --staged)"
		}
		fmt.Fprintf(out, "left as it is, because %s: %s\n", why, file)
	}
	fmt.Fprintf(out, "wrote %d specs, removed %d\n", len(a.Written), len(a.Removed))
	return ExitOK
}
