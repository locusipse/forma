package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/loops"
)

// forma build starts the build workflow in Centurion, or joins the one that is
// active for the project, and shows it.

var buildCommand = runCommand{
	word: "build", a: "A build", noun: "Build", workflow: loops.Build,
	// Every turn of every unit is kept in the run. An activity that was cut
	// off, as by the daemon dying, keeps its share of these for good, and a
	// share is the whole divided by the activities at a time: with more of
	// those, a build outlives more such deaths.
	budget: map[string]any{"input_bytes": 256 << 20, "result_bytes": 256 << 20, "evidence_bytes": 256 << 20,
		"activity_concurrency": 16},
	lasts:   "It ends a day after it started, time at a prompt included; what it committed stays.",
	stopped: "What it committed stays on its branch; forma build goes on from it.",
	// The words for the step a run is on, by how its key ends.
	steps: map[string]string{
		"plan":     "reading the graph",
		"building": "building and checking a wave of units",
		"record":   "recording the results",
		"clean":    "removing the worktrees",
	},
}

func runBuild(args []string, out, errw io.Writer) int {
	set := newFlags("build", "[project]", errw)
	maxCost := set.Float64("max-cost", 10, "the most the build's model turns may cost, in USD, from 0.05 to 50")
	node := set.String("node", "", "build only the units of this node or cluster, and what they require")
	runID := set.String("run", "", "show the build with this run ID, also one that has ended")
	stop := set.Bool("stop", false, "stop the active build; what it committed stays on its branch")
	usage := set.Usage
	set.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nRun it again to come back to an active build. Exit codes: 0 done or left, 1 failed or stopped,")
		fmt.Fprintln(errw, "2 usage or I/O error, 3 Centurion or Claude Code cannot be used, 4 waits for an answer and")
		fmt.Fprintln(errw, "there is no terminal.")
	}
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	given := false
	set.Visit(func(f *flag.Flag) { given = given || f.Name == "max-cost" || f.Name == "node" })
	switch {
	case len(pos) > 1 || *runID != "" && (len(pos) > 0 || *stop):
		set.Usage()
		return ExitUsage
	case !(*maxCost >= 0.05 && *maxCost <= 50):
		return fail(errw, errors.New("--max-cost is from 0.05 to 50"))
	}
	h, err := project.DefaultHome()
	if err != nil {
		return fail(errw, err)
	}
	ctx, done := signals()
	defer done()

	c, code := buildCommand.find(errw)
	if code != ExitOK {
		return code
	}
	if *runID == "" && !*stop {
		if code := buildCommand.ready(ctx, c, h, errw); code != ExitOK {
			return code
		}
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return buildCommand.centurionFailed(errw, c, err)
	}
	defer conn.Close()

	if *runID != "" {
		if _, err := conn.Get(ctx, *runID); err != nil {
			return fail(errw, fmt.Errorf("read %s: %w", *runID, err))
		}
		conn.Close()
		return showBuild(ctx, c, h, shownRun{id: *runID}, out, errw)
	}

	p, code := projectOf(h, pos, out, errw)
	if code != ExitOK {
		return code
	}
	if *stop {
		command := buildCommand
		command.ending = func() { tidyBuild(ctx, c, h, p, errw) }
		return command.stop(ctx, c, conn, p, out, errw)
	}

	command := buildCommand
	command.before = func() (bool, int) { return planBuild(h, p, *node, out, errw) }
	input := map[string]any{"project": p.ID, "node": *node, "max_cost_usd": *maxCost}
	if err := withGitUsers(input, p); err != nil {
		return fail(errw, err)
	}
	if env := toolCaches(); len(env) > 0 {
		input["env"] = env
	}
	run, joined, code := command.joinOrStart(ctx, c, conn, h, p, input, errw)
	if code != ExitOK || run.id == "" {
		return code
	}
	if joined {
		buildCommand.joined(out, p.Name, given)
	}
	conn.Close()
	code = showBuild(ctx, c, h, run, out, errw)
	if code == ExitProblems {
		tidyBuild(ctx, c, h, p, errw) // of a run that failed or was stopped
	}
	return code
}

// buildOf is the build of a project as a step has it, with no branch named.
func buildOf(h project.Home, p project.Project, node string, out, errw io.Writer) *buildStep {
	return &buildStep{home: h, project: p, node: node, out: out, errw: errw}
}

// planBuild says, before a run is started, what stands in the way of one, or
// that there is nothing to build. What an earlier build left behind, when it
// was stopped with nobody looking, is recorded and removed first. The caller
// holds the home's lock.
func planBuild(h project.Home, p project.Project, node string, out, errw io.Writer) (done bool, code int) {
	x := buildOf(h, p, node, out, errw)
	if err := x.tidy(); err != nil {
		return true, fail(errw, err)
	}
	refused := x.load()
	var plan *buildPlan
	if refused == nil {
		var err error
		if plan, refused, err = x.planned(); err != nil {
			return true, fail(errw, err)
		}
	}
	if refused != nil {
		fmt.Fprintln(errw, "forma:", refused.Why)
		return true, ExitProblems
	}
	if len(plan.Waves) == 0 {
		fmt.Fprintln(out, plan.Summary)
		return true, ExitOK
	}
	return false, ExitOK
}

// tidy records what the commits of a build hold and removes its worktrees, when
// there are any. The caller holds the home's lock, and no build of the project
// is active.
func (x *buildStep) tidy() error {
	folder, err := x.folder()
	if err != nil {
		return err
	}
	if left, err := os.ReadDir(folder); errors.Is(err, fs.ErrNotExist) || err == nil && len(left) == 0 {
		return nil
	} else if err != nil {
		return err
	}
	if x.load() == nil {
		if _, err := x.recorded(nil, nil); err != nil {
			return err
		}
	}
	_, err = x.cleaned()
	return err
}

// tidyBuild tidies after a run that ended with no step of its own to do so.
func tidyBuild(ctx context.Context, c *centurion.Centurion, h project.Home, p project.Project, errw io.Writer) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancel()
	warn := func(err error) {
		fmt.Fprintf(errw, "forma: the build's worktrees are still there; forma build removes them: %v\n", err)
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		warn(err)
		return
	}
	defer conn.Close()
	// A run that is cancelled is live until what it runs has ended.
	for {
		active, err := buildCommand.active(ctx, conn, p.ID)
		if err == nil && len(active) == 0 {
			break
		}
		select {
		case <-ctx.Done():
			warn(errors.New("its run has not ended"))
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
	x := buildOf(h, p, "", io.Discard, errw)
	// A step of a cancelled run may still be running a command: its worktree
	// stays until it has ended.
	alone, err := x.running(ctx, syscall.LOCK_EX)
	if err != nil {
		warn(err)
		return
	}
	alone()
	unlock, err := h.Lock()
	if err != nil {
		warn(err)
		return
	}
	defer unlock()
	if err := x.tidy(); err != nil {
		warn(err)
	}
}

func showBuild(ctx context.Context, c *centurion.Centurion, h project.Home, run shownRun, out, errw io.Writer) int {
	return buildCommand.show(ctx, c, run, buildWords, out, errw)
}

// buildWords is what is shown when a build ends: its result, or why it did not
// get one.
func buildWords(state etui.State, info centurion.Info) (string, string) {
	switch state {
	case etui.Cancelled:
		return "", "Build was stopped. What it committed is on its branch; forma build goes on from it."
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
		return "", "Build failed: " + strings.TrimRight(why, ".\n") + ". Nothing is merged, pushed or deleted."
	}
	var result struct {
		State        string `json:"state"`
		Summary      string `json:"summary"`
		Branch       string `json:"branch"`
		Repositories []struct{ Name, Path string }
		Built        []struct{ Unit, Repository, Commit string }
		Failed       []struct{ Unit, Why string }
		Blocked      []struct{ Unit, On string }
		Notes        []string        `json:"notes"`
		Pass         int             `json:"pass"`
		Fail         int             `json:"fail"`
		Skip         int             `json:"skip"`
		Cost         float64         `json:"cost_usd"`
		MaxCost      float64         `json:"max_cost_usd"`
		Wrapped      json.RawMessage `json:"result"`
	}
	err := json.Unmarshal(info.Result, &result)
	if err == nil && result.State == "" {
		err = json.Unmarshal(result.Wrapped, &result)
	}
	switch {
	case err != nil || result.State == "":
		return "Build ended: " + string(info.Result), ""
	case result.State == "not_started":
		return "Build was not started: nothing was written and no model was called.", ""
	case result.State == "nothing":
		return result.Summary, ""
	}
	lines := []string{"Build is done."}
	if result.State == "stopped_at_cost" {
		lines[0] = "Build stopped at its cost limit: run forma build again to build what is left."
	}
	var built []string
	committed := map[string]bool{} // repositories
	for _, b := range result.Built {
		built = append(built, b.Unit+" ("+b.Commit[:min(len(b.Commit), 12)]+")")
		committed[b.Repository] = true
	}
	if len(built) == 0 {
		lines = append(lines, "No unit was built.")
	} else {
		lines = append(lines, "Built: "+strings.Join(built, ", "))
		for _, r := range result.Repositories {
			if !committed[r.Name] {
				continue
			}
			lines = append(lines, "Look: branch "+result.Branch+" of "+r.Name+", in "+r.Path)
		}
	}
	for _, f := range result.Failed {
		why, _, more := strings.Cut(f.Why, "\n")
		if more {
			why += " ..."
		}
		lines = append(lines, "Failed: "+f.Unit+": "+why)
	}
	for _, b := range result.Blocked {
		lines = append(lines, "Not built: "+b.Unit+", which requires "+b.On)
	}
	lines = append(lines, result.Notes...)
	lines = append(lines, fmt.Sprintf("Evals: %d pass, %d fail, %d skipped.", result.Pass, result.Fail, result.Skip),
		fmt.Sprintf("Cost: %.2f USD of at most %.2f.", result.Cost, result.MaxCost),
		"Nothing is merged, pushed or deleted.")
	return strings.Join(lines, "\n"), ""
}
