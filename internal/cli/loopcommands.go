package cli

// forma queue and forma intake start their workflow in Centurion, or join the
// one that is active for the graph's folder, and show it. The workflows are
// installed once for all projects: a run is told the folder and the program,
// and is granted those.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/units"
	"github.com/locusipse/forma/loops"
)

// errNothingToStart is what a command's check gives when a run would have
// nothing to do, which it has said.
var errNothingToStart = errors.New("there is nothing to start")

var queueCommand = runCommand{
	word: "queue", a: "A queue", noun: "Queue", workflow: loops.Queue, named: "--project ", blanks: true,
	lasts:   "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped: "What you approved is in the graph.",
	steps: map[string]string{
		"queue":  "reading the open questions",
		"briefs": "writing the briefs",
		"groups": "grouping them",
	},
	progress: "a model is working on the open questions",
}

var intakeCommand = runCommand{
	word: "intake", a: "An intake", noun: "Intake", workflow: loops.Intake, named: "--project ", blanks: true,
	lasts:   "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped: "What you approved is in the graph; forma intake goes on with the other drops.",
	steps: map[string]string{
		"inbox":   "reading the inbox",
		"read":    "reading a drop",
		"draft":   "drawing a proposal",
		"propose": "checking the proposal",
		"record":  "keeping your decision",
	},
	progress: "a model is working on a drop",
	goOn:     goOnIntake,
}

// goOnIntake is the command that takes up what an intake left, with what is left
// of its limit: what was counted for a lost turn is spent.
func goOnIntake(info centurion.Info) string {
	var result intakeResult
	if !resultOf(info, &result, func(r intakeResult) bool { return r.Project != "" }) || result.MaxCost <= 0 {
		return ""
	}
	command := func(limit float64) string {
		return formaRun(fmt.Sprintf("intake --project %s --max-cost %.2f", project.ShellWord(nameOfFolder(result.Project)), limit))
	}
	// Whole cents, and never more than is left.
	left := math.Floor((result.MaxCost-result.Cost)*100+1e-6) / 100
	if left < 0.05 {
		return fmt.Sprintf("The limit of %.2f USD is used up. To go on with a new one: %s", result.MaxCost, command(result.MaxCost))
	}
	return "To go on: " + command(left)
}

// nameOfFolder is the name of the project whose folder this is, else the folder.
func nameOfFolder(folder string) string {
	h, err := project.DefaultHome()
	if err != nil {
		return folder
	}
	known, _, err := h.List()
	at := slices.IndexFunc(known, func(p project.Project) bool { return sameProject(p.Dir, folder) })
	if err != nil || at < 0 {
		return folder
	}
	return known[at].Name
}

// graphAt is the folder of the graph that dir holds or is.
func graphAt(dir string) (string, bool) {
	if _, err := arch.Dir(dir); err != nil {
		return "", false
	}
	g, err := openGraphProject(dir)
	return g.root, err == nil
}

// target is the folder whose graph a queue or an intake works: that of the
// project named by name, ID or folder, else the current directory, else the
// folder of the project that claims the repository here. Its ID is the folder,
// which is what a run is told and found by.
func target(h project.Home, named string, errw io.Writer) (project.Project, int) {
	var p project.Project
	at := func(folder, name string) (project.Project, int) {
		folder = resolveExisting(folder)
		if name == "" {
			name = folder
		}
		return project.Project{ID: folder, Name: name, Dir: folder}, ExitOK
	}
	const hint = "Name one with --project <name, ID or folder>."
	if named != "" {
		known, err := h.Get(named)
		if err == nil {
			return at(known.Dir, known.Name)
		}
		if folder, ok := graphAt(named); ok {
			return at(folder, "")
		}
		fmt.Fprintf(errw, "forma: %v, and %s is no folder with a graph. %s\n", err, named, hint)
		return p, ExitProblems
	}
	if folder, ok := graphAt("."); ok {
		return at(folder, "")
	}
	// Outside a git repository no project claims anything.
	known, claimed, err := h.Find(".")
	if err != nil || !claimed {
		fmt.Fprintln(errw, "forma: there is no graph here, and no project claims this repository. "+hint)
		return p, ExitProblems
	}
	return at(known.Dir, known.Name)
}

// A loopRun is what one command line of a queue or an intake asks.
type loopRun struct {
	named string // --project
	runID string // --run
	stop  bool   // --stop
	given bool   // an option of the run was given
}

// run does what extract does, for a workflow of one folder: input is what a
// start gives beside the folder and the program, and before completes it when a
// run is about to be started.
func (r runCommand) run(asked loopRun, input map[string]any, before func(folder string) error,
	words func(etui.State, centurion.Info) (string, string), out, errw io.Writer) int {
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	ctx, done := signals()
	if r.ctx != nil {
		done()
		ctx, done = signal.NotifyContext(r.ctx, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	}
	defer done()
	c, code := r.find(errw)
	if code != ExitOK {
		return code
	}
	show := func(ctx context.Context, run shownRun) int { return r.show(ctx, c, run, words, out, errw) }
	if asked.runID != "" {
		conn, err := c.Connect(ctx)
		if err != nil {
			return r.centurionFailed(errw, c, err)
		}
		defer conn.Close()
		if _, err := conn.Get(ctx, asked.runID); err != nil {
			return fail(errw, fmt.Errorf("read %s: %w", asked.runID, err))
		}
		conn.Close()
		return show(ctx, shownRun{id: asked.runID})
	}
	p, code := target(h, asked.named, errw)
	if code != ExitOK {
		return code
	}
	if !asked.stop {
		if code := r.ready(ctx, c, h, errw); code != ExitOK {
			return code
		}
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return r.centurionFailed(errw, c, err)
	}
	defer conn.Close()
	if asked.stop {
		return r.stop(ctx, c, conn, p, out, errw)
	}
	program, err := programPath()
	if err != nil {
		return fail(errw, err)
	}
	input["project"], input["forma"] = p.Dir, program
	// Asked before the home is locked: another command does not wait for a
	// person's answer. A run that is active is joined, and nothing is asked.
	if active, err := r.active(ctx, conn, p.ID); err == nil && len(active) == 0 {
		if earlier(ctx, c, conn, r.word, p, out) && onTerminal(out) && !agreed(ctx, out) {
			fmt.Fprintln(errw, "forma: nothing was started")
			return ExitProblems
		}
	}
	r.before = func() (bool, int) {
		if before != nil {
			if err := before(p.Dir); errors.Is(err, errNothingToStart) {
				return true, ExitOK
			} else if err != nil {
				fmt.Fprintln(errw, "forma:", err)
				return true, ExitProblems
			}
		}
		return false, ExitOK
	}
	run, joined, code := r.joinOrStart(ctx, c, conn, h, p, input, errw)
	if code != ExitOK || run.id == "" {
		return code
	}
	if joined {
		r.joined(out, p.Name, asked.given)
	}
	if r.told != nil {
		r.progress, r.lasts = r.told(run.input, joined)
	}
	conn.Close()
	return show(ctx, run)
}

// earlierWait is the most a start waits to learn of an earlier install's runs.
const earlierWait = 3 * time.Second

// earlier says that a run of the workflow as loops/install.py installed it,
// "forma-<word>", still waits or works on this folder: it is not joined, so a
// new one asks the same again. It reports whether it named one; what cannot be
// read in time is left out.
func earlier(ctx context.Context, c *centurion.Centurion, conn *centurion.Conn, word string, p project.Project, out io.Writer) bool {
	ctx, cancel := context.WithTimeout(ctx, earlierWait)
	defer cancel()
	runs, err := conn.GrantedTo(ctx, "forma-"+word, p.Dir)
	if err != nil {
		return false
	}
	for _, run := range runs {
		fmt.Fprintf(out, "An earlier install's %s of %s is still active (run %s), and is not joined here. "+
			"To answer it: %[4]s %[3]s. To stop it: %[5]s %[3]s\n",
			word, p.Name, project.ShellWord(run.ID), centurionRun(c, "gate list"), centurionRun(c, "run cancel"))
	}
	return len(runs) > 0
}

// agreed asks a person at a terminal whether to start a run all the same. Enter
// and "y" or "yes" do; every other answer, the end of the input and an interrupt
// do not.
func agreed(ctx context.Context, out io.Writer) bool {
	fmt.Fprint(out, "Start a new run? [Enter starts it, n does not] ")
	said := make(chan string, 1)
	go func() {
		line, err := bufio.NewReader(stdin).ReadString('\n')
		if err != nil {
			line = "no"
		}
		said <- line
	}()
	select {
	case line := <-said:
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "", "y", "yes":
			return true
		}
	case <-ctx.Done():
		fmt.Fprintln(out)
	}
	return false
}

// intakeIdentity gives a run of intake or queue on a project folder the person's git name and
// email: a step has an empty home, and applying a change is a commit there. A
// graph beside its code is committed by the person, so its run needs nothing.
func intakeIdentity(input map[string]any, root string) error {
	folder, ok, err := projectFolderOf(root)
	if err != nil || !ok {
		return err
	}
	if err := canAccept(folder); err != nil {
		return err
	}
	return withGitIdentity(input, folder)
}

func runQueue(args []string, out, errw io.Writer) int {
	set := newFlags("queue", "", errw)
	var asked loopRun
	set.StringVar(&asked.named, "project", "", "the project, by name, ID or folder; unless given, that of the current directory")
	set.StringVar(&asked.runID, "run", "", "show the queue run with this ID, also one that has ended")
	set.BoolVar(&asked.stop, "stop", false, "stop the active queue run; what was approved stays in the graph")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nRun it again to come back to an active run. "+loopExits)
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) > 0 || asked.runID != "" && (asked.named != "" || asked.stop) {
		set.Usage()
		return ExitUsage
	}
	input := map[string]any{}
	return queueCommand.run(asked, input, func(folder string) error { return intakeIdentity(input, folder) },
		queueWords, out, errw)
}

const loopExits = "Exit codes: 0 done or left, 1 failed or stopped,\n" +
	"2 usage or I/O error, 3 Centurion or Claude Code cannot be used, 4 waits for an answer and\n" +
	"there is no terminal."

// endedEarly is what is shown of a run that did not get a result.
func endedEarly(noun string, state etui.State, info centurion.Info) (string, bool) {
	switch state {
	case etui.Cancelled:
		return noun + " was stopped. What you approved is in the graph.", true
	case etui.Failed:
		var failure struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		why := ""
		if json.Unmarshal(info.Error, &failure) == nil {
			why = failure.Message
		}
		if why == "" {
			why = "Centurion ended it as " + info.Status
		}
		return noun + " failed: " + strings.TrimRight(why, ".\n") + ". What you approved before is in the graph.", true
	}
	return "", false
}

// resultOf reads a run's result, which a delivery start wraps in "result".
func resultOf[T any](info centurion.Info, result *T, read func(T) bool) bool {
	if err := json.Unmarshal(info.Result, result); err != nil {
		return false
	}
	if read(*result) {
		return true
	}
	var wrapped struct {
		Result json.RawMessage `json:"result"`
	}
	return json.Unmarshal(info.Result, &wrapped) == nil && json.Unmarshal(wrapped.Result, result) == nil && read(*result)
}

type queueResult struct {
	Moved []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"moved"`
	Left    []string `json:"left"`
	Changed []string `json:"changed"`
	// Status, Choice and Hash are given in a project folder: what was approved.
	Failed    []struct{ ID, Error, Status, Choice, Hash string }
	Waiting   []string `json:"waiting"`
	Oversized []string `json:"oversized"`

	NotCommitted []string `json:"not_committed"`
	SpecsLeft    []string `json:"specs_left"`
	Project      string   `json:"project"` // the folder of the graph
}

func queueWords(state etui.State, info centurion.Info) (string, string) {
	if why, ended := endedEarly("Queue", state, info); ended {
		return "", why
	}
	var result queueResult
	if !resultOf(info, &result, func(r queueResult) bool { return r.Moved != nil }) {
		return "Queue ended: " + string(info.Result), ""
	}
	lines := []string{"Queue is done. Moved " + strconv.Itoa(len(result.Moved)) + " records."}
	count := func(what string, ids []string) {
		if len(ids) > 0 {
			lines = append(lines, what+": "+strings.Join(ids, ", "))
		}
	}
	count("Left open by you", result.Left)
	count("Changed during the run, so not moved", result.Changed)
	for _, f := range result.Failed {
		lines = append(lines, "Not moved: "+f.ID+": "+f.Error)
		if f.Status != "" {
			// What was approved is given by hand, and no new queue asks a model again.
			words := "record --commit --if-hash " + project.ShellWord(f.Hash)
			if f.Choice != "" {
				words += " --answer " + project.ShellWord(f.Choice)
			}
			lines = append(lines, "  To move it as you approved, once that is mended: "+
				formaRun(words+" "+project.ShellWord(result.Project)+" "+project.ShellWord(f.ID)+" "+f.Status))
		}
	}
	count("Waiting for another run", result.Waiting)
	count("Too long for a run", result.Oversized)
	for _, n := range result.NotCommitted {
		lines = append(lines, "NOT COMMITTED: "+n)
	}
	for _, m := range result.Moved {
		if m.Status == arch.StatusAnswered {
			lines = append(lines, "An answer is kept on its question and is in no spec: only a decision binds what is built; "+
				"the forma:steer skill writes one.")
			break
		}
	}
	lines = append(lines, whatNext(result.Project, result.SpecsLeft)...)
	return strings.Join(lines, "\n"), ""
}

type intakeResult struct {
	ChangeSets []struct {
		Drop   string `json:"drop"`
		Name   string `json:"name"`
		Status string `json:"status"`
		Error  string `json:"error"`
	} `json:"change_sets"`
	NotCommitted []string `json:"not_committed"`
	SpecsLeft    []string `json:"specs_left"`
	Left         []struct {
		Drop  string `json:"drop"`
		State string `json:"state"`
		Why   string `json:"why"`
	} `json:"left"`
	Waiting []string `json:"waiting"`
	Project string   `json:"project"` // the folder of the graph
	Cost    float64  `json:"cost_usd"`
	MaxCost float64  `json:"max_cost_usd"`
	turnFacts
}

func intakeWords(state etui.State, info centurion.Info) (string, string) {
	if why, ended := endedEarly("Intake", state, info); ended {
		return "", why
	}
	var result intakeResult
	if !resultOf(info, &result, func(r intakeResult) bool { return r.ChangeSets != nil }) {
		return "Intake ended: " + string(info.Result), ""
	}
	lines := []string{"Intake is done."}
	if result.Failed != nil {
		lines[0] = "Intake ended, and a model turn failed."
	}
	if len(result.ChangeSets) == 0 {
		lines = append(lines, "No change set was made.")
	}
	for _, c := range result.ChangeSets {
		line := c.Drop + ": " + c.Name + " is " + strings.ReplaceAll(c.Status, "_", " ")
		if c.Error != "" {
			line += ": " + c.Error
		}
		lines = append(lines, line)
	}
	for _, n := range result.NotCommitted {
		lines = append(lines, "NOT COMMITTED: "+n)
	}
	for _, l := range result.Left {
		lines = append(lines, l.Drop+" is left ("+l.State+"): "+l.Why)
	}
	if len(result.Waiting) > 0 {
		lines = append(lines, "Waiting for another run: "+strings.Join(result.Waiting, ", "))
	}
	lines = append(lines, costLine(result.Cost, result.Unknown, result.MaxCost))
	lines = append(lines, whatNext(result.Project, result.SpecsLeft)...)
	return strings.Join(lines, "\n"), ""
}

// whatNext says what is open in the graph of this folder after an intake or a
// queue, with the command that closes each thing, and where the design is.
// left are the specs the run did not write because a person had. A result of an
// earlier version of a workflow names no folder, and a graph that cannot be
// read is left out.
func whatNext(folder string, left []string) []string {
	if folder == "" {
		return nil
	}
	dir, err := arch.Dir(folder)
	if err != nil {
		return nil
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return nil
	}
	questions, changes := 0, 0
	for _, n := range g.Nodes {
		switch {
		case n.Kind == "question" && n.Manifest.Status == arch.StatusOpen:
			questions++
		case n.Kind == "proposal" && n.Manifest.Status == arch.StatusOpen:
			changes++
		}
	}
	name, look := nameOfFolder(folder), "the folder "+dir
	if name != folder {
		look = formaRun("project open "+project.ShellWord(name)) + ", or " + look
	}
	queue := formaRun("queue --project " + project.ShellWord(name))
	at := project.ShellWord(folder)
	var lines []string
	switch {
	case questions == 1:
		lines = append(lines, "1 open question in the design. To answer it: "+queue)
	case questions > 1:
		lines = append(lines, fmt.Sprintf("%d open questions in the design. To answer them: %s", questions, queue))
	}
	if changes > 0 {
		lines = append(lines, fmt.Sprintf("Proposed changes that wait for your decision: %d. To see them: %s",
			changes, formaRun("query record "+at)))
	}
	green, err := greenOf(folder, "")
	if err == nil {
		missing := green.Missing
		if len(missing.Errors) > 0 {
			lines = append(lines, "The graph has errors. To list them: "+formaRun("lint "+at))
		}
		if n := len(missing.Gaps); n > 0 {
			lines = append(lines, fmt.Sprintf("Gaps that keep the design from being green: %d. No forma command closes one: "+
				"the forma:gap-check skill proposes edits. To list them: %s", n, formaRun("green "+at)))
		}
		if parts := uncheckedParts(missing.Gaps); len(parts) > 0 {
			const most = 10
			if len(parts) > most {
				parts = append(parts[:most:most], fmt.Sprintf("and %d more", len(parts)-most))
			}
			lines = append(lines, "Parts with no check: "+strings.Join(parts, ", ")+". The forma:gap-check skill proposes them.")
		}
		// In a project's folder the specs are committed, and none a person wrote is
		// written over. Beside code, forma spec has the folder to itself.
		write, ok := formaRun("spec "+at), ""
		if _, inProject, err := projectFolderOf(folder); err == nil && inProject {
			write = formaRun("spec --commit " + at)
		} else {
			ok = ". It replaces the Markdown files of generated/specs: move one of your own out first"
		}
		unwritten := 0
		for _, spec := range missing.Specs {
			if !slices.Contains(left, spec.Path) {
				unwritten++
			}
		}
		if unwritten > 0 {
			lines = append(lines, "Specs that are missing or stale. To write them: "+write+ok)
		}
	}
	if len(left) > 0 {
		var edited, staged []string
		versions, _ := project.StagedVersions(folder, units.SpecDir)
		for _, file := range left {
			if _, ok := versions[file]; ok {
				staged = append(staged, file)
			} else {
				edited = append(edited, file)
			}
		}
		if len(edited) > 0 {
			lines = append(lines, "Left as it is, because forma did not write what it holds: "+strings.Join(edited, ", ")+". "+
				"Move it out of generated/specs to keep it; then "+formaRun("spec --commit "+at)+" writes what is missing.")
		}
		if len(staged) > 0 {
			lines = append(lines, "Left as it is, because a version of it is staged and not committed: "+strings.Join(staged, ", ")+
				". Commit it, or unstage it with git restore --staged; then run "+formaRun("spec --commit "+at)+".")
		}
	}
	if err == nil && green.Green && changes == 0 {
		lines = append(lines, "The design is green: nothing in it is open.")
	}
	return append(lines, "The design: "+look)
}

var errNoLimit = errors.New("--max-cost is from 0.05 to 50")

// uncheckedParts are the names of the nodes that no-evals gaps are about, as the
// gaps' messages give them.
func uncheckedParts(gaps []greenGap) []string {
	var names []string
	for _, gap := range gaps {
		if gap.Code != "no-evals" {
			continue
		}
		if quoted, err := strconv.QuotedPrefix(gap.Message); err == nil {
			if name, err := strconv.Unquote(quoted); err == nil {
				names = append(names, name)
			}
		}
	}
	return names
}
