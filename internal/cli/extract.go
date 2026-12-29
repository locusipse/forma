package cli

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/extract"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/loops"
)

// The commands of the extract workflow. forma workflows writes the folder
// Centurion loads it from; forma extract-step is what its run executes, and is
// all the run may execute. A step's refusal is one of graph, uncommitted,
// repositories, not-read, too-large, reply, code-changed or graph-changed.

// workflowFolder writes the folder of workflows into Forma's home.
func workflowFolder(h project.Home) (loops.Folder, error) {
	program, err := programPath()
	if err != nil {
		return loops.Folder{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return loops.Folder{}, err
	}
	defer unlock()
	home, err := filepath.EvalSymlinks(h.Dir)
	if err != nil {
		return loops.Folder{}, err
	}
	return loops.Write(home, program)
}

// launcherEnv names the script that started this program, when what installed
// Forma keeps one at a path that an update does not change.
const launcherEnv = "FORMA_LAUNCHER"

// programPath is the forma program that the workflows' grants name: the launcher
// that started this one, else this program's own file. Centurion asks a person
// again about a program at a new path, so a launcher saves them the question
// after an update. A launcher is a file named forma that can be run and answers
// --version as forma does.
func programPath() (string, error) {
	if launcher := os.Getenv(launcherEnv); filepath.IsAbs(launcher) && filepath.Base(launcher) == "forma" {
		if info, err := os.Stat(launcher); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 && answersAsForma(launcher) {
			return launcher, nil
		}
	}
	program, err := os.Executable()
	if err == nil {
		program, err = filepath.EvalSymlinks(program)
	}
	if err != nil {
		return "", fmt.Errorf("find the forma program: %w", err)
	}
	return program, nil
}

// answersAsForma asks a launcher for its version, so that no run is granted a
// program that is something else.
func answersAsForma(program string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, "--version")
	cmd.WaitDelay = time.Second
	said, err := cmd.Output()
	return err == nil && strings.HasPrefix(string(said), "forma ")
}

func runWorkflows(args []string, out, errw io.Writer) int {
	fs := newFlags("workflows", "", errw)
	asJSON := fs.Bool("json", false, "write the folder and its workflows as JSON")
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	if len(pos) > 0 {
		fs.Usage()
		return ExitUsage
	}
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	folder, err := workflowFolder(h)
	if err != nil {
		return fail(errw, err)
	}
	if *asJSON {
		return writeAnswer(folder, out, errw)
	}
	fmt.Fprintf(out, "wrote the workflows to %s\n", folder.Path)
	for _, w := range folder.Workflows {
		fmt.Fprintf(out, "  %s@%d\n", w.Name, w.Version)
	}
	fmt.Fprintf(out, "Centurion loads them when its config.toml has:\n\n%s\n", folder.Config())
	return ExitOK
}

func extractUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: forma extract-step facts <project> [--max-cost USD]")
	fmt.Fprintln(w, "       forma extract-step select <project>              (the choice on the standard input)")
	fmt.Fprintln(w, "       forma extract-step task <project> --step atlas|parts|features [--system ID] [--max-bytes N]")
	fmt.Fprintln(w, "       forma extract-step check <project> --step ... [--system ID]  (a reply on the standard input)")
	fmt.Fprintln(w, "       forma extract-step apply <project> --step ... [--system ID]  (a reply on the standard input)")
	fmt.Fprintln(w, "These are the steps of the extract workflow. Each takes --home DIR for Forma's home and --git JSON")
	fmt.Fprintln(w, "for the person's git settings.")
}

// An extraction is one step on one project.
type extraction struct {
	home    project.Home
	project project.Project
	graph   string // its folder
	errw    io.Writer
}

func runExtractStep(args []string, out, errw io.Writer) int {
	if len(args) == 0 {
		extractUsage(errw)
		return ExitUsage
	}
	what := args[0]
	if what == "-h" || what == "--help" || what == "help" {
		extractUsage(out)
		return ExitOK
	}
	if !slices.Contains([]string{"facts", "select", "task", "check", "apply"}, what) {
		fmt.Fprintf(errw, "forma: unknown extract step %q\n\n", what)
		extractUsage(errw)
		return ExitUsage
	}
	fs := newFlags("extract-step "+what, "<project>", errw)
	home := fs.String("home", "", "Forma's home (default: $FORMA_HOME or ~/.forma)")
	users := fs.String("git", "", gitUsage)
	step := fs.String("step", "", "atlas, parts or features")
	system := fs.String("system", "", "the ID of the system that parts and features are of")
	maxBytes := fs.Int("max-bytes", 60000, "how much of the facts one model turn is given")
	maxCost := fs.Float64("max-cost", 0, "with facts: the most the run may cost, to be told to the person")
	pos, code, ok := parse(fs, args[1:])
	if !ok {
		return code
	}
	if len(pos) != 1 {
		extractUsage(errw)
		return ExitUsage
	}
	if err := gitUsers(*users); err != nil {
		return fail(errw, err)
	}
	h, p, err := stepProject(*home, pos[0])
	if err != nil {
		return fail(errw, err)
	}
	x := extraction{home: h, project: p, graph: filepath.Join(p.Dir, project.GraphDir), errw: errw}

	g, refused := x.load()
	if refused != nil {
		return writeAnswer(refused, out, errw)
	}
	switch what {
	case "select":
		return x.choose(g, out)
	case "facts", "task": // asked before the model is paid
		dirty, err := project.Uncommitted(p.Dir, project.GraphDir)
		if err != nil {
			return writeAnswer(stepRefusal{"graph", err.Error()}, out, errw)
		}
		if dirty {
			return writeAnswer(x.uncommitted(), out, errw)
		}
		if err := project.CanCommit(p.Dir); err != nil {
			return writeAnswer(stepRefusal{"graph", err.Error()}, out, errw)
		}
	}
	if what != "facts" {
		if *step != extract.Atlas && *step != extract.Parts && *step != extract.Features {
			fmt.Fprintf(errw, "forma: --step is atlas, parts or features, not %q\n", *step)
			return ExitUsage
		}
	}
	facts, err := extract.Read(p.Repositories)
	if err != nil {
		return fail(errw, err)
	}
	if len(facts.Repositories) == 0 {
		return writeAnswer(stepRefusal{"repositories",
			"no repository of the project is on this machine with a commit to read: " + strings.Join(facts.LeftOut, "; ")}, out, errw)
	}
	if what == "facts" {
		return x.facts(g, facts, *maxBytes, *maxCost, out)
	}
	drawing := extract.Step{Name: *step}
	if drawing.Name != extract.Atlas {
		drawing.System = g.ByID(*system)
		if drawing.System == nil || drawing.System.Kind != "system" {
			fmt.Fprintf(errw, "forma: --system names no system of the graph: %q\n", *system)
			return ExitUsage
		}
	}
	if what == "task" {
		return x.task(g, facts, drawing, *maxBytes, out)
	}
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return fail(errw, err)
	}
	return x.draw(what == "apply", facts, drawing, raw, out)
}

// load reads the project's graph, which must lint.
func (x extraction) load() (*arch.Graph, *stepRefusal) {
	var said bytes.Buffer
	g, _, ok := openForImpact(x.project.Dir, "the project's graph", &said)
	if !ok {
		return nil, &stepRefusal{"graph", strings.TrimSpace(said.String())}
	}
	return g.G, nil
}

func (x extraction) uncommitted() stepRefusal {
	return stepRefusal{"uncommitted", "the graph has changes that are not committed: commit or restore them in " + x.project.Dir + ", then run extract again"}
}

// A drawnSystem is a system that parts and features can be drawn of.
type drawnSystem struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Code     bool   `json:"code"` // the graph says which code it came from
	Parts    int    `json:"parts"`
	Features int    `json:"features"`
}

// drawnSystems lists the systems of the graph that are built. One that says no
// code it came from is drawn from all of the project's.
func drawnSystems(g *arch.Graph) []drawnSystem {
	out := []drawnSystem{}
	for _, n := range g.Nodes {
		if n.Kind != "system" || n.Parked() {
			continue
		}
		s := drawnSystem{ID: n.ID, Name: n.Name, Code: extract.ParseFrom(n.Manifest.From) != nil}
		for _, c := range n.Children {
			switch fam, _ := arch.FamilyOf(c.Kind); fam {
			case arch.FamilyArchitecture:
				s.Parts++
			case arch.FamilyIntent:
				s.Features++
			}
		}
		out = append(out, s)
	}
	return out
}

// choose reads which systems a person named: "all", "none", or names.
func (x extraction) choose(g *arch.Graph, out io.Writer) int {
	raw, err := io.ReadAll(stdin)
	if err != nil {
		return fail(x.errw, err)
	}
	systems := drawnSystems(g)
	chosen, unknown := []drawnSystem{}, []string{}
	words := strings.FieldsFunc(strings.ToLower(string(raw)), func(r rune) bool { return strings.ContainsRune(" ,;\t\r\n", r) })
	for _, w := range words {
		w = strings.Trim(w, ".'\"`")
		at := slices.IndexFunc(systems, func(s drawnSystem) bool { return strings.ToLower(s.Name) == w })
		switch {
		case w == "" || w == "and" || w == "none" && len(words) == 1:
		case w == "all" && len(words) == 1:
			chosen = systems
		case at < 0:
			unknown = append(unknown, cutWord(w))
		case !slices.ContainsFunc(chosen, func(s drawnSystem) bool { return s.ID == systems[at].ID }):
			chosen = append(chosen, systems[at])
		}
	}
	return writeAnswer(map[string]any{"systems": chosen, "unknown": unknown[:min(len(unknown), 10)]}, out, x.errw)
}

func cutWord(w string) string {
	w = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, strings.ToValidUTF8(w, "?"))
	if r := []rune(w); len(r) > 48 {
		return string(r[:48])
	}
	return w
}

// The most of the start gate's summary, which Centurion cuts off at 16 KB.
const maxStartSummary = 15000

// facts says what there is to read, before the first model call.
func (x extraction) facts(g *arch.Graph, facts *extract.Facts, maxBytes int, maxCost float64, out io.Writer) int {
	task, view, tooLarge, err := x.taskText(g, facts, extract.Step{Name: extract.Atlas}, maxBytes)
	if err != nil {
		return fail(x.errw, err)
	}
	lines := []string{"Extract draws the graph of " + x.project.Name + " from its code, top down. Code is read at each repository's last commit, and never changed.", "",
		"To read: " + facts.Size() + "."}
	for _, r := range facts.Repositories[:min(len(facts.Repositories), 30)] {
		line := fmt.Sprintf("  %s at %s: %d files", r.Name, r.Revision[:12], r.Files)
		if r.Uncommitted > 0 {
			line += fmt.Sprintf("; %d files with uncommitted changes are read as committed, or not at all", r.Uncommitted)
		}
		lines = append(lines, line)
	}
	if n := len(facts.Repositories) - 30; n > 0 {
		lines = append(lines, fmt.Sprintf("  and %d more", n))
	}
	lines = append(lines, "", fmt.Sprintf("The first model turn is given %d KB of facts and of what the graph holds; no turn is given more than %d KB.",
		(len(task)+1023)/1024, (maxBytes+1023)/1024))
	if len(view.LeftOut) > 0 {
		lines = append(lines, "Left out:")
		for _, l := range view.LeftOut[:min(len(view.LeftOut), 20)] {
			lines = append(lines, "- "+l)
		}
		if len(view.LeftOut) > 20 {
			lines = append(lines, fmt.Sprintf("- and %d more", len(view.LeftOut)-20))
		}
	}
	if maxCost > 0 {
		lines = append(lines, "", fmt.Sprintf("Each model turn costs at most 1 USD. The whole run costs at most %.2f USD: no turn starts that could pass it.", maxCost))
	}
	if n := len(drawnSystems(g)); n > 0 {
		lines = append(lines, "", fmt.Sprintf("The graph has %d %s already: only what is missing is proposed, and no node there is changed.",
			n, plural(n, "system", "systems")))
	}
	end := "\n\nNothing is added to the graph without your approval. Approve to start."
	summary := strings.Join(lines, "\n")
	if most := maxStartSummary - len(end); len(summary) > most {
		summary = strings.ToValidUTF8(summary[:most], "")
	}
	answer := map[string]any{
		"summary": summary + end, "systems": drawnSystems(g), "left_out": append([]string{}, view.LeftOut...),
		"revisions": facts.Revisions(),
	}
	if tooLarge != "" {
		answer["too_large"] = tooLarge
	}
	return writeAnswer(answer, out, x.errw)
}

// task answers with what one model turn reads.
func (x extraction) task(g *arch.Graph, facts *extract.Facts, step extract.Step, maxBytes int, out io.Writer) int {
	if missing := notRead(facts, step); len(missing) > 0 {
		return writeAnswer(stepRefusal{"not-read", "its code is in " + strings.Join(missing, ", ") +
			", which could not be read on this machine"}, out, x.errw)
	}
	text, view, tooLarge, err := x.taskText(g, facts, step, maxBytes)
	if err != nil {
		return fail(x.errw, err)
	}
	if tooLarge != "" {
		return writeAnswer(stepRefusal{"too-large", tooLarge}, out, x.errw)
	}
	hash, err := arch.ReadHash(x.graph)
	if err != nil {
		return fail(x.errw, err)
	}
	// As text: the run hands it on and does not write it again.
	return writeAnswer(map[string]any{
		"task": string(text), "graph": hash, "revisions": facts.Revisions(), "left_out": append([]string{}, view.LeftOut...),
	}, out, x.errw)
}

// notRead names the repositories the code of the step's system is in, when none
// of them was read: a model could say nothing of it that check takes.
func notRead(facts *extract.Facts, step extract.Step) []string {
	if step.System == nil {
		return nil
	}
	var missing []string
	for _, place := range extract.ParseFrom(step.System.Manifest.From) {
		if slices.ContainsFunc(facts.Repositories, func(r *extract.Repository) bool { return r.Name == place.Repository }) {
			return nil
		}
		if !slices.Contains(missing, place.Repository) {
			missing = append(missing, place.Repository)
		}
	}
	return missing
}

// taskText is what one model turn reads, in at most maxBytes. It holds no ID and
// no path of this machine. tooLarge says why it cannot be that short.
func (x extraction) taskText(g *arch.Graph, facts *extract.Facts, step extract.Step, maxBytes int) (text []byte, view extract.View, tooLarge string, err error) {
	var scope []extract.Place
	task := map[string]any{"task": "extract", "step": step.Name}
	for _, n := range g.Nodes {
		if n.Kind == arch.ProductKind {
			task["product"] = n.Name
		}
	}
	existing := []extract.Node{}
	for _, n := range extract.Nodes(g) {
		if step.System != nil {
			system := n.System == step.System.Name
			if !system && n.Kind != "system" {
				continue
			}
		} else if n.Kind != "system" {
			continue
		}
		if r := []rune(n.Intent); len(r) > 160 {
			n.Intent = string(r[:160])
		}
		existing = append(existing, n)
	}
	if step.System != nil {
		scope = extract.ParseFrom(step.System.Manifest.From)
		task["system"] = map[string]any{"name": step.System.Name, "intent": step.System.Manifest.Intent, "code": scope}
	}
	task["existing"] = existing
	rest, err := json.Marshal(task)
	if err != nil {
		return nil, view, "", err
	}
	// The facts get what the rest of the task leaves of the bound.
	view = facts.View(scope, maxBytes-len(rest)-len(`,"facts":`))
	task["facts"] = view
	if text, err = json.Marshal(task); err != nil {
		return nil, view, "", err
	}
	if len(text) > maxBytes {
		tooLarge = fmt.Sprintf("the facts and the graph do not fit in %d bytes, even cut to the least: they take %d. Give extract a larger --max-read",
			maxBytes, len(text))
	}
	return text, view, tooLarge, nil
}

// A drawInput is what check and apply read.
type drawInput struct {
	Graph     string            `json:"graph"` // the hash that task gave
	Revisions map[string]string `json:"revisions"`
	Reply     extract.Reply     `json:"reply"`
}

// draw holds a reply against the code and the graph, and with apply adds it to
// the graph: as a change set that is accepted, in one commit.
func (x extraction) draw(apply bool, facts *extract.Facts, step extract.Step, raw []byte, out io.Writer) int {
	refuse := func(kind, why string) int { return writeAnswer(stepRefusal{kind, why}, out, x.errw) }
	var in drawInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return fail(x.errw, fmt.Errorf("read the reply: %w", err))
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])
	if apply {
		unlock, err := x.home.Lock()
		if err != nil {
			return fail(x.errw, err)
		}
		defer unlock()
	}
	g, refused := x.load()
	if refused != nil {
		return writeAnswer(refused, out, x.errw)
	}
	if apply {
		if n, plan := appliedBefore(g, hash); n != nil {
			return x.finish(n.ID, plan, out) // the command was cut off
		}
		dirty, err := project.Uncommitted(x.project.Dir, project.GraphDir)
		if err != nil {
			return refuse("graph", err.Error())
		}
		if dirty {
			return writeAnswer(x.uncommitted(), out, x.errw)
		}
		if err := project.CanCommit(x.project.Dir); err != nil {
			return refuse("graph", err.Error())
		}
	}
	if !maps.Equal(in.Revisions, facts.Revisions()) {
		return refuse("code-changed", changedCode(in.Revisions, facts.Revisions()))
	}
	now, err := arch.ReadHash(x.graph)
	if err != nil {
		return fail(x.errw, err)
	}
	if now != in.Graph {
		return refuse("graph-changed", "the graph changed since the proposal was drawn")
	}
	if step.System != nil {
		step.System = g.ByID(step.System.ID)
	}
	plan, why := extract.Check(g, facts, step, in.Reply)
	if why != "" {
		return refuse("reply", why)
	}
	if plan.Empty() {
		return writeAnswer(plan, out, x.errw)
	}

	// The edits are made in a copy, which must lint.
	folder, err := os.MkdirTemp("", "forma-extract-*")
	if err != nil {
		return fail(x.errw, err)
	}
	defer os.RemoveAll(folder)
	dir := filepath.Join(folder, project.GraphDir)
	if err := arch.CopyGraph(x.graph, dir, atomicfile.Write); err != nil {
		return fail(x.errw, err)
	}
	copied, _, err := arch.Load(dir)
	if err != nil {
		return fail(x.errw, err)
	}
	if _, err := copied.ApplyEdits(plan.Edits, atomicfile.Write); errors.Is(err, arch.ErrChange) {
		return refuse("reply", err.Error())
	} else if err != nil {
		return fail(x.errw, err)
	}
	var said bytes.Buffer
	changed, _, ok := openForImpact(folder, "the changed graph", &said)
	if !ok {
		return refuse("reply", "the graph would have errors:\n"+errorLines(said.String(), dir+string(filepath.Separator)))
	}
	if !apply {
		return writeAnswer(plan, out, x.errw)
	}

	base, _, ok := openForImpact(x.project.Dir, "the project's graph", x.errw)
	if !ok {
		return ExitProblems
	}
	name := "extract-" + step.Name
	if step.System != nil {
		name += "-" + step.System.Name
	}
	var answer bytes.Buffer
	change := arch.ChangeSet{Name: base.G.FreeName(name), Text: plan.Summary + "\n", Undo: "cheap"}
	if code := keepChange(x.graph, base, changed, change, "", changeReport{Edits: hash, Extract: plan}, nil, true, &answer, x.errw); code != ExitOK {
		return code
	}
	var made proposed
	if err := json.Unmarshal(answer.Bytes(), &made); err != nil {
		return fail(x.errw, err)
	}
	return x.finish(made.ID, plan, out)
}

// errorLines keeps the errors of a lint report, with their places in the graph.
func errorLines(report, prefix string) string {
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(report, prefix, ""), "\n") {
		if strings.Contains(line, ": error: ") && len(out) < 10 {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// appliedBefore finds the proposal that the same input made, and what it adds.
func appliedBefore(g *arch.Graph, hash string) (*arch.Node, *extract.Plan) {
	for _, n := range g.Nodes {
		if n.Kind != "proposal" || !n.HasChange() || n.Manifest.Status == arch.StatusRejected {
			continue
		}
		var report changeReport
		if raw, err := n.ChangeReport(); err == nil && json.Unmarshal(raw, &report) == nil && report.Edits == hash && report.Extract != nil {
			return n, report.Extract
		}
	}
	return nil, nil
}

// finish accepts the proposal, which applies it, and commits what it added.
// The person approved it at the run's gate.
func (x extraction) finish(id string, plan *extract.Plan, out io.Writer) int {
	g, _, err := arch.Load(x.graph)
	if err != nil {
		return fail(x.errw, err)
	}
	n := g.ByID(id)
	files, err := n.Change()
	if err != nil {
		return fail(x.errw, err)
	}
	if n.Manifest.Status == arch.StatusOpen {
		if code := moveRecord(x.graph, id, arch.StatusAccepted, "", "", "", "", io.Discard, x.errw); code != ExitOK {
			return code
		}
	}
	folders := map[string]bool{path.Join(project.GraphDir, id): true}
	for _, f := range files {
		top, _, _ := strings.Cut(f.Path, "/")
		folders[path.Join(project.GraphDir, top)] = true
	}
	paths := slices.Collect(maps.Keys(folders))
	sort.Strings(paths)
	if err := project.Commit(x.project.Dir, "Extract: "+n.Name, paths...); err != nil {
		return fail(x.errw, fmt.Errorf("the change %s is applied and not committed: %w", id, err))
	}
	return writeAnswer(struct {
		Applied string `json:"applied"`
		*extract.Plan
	}{id, plan}, out, x.errw)
}

func changedCode(was, now map[string]string) string {
	var out []string
	for name, rev := range now {
		if was[name] != rev {
			out = append(out, fmt.Sprintf("%s is now at %s", name, rev[:12]))
		}
	}
	sort.Strings(out)
	if len(out) == 0 {
		return "the repositories on this machine are not those the proposal was drawn from"
	}
	return "the code changed while the proposal was drawn: " + strings.Join(out, ", ")
}
