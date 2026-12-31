package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/internal/settings"
	"github.com/locusipse/forma/loops"
)

// forma extract starts the extract workflow in Centurion, or joins the one
// that is active for the project, and shows it.

var extractCommand = runCommand{
	word: "extract", a: "An extract", noun: "Extract", workflow: loops.Extract,
	lasts:   "It ends a day after it started, time at a prompt included; what you approved stays.",
	stopped: "What you approved is in the graph; forma extract goes on from it.",
	// The words for the step a run is on, by how its key ends.
	steps: map[string]string{
		"facts":  "reading the code",
		"task":   "reading the code",
		"draft":  "drawing a proposal",
		"check":  "checking the proposal",
		"apply":  "adding it to the graph",
		"select": "reading your choice",
	},
	progress: "a model is working from the facts of the code",
}

// extractSettings puts what config.toml of Forma's home sets in the place of
// each flag that was not named.
func extractSettings(named map[string]bool, depth *string, maxCost *float64, maxRead *int) error {
	h, err := project.DefaultHome()
	if err != nil {
		return err
	}
	for name, set := range map[string]struct {
		flag string
		take func(string)
	}{
		settings.Depth:   {"depth", func(v string) { *depth = v }},
		settings.MaxCost: {"max-cost", func(v string) { *maxCost, _ = strconv.ParseFloat(v, 64) }},
		settings.MaxRead: {"max-read", func(v string) { *maxRead, _ = strconv.Atoi(v) }},
	} {
		if named[set.flag] {
			continue
		}
		value, err := settings.Value(h.Dir, name)
		if err != nil {
			return err
		}
		if value != "" {
			set.take(value)
		}
	}
	return nil
}

func runExtract(args []string, out, errw io.Writer) int {
	set := newFlags("extract", "[project]", errw)
	depth := set.String("depth", "features", "how far to draw: systems, parts or features; unless given, the extract.depth setting")
	maxCost := set.Float64("max-cost", 10, "the most the extract may cost, in USD, from 0.05 to 50; unless given, the extract.max_cost setting")
	maxRead := set.Int("max-read", 60000, "how many bytes of facts one model turn is given, from 8000 to 150000; unless given, the extract.max_read setting")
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
	named := map[string]bool{}
	set.Visit(func(f *flag.Flag) {
		named[f.Name] = true
		given = given || f.Name == "depth" || f.Name == "max-cost" || f.Name == "max-read"
	})
	// What the person has set stands for a flag that was not given to a run
	// that may start.
	if *runID == "" && !*stop {
		if err := extractSettings(named, depth, maxCost, maxRead); err != nil {
			return fail(errw, err)
		}
	}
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
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	ctx, done := signals()
	defer done()

	// Everything that can be known to be missing is asked for first, before
	// anything of Forma's is written.
	c, code := extractCommand.find(errw)
	if code != ExitOK {
		return code
	}
	if *runID == "" && !*stop {
		if _, err := c.Workflows(ctx); errors.Is(err, centurion.ErrTooOld) {
			if run, ok := extractCommand.activeHere(ctx, c, h, pos); ok {
				extractCommand.joined(out, run.name, given)
				return showExtract(ctx, c, h, run, out, errw)
			}
		}
		if code := extractCommand.ready(ctx, c, h, errw); code != ExitOK {
			return code
		}
	}
	conn, err := c.Connect(ctx)
	if err != nil {
		return extractCommand.centurionFailed(errw, c, err)
	}
	defer conn.Close()

	if *runID != "" {
		if _, err := conn.Get(ctx, *runID); err != nil {
			return fail(errw, fmt.Errorf("read %s: %w", *runID, err))
		}
		conn.Close()
		return showExtract(ctx, c, h, shownRun{id: *runID}, out, errw)
	}

	p, code := projectOf(h, pos, out, errw)
	if code != ExitOK {
		return code
	}
	if *stop {
		return extractCommand.stop(ctx, c, conn, p, out, errw)
	}

	// The workflow's manifest lists the settings as options, with these names.
	input := map[string]any{"project": p.ID,
		"options": map[string]any{"depth": *depth, "max_cost_usd": *maxCost, "max_read_bytes": *maxRead}}
	// The run adds to the graph in commits of the person's.
	command := extractCommand
	command.before = func() (bool, int) {
		if err := project.CanCommit(p.Dir); err != nil {
			fmt.Fprintln(errw, "forma:", err)
			return true, ExitProblems
		}
		return false, ExitOK
	}
	if err := withGitUsers(input, p, p.Dir); err != nil {
		return fail(errw, err)
	}
	run, joined, code := command.joinOrStart(ctx, c, conn, h, p, input, errw)
	if code != ExitOK || run.id == "" {
		return code
	}
	if joined {
		extractCommand.joined(out, p.Name, given)
	}
	conn.Close()
	return showExtract(ctx, c, h, run, out, errw)
}

func showExtract(ctx context.Context, c *centurion.Centurion, h project.Home, run shownRun, out, errw io.Writer) int {
	return extractCommand.show(ctx, c, run, func(state etui.State, info centurion.Info) (string, string) {
		return extractWords(h, state, info)
	}, out, errw)
}

// extractWords is what is shown when an extract ends: its result, or why it
// did not get one.
func extractWords(h project.Home, state etui.State, info centurion.Info) (string, string) {
	switch state {
	case etui.Cancelled:
		return "", "Extract was stopped. What you approved is in the graph; " + formaRun("extract") + " goes on from it."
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
		Unknown     float64         `json:"unknown_usd"`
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
		lines[0] = "Extract stopped at its cost limit: run " + formaRun("extract") + " again to draw what is missing."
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
	lines = append(lines, costLine(result.Cost, result.Unknown, result.MaxCost))
	if p, err := h.Get(result.Project); err == nil {
		lines = append(lines, "Look: "+formaRun("project open "+project.ShellWord(p.Name))+", or the folder "+filepath.Join(p.Dir, project.GraphDir))
	}
	return strings.Join(lines, "\n"), ""
}
