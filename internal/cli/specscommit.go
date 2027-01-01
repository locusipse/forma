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

// wrote says whether the file holds what forma made of the graph as it stood
// when a commit last set the file, with no edit since. What cannot be told is
// taken to be the person's.
func (o *ownSpecs) wrote(file string, disk []byte) bool {
	_, head, err := project.AtHead(o.folder, file)
	if err != nil {
		return false
	}
	if differs, err := project.Differs(o.folder, file); err != nil || differs || head == "" {
		return false
	}
	commit, err := project.LastCommitOf(o.folder, file)
	if err != nil || commit == "" {
		return false
	}
	specs, known := o.then[commit]
	if !known {
		specs = specsAt(o.folder, commit)
		o.then[commit] = specs
	}
	want, ok := specs[file]
	return ok && bytes.Equal(want, disk)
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
	defer project.HoldSignals()()
	var commit []string
	keep := map[string]bool{}
	for _, u := range set.Units {
		file := units.SpecPath(u.Name)
		keep[path.Base(file)] = true
		at := filepath.Join(folder, filepath.FromSlash(file))
		data := set.Spec(u)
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
	dirty := false
	for _, file := range slices.Clone(commit) {
		differs, err := project.Differs(folder, file)
		if err != nil {
			return fail(errw, err)
		}
		dirty = dirty || differs
	}
	if dirty {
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
		fmt.Fprintf(out, "left as it is, because forma did not write what it holds: %s\n", file)
	}
	fmt.Fprintf(out, "wrote %d specs, removed %d\n", len(a.Written), len(a.Removed))
	return ExitOK
}
