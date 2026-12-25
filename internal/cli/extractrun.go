package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/loops"
)

// forma extract starts the extract workflow in Centurion, or joins the one
// that is active for the project, and shows it until it ends or the person
// leaves. It answers nothing by itself. A message says extract, not workflow.

// Exit codes of extract, beside ExitOK, ExitProblems (the extract failed or
// was stopped) and ExitUsage.
const (
	ExitUnavailable = 3 // Centurion or the agent host cannot be used; nothing was changed
	ExitWaiting     = 4 // it waits for an answer, and there is no terminal to give it on
)

// What a person who leaves is told of the run's deadline.
const lasts = "It ends a day after it started, time at a prompt included; what you approved stays."

const centurionAt = "https://github.com/locusipse/centurion"

func runExtract(args []string, out, errw io.Writer) int {
	set := newFlags("extract", "[project]", errw)
	depth := set.String("depth", "features", "how far to draw: systems, parts or features")
	maxCost := set.Float64("max-cost", 10, "the most the extract may cost, in USD, from 0.05 to 50")
	maxRead := set.Int("max-read", 60000, "how many bytes of facts one model turn is given, from 8000 to 150000")
	runID := set.String("run", "", "show the extract with this run ID, also one that has ended")
	stop := set.Bool("stop", false, "stop the active extract; what was approved stays in the graph")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nRun it again to come back to an active extract. Exit codes: 0 done or left, 1 failed or stopped,")
		fmt.Fprintln(errw, "2 usage or I/O error, 3 Centurion or Claude Code cannot be used, 4 waits for an answer and")
		fmt.Fprintln(errw, "there is no terminal.")
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	given := false
	set.Visit(func(f *flag.Flag) { given = given || f.Name == "depth" || f.Name == "max-cost" || f.Name == "max-read" })
	switch {
	case len(pos) > 1 || *runID != "" && (len(pos) > 0 || *stop):
		set.Usage()
		return ExitUsage
	case *depth != "systems" && *depth != "parts" && *depth != "features":
		return fail(errw, fmt.Errorf("--depth is systems, parts or features, not %q", *depth))
	case !(*maxCost >= 0.05 && *maxCost <= 50):
		return fail(errw, errors.New("--max-cost is from 0.05 to 50"))
	case *maxRead < 8000 || *maxRead > 150000:
		return fail(errw, errors.New("--max-read is from 8000 to 150000"))
	}
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	ctx, done := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer done()

	// Everything that can be known to be missing is asked for first, before
	// anything of Forma's is written.
	c, err := centurion.Find("forma/" + Version)
	if errors.Is(err, centurion.ErrNotInstalled) {
		return unavailable(errw, "extract needs Centurion, which is not installed: install it ("+centurionAt+"), then run forma extract again")
	} else if err != nil {
		return fail(errw, err)
	}
	starting := *runID == "" && !*stop
	var dir string // where Centurion must list the workflows
	if starting {
		listing, err := c.Workflows(ctx)
		if err != nil {
			return centurionFailed(errw, c, err)
		}
		if !centurion.ClaudeCode() {
			return unavailable(errw, "extract needs Claude Code, which is not installed: install it and sign in, then run forma extract again")
		}
		dir = filepath.Join(resolveExisting(h.Dir), loops.FolderName)
		if !lists(listing, dir) {
			return unlisted(errw, c, dir)
		}
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return centurionFailed(errw, c, err)
	}
	defer conn.Close()

	if *runID != "" {
		if _, err := conn.Get(ctx, *runID); err != nil {
			return fail(errw, fmt.Errorf("read %s: %w", *runID, err))
		}
		conn.Close()
		return showExtract(ctx, c, h, extractRun{id: *runID}, out, errw)
	}

	var p project.Project
	if len(pos) == 1 {
		if p, err = h.Get(pos[0]); err != nil {
			return refuse(errw, err)
		}
	} else {
		var claimed bool
		if p, claimed, err = h.Find("."); err != nil {
			return refuse(errw, err)
		}
		if !claimed {
			if p, code = askHere(h, out, errw); code != ExitOK {
				return code
			}
		}
	}
	if *stop {
		return stopExtract(ctx, c, conn, p, out, errw)
	}

	folder, err := workflowFolder(h)
	if err != nil {
		return fail(errw, err)
	}
	listing, err := c.Workflows(ctx)
	if err != nil {
		return centurionFailed(errw, c, err)
	}
	for _, w := range listing.Workflows {
		if strings.HasPrefix(w.Name, loops.Prefix+"/") && len(w.Problems) > 0 {
			return unavailable(errw, fmt.Sprintf("Centurion cannot load %s: %s; see centurion workflow list", w.Name, w.Problems[0]))
		}
	}

	input := map[string]any{"project": p.ID, "depth": *depth, "max_cost_usd": *maxCost, "max_read_bytes": *maxRead}
	run, joined, code := joinOrStart(ctx, c, conn, h, p, folder, input, errw)
	if code != ExitOK {
		return code
	}
	if joined {
		fmt.Fprintf(out, "An extract of %s is already active: joining it.\n", p.Name)
		if given {
			fmt.Fprintln(out, "It keeps the options it was started with. To start over: forma extract --stop, then forma extract.")
		}
	}
	conn.Close()
	return showExtract(ctx, c, h, run, out, errw)
}

// joinOrStart gives the active extract of the project, or starts one. The home's
// lock is held, so that two commands run at once start one between them.
func joinOrStart(ctx context.Context, c *centurion.Centurion, conn *centurion.Conn, h project.Home, p project.Project,
	folder loops.Folder, input map[string]any, errw io.Writer) (extractRun, bool, int) {
	run := extractRun{name: p.Name}
	unlock, err := h.Lock()
	if err != nil {
		return run, false, fail(errw, err)
	}
	defer unlock()
	active, err := activeExtracts(ctx, conn, p.ID)
	if err != nil {
		return run, false, centurionFailed(errw, c, err)
	}
	if len(active) > 0 {
		run.id, run.started = active[0].ID, active[0].Created
		return run, true, ExitOK
	}
	var names []string
	for _, w := range folder.Workflows {
		names = append(names, w.Name)
	}
	if err := c.Install(ctx, names...); err != nil {
		return run, false, unavailable(errw, "Centurion did not take Forma's extract: "+err.Error())
	}
	made, err := c.Start(ctx, loops.Extract, folder.Workflows[0].Version, input)
	if err != nil {
		return run, false, fail(errw, fmt.Errorf("start extract: %w", err))
	}
	run.id, run.started = made.ID, made.Created
	return run, false, ExitOK
}

func unavailable(errw io.Writer, why string) int {
	fmt.Fprintln(errw, "forma:", why)
	return ExitUnavailable
}

func centurionFailed(errw io.Writer, c *centurion.Centurion, err error) int {
	var daemon *centurion.DaemonError
	switch {
	case errors.Is(err, centurion.ErrTooOld):
		return unavailable(errw, "extract needs a newer Centurion than "+c.Program+
			": update it, stop its daemon with centurion serve stop, then run forma extract again")
	case errors.As(err, &daemon):
		return unavailable(errw, daemon.Error())
	}
	return unavailable(errw, "Centurion cannot be used: "+err.Error())
}

func unlisted(errw io.Writer, c *centurion.Centurion, dir string) int {
	fmt.Fprintf(errw, "forma: Centurion does not list Forma's workflows: add these lines to %s, then run forma extract again:\n\n%s\n",
		c.ConfigFile(), loops.Folder{Path: dir}.Config())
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

// activeExtracts is the runs of extract on the project that have not ended.
func activeExtracts(ctx context.Context, conn *centurion.Conn, projectID string) ([]centurion.Run, error) {
	live, err := conn.Live(ctx, loops.Extract)
	if err != nil {
		return nil, err
	}
	var out []centurion.Run
	for _, r := range live {
		var input struct {
			Project string `json:"project"`
		}
		if json.Unmarshal(r.Input, &input) == nil && input.Project == projectID {
			out = append(out, r)
		}
	}
	return out, nil
}

func stopExtract(ctx context.Context, c *centurion.Centurion, conn *centurion.Conn, p project.Project, out, errw io.Writer) int {
	active, err := activeExtracts(ctx, conn, p.ID)
	if err != nil {
		return centurionFailed(errw, c, err)
	}
	if len(active) == 0 {
		fmt.Fprintf(errw, "forma: no extract of %s is active\n", p.Name)
		return ExitProblems
	}
	for _, r := range active {
		if err := c.Cancel(ctx, r.ID, "forma extract --stop"); err != nil {
			return fail(errw, fmt.Errorf("stop %s: %w", r.ID, err))
		}
		fmt.Fprintf(out, "Stopped the extract of %s (run %s). What you approved is in the graph; forma extract goes on from it.\n", p.Name, r.ID)
	}
	return ExitOK
}

// An extractRun is one run to show. Of a run that was named by its ID, neither
// its project nor when it started is known.
type extractRun struct {
	id      string
	name    string
	started time.Time
}

// onTerminal reports whether the run screen can be drawn.
func onTerminal(out io.Writer) bool {
	in, ok := stdin.(*os.File)
	to, ok2 := out.(*os.File)
	return ok && ok2 && terminal(in) && terminal(to) && os.Getenv("TERM") != "dumb"
}

func showExtract(ctx context.Context, c *centurion.Centurion, h project.Home, run extractRun, out, errw io.Writer) int {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	screen := onTerminal(out)
	waits := false
	source := &centurion.Source{Centurion: c, Run: run.id, Hold: screen, Words: func(state etui.State, info centurion.Info) (string, string) {
		return extractWords(h, state, info)
	}}
	if !screen {
		// Nothing can be answered here, so there is nothing to wait for.
		source.Waiting = func() { waits = true; cancel() }
	}
	again := "forma extract --run " + run.id
	outcome, err := etui.Run(ctx, source, etui.Options{
		RunID: run.id, Started: run.started, In: stdin, Out: out,
		AnswerHint: func(etui.Prompt) string { return "in a terminal, run: " + again },
	})
	state := outcome.State
	switch {
	case state.Final():
		switch state {
		case etui.Finished:
			return ExitOK
		case etui.Failed:
			fmt.Fprintf(errw, "forma: extract failed (exit code %d)\n", ExitProblems)
		}
		return ExitProblems
	case waits:
		fmt.Fprintf(out, "Extract waits for your answer. In a terminal, run: %s\n%s\n", again, lasts)
		return ExitWaiting
	case err != nil && !errors.Is(err, context.Canceled):
		return fail(errw, err)
	}
	back := again
	if run.name != "" {
		back = "forma extract " + run.name + " (or, once it has ended, " + again + ")"
	}
	fmt.Fprintf(out, "Extract goes on. To come back: %s\n%s\n", back, lasts)
	return ExitOK
}

// extractWords is what is shown when an extract ends: its result, or why it
// did not get one.
func extractWords(h project.Home, state etui.State, info centurion.Info) (string, string) {
	switch state {
	case etui.Cancelled:
		return "", "Extract was stopped. What you approved is in the graph; forma extract goes on from it."
	case etui.Failed:
		var failure struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		var why string
		if json.Unmarshal(info.Error, &failure) == nil {
			why = failure.Message
		}
		if why == "" {
			why = "Centurion ended it as " + info.Status
		}
		return "", "Extract failed: " + strings.TrimRight(why, ".\n") + ". What you approved before is in the graph."
	}
	var result struct {
		Project string `json:"project"`
		State   string `json:"state"`
		Added   []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
		} `json:"added"`
		Questions   []string `json:"questions"`
		Rejected    []string `json:"rejected"`
		Failed      []struct{ Step, Why string }
		Notes       []string        `json:"notes"`
		LeftOut     []string        `json:"left_out"`
		CodeChanges []string        `json:"code_changes"`
		Cost        float64         `json:"cost_usd"`
		MaxCost     float64         `json:"max_cost_usd"`
		Wrapped     json.RawMessage `json:"result"`
	}
	err := json.Unmarshal(info.Result, &result)
	if err == nil && result.State == "" {
		err = json.Unmarshal(result.Wrapped, &result)
	}
	if err != nil || result.State == "" {
		return "Extract ended: " + string(info.Result), ""
	}
	if result.State == "not_started" {
		return "Extract was not started: nothing was changed.", ""
	}
	lines := []string{"Extract is done."}
	if result.State == "stopped_at_cost" {
		lines[0] = "Extract stopped at its cost limit: run forma extract again to draw what is missing."
	}
	var added []string
	for _, a := range result.Added {
		added = append(added, a.Name+" ("+a.Kind+")")
	}
	if len(added) == 0 {
		lines = append(lines, "Nothing was added to the graph.")
	} else {
		lines = append(lines, "Drawn: "+strings.Join(added, ", "))
	}
	if len(result.Questions) > 0 {
		lines = append(lines, "Waiting for you, as open questions in the graph: "+strings.Join(result.Questions, ", "))
	}
	if len(result.Rejected) > 0 {
		lines = append(lines, "Left out by you: "+strings.Join(result.Rejected, ", "))
	}
	for _, f := range result.Failed {
		lines = append(lines, "Not drawn: "+f.Step+": "+f.Why)
	}
	lines = append(lines, result.Notes...)
	if len(result.CodeChanges) > 0 {
		lines = append(lines, "The code changed during the extract: "+strings.Join(result.CodeChanges, ", "))
	}
	if n := len(result.LeftOut); n > 0 {
		shown := result.LeftOut[:min(n, 5)]
		line := "Not all of the code was read: " + strings.Join(shown, "; ")
		if n > len(shown) {
			line += "; and " + strconv.Itoa(n-len(shown)) + " more"
		}
		lines = append(lines, line)
	}
	lines = append(lines, fmt.Sprintf("Cost: %.2f USD of at most %.2f.", result.Cost, result.MaxCost))
	if p, err := h.Get(result.Project); err == nil {
		lines = append(lines, "Look: forma project open "+p.Name+", or the folder "+filepath.Join(p.Dir, project.GraphDir))
	}
	return strings.Join(lines, "\n"), ""
}
