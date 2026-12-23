package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/impact"
	"github.com/locusipse/forma/internal/patch"
	"github.com/locusipse/forma/internal/units"
)

// A changeReport is what a proposal keeps beside its change: what lint and
// impact said of the changed graph when it was proposed.
type changeReport struct {
	Forma   string        `json:"forma"`
	Version int           `json:"version"`
	Lint    lintCounts    `json:"lint"`
	Impact  impact.Report `json:"impact"`
}

type lintCounts struct {
	Errors   int      `json:"errors"` // always 0: a graph with errors is not proposed
	Warnings []string `json:"warnings"`
}

// A proposed is the answer of forma propose --json.
type proposed struct {
	ID      string       `json:"id"`
	Name    string       `json:"name"`
	Status  string       `json:"status"`
	Undo    string       `json:"undo,omitempty"`
	Files   []string     `json:"files"`
	Applies bool         `json:"applies"`
	Why     string       `json:"why,omitempty"`
	Report  changeReport `json:"report"`
}

// runPropose keeps the difference between two copies of a graph in the
// project's graph as an open proposal. It adds that one node and, for a change
// made from a drop, marks the drop processed. It applies nothing and does not
// commit.
func runPropose(args []string, out, errw io.Writer) int {
	fs := newFlags("propose", "[dir] <changed>", errw)
	baseDir := fs.String("base", "", "the graph the changed copy was made from (default: the project's graph as it is)")
	name := fs.String("name", "", "the proposal's name (default: made from its ID)")
	textFile := fs.String("text", "", "a Markdown file that says what the change does and why, or - for the standard input")
	from := fs.String("from", "", "the drop the change was made from, which is marked processed")
	undo := fs.String("undo", "", "what the change costs to undo: "+strings.Join(arch.Undos, ", "))
	asJSON := fs.Bool("json", false, "write the answer as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, changedDir := ".", ""
	switch len(pos) {
	case 1:
		changedDir = pos[0]
	case 2:
		root, changedDir = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	if *undo != "" && !slices.Contains(arch.Undos, *undo) {
		fmt.Fprintf(errw, "forma: --undo is one of %s, not %q\n", strings.Join(arch.Undos, ", "), *undo)
		return ExitUsage
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	var text []byte
	switch *textFile {
	case "":
	case "-":
		text, err = io.ReadAll(stdin)
	default:
		text, err = os.ReadFile(*textFile)
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read the proposal's text: %w", err))
	}
	if *baseDir == "" {
		*baseDir = root
	}
	base, code, ok := openForImpact(*baseDir, "the base graph", errw)
	if !ok {
		return code
	}
	changed, code, ok := openForImpact(changedDir, "the changed graph", errw)
	if !ok {
		return code
	}
	refuse := func(err error) int {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	diff, err := arch.Difference(base.G, changed.G)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err)
	}
	if err != nil {
		return fail(errw, err)
	}
	rep, err := impact.Compare(base, changed)
	var clash *units.CaseError
	if errors.As(err, &clash) {
		return refuse(fmt.Errorf("%w: it is not proposed", clash))
	}
	if err != nil {
		return fail(errw, err)
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	change := arch.ChangeSet{Name: *name, Text: string(text), Undo: *undo, Base: base.G, Changed: changed.G, Diff: diff}
	var drop *arch.Node
	if *from != "" {
		if drop, err = g.Resolve(*from); err != nil {
			return refuse(fmt.Errorf("--from: %w", err))
		}
		if drop.Kind != arch.DropKind {
			return refuse(fmt.Errorf("--from names a drop, and %s is a %s", drop.Path, drop.Kind))
		}
		change.From = drop.ID
	}
	report := changeReport{Forma: "change-report", Version: 1, Lint: lintCounts{Warnings: warningsOf(changed.G)}, Impact: rep}
	if change.Report, err = json.MarshalIndent(report, "", "  "); err != nil {
		return fail(errw, err)
	}
	change.Report = append(change.Report, '\n')
	id, named, err := g.AddProposal(change)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err)
	}
	if err != nil {
		return fail(errw, err)
	}
	if drop != nil && drop.Manifest.Status != arch.StatusProcessed {
		if err := markProcessed(drop); err != nil {
			return fail(errw, fmt.Errorf("the proposal %s is added, and its drop is not marked processed: %w; run the command again", id, err))
		}
	}

	files, err := patch.Parse(diff)
	if err != nil {
		return fail(errw, err)
	}
	answer := proposed{ID: id, Name: named, Status: arch.StatusOpen, Undo: *undo, Report: report}
	for _, f := range files {
		answer.Files = append(answer.Files, f.Path)
	}
	tried, err := tryChange(dir, files)
	if err != nil {
		return fail(errw, err)
	}
	defer tried.remove()
	answer.Applies, answer.Why = tried.why == "", tried.why
	if !answer.Applies {
		fmt.Fprintf(errw, "forma: warning: it cannot be accepted as the graph is now: %s\n", answer.Why)
	}
	if *asJSON {
		b, err := json.MarshalIndent(answer, "", "  ")
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "%s\n", b)
		return ExitOK
	}
	fmt.Fprintf(out, "%s: open (%s)\n", named, filepath.Join(dir, id))
	if *undo != "" {
		fmt.Fprintf(out, "to undo: %s\n", *undo)
	}
	writeImpact(out, rep)
	return ExitOK
}

func markProcessed(drop *arch.Node) error {
	src, err := os.ReadFile(drop.File())
	if err != nil {
		return err
	}
	next, err := arch.SetStatus(src, arch.StatusProcessed, "", "", "")
	if err != nil {
		return err
	}
	return atomicfile.Write(drop.File(), next)
}

// warningsOf lists the warnings of a graph with their places in it.
func warningsOf(g *arch.Graph) []string {
	out := []string{}
	_, problems, err := arch.Load(g.Dir)
	if err != nil {
		return out
	}
	for _, p := range problems {
		if p.Severity == diag.Warning {
			if rel, err := filepath.Rel(g.Dir, p.Loc.File); err == nil {
				p.Loc.File = filepath.ToSlash(rel)
			}
			out = append(out, p.String())
		}
	}
	return out
}

// A trial is a graph with a change applied to a copy of it.
type trial struct {
	folder string // the project folder of the copy
	why    string // why the change cannot be applied, or ""
}

func (t trial) dir() string { return filepath.Join(t.folder, "graph") }
func (t trial) remove()     { os.RemoveAll(t.folder) }

// tryChange applies a change to a copy of the graph in dir and lints it, so that
// nothing is written to the graph before the whole result is known to be good.
func tryChange(dir string, files []patch.File) (trial, error) {
	folder, err := os.MkdirTemp("", "forma-change-*")
	if err != nil {
		return trial{}, err
	}
	t := trial{folder: folder}
	if err := arch.CopyGraph(dir, t.dir(), atomicfile.Write); err != nil {
		t.remove()
		return trial{}, err
	}
	if err := arch.ApplyChange(t.dir(), files, atomicfile.Write); err != nil {
		t.why = err.Error()
		return t, nil
	}
	_, problems, err := arch.Load(t.dir())
	if err != nil {
		t.remove()
		return trial{}, err
	}
	var errs []string
	for _, p := range problems {
		if p.Severity == diag.Error {
			if rel, err := filepath.Rel(t.dir(), p.Loc.File); err == nil {
				p.Loc.File = filepath.ToSlash(rel)
			}
			errs = append(errs, p.String())
		}
	}
	if len(errs) > 0 {
		t.why = "the graph would have errors:\n" + strings.Join(errs, "\n")
	}
	return t, nil
}

// acceptChange applies the change a proposal holds and then writes manifest, in
// which it is accepted. Nothing is written when any part of the change cannot
// be applied or the result has lint errors. The status is written last: a
// command that was cut off leaves the proposal open, and accepting it again
// applies what is left.
func acceptChange(g *arch.Graph, n *arch.Node, manifest []byte, out, errw io.Writer) int {
	files, err := n.Change()
	if err != nil {
		return fail(errw, err)
	}
	tried, err := tryChange(g.Dir, files)
	if err != nil {
		return fail(errw, err)
	}
	defer tried.remove()
	if tried.why != "" {
		fmt.Fprintf(errw, "forma: %s cannot be applied, so nothing is changed: %s\n", n.Path, tried.why)
		return ExitProblems
	}
	// what it touches in the graph as it is now, which may have moved on since
	// it was proposed; a graph with errors has no impact to report
	var rep *impact.Report
	if before, _, ok := openForImpact(g.Dir, "", io.Discard); ok {
		if after, _, ok := openForImpact(tried.folder, "", io.Discard); ok {
			if r, err := impact.Compare(before, after); err == nil {
				rep = &r
			}
		}
	}
	if err := arch.ApplyChange(g.Dir, files, atomicfile.Write); err != nil {
		fmt.Fprintf(errw, "forma: %s is not accepted: %v\n", n.Path, err)
		return ExitProblems
	}
	if err := atomicfile.Write(n.File(), manifest); err != nil {
		return fail(errw, fmt.Errorf("the change of %s is applied and its status is not written: %w; accept it again", n.Path, err))
	}
	fmt.Fprintf(out, "%s: open -> accepted (%s)\n", n.Path, n.File())
	if rep != nil {
		writeImpact(out, *rep)
	}
	return ExitOK
}
