package cli

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// runLint reads the architecture graph of a project and reports every
// problem as file:line:column: severity: message [code]. Given a file instead
// of a folder, it checks that file as a pattern file.
func runLint(args []string, out, errw io.Writer) int {
	fs := newFlags("lint", "[dir | pattern-file]", errw)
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
	if info, err := os.Stat(root); err == nil && info.Mode().IsRegular() {
		problems, err := arch.LintPattern(root)
		if err != nil {
			return fail(errw, err)
		}
		return report(problems, out)
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	if arch.IsFolderGraph(dir) {
		_, problems, err := arch.LoadFolders(dir)
		if err != nil {
			return fail(errw, err)
		}
		return report(problems, out)
	}
	g, problems, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	_, placeProblems, err := arch.LoadPlacement(g)
	if err != nil {
		return fail(errw, err)
	}
	if len(placeProblems) > 0 {
		problems = append(problems, placeProblems...)
		arch.SortProblems(problems)
	}
	return report(problems, out)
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
	var lines []string
	if arch.IsFolderGraph(dir) {
		g, _, err := arch.LoadFolders(dir)
		if err != nil {
			return fail(errw, err)
		}
		for _, n := range g.ByEnding(ending) {
			lines = append(lines, folderNodeLine(n))
		}
	} else {
		g, _, err := arch.Load(dir)
		if err != nil {
			return fail(errw, err)
		}
		for _, n := range g.ByEnding(ending) {
			lines = append(lines, nodeLine(n))
		}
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

// folderNodeLine is nodeLine for a node folder: the place is its manifest.
func folderNodeLine(n *arch.FolderNode) string {
	return strings.Join([]string{n.ID, n.Kind, n.Path, n.File()}, "\t")
}

// nodeLine is the one-line form of a node: id, kind, name and where it is.
func nodeLine(n *arch.Node) string {
	return strings.Join([]string{n.ID, n.Kind, n.Path, fmt.Sprintf("%s:%d", n.Loc.File, n.Loc.Line)}, "\t")
}
