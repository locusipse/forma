package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/build"
	"github.com/locusipse/forma/internal/units"
)

// forma green says whether a cluster, a node and all under it, or with no node
// the whole graph, is ready to be built from: no gap of forma query gaps, no
// open question or proposal, and specs that are generated and current. It is a
// mechanical check: the judged gaps are not part of it.

const judgedNote = "The judged gaps are not part of this check."

// A greenReport is what green answers. Another program reads it.
type greenReport struct {
	Forma      string       `json:"forma"` // "green"
	Version    int          `json:"version"`
	Node       *greenNode   `json:"node"` // null for the whole graph and for a graph with errors
	Graph      string       `json:"graph"`
	Green      bool         `json:"green"`
	Missing    greenMissing `json:"missing"`
	JudgedGaps string       `json:"judged_gaps"` // "not checked"
	inProject  bool         // the graph is that of a project folder
}

type greenNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
}

type greenMissing struct {
	Errors  []string    `json:"errors"` // lint's, of a graph that cannot be read
	Gaps    []greenGap  `json:"gaps"`
	Records []greenNode `json:"records"` // open questions and proposals
	Specs   []greenSpec `json:"specs"`
}

type greenGap struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type greenSpec struct {
	Unit  string `json:"unit"`
	Path  string `json:"path"`
	State string `json:"state"` // missing or stale
}

func runGreen(args []string, out, errw io.Writer) int {
	fs := newFlags("green", "[dir] [node]", errw)
	asJSON := fs.Bool("json", false, "write the answer as JSON")
	usage := fs.Usage
	fs.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nWith no node, the whole graph. One argument that is a folder with a graph is the folder.")
		fmt.Fprintln(errw, "For a node of that name, give both: forma green <dir> <node>.")
		fmt.Fprintln(errw, judgedNote+" Exit codes: 0 green, 1 not, 2 usage or I/O error.")
	}
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, ref := ".", ""
	switch len(pos) {
	case 0:
	case 1:
		if _, err := arch.Dir(pos[0]); err == nil {
			root = pos[0]
		} else {
			ref = pos[0]
		}
	case 2:
		root, ref = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	report, err := greenOf(root, ref)
	if err != nil {
		return fail(errw, err)
	}
	_, report.inProject, _ = projectFolderOf(root)
	return report.write(ref, *asJSON, out, errw)
}

// greenOf says what keeps a node of the graph at root, or with no ref the whole
// graph, from being green. A graph with lint errors is answered by them alone.
func greenOf(root, ref string) (greenReport, error) {
	none := greenReport{}
	p, err := openGraphProject(root)
	if err != nil {
		return none, err
	}
	report := greenReport{Forma: "green", Version: 1, JudgedGaps: "not checked",
		Missing: greenMissing{Errors: []string{}, Gaps: []greenGap{}, Records: []greenNode{}, Specs: []greenSpec{}}}
	g, snap, err := p.readGraph()
	var refused *lintErrors
	switch {
	case errors.As(err, &refused):
		var said bytes.Buffer
		for _, problem := range refused.problems {
			fmt.Fprintln(&said, problem)
		}
		report.Missing.Errors = strings.Split(strings.TrimSpace(said.String()), "\n")
		return report, nil
	case err != nil:
		return none, err
	}
	report.Graph = snap.Built
	set, err := units.New(g, snap)
	if err != nil {
		return none, err
	}
	nodes := g.Nodes
	var names []string
	if ref == "" {
		for _, u := range set.Units {
			names = append(names, u.Name)
		}
	} else {
		n, err := g.Resolve(ref)
		if err != nil {
			return none, err
		}
		report.Node = &greenNode{n.ID, n.Path, n.Kind}
		nodes, names = build.Cluster(n, set)
	}
	in := map[string]bool{}
	for _, c := range nodes {
		in[c.ID] = true
	}
	for _, row := range snap.Gaps {
		// A gap of a file of no node is every cluster's.
		owner, _, _ := strings.Cut(row.File, "/")
		// No library of patterns is built, so there is none to follow: lint
		// warns of a node without one, and it is not held against it here.
		if row.Code != "no-pattern" && (g.ByID(owner) == nil || in[owner]) {
			report.Missing.Gaps = append(report.Missing.Gaps, greenGap{row.File, row.Line, row.Col, row.Code, row.Msg})
		}
	}
	for _, r := range g.Nodes {
		open := (r.Kind == "question" || r.Kind == "proposal") && r.Manifest.Status == arch.StatusOpen && !r.Parked()
		if open && (in[r.ID] || slices.ContainsFunc(r.Manifest.About, func(id string) bool { return in[id] })) {
			report.Missing.Records = append(report.Missing.Records, greenNode{r.ID, r.Path, r.Kind})
		}
	}
	for _, name := range names {
		state, err := specState(p.root, set, name)
		if err != nil {
			return none, err
		}
		if state != "" {
			report.Missing.Specs = append(report.Missing.Specs, greenSpec{name, units.SpecPath(name), state})
		}
	}
	m := report.Missing
	report.Green = len(m.Gaps)+len(m.Records)+len(m.Specs) == 0
	return report, nil
}

func (r greenReport) write(ref string, asJSON bool, out, errw io.Writer) int {
	code := ExitOK
	if !r.Green {
		code = ExitProblems
	}
	if asJSON {
		if written := writeAnswer(r, out, errw); written != ExitOK {
			return written
		}
		return code
	}
	switch {
	case r.Node != nil:
		ref = r.Node.Name
	case ref == "":
		ref = "the graph"
	}
	if r.Green {
		fmt.Fprintf(out, "%s is green. %s\n", ref, judgedNote)
		return code
	}
	fmt.Fprintf(out, "%s is not green:\n", ref)
	for _, e := range r.Missing.Errors {
		fmt.Fprintf(out, "  %s\n", e)
	}
	for _, g := range r.Missing.Gaps {
		fmt.Fprintf(out, "  gap: %s:%d: %s [%s]\n", g.File, g.Line, g.Message, g.Code)
	}
	for _, q := range r.Missing.Records {
		fmt.Fprintf(out, "  open %s: %s\n", q.Kind, q.Name)
	}
	write := "forma spec"
	if r.inProject {
		write += " --commit" // which writes over nothing a person wrote
	}
	for _, s := range r.Missing.Specs {
		fmt.Fprintf(out, "  spec %s: %s (%s)\n", s.State, s.Path, write)
	}
	fmt.Fprintln(out, judgedNote)
	return code
}

// specState is how the generated spec of a unit stands in the project folder
// root: "missing", "stale", or "" when it is current.
func specState(root string, set *units.Set, name string) (string, error) {
	have, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(units.SpecPath(name))))
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "missing", nil
	case err != nil:
		return "", err
	case !bytes.Equal(have, set.Spec(set.Unit(name))):
		return "stale", nil
	}
	return "", nil
}
