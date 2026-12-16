// Package cli is the forma command line: a table of subcommands, each
// parsed with the standard flag package.
//
// Exit codes: 0 success; 1 the command ran and found problems, or a check
// failed; 2 bad usage or a file that could not be read or written.
package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Exit codes.
const (
	ExitOK       = 0
	ExitProblems = 1
	ExitUsage    = 2
)

type command struct {
	summary string
	run     func(args []string, out, errw io.Writer) int
}

var commands map[string]command

func init() {
	commands = map[string]command{
		"validate":  {"Check the atlas, maps and targets; report every problem with file, line and column", runValidate},
		"fmt":       {"Rewrite source files in one canonical layout and assign missing rule ids", runFmt},
		"project":   {"Write one spec per unit in a spec shape, a prompt bundle for the prose, and a lock file", runProject},
		"partition": {"Cut one target into ordered units of work, and merge the case writer's cases", runPartition},
		"check":     {"Check a source tree against a target: imports across undeclared boundaries, changed frozen interfaces; in a project with graph/, the structure check", runCheck},
		"diagram":   {"Draw the domain graph or the feature graph of an intent map as Mermaid or Graphviz, with the imports found in code, or one node of an architecture graph as Mermaid", runDiagram},
		"status":    {"List the partitions, units, prose and spec files that are out of date", runStatus},
		"graph":     {"Write the systems, domains, features, units and their staleness as one JSON file for the viewer", runGraph},
		"diff":      {"Compare a map with an earlier version node by node: the version bump and the units to regenerate", runDiff},
		"trace":     {"Follow a rule id to its units, spec files and tests; --missing lists rules no test names", runTrace},
		"extract":   {"Draft a map from the import graph of existing code", runExtract},
		"lint":      {"Check the architecture graph in graph/: kinds, ids, references and records; report every problem", runLint},
		"id":        {"Print the node whose id ends with the given text, with or without its prefix", runID},
		"view":      {"Build the SQLite view of the architecture graph in .forma/view.sqlite; it refuses a graph with lint errors", runView},
		"query":     {"Answer one named query on the view as JSON: node, neighbours, closure, thread, dependents, evals, status, queue, gaps", runQuery},
		"serve":     {"Serve the graph to a page on 127.0.0.1: a JSON API over the view and the notes, and the files of a built page", runServe},
		"evals":     {"Write the eval data file generated/evals.json for a workflow runner: every accept line, invariant, promise, budget and contract", runEvals},
		"results":   {"Load the results file a workflow runner wrote into the view, so a node's eval status can be queried", runResults},
		"note":      {"Add, list and export the notes on the graph's nodes, kept in .forma/notes.sqlite", runNote},
		"render":    {"Write a quick view of the architecture graph as a document in generated/: product, as a PRD", runRender},
		"spec":      {"Write the level four spec of every component of the architecture graph into generated/specs/; it refuses a graph with lint errors", runUnitSpecs},
		"plan":      {"Write the build plan of the architecture graph, the components in waves with their specs and feature changes, to generated/plan.json; it refuses a graph with lint errors or a requires cycle", runUnitPlan},
		"score":     {"Report the six measures of one or more builds from a projection", runScore},
	}
}

// Version is set at build time with -ldflags "-X ...cli.Version=<tag>".
var Version = "dev"

// Run runs the program with the arguments after its name.
func Run(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		usage(out)
		if len(args) == 0 {
			return ExitUsage
		}
		return ExitOK
	}
	if args[0] == "--version" || args[0] == "version" {
		fmt.Fprintln(out, "forma", Version)
		return ExitOK
	}
	c, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(errw, "forma: unknown command %q\n\n", args[0])
		usage(errw)
		return ExitUsage
	}
	return c.run(args[1:], out, errw)
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "forma: intent maps to specs. It never calls a model.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage: forma <command> [flags] [arguments]")
	fmt.Fprintln(w)
	var names []string
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-10s %s\n", n, commands[n].summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run forma <command> -h for its flags. Exit codes: 0 ok, 1 problems found, 2 usage or I/O error.")
}

// newFlags returns a flag set that writes its usage to errw.
func newFlags(name, args string, errw io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(errw)
	fs.Usage = func() {
		fmt.Fprintf(errw, "Usage: forma %s [flags] %s\n", name, args)
		fs.PrintDefaults()
	}
	return fs
}

// parse parses flags, letting them follow the positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, int, bool) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, ExitOK, false
			}
			return nil, ExitUsage, false
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, 0, true
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

// multi is a flag that may be given more than once.
type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(s string) error { *m = append(*m, s); return nil }

func fail(errw io.Writer, err error) int {
	fmt.Fprintln(errw, "forma:", err)
	return ExitUsage
}
