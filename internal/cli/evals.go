package cli

import (
	"fmt"
	"io"
	"os"

	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/store"
)

// runEvals writes the eval data file of a graph. Forma never runs an eval:
// a workflow runner reads the file, runs the evals and writes a results file.
func runEvals(args []string, out, errw io.Writer) int {
	fs := newFlags("evals", "[dir]", errw)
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
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	snap, code, ok := p.load(errw, "the eval data file is not written")
	if !ok {
		return code
	}
	doc, err := store.NewEvalsDoc(snap)
	if err != nil {
		return fail(errw, err)
	}
	b, err := store.EncodeJSON(doc)
	if err != nil {
		return fail(errw, err)
	}
	if err := atomicfile.Write(p.evalsPath(), b); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %s: %d evals\n", p.evalsPath(), len(doc.Evals))
	return ExitOK
}

// runResults loads a runner's results file into the project: it keeps a copy
// in .forma/results.json, so that every rebuild of the view loads it again,
// and builds the view with it.
func runResults(args []string, out, errw io.Writer) int {
	fs := newFlags("results", "[dir] <file>", errw)
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, file := ".", ""
	switch len(pos) {
	case 1:
		file = pos[0]
	case 2:
		root, file = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return fail(errw, err)
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	results, bad := store.ParseResults(data)
	if results == nil {
		for _, msg := range bad {
			fmt.Fprintf(errw, "%s: error: %s [bad-results]\n", file, msg)
		}
		fmt.Fprintf(errw, "%d errors\nforma: nothing is loaded\n", len(bad))
		return ExitProblems
	}
	snap, code, ok := p.load(errw, "no results are loaded")
	if !ok {
		return code
	}
	unknown := results.Unknown(snap)
	for _, id := range unknown {
		fmt.Fprintf(errw, "%s: warning: %s is no eval of the graph; ignored [unknown-eval]\n", file, id)
	}
	if len(results.Results) > 0 && len(unknown) == len(results.Results) {
		fmt.Fprintf(errw, "forma: none of the %d results names an eval of this graph, so nothing is loaded; run forma evals again and run those\n", len(unknown))
		return ExitProblems
	}
	stale := results.Graph != snap.Built
	if stale {
		fmt.Fprintf(errw, "forma: warning: the results are of graph %s and the graph is now %s, so every result is marked stale; run the new forma evals file\n",
			short(results.Graph), short(snap.Built))
	}
	if err := p.loadResults(snap, results); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "loaded %d results of %q into %s", len(results.Results)-len(unknown), results.Runner, p.viewPath())
	if stale {
		fmt.Fprint(out, " (stale)")
	}
	fmt.Fprintln(out)
	return ExitOK
}

// loadResults builds the view with the results and keeps them for every later
// rebuild. The view is built first; only when it is in place is the copy that
// rebuilds read replaced. A failure in either step leaves the old view and the
// old copy, so they never disagree.
func (p graphProject) loadResults(snap store.Snapshot, results *store.Results) error {
	encoded, err := results.Encode()
	if err != nil {
		return err
	}
	if err := store.BuildViewWith(p.viewPath(), snap, results); err != nil {
		return err
	}
	return atomicfile.Write(p.resultsPath(), encoded)
}

func short(hash string) string {
	if len(hash) > 8 {
		return hash[:8]
	}
	return hash
}
