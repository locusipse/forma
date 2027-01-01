package cli

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/locusipse/forma/internal/extract"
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

	// The records that accepting it moves, because its new decisions settle them:
	Answers  []string `json:"answers,omitempty"`  // the open questions they cite
	Replaces []string `json:"replaces,omitempty"` // the accepted decisions they supersede

	// Of a change set made from edits:
	Edits string      `json:"edits,omitempty"` // their hash
	Items []arch.Item `json:"items,omitempty"` // every part the edits touch, stated or inferred
	// Unchecked are the nodes the edits add or leave with nothing to check them by.
	Unchecked []string `json:"unchecked,omitempty"`

	// Of a change set that extract made: what it adds, to answer the same when
	// its apply is run again.
	Extract *extract.Plan `json:"extract,omitempty"`
}

type lintCounts struct {
	Errors   int      `json:"errors"` // always 0: a graph with errors is not proposed
	Warnings []string `json:"warnings"`
}

// A proposed is the answer of forma propose --json.
type proposed struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Status   string       `json:"status"`
	Text     string       `json:"text,omitempty"`
	Undo     string       `json:"undo,omitempty"`
	Files    []string     `json:"files"`
	Applies  bool         `json:"applies"`
	Why      string       `json:"why,omitempty"`
	Unplaced []arch.Span  `json:"unplaced,omitempty"`
	Report   changeReport `json:"report"`
}

// A refusal is the answer of forma propose --edits --json when it proposes
// nothing. Refused is graph-changed when the graph is not the one the edits were
// made for, and edits when they can be mended.
type refusal struct {
	Refused string `json:"refused"`
	Why     string `json:"why"`
}

// runPropose keeps the difference between two copies of a graph in the
// project's graph as an open proposal. It adds that one node and, for a change
// made from a drop, marks the drop processed. It applies nothing and does not
// commit.
func runPropose(args []string, out, errw io.Writer) int {
	fs := newFlags("propose", "[dir] <changed>\n   or: forma propose --edits <file | -> --from <drop> [--json] [dir]", errw)
	baseDir := fs.String("base", "", "the graph the changed copy was made from (default: the project's graph as it is)")
	name := fs.String("name", "", "the proposal's name (default: made from its ID)")
	textFile := fs.String("text", "", "a Markdown file that says what the change does and why, or - for the standard input")
	from := fs.String("from", "", "the drop the change was made from, which is marked processed")
	undo := fs.String("undo", "", "what the change costs to undo: "+strings.Join(arch.Undos, ", "))
	editsFile := fs.String("edits", "", "in place of <changed>: a JSON file of edits to make in a copy of the graph, or - for the standard input; each part is marked stated or inferred")
	asJSON := fs.Bool("json", false, "write the answer as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, changedDir := ".", ""
	if *editsFile != "" {
		if len(pos) > 1 || *from == "" || *baseDir != "" || *name != "" || *textFile != "" || *undo != "" {
			fmt.Fprintln(errw, "forma: --edits takes --from <drop> and at most the project's folder: the name, the text and the cost to undo are in the edits")
			return ExitUsage
		}
		if len(pos) == 1 {
			root = pos[0]
		}
		return proposeEdits(root, *editsFile, *from, *asJSON, out, errw)
	}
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
	change := arch.ChangeSet{Name: *name, Text: string(text), Undo: *undo}
	return keepChange(dir, base, changed, change, *from, changeReport{}, nil, *asJSON, out, errw)
}

// keepChange adds the difference between two graphs as an open proposal to the
// graph in dir, and answers with it. With a drop it marks that processed, with
// the lines nothing was made from.
func keepChange(dir string, base, changed impact.Graph, change arch.ChangeSet, from string, report changeReport, unplaced []arch.Span, asJSON bool, out, errw io.Writer) int {
	refuse := func(err error) int {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	settled, folder, err := settle(base, changed, &report)
	defer os.RemoveAll(folder)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err)
	}
	if err != nil {
		return fail(errw, err)
	}
	diff, err := arch.Difference(base.G, changed.G, settled.G)
	if errors.Is(err, arch.ErrChange) {
		return refuse(err)
	}
	if err != nil {
		return fail(errw, err)
	}
	rep, err := impact.Compare(base, settled)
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
	change.Base, change.Changed, change.Diff = base.G, settled.G, diff
	var drop *arch.Node
	if from != "" {
		if drop, err = g.Resolve(from); err != nil {
			return refuse(fmt.Errorf("--from: %w", err))
		}
		if drop.Kind != arch.DropKind {
			return refuse(fmt.Errorf("--from names a drop, and %s is a %s", drop.Path, drop.Kind))
		}
		change.From = drop.ID
	}
	report.Forma, report.Version = "change-report", 1
	report.Lint, report.Impact = lintCounts{Warnings: warningsOf(settled.G)}, rep
	if report.Edits != "" {
		var added []string
		for _, n := range rep.Nodes.Added {
			added = append(added, n.ID)
		}
		report.Unchecked = settled.G.Unchecked(added)
		// And the nodes that lose the last check they had.
		for _, n := range rep.Nodes.Changed {
			if id := []string{n.ID}; len(base.G.Unchecked(id)) == 0 {
				report.Unchecked = append(report.Unchecked, settled.G.Unchecked(id)...)
			}
		}
	}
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
		if err := markProcessed(drop, unplaced); err != nil {
			return fail(errw, fmt.Errorf("the proposal %s is added, and its drop is not marked processed: %w; run the command again", id, err))
		}
	}
	return answerProposed(dir, proposed{
		ID: id, Name: named, Status: arch.StatusOpen, Text: change.Text, Undo: change.Undo, Report: report, Unplaced: unplaced,
	}, diff, asJSON, out, errw)
}

// settle gives the changed graph with the records moved that its new decisions
// settle, and names them in the report. That is a copy in folder, which the
// caller removes, or the changed graph itself when there are none.
func settle(base, changed impact.Graph, report *changeReport) (settled impact.Graph, folder string, err error) {
	if folder, err = os.MkdirTemp("", "forma-settled-*"); err != nil {
		return changed, "", err
	}
	dir := filepath.Join(folder, "graph")
	if err = arch.CopyGraph(changed.G.Dir, dir, atomicfile.Write); err != nil {
		return changed, folder, err
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return changed, folder, err
	}
	report.Answers, report.Replaces, err = g.Settle(base.G, atomicfile.Write)
	if err != nil || len(report.Answers)+len(report.Replaces) == 0 {
		return changed, folder, err
	}
	var said bytes.Buffer
	settled, _, ok := openForImpact(folder, "the changed graph", &said)
	if !ok {
		return changed, folder, errors.New(strings.TrimSpace(said.String()))
	}
	return settled, folder, nil
}

// answerProposed says what a proposal holds and whether it can be accepted.
func answerProposed(dir string, answer proposed, diff []byte, asJSON bool, out, errw io.Writer) int {
	files, err := patch.Parse(diff)
	if err != nil {
		return fail(errw, err)
	}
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
	if asJSON {
		b, err := json.MarshalIndent(answer, "", "  ")
		if err != nil {
			return fail(errw, err)
		}
		fmt.Fprintf(out, "%s\n", b)
		return ExitOK
	}
	fmt.Fprintf(out, "%s: open (%s)\n", answer.Name, filepath.Join(dir, answer.ID))
	if answer.Undo != "" {
		fmt.Fprintf(out, "to undo: %s\n", answer.Undo)
	}
	writeMarks(out, answer)
	writeImpact(out, answer.Report.Impact)
	return ExitOK
}

// proposeEdits makes the edits a model gave in a copy of the graph, marks every
// part of them against the drop and keeps the result as an open proposal. The
// same edits given again answer with the proposal they made: the IDs of new
// nodes are minted each time, so the difference alone would not say so.
func proposeEdits(root, file, from string, asJSON bool, out, errw io.Writer) int {
	refuse := func(kind, why string) int {
		if asJSON {
			b, _ := json.MarshalIndent(refusal{kind, why}, "", "  ")
			fmt.Fprintf(out, "%s\n", b)
		}
		fmt.Fprintf(errw, "forma: %s\n", why)
		return ExitProblems
	}
	var raw []byte
	var err error
	if file == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read the edits: %w", err))
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	base, code, ok := openForImpact(root, "the project's graph", errw)
	if !ok {
		return code
	}
	drop, err := base.G.Resolve(from)
	if err == nil && drop.Kind != arch.DropKind {
		err = fmt.Errorf("%s is a %s, not a drop", drop.Path, drop.Kind)
	}
	if err != nil {
		fmt.Fprintf(errw, "forma: --from: %v\n", err)
		return ExitProblems
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if n := base.G.OpenChange(drop); n != nil {
		return proposedBefore(dir, n, drop, hash, asJSON, out, errw)
	}
	set, err := readEditSet(raw)
	if err != nil {
		return refuse("edits", fmt.Sprintf("the edits cannot be read: %v", err))
	}
	if !slices.Contains(arch.Undos, set.Undo) {
		return refuse("edits", fmt.Sprintf("undo is one of %s, not %q", strings.Join(arch.Undos, ", "), set.Undo))
	}
	now, err := arch.ReadHash(dir)
	if err != nil {
		return fail(errw, err)
	}
	if set.Graph != now {
		return refuse("graph-changed", fmt.Sprintf("the graph is not the one the edits were made for: its hash is %s, not %s", now, set.Graph))
	}
	c, why, err := drawUp(base.G, drop, set)
	defer os.RemoveAll(c.folder)
	if err != nil {
		return fail(errw, err)
	}
	if why != "" {
		return refuse("edits", why)
	}
	changed, code, ok := openForImpact(c.folder, "the changed graph", errw)
	if !ok {
		return code
	}
	report := changeReport{Edits: hash, Items: c.items}
	change := arch.ChangeSet{Name: base.G.FreeName(set.Name), Text: set.Text, Undo: set.Undo}
	var said bytes.Buffer
	code = keepChange(dir, base, changed, change, drop.ID, report, c.unplaced, asJSON, out, &said)
	if code == ExitProblems {
		return refuse("edits", strings.TrimPrefix(strings.TrimSpace(said.String()), "forma: "))
	}
	fmt.Fprint(errw, said.String())
	return code
}

// proposedBefore answers edits given for a drop that has an open proposal: with
// that proposal when the same edits made it, and with a refusal otherwise.
func proposedBefore(dir string, n, drop *arch.Node, hash string, asJSON bool, out, errw io.Writer) int {
	var report changeReport
	raw, err := n.ChangeReport()
	if err == nil {
		err = json.Unmarshal(raw, &report)
	}
	if err != nil {
		return fail(errw, err)
	}
	if report.Edits != hash {
		fmt.Fprintf(errw, "forma: %s has an open proposal already, %s: accept it or send it back first\n", drop.Path, n.Path)
		return ExitProblems
	}
	diff, err := n.ChangeBytes()
	if err != nil {
		return fail(errw, err)
	}
	text, err := n.Prose()
	if err != nil {
		return fail(errw, err)
	}
	unplaced := drop.Manifest.Unplaced
	if drop.Manifest.Status == arch.StatusNew { // it was cut off before this
		dropped, err := drop.Prose()
		if err != nil {
			return fail(errw, err)
		}
		unplaced = arch.Unplaced(dropped, report.Items)
		if err := markProcessed(drop, unplaced); err != nil {
			return fail(errw, err)
		}
	}
	return answerProposed(dir, proposed{
		ID: n.ID, Name: n.Name, Status: n.Manifest.Status, Text: text, Undo: n.Manifest.Undo, Report: report, Unplaced: unplaced,
	}, diff, asJSON, out, errw)
}

// writeMarks lists the parts of a change set made from edits, and the records
// that accepting any change set moves.
func writeMarks(out io.Writer, a proposed) {
	if len(a.Report.Items) > 0 {
		fmt.Fprintf(out, "parts (%d)\n", len(a.Report.Items))
	}
	for _, it := range a.Report.Items {
		where := ""
		if it.Mark == arch.Stated {
			where = fmt.Sprintf(" (lines %d to %d)", it.First, it.Last)
		}
		fmt.Fprintf(out, "  %s%s  %s %s %s: %s\n", it.Mark, where, it.Does, it.Name, it.Part, it.Value)
	}
	for _, q := range a.Report.Answers {
		fmt.Fprintf(out, "answers the open question %s, which accepting moves to answered\n", q)
	}
	for _, d := range a.Report.Replaces {
		fmt.Fprintf(out, "replaces the decision %s, which accepting moves to superseded\n", d)
	}
	for _, s := range a.Unplaced {
		fmt.Fprintf(out, "not used: lines %d to %d of the drop\n", s.First, s.Last)
	}
}

func markProcessed(drop *arch.Node, unplaced []arch.Span) error {
	src, err := os.ReadFile(drop.File())
	if err != nil {
		return err
	}
	next, err := arch.SetDropStatus(src, arch.StatusProcessed, unplaced)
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
