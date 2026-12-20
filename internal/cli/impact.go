package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/locusipse/forma/internal/impact"
	"github.com/locusipse/forma/internal/units"
)

// runImpact compares the graph of the project with the graph in a base
// folder and reports what the difference touches. It writes nothing: it opens
// no view, runs no other program and exits 0 whether or not the graphs differ.
func runImpact(args []string, out, errw io.Writer) int {
	fs := newFlags("impact", "[dir] <base>", errw)
	asJSON := fs.Bool("json", false, "write the report as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, baseDir := ".", ""
	switch len(pos) {
	case 1:
		baseDir = pos[0]
	case 2:
		root, baseDir = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	cur, code, ok := openForImpact(root, "the current graph", errw)
	if !ok {
		return code
	}
	base, code, ok := openForImpact(baseDir, "the base graph", errw)
	if !ok {
		return code
	}
	rep, err := impact.Compare(base, cur)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		fmt.Fprintf(errw, "forma: %v\nforma: the impact is not reported\n", clash)
		return ExitProblems
	}
	if err != nil {
		return fail(errw, err)
	}
	if *asJSON {
		b, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "%s\n", b)
		return ExitOK
	}
	writeImpact(out, rep)
	return ExitOK
}

// openForImpact reads the graph of a folder for the comparison. A graph with
// lint errors is not compared: its problems are written to errw, and the last
// line says which graph it is.
func openForImpact(folder, which string, errw io.Writer) (impact.Graph, int, bool) {
	p, err := openGraphProject(folder)
	if err != nil {
		return impact.Graph{}, fail(errw, err), false
	}
	g, snap, code, ok := p.loadRefusing("the impact is not reported ("+which+" is the one in "+folder+")", errw)
	if !ok {
		return impact.Graph{}, code, false
	}
	return impact.Graph{G: g, Snap: snap}, ExitOK, true
}

func writeImpact(out io.Writer, rep impact.Report) {
	nodes := func(title string, list []impact.Node) {
		fmt.Fprintf(out, "%s (%d)\n", title, len(list))
		for _, n := range list {
			fmt.Fprintf(out, "  %s  %s  %s\n", n.ID, n.Kind, n.Name)
		}
	}
	nodes("nodes added", rep.Nodes.Added)
	nodes("nodes removed", rep.Nodes.Removed)
	nodes("nodes changed", rep.Nodes.Changed)
	fmt.Fprintf(out, "units gone stale (%d)\n", len(rep.Units))
	for _, u := range rep.Units {
		fmt.Fprintf(out, "  %s  %s\n", u.ID, u.Name)
	}
	fmt.Fprintf(out, "evals to redo (%d)\n", len(rep.Evals))
	for _, e := range rep.Evals {
		fmt.Fprintf(out, "  %s  %s\n", e.ID, e.Why)
	}
	fmt.Fprintf(out, "rules lost (%d)\n", len(rep.LostRules))
	for _, l := range rep.LostRules {
		fmt.Fprintf(out, "  %s  %s  (%s  %s  %s)\n", l.Kind, lostLine(l.Kind, l.Text), l.Node.ID, l.Node.Kind, l.Node.Name)
	}
}

// lostLine is the text of a lost rule as the text form shows it. A decision
// is its whole prose file, so only its first sentence is shown; --json has
// the rest.
func lostLine(kind, text string) string {
	if kind != impact.RuleDecision {
		return text
	}
	for i := 0; i+1 < len(text); i++ {
		if strings.ContainsRune(".?!", rune(text[i])) && text[i+1] == ' ' {
			return text[:i+1]
		}
	}
	return text
}
