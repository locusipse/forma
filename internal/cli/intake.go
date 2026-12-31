package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/project"
)

// An intake is what a model needs to draft a change set from a drop with no
// tool of its own.
type intake struct {
	Drop     intakeDrop       `json:"drop"`
	Graph    string           `json:"graph"` // the hash of the nodes below
	Nodes    []arch.GraphNode `json:"nodes"`
	SentBack []sentBack       `json:"sent_back"`
	Proposed string           `json:"proposed,omitempty"` // the open proposal made from the drop
}

type intakeDrop struct {
	ID     string       `json:"id"`
	Name   string       `json:"name"`
	Status string       `json:"status"`
	Lines  []intakeLine `json:"lines"`
}

type intakeLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// A sentBack is an earlier change set from the drop that a person rejected.
type sentBack struct {
	Name  string `json:"name"`
	Text  string `json:"text,omitempty"`
	Notes string `json:"notes,omitempty"`
}

// startInputOfIntake prints what an intake run of a project needs of the person
// who starts it: its folder, this program and, in a project folder, their git
// name and email. A folder given as the argument is that folder, also when a
// project has its name; named is --project.
func startInputOfIntake(folder, named string, out, errw io.Writer) int {
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	var p project.Project
	if folder == "" {
		var code int
		if p, code = target(h, named, errw); code != ExitOK {
			return code
		}
	} else if root, ok := graphAt(folder); ok {
		p.Dir = resolveExisting(root)
	} else {
		fmt.Fprintf(errw, "forma: %s is no folder with a graph. Name a project with --project <name, ID or folder>.\n", folder)
		return ExitProblems
	}
	program, err := programPath()
	if err != nil {
		return fail(errw, err)
	}
	input := map[string]any{"project": p.Dir, "forma": program}
	if err := intakeIdentity(input, p.Dir); err != nil {
		return fail(errw, err)
	}
	return writeAnswer(input, out, errw)
}

// runIntake with a drop prints it, its lines numbered, beside the graph it is
// to be worked into, and changes nothing. Without one it starts the intake of
// the new drops in Centurion.
func runIntake(args []string, out, errw io.Writer) int {
	fs := newFlags("intake", "[dir] <drop>\n   or: forma intake [flags]\n   or: forma intake --start-input [dir]", errw)
	start := fs.Bool("start-input", false, "start nothing: print the input of an intake run, as JSON, to start one by hand")
	var asked loopRun
	fs.StringVar(&asked.named, "project", "", "the project, by name, ID or folder; unless given, that of the current directory")
	maxCost := fs.Float64("max-cost", 10, "the most the run may cost, in USD, from 0.05 to 50")
	fs.StringVar(&asked.runID, "run", "", "show the intake with this run ID, also one that has ended")
	fs.BoolVar(&asked.stop, "stop", false, "stop the active intake; what was approved stays in the graph")
	usage := fs.Usage
	fs.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nWithout a drop, it starts the intake of the new drops, or comes back to the active one.\n"+loopExits)
	}
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	loop := false
	fs.Visit(func(f *flag.Flag) {
		asked.given = asked.given || f.Name == "max-cost"
		loop = loop || f.Name != "start-input" && f.Name != "project"
	})
	if asked.given && !(*maxCost >= 0.05 && *maxCost <= 50) {
		return fail(errw, errNoLimit)
	}
	if *start {
		if len(pos) > 1 || loop || len(pos) == 1 && asked.named != "" {
			fs.Usage()
			return ExitUsage
		}
		folder := ""
		if len(pos) == 1 {
			folder = pos[0]
		}
		return startInputOfIntake(folder, asked.named, out, errw)
	}
	if len(pos) == 0 {
		if asked.runID != "" && (asked.named != "" || asked.stop) {
			fs.Usage()
			return ExitUsage
		}
		input := map[string]any{"options": map[string]any{"max_cost_usd": *maxCost}}
		return intakeCommand.run(asked, input, func(folder string) error { return intakeIdentity(input, folder) },
			intakeWords, out, errw)
	}
	root, ref := ".", ""
	switch {
	case len(pos) == 1 && !loop && asked.named == "":
		ref = pos[0]
	case len(pos) == 2 && !loop && asked.named == "":
		root, ref = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	g, _, code, ok := p.loadRefusing("the drop is not read", errw)
	if !ok {
		return code
	}
	n, err := g.Resolve(ref)
	if err == nil && n.Kind != arch.DropKind {
		err = fmt.Errorf("%s is a %s, not a drop", n.Path, n.Kind)
	}
	if err != nil {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	text, err := n.Prose()
	if err != nil {
		return fail(errw, err)
	}
	a := intake{Drop: intakeDrop{ID: n.ID, Name: n.Path, Status: n.Manifest.Status}, SentBack: []sentBack{}}
	for i, l := range arch.DropLines(text) {
		a.Drop.Lines = append(a.Drop.Lines, intakeLine{i + 1, l})
	}
	if a.Graph, err = arch.ReadHash(g.Dir); err != nil {
		return fail(errw, err)
	}
	if a.Nodes, err = g.Design(); err != nil {
		return fail(errw, err)
	}
	for _, b := range g.SentBack(n) {
		why, err := b.Prose()
		if err != nil {
			return fail(errw, err)
		}
		a.SentBack = append(a.SentBack, sentBack{b.Name, why, b.Manifest.Notes})
	}
	if open := g.OpenChange(n); open != nil {
		a.Proposed = open.Path
	}
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "%s\n", b)
	return ExitOK
}

// An editSet is what forma propose --edits reads: a change set as a model gives
// it.
type editSet struct {
	Graph      string           `json:"graph"` // the hash that forma intake gave
	Name       string           `json:"name"`
	Text       string           `json:"text"`
	Undo       string           `json:"undo"`
	Edits      []arch.Edit      `json:"edits"`
	Statements []arch.Statement `json:"statements"`
}

func readEditSet(raw []byte) (editSet, error) {
	var s editSet
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return s, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return s, errors.New("there is more than one value")
	}
	tidyEdits(s.Edits)
	return s, nil
}

// tidyEdits reads edits as a model gives them.
func tidyEdits(edits []arch.Edit) {
	for i := range edits {
		// a manifest may be given as JSON text, which a reply schema can hold
		var text string
		if m := edits[i].Manifest; string(m) == "null" {
			edits[i].Manifest = nil
		} else if json.Unmarshal(m, &text) == nil {
			edits[i].Manifest = json.RawMessage(strings.TrimSpace(text))
		}
		// a model that fills every field gives "" for one it does not use
		if t := edits[i].Text; t != nil && *t == "" {
			edits[i].Text = nil
		}
	}
}

// A markedCopy is a copy of a graph with a set of edits made to it.
type markedCopy struct {
	folder   string
	items    []arch.Item
	unplaced []arch.Span
}

// drawUp makes the edits in a copy of the graph and marks them against the
// drop. A refusal is the second value: it names new nodes by their labels, as
// the edits do. The caller removes the folder.
func drawUp(g *arch.Graph, drop *arch.Node, set editSet) (c markedCopy, refused string, err error) {
	if c.folder, err = os.MkdirTemp("", "forma-edits-*"); err != nil {
		return c, "", err
	}
	dir := filepath.Join(c.folder, "graph")
	var labels arch.Labels
	refuse := func(why string) (markedCopy, string, error) {
		why = strings.ReplaceAll(why, dir+string(filepath.Separator), "")
		return c, labels.Name(strings.TrimSpace(why)), nil
	}
	if err := arch.CopyGraph(g.Dir, dir, atomicfile.Write); err != nil {
		return c, "", err
	}
	copied, _, err := arch.Load(dir)
	if err != nil {
		return c, "", err
	}
	labels, err = copied.ApplyEdits(set.Edits, atomicfile.Write)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err.Error())
	}
	if err != nil {
		return c, "", err
	}
	var said bytes.Buffer
	changed, code, ok := openForImpact(c.folder, "the changed graph", &said)
	if !ok && code == ExitProblems {
		// the problems, without the line that says which folder has them
		problems, _, _ := strings.Cut(said.String(), "\nforma: ")
		return refuse("the edits leave the graph with errors:\n" + problems)
	}
	if !ok {
		return c, "", errors.New(strings.TrimSpace(said.String()))
	}
	text, err := drop.Prose()
	if err != nil {
		return c, "", err
	}
	c.items, c.unplaced, err = arch.MarkItems(g, changed.G, labels, set.Statements, text)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err.Error())
	}
	if err != nil {
		return c, "", err
	}
	for _, it := range c.items {
		if n := changed.G.ByID(it.Node); it.Part == arch.WholeNode && it.Does == arch.OpAdd && n.Kind == "decision" && it.Mark != arch.Stated {
			return refuse(fmt.Sprintf("%s is a decision that no passage of the drop states: give the passage for its part %q, or make it a question", n.ID, arch.WholeNode))
		}
	}
	return c, "", nil
}
