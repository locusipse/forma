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
		"fmt":          {"Rewrite the graph's files in one canonical layout and assign missing node ids", runFmt},
		"config":       {"List, set and check what a person can set for Forma on this machine", runConfig},
		"check":        {"The structure check: the imports of the code the placement file names must be ones the graph allows", runCheck},
		"change":       {"Change a project's design whole or not at all: read, try, apply, propose", runChange},
		"ask":          {"Add one open question to the graph, given as JSON in a file or on the standard input given as -", runAsk},
		"drop":         {"Put a text in the inbox: a file, or the standard input given as -, kept word for word as a drop in the graph", runDrop},
		"diagram":      {"Draw the architecture graph, or one opened node of it, as Mermaid", runDiagram},
		"lint":         {"Check the architecture graph in graph/: kinds, ids, references and records; or a pattern file given as a path; report every problem", runLint},
		"id":           {"Print the node whose id ends with the given text, with or without its prefix; with --expose, mint the ID of an exposed item", runID},
		"view":         {"Build the SQLite view of the architecture graph in .forma/view.sqlite; it refuses a graph with lint errors", runView},
		"query":        {"Answer one named query on the view as JSON: node, neighbours, closure, thread, dependents, evals, status, queue, record, inbox, gaps, shape", runQuery},
		"workflows":    {"Write the folder of workflows that Centurion loads, such as forma/extract, into Forma's home", runWorkflows},
		"intake":       {"Start the intake of a project's new drops, in Centurion; or, with a drop, print it beside the graph as JSON", runIntake},
		"queue":        {"Work a project's open questions and proposals, in Centurion: each group stops for your approval", runQueue},
		"skill":        {"Print a file of one of the plugin's skills, as this program carries it", runSkill},
		"extract":      {"Draw a project's graph from its code, in Centurion: each step stops for your approval", runExtract},
		"repair":       {"Repair the links of a project that point at nothing, in Centurion: each repair stops for your approval", runRepair},
		"catch-up":     {"Bring a project's pinned links forward, in Centurion: the change stops for your approval", runCatchUp},
		"work-step":    {"The steps the repair, catch-up and onboarding workflows run", runWorkStep},
		"extract-step": {"The steps the extract workflow runs: the facts of the code, and checking and applying a proposal", runExtractStep},
		"units":        {"Write what a builder needs of a project as JSON: its units, their evals, what the commits say is built and the results loaded", runUnits},
		"green":        {"Say whether a node and all under it, or the whole graph, has no mechanical gap, no open question or proposal, and current specs; the judged gaps are not part of it", runGreen},
		"explorer":     {"Serve the graph of a folder and open it in the browser", runExplorer},
		".":            {"Open the project of the current directory in the terminal screen; with none, ask to start one or to add to one", runHere},
		"project":      {"Create, extend, list, open (on the terminal screen) and version projects, each a folder in Forma's home: new, start, add, list, open, version, scan, make, onboard", runProject},
		"link":         {"Link a node to an item another project exposes, and check the links: add, list, check, move, replace", runLink},
		"serve":        {"Serve the graph to a page on 127.0.0.1: a JSON API over the view and the notes, and the files of a built page", runServe},
		"evals":        {"Write the eval data file generated/evals.json for a workflow runner: every accept line, invariant, promise, budget and contract", runEvals},
		"results":      {"Load the results file a workflow runner wrote into the view, so a node's eval status can be queried", runResults},
		"note":         {"Add, list and export the notes on the graph's nodes, kept in .forma/notes.sqlite", runNote},
		"render":       {"Write a quick view of the architecture graph as a document in generated/: product, as a PRD", runRender},
		"spec":         {"Write the level four spec of every component of the architecture graph into generated/specs/; it refuses a graph with lint errors", runUnitSpecs},
		"impact":       {"Compare the graph with a base graph in another folder and report the nodes added, removed and changed, the units that go stale and the evals to redo", runImpact},
		"propose":      {"Keep a changed copy of the graph as an open proposal: the difference, what it touches and why; accepting it with forma record applies it", runPropose},
		"record":       {"Move a decision, proposal, question or drop to a status its kind allows, by rewriting the status in its file; with --since <commit>, list the records whose status changed since that commit", runRecord},
		"plan":         {"Write the build plan of the architecture graph, the components in waves with their specs and feature changes, to generated/plan.json; it refuses a graph with lint errors or a requires cycle", runUnitPlan},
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
	recoverProjects(errw)
	return c.run(args[1:], out, errw)
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "forma: the architecture graph in graph/ and what is built from it. It calls no model; extract has Centurion call one.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage: forma <command> [flags] [arguments]")
	fmt.Fprintln(w)
	var names []string
	for n := range commands {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(w, "  %-12s %s\n", n, commands[n].summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run forma <command> -h for its flags and exit codes. Common ones: 0 ok, 1 problems found, 2 usage or I/O error.")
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
