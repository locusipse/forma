package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// runLint reads the architecture graph of a project and reports every
// problem as file:line:column: severity: message [code]. Given a pattern
// folder (or its pattern.json) instead of a project, it checks the pattern.
func runLint(args []string, out, errw io.Writer) int {
	fs := newFlags("lint", "[dir | pattern-folder]", errw)
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) > 1 {
		fs.Usage()
		return ExitUsage
	}
	root := "."
	if len(pos) == 1 {
		root = pos[0]
	}
	if dir, ok := patternFolder(root); ok {
		_, problems, err := arch.ReadPatternFolder(dir)
		if err != nil {
			return fail(errw, err)
		}
		return report(problems, out)
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	g, problems, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	_, repos, err := placedIn(g)
	if err != nil {
		return fail(errw, err)
	}
	_, placeProblems, err := arch.LoadPlacement(g, repos)
	if err != nil {
		return fail(errw, err)
	}
	if len(placeProblems) > 0 {
		problems = append(problems, placeProblems...)
		arch.SortProblems(problems)
	}
	return report(problems, out)
}

// patternFolder reports whether path is a pattern folder, or the pattern.json
// of one, and returns the folder.
func patternFolder(path string) (string, bool) {
	info, err := os.Stat(path)
	if err != nil {
		return "", false
	}
	if info.Mode().IsRegular() && filepath.Base(path) == arch.PatternManifestFile {
		return filepath.Dir(path), true
	}
	if info.IsDir() {
		if _, err := os.Stat(filepath.Join(path, arch.PatternManifestFile)); err == nil {
			return path, true
		}
	}
	return "", false
}

// report prints the problems of a lint, one a line, and their count, and
// exits 1 when any is an error.
func report(problems []diag.Problem, out io.Writer) int {
	errors, warnings := 0, 0
	for _, p := range problems {
		fmt.Fprintln(out, p)
		if p.Severity == diag.Error {
			errors++
		} else {
			warnings++
		}
	}
	fmt.Fprintf(out, "%d errors, %d warnings\n", errors, warnings)
	if errors > 0 {
		return ExitProblems
	}
	return ExitOK
}

// runID prints the node whose ID ends with the given text.
func runID(args []string, out, errw io.Writer) int {
	fs := newFlags("id", "[dir] <ending>", errw)
	expose := fs.String("expose", "", "mint an ID for the exposed item with this `name` of the node that <ending> names, by full name or ID ending, and print it")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, ending := ".", ""
	switch len(pos) {
	case 1:
		ending = pos[0]
	case 2:
		root, ending = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	if *expose != "" {
		return mintItemID(g, ending, *expose, out, errw)
	}
	var lines []string
	for _, n := range g.ByEnding(ending) {
		lines = append(lines, nodeLine(n))
	}
	switch len(lines) {
	case 0:
		fmt.Fprintf(errw, "forma: no node has an id ending %q\n", ending)
		return ExitProblems
	case 1:
		fmt.Fprintln(out, lines[0])
		return ExitOK
	}
	fmt.Fprintf(errw, "forma: %q ends %d ids; give more of it:\n", ending, len(lines))
	for _, l := range lines {
		fmt.Fprintln(errw, "  "+l)
	}
	return ExitProblems
}

// mintItemID gives an exposed item its ID, once, and prints it.
func mintItemID(g *arch.Graph, ref, name string, out, errw io.Writer) int {
	n, err := g.Resolve(ref)
	if err != nil {
		fmt.Fprintln(errw, "forma:", err)
		return ExitProblems
	}
	id, _, err := arch.MintItemID(n, name)
	if err != nil {
		return fail(errw, err)
	}
	if !n.VisibleOutside() {
		fmt.Fprintf(errw, "forma: another project cannot link to it: %q is parked or is a part of a node that is not a system\n", n.Path)
	}
	fmt.Fprintln(out, id)
	return ExitOK
}

// nodeLine is the one-line form of a node: id, kind, name and its manifest.
func nodeLine(n *arch.Node) string {
	return strings.Join([]string{n.ID, n.Kind, n.Path, n.File()}, "\t")
}
