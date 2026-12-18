package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
)

// recordInFolders moves a record of a graph of node folders to another
// status by rewriting the status in its manifest and nothing else the file
// holds, and for a decision the one key that names its successor. It does not
// commit.
func recordInFolders(dir, ref, status, by string, out, errw io.Writer) int {
	g, problems, err := arch.LoadFolders(dir)
	if err != nil {
		return fail(errw, err)
	}
	if hasErrors(problems) {
		refused := &lintErrors{problems: problems}
		for _, p := range problems {
			if p.Severity == diag.Error {
				refused.errors++
			} else {
				refused.warnings++
			}
		}
		refused.report(errw, "no record is changed")
		return ExitProblems
	}
	n, err := g.Resolve(ref)
	if err != nil {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	moves, isRecord := recordMoves[n.Kind]
	if !isRecord {
		fmt.Fprintf(errw, "forma: %s is a %s, not a record: only a decision, a proposal or a question has a status\n", n.Path, n.Kind)
		return ExitProblems
	}
	old := n.Manifest.Status
	if !contains(moves[old], status) {
		fmt.Fprintf(errw, "forma: %s\n", refusedMove(n.Path, n.Kind, old, status, moves))
		return ExitProblems
	}
	successor := ""
	switch {
	case n.Kind == "decision":
		if by == "" {
			fmt.Fprintf(errw, "forma: a superseded decision names the decision that replaces it: give --by <ref> for %s\n", n.Path)
			return ExitProblems
		}
		next, err := g.Resolve(by)
		if err != nil {
			fmt.Fprintf(errw, "forma: --by: %v\n", err)
			return ExitProblems
		}
		if next.Kind != "decision" || next == n {
			what := "a " + next.Kind
			if next == n {
				what = "the decision itself"
			}
			fmt.Fprintf(errw, "forma: --by names another decision, and %s is %s\n", next.Path, what)
			return ExitProblems
		}
		successor = next.ID
	case by != "":
		fmt.Fprintf(errw, "forma: --by is for a decision moved to superseded, and %s is a %s\n", n.Path, n.Kind)
		return ExitProblems
	}

	file := n.File()
	src, err := os.ReadFile(file)
	if err != nil {
		return fail(errw, err)
	}
	next, err := arch.SetStatus(src, status, successor)
	if err != nil {
		return fail(errw, fmt.Errorf("%s: %w", file, err))
	}
	if err := atomicfile.Write(file, next); err != nil {
		return fail(errw, err)
	}
	// the new file must leave a graph that lints; if it does not, the old
	// file is put back
	if _, after, err := arch.LoadFolders(dir); err != nil || hasErrors(after) {
		if werr := atomicfile.Write(file, src); werr != nil {
			return fail(errw, werr)
		}
		if err != nil {
			return fail(errw, err)
		}
		hint := false
		for _, pr := range after {
			if pr.Severity == diag.Error {
				fmt.Fprintln(errw, pr)
				hint = hint || pr.Code == "uncited-supersede"
			}
		}
		if hint {
			fmt.Fprintln(errw, `forma: write "superseded": true on the cites of the decision, then move it`)
		}
		fmt.Fprintf(errw, "forma: the move would leave the graph with errors, so %s is unchanged\n", file)
		return ExitProblems
	}
	fmt.Fprintf(out, "%s: %s -> %s (%s)\n", n.Path, old, status, file)
	return ExitOK
}
