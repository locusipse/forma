package cli

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/units"
)

// unitProject loads the units of the project a command names, or says why
// not. dir is the project folder, where generated/ is written.
func unitProject(command string, args []string, what string, errw io.Writer) (p graphProject, set *units.Set, hash string, code int, ok bool) {
	fs := newFlags(command, "[dir]", errw)
	return specUnits(fs, args, what, errw)
}

// specUnits is unitProject for a command with flags of its own, set in fs.
func specUnits(fs *flag.FlagSet, args []string, what string, errw io.Writer) (p graphProject, set *units.Set, hash string, code int, ok bool) {
	pos, code, ok := parse(fs, args)
	if !ok {
		return p, nil, "", code, false
	}
	if len(pos) > 1 {
		fs.Usage()
		return p, nil, "", ExitUsage, false
	}
	root := "."
	if len(pos) == 1 {
		root = pos[0]
	}
	p, err := openGraphProject(root)
	if err != nil {
		return p, nil, "", fail(errw, err), false
	}
	g, snap, code, ok := p.loadClean(what, errw)
	if !ok {
		return p, nil, "", code, false
	}
	set, err = units.New(g, snap)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		fmt.Fprintf(errw, "forma: %v\nforma: %s are not built\n", clash, what)
		return p, nil, "", ExitProblems, false
	}
	if err != nil {
		return p, nil, "", fail(errw, err), false
	}
	return p, set, snap.Built, ExitOK, true
}

// runUnitSpecs writes the level four spec of every unit of the graph into
// generated/specs/ of the project, and removes the spec files there that no
// unit owns. With --commit it writes and commits only over what it wrote.
func runUnitSpecs(args []string, out, errw io.Writer) int {
	fs := newFlags("spec", "[--commit [--json] [--git <json>]] [dir]", errw)
	commit := fs.Bool("commit", false, "for a project folder: commit the specs written, and leave every spec that holds what this program did not write")
	asJSON := fs.Bool("json", false, "with --commit: write the answer as JSON")
	users := fs.String("git", "", gitUsage)
	p, set, _, code, ok := specUnits(fs, args, "the specs are", errw)
	if !ok {
		return code
	}
	if *commit {
		if err := gitUsers(*users); err != nil {
			return fail(errw, err)
		}
		return commitSpecs(p.root, set, *asJSON, out, errw)
	}
	if *asJSON || *users != "" {
		fmt.Fprintln(errw, "forma: --json and --git go with --commit")
		return ExitUsage
	}
	dir := filepath.Join(p.root, filepath.FromSlash(units.SpecDir))
	changed, removed, err := writeSpecs(p.root, set)
	if err != nil {
		return fail(errw, err)
	}
	for _, name := range removed {
		fmt.Fprintf(out, "removed %s\n", filepath.Join(dir, name))
	}
	fmt.Fprintf(out, "wrote %s: %d specs, %d changed, %d removed\n", dir, len(set.Units), changed, len(removed))
	return ExitOK
}

// writeSpecs writes the spec of every unit of set into the project folder root
// and removes the spec files that no unit owns.
func writeSpecs(root string, set *units.Set) (changed int, removed []string, err error) {
	keep := map[string]bool{}
	for _, u := range set.Units {
		path := filepath.Join(root, filepath.FromSlash(units.SpecPath(u.Name)))
		keep[filepath.Base(path)] = true
		data := set.Spec(u)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, data) {
			continue
		}
		if err := atomicfile.Write(path, data); err != nil {
			return changed, nil, err
		}
		changed++
	}
	removed, err = removeStaleSpecs(filepath.Join(root, filepath.FromSlash(units.SpecDir)), keep)
	return changed, removed, err
}

// removeStaleSpecs removes the Markdown files of dir that are not in keep.
// Other files and folders stay.
func removeStaleSpecs(dir string, keep map[string]bool) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var removed []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".md") && !keep[e.Name()] {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return nil, err
			}
			removed = append(removed, e.Name())
		}
	}
	sort.Strings(removed)
	return removed, nil
}

// runUnitPlan writes generated/plan.json of the project: the units in waves,
// each with its spec, what it waits on and the feature changes that land on
// it. A cycle among the units refuses it.
func runUnitPlan(args []string, out, errw io.Writer) int {
	p, set, hash, code, ok := unitProject("plan", args, "the plan is", errw)
	if !ok {
		return code
	}
	plan, err := set.Plan(hash)
	var cycle *units.CycleError
	if errors.As(err, &cycle) {
		fmt.Fprintf(errw, "forma: %v\nforma: the plan is not built\n", cycle)
		return ExitProblems
	}
	if err != nil {
		return fail(errw, err)
	}
	path := filepath.Join(p.root, filepath.FromSlash(units.PlanFile))
	data := plan.JSON()
	if old, err := os.ReadFile(path); err != nil || !bytes.Equal(old, data) {
		if err := atomicfile.Write(path, data); err != nil {
			return fail(errw, err)
		}
	}
	changes := 0
	for _, u := range set.Units {
		changes += len(u.Features)
	}
	fmt.Fprintf(out, "wrote %s: %d units in %d waves, %d feature changes\n", path, len(set.Units), len(plan.Waves), changes)
	return ExitOK
}
