package cli

// What a command that runs one of Forma's workflows in Centurion does, as
// extract does: it asks for what may be missing, starts a run or joins the one
// that is active for the project, and shows it until it ends or the person
// leaves. It answers nothing by itself. A message says the command's word, not
// workflow.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/settings"
	"github.com/locusipse/forma/loops"
)

// Exit codes of such a command, beside ExitOK, ExitProblems (the run failed or
// was stopped) and ExitUsage.
const (
	ExitUnavailable = 3 // Centurion or the agent host cannot be used; nothing was changed
	ExitWaiting     = 4 // it waits for an answer, and there is no terminal to give it on
)

const centurionAt = "https://github.com/locusipse/centurion"

// A runCommand is one such command.
type runCommand struct {
	// covers, when set, are the projects that the run is to be of: it is found
	// by any of them in its input's "projects", not by "project".
	covers []string
	// folder, when set, is the folder that such a run is of: a run of it is
	// found also after a rename, and one of another folder is not joined.
	folder string
	// nameOf is the name of a project that such a run is of.
	nameOf   func(id string) string
	word     string // the command: forma <word>
	a        string // the word with its article, such as "An extract"
	noun     string // the word as a sentence starts with it
	workflow string // the workflow of the folder it starts
	lasts    string // what a person who leaves is told of the run's deadline
	named    string // what comes before the project's name to name it: "" or a flag
	blanks   bool   // its grants are filled from the input, which needs a Centurion with the list of what may be granted
	stopped  string // what follows "Stopped the <word> of <project> (run <id>). "
	steps    map[string]string
	progress string
	// before is asked, with the home's lock held, before a run is started when
	// none is active. done says there is nothing to start. Optional.
	before func() (done bool, code int)
	// ctx, when set, is what an interrupt has ended already: nothing is started
	// after one.
	ctx context.Context
	// told, when set, is told of the run that is shown, with its input, and
	// whether it was active already. It gives what the run screen says while a
	// model works, and what is said when the screen is closed.
	told func(input json.RawMessage, joined bool) (progress, lasts string)
	// goOn, when set, is the command that goes on after a run whose model turn
	// gave nothing, or "" where its result does not say; wentOn is told it.
	goOn   func(centurion.Info) string
	wentOn *string
}

// signals ends the context on an interrupt.
func signals() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
}

// find is this machine's Centurion, or why there is none.
func (r runCommand) find(errw io.Writer) (*centurion.Centurion, int) {
	c, err := findCenturion()
	if errors.Is(err, centurion.ErrNotInstalled) {
		return nil, unavailable(errw, r.needsCenturion())
	} else if err != nil {
		return nil, fail(errw, err)
	}
	return c, ExitOK
}

// findCenturion is Centurion, with the program the person has set for it.
func findCenturion() (*centurion.Centurion, error) {
	configured := ""
	if os.Getenv("CENTURION") == "" {
		h, err := project.DefaultHome()
		if err != nil {
			return nil, err
		}
		if configured, err = settings.Value(h.Dir, settings.Centurion); err != nil {
			return nil, err
		}
		if configured == "" {
			configured = os.Getenv(settings.InstalledCenturion)
		}
	}
	return centurion.Find("forma/"+Version, configured)
}

// needsCenturion is what is said when Centurion is not installed.
func (r runCommand) needsCenturion() string {
	return r.word + " needs Centurion, which is not installed: install it (" + centurionAt + "), then run " + formaRun(r.word) + " again"
}

// ready asks for all that a start needs: a Centurion that lists Forma's
// workflows, and the agent host.
func (r runCommand) ready(ctx context.Context, c *centurion.Centurion, h project.Home, errw io.Writer) int {
	listing, err := c.Workflows(ctx)
	if err != nil {
		return r.centurionFailed(errw, c, err)
	}
	if r.blanks {
		if err := c.GrantList(ctx); err != nil {
			return r.centurionFailed(errw, c, err)
		}
	}
	if !centurion.ClaudeCode() {
		return unavailable(errw, r.word+" needs Claude Code, which is not installed: install it and sign in, then run "+formaRun(r.word)+" again")
	}
	dir := filepath.Join(resolveExisting(h.Dir), loops.FolderName) // where Centurion must list the workflows
	if !lists(listing, dir) {
		return r.unlisted(errw, c, dir)
	}
	return ExitOK
}

// projectOf is the project named, or that of the current directory.
func projectOf(h project.Home, args []string, out, errw io.Writer) (project.Project, int) {
	if len(args) == 1 {
		p, err := h.Get(args[0])
		if err != nil {
			return p, refuse(errw, err)
		}
		return p, ExitOK
	}
	p, claimed, err := h.Find(".")
	if err != nil {
		return p, refuse(errw, err)
	}
	if !claimed {
		return askHere(h, out, errw)
	}
	return p, ExitOK
}

// A shownRun is one run to show. Of a run that was named by its ID, neither
// its project nor when it started is known.
type shownRun struct {
	id      string
	name    string
	started time.Time
	input   json.RawMessage // of a run that was started or joined
}

// joinOrStart writes the folder of workflows and gives the active run of the
// project, or starts one. The home's lock is held, so that two commands run at
// once start one between them.
func (r runCommand) joinOrStart(ctx context.Context, c *centurion.Centurion, conn *centurion.Conn, h project.Home, p project.Project,
	input map[string]any, errw io.Writer) (run shownRun, joined bool, code int) {
	run = shownRun{name: p.Name}
	folder, err := workflowFolder(h)
	if err != nil {
		return run, false, fail(errw, err)
	}
	listing, err := c.Workflows(ctx)
	if err != nil {
		return run, false, r.centurionFailed(errw, c, err)
	}
	for _, w := range listing.Workflows {
		if strings.HasPrefix(w.Name, loops.Prefix+"/") && len(w.Problems) > 0 {
			return run, false, unavailable(errw, fmt.Sprintf("Centurion cannot load %s: %s; see %s", w.Name, w.Problems[0], centurionRun(c, "workflow list")))
		}
	}
	unlock, err := h.Lock()
	if err != nil {
		return run, false, fail(errw, err)
	}
	defer unlock()
	active, err := r.active(ctx, conn, p.ID)
	if err != nil {
		return run, false, r.centurionFailed(errw, c, err)
	}
	if len(active) > 0 {
		if r.folder != "" {
			if why := notThisFolder(p.ID, active[0]); why != "" {
				fmt.Fprintln(errw, "forma:", why)
				return run, false, ExitProblems
			}
		}
		if r.covers != nil && !r.holdsAll(active[0]) {
			fmt.Fprintf(errw, "forma: %s of some of these projects is already active, and nothing was started. Follow it with %s --run %s, and run this again when it has ended.\n",
				strings.ToLower(r.a[:1])+r.a[1:], formaRun(r.word), active[0].ID)
			return run, false, ExitProblems
		}
		run.id, run.started, run.input = active[0].ID, active[0].Created, active[0].Input
		return run, true, ExitOK
	}
	if r.before != nil {
		if done, code := r.before(); done {
			return run, false, code
		}
	}
	// The command's workflow and those it runs as children.
	var names []string
	var version uint64
	for _, w := range folder.Workflows {
		if w.Name != r.workflow && !strings.HasPrefix(w.Name, r.workflow+"-") {
			continue
		}
		names = append(names, w.Name)
		if w.Name == r.workflow {
			version = w.Version
		}
	}
	if err := c.Install(ctx, names...); err != nil {
		return run, false, unavailable(errw, "Centurion did not take Forma's "+r.word+": "+err.Error())
	}
	made, err := c.Start(ctx, r.workflow, version, input)
	if err != nil {
		return run, false, fail(errw, fmt.Errorf("start %s: %w", r.word, err))
	}
	run.id, run.started = made.ID, made.Created
	if run.input, err = json.Marshal(input); err != nil {
		return run, false, fail(errw, err)
	}
	return run, false, ExitOK
}

func unavailable(errw io.Writer, why string) int {
	fmt.Fprintln(errw, "forma:", why)
	return ExitUnavailable
}

func (r runCommand) centurionFailed(errw io.Writer, c *centurion.Centurion, err error) int {
	var daemon *centurion.DaemonError
	switch {
	case errors.Is(err, centurion.ErrOldDaemon):
		return unavailable(errw, r.word+" needs "+centurion.Needed+", and the running Centurion daemon is older: "+
			"stop it with "+centurionRun(c, "serve stop")+", then run "+formaRun(r.word)+" again")
	case errors.Is(err, centurion.ErrTooOld):
		return unavailable(errw, r.word+" needs "+centurion.Needed+", and "+c.Program+" is older: update it, "+
			"stop its daemon with "+centurionRun(c, "serve stop")+", then run "+formaRun(r.word)+" again")
	case errors.As(err, &daemon):
		return unavailable(errw, daemon.Error())
	}
	return unavailable(errw, "Centurion cannot be used: "+err.Error())
}

func (r runCommand) unlisted(errw io.Writer, c *centurion.Centurion, dir string) int {
	fmt.Fprintf(errw, "forma: Centurion does not list Forma's workflows: add these lines to %s, then run %s again:\n\n%s\n",
		c.ConfigFile(), formaRun(r.word), loops.Folder{Path: dir}.Config())
	return ExitUnavailable
}

// resolveExisting resolves the links of the part of a path that exists, and
// keeps the rest: the home and the folder in it may not be made yet.
func resolveExisting(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	rest := ""
	for {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return filepath.Join(path, rest)
		}
		path, rest = parent, filepath.Join(filepath.Base(path), rest)
	}
}

func lists(listing centurion.Listing, dir string) bool {
	for _, f := range listing.Folders {
		if resolveExisting(f.Path) == dir {
			return true
		}
	}
	return false
}

// sameProject reports whether the project of a run's input is the one with this
// ID. A queue's and an intake's is a folder, which a start by hand may have
// written another way: with a last "/", through a link, or on a disk that
// ignores case in another case.
func sameProject(given, id string) bool {
	if given == id {
		return true
	}
	if !filepath.IsAbs(given) || !filepath.IsAbs(id) {
		return false
	}
	a, errA := os.Stat(given)
	b, errB := os.Stat(id)
	return errA == nil && errB == nil && os.SameFile(a, b)
}

// active is the runs of the command's workflow on the project that have not
// ended.
func (r runCommand) active(ctx context.Context, conn *centurion.Conn, projectID string) ([]centurion.Run, error) {
	live, err := conn.Live(ctx, r.workflow)
	if err != nil {
		return nil, err
	}
	var out []centurion.Run
	for _, run := range live {
		var input struct {
			Project string `json:"project"`
		}
		switch {
		case r.covers != nil:
			// A run of any of these projects; one that has them all first.
			if has := projectsOf(run); slices.ContainsFunc(r.covers, func(id string) bool { return slices.Contains(has, id) }) {
				out = append(out, run)
			}
		case json.Unmarshal(run.Input, &input) == nil &&
			(sameProject(input.Project, projectID) || r.folder != "" && ofFolder(r.folder, run)):
			out = append(out, run)
		}
	}
	if r.folder != "" { // one that can be joined first
		slices.SortStableFunc(out, func(a, b centurion.Run) int {
			return len(notThisFolder(r.folder, a)) - len(notThisFolder(r.folder, b))
		})
	}
	if r.covers != nil {
		slices.SortStableFunc(out, func(a, b centurion.Run) int {
			x, y := r.holdsAll(a), r.holdsAll(b)
			switch {
			case x == y:
				return 0
			case x:
				return -1
			}
			return 1
		})
	}
	return out, nil
}

func (r runCommand) stop(ctx context.Context, c *centurion.Centurion, conn *centurion.Conn, p project.Project, out, errw io.Writer) int {
	active, err := r.active(ctx, conn, p.ID)
	if err != nil {
		return r.centurionFailed(errw, c, err)
	}
	if len(active) == 0 {
		fmt.Fprintf(errw, "forma: no %s of %s is active\n", r.word, p.Name)
		return ExitProblems
	}
	// Two folders can have swapped names: the run of the folder that is here now
	// is stopped, and one that only names this path is left.
	if r.folder != "" {
		if own := slices.DeleteFunc(slices.Clone(active), func(run centurion.Run) bool { return !ofFolder(r.folder, run) }); len(own) > 0 {
			active = own
		}
	}
	for _, run := range active {
		if err := c.Cancel(ctx, run.ID, "forma "+r.word+" --stop"); err != nil {
			return fail(errw, fmt.Errorf("stop %s: %w", run.ID, err))
		}
	}
	for _, run := range active {
		// A run of several projects stops for all of them, also those that
		// were not asked about.
		name := p.Name
		if r.covers != nil && r.nameOf != nil {
			var names []string
			for _, id := range projectsOf(run) {
				names = append(names, r.nameOf(id))
			}
			name = strings.Join(names, ", ")
		}
		// What follows may name a command of Forma's.
		fmt.Fprintf(out, "Stopped the %s of %s (run %s). %s\n", r.word, name, run.ID,
			strings.ReplaceAll(r.stopped, "forma ", formaRun("")))
	}
	return ExitOK
}

// activeHere is the active run of the project named, or of the current
// directory, if a daemon that already answers has one. It asks nothing of the
// person and says nothing. It starts no daemon: with a Centurion that is too old
// to start a run, the person is about to update it.
func (r runCommand) activeHere(ctx context.Context, c *centurion.Centurion, h project.Home, args []string) (run shownRun, ok bool) {
	var p project.Project
	var err error
	if len(args) == 1 {
		p, err = h.Get(args[0])
	} else {
		p, ok, err = h.Find(".")
		if !ok {
			return run, false
		}
	}
	if err != nil {
		return run, false
	}
	conn, err := c.Join(ctx)
	if err != nil {
		return run, false
	}
	defer conn.Close()
	active, err := r.active(ctx, conn, p.ID)
	if err != nil || len(active) == 0 {
		return run, false
	}
	return shownRun{id: active[0].ID, name: p.Name, started: active[0].Created}, true
}

// joined tells a person that the run shown is one that was active already.
func (r runCommand) joined(out io.Writer, name string, given bool) {
	fmt.Fprintf(out, "%s of %s is already active: joining it.\n", r.a, name)
	if given {
		back := formaRun(r.word + " " + r.named + project.ShellWord(name))
		fmt.Fprintf(out, "It keeps the options it was started with. To start over: %s --stop, then %s.\n", back, back)
	}
}

// onTerminal reports whether the run screen can be drawn.
func onTerminal(out io.Writer) bool {
	in, ok := stdin.(*os.File)
	to, ok2 := out.(*os.File)
	return ok && ok2 && terminal(in) && terminal(to) && os.Getenv("TERM") != "dumb"
}

// show shows a run until it ends or the person leaves. words gives the result
// and the error of one that has ended.
func (r runCommand) show(ctx context.Context, c *centurion.Centurion, run shownRun,
	words func(etui.State, centurion.Info) (string, string), out, errw io.Writer) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	screen := onTerminal(out)
	waits := false
	source := &centurion.Source{Centurion: c, Run: run.id, Hold: screen, Words: words,
		Reason: "forma " + r.word, Steps: r.steps, Progress: r.progress}
	if !screen {
		// Nothing can be answered here, so there is nothing to wait for.
		source.Waiting = func() { waits = true; cancel() }
	}
	again := formaRun(r.word + " --run " + run.id)
	outcome, err := etui.Run(ctx, source, etui.Options{
		RunID: run.id, Started: run.started, In: stdin, Out: out,
		AnswerHint: func(etui.Prompt) string { return "in a terminal, run: " + again },
	})
	state := outcome.State
	switch {
	case state.Final():
		switch state {
		case etui.Finished:
			// A run that ends well may still tell of a model turn that gave
			// nothing, which is a failure of the command. An extract says so
			// itself, of the step that was not drawn.
			_, info := source.End()
			if facts := factsOf(info); facts.Failed != nil {
				command := ""
				if r.goOn != nil {
					command = r.goOn(info)
				}
				if r.wentOn != nil {
					*r.wentOn = command
				}
				fmt.Fprintf(errw, "forma: %s failed: %s. %s\n", r.word, facts.why(), facts.nextWith(command))
				return ExitProblems
			}
			return ExitOK
		case etui.Failed:
			fmt.Fprintf(errw, "forma: %s failed (exit code %d)\n", r.word, ExitProblems)
		}
		return ExitProblems
	case waits:
		fmt.Fprintf(out, "%s waits for your answer. In a terminal, run: %s\n%s\n", r.noun, again, r.lasts)
		return ExitWaiting
	case err != nil && !errors.Is(err, context.Canceled):
		return fail(errw, err)
	}
	back := again
	if run.name != "" {
		back = formaRun(r.word+" "+r.named+project.ShellWord(run.name)) + " (or, once it has ended, " + again + ")"
	}
	fmt.Fprintf(out, "%s goes on. To come back: %s\n%s\n", r.noun, back, r.lasts)
	return ExitOK
}

// projectsOf are the projects that a run's input names.
func projectsOf(run centurion.Run) []string {
	var input struct {
		Projects []string `json:"projects"`
	}
	if json.Unmarshal(run.Input, &input) != nil {
		return nil
	}
	return input.Projects
}

// holdsAll reports whether the run is of every project that this command covers.
func (r runCommand) holdsAll(run centurion.Run) bool {
	has := projectsOf(run)
	return !slices.ContainsFunc(r.covers, func(id string) bool { return !slices.Contains(has, id) })
}
