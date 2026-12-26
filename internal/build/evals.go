package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/locusipse/forma/internal/store"
)

// How an eval is run.
const (
	ByCommand = "command" // forma runs the commands it names
	ByJudge   = "judge"   // another agent than the builder reads the code
	NotRun    = "skip"    // nothing can run it
)

// An Eval is one eval of a unit and how it is run.
type Eval struct {
	store.EvalEntry
	Method   string     `json:"method"`
	Commands [][]string `json:"commands"`
	Why      string     `json:"why"` // of one that is not run
	// The other units a feature's accept line is about. It is run only when
	// they are built.
	Needs []string `json:"needs"`
}

// An eval names a command when all it claims is that commands succeed: every
// "then" line of an accept line, or the whole text of another eval, reads
// `command args` succeeds.
var claim = regexp.MustCompile("^`([^`]+)` succeeds\\.?$")

// What a shell would read as more than a word. No shell runs a command.
const shellMarks = "\"'\\$|&;<>*?~(){}#\n"

func classify(e store.EvalEntry) Eval {
	out := Eval{EvalEntry: e, Method: ByJudge, Commands: [][]string{}, Needs: []string{}}
	lines := []string{e.Text}
	if e.Kind == "accept" {
		lines = e.Then
	}
	var commands [][]string
	plain := true
	for _, l := range lines {
		m := claim.FindStringSubmatch(strings.TrimSpace(l))
		if m == nil || e.Kind == "contract" {
			commands = nil
			break
		}
		words := strings.Fields(m[1])
		plain = plain && len(words) > 0 && !strings.ContainsAny(m[1], shellMarks)
		commands = append(commands, words)
	}
	switch {
	case len(commands) > 0 && plain:
		out.Method, out.Commands = ByCommand, commands
	case len(commands) > 0:
		out.Method, out.Why = NotRun, "its command is not plain words, and no shell runs it"
	case e.Kind == "budget":
		out.Method, out.Why = NotRun, "it names no command, so nothing is measured"
	}
	return out
}

// An Outcome is what was found of one eval.
type Outcome struct {
	ID       string   `json:"id"`
	Status   string   `json:"status"`
	Detail   string   `json:"detail,omitempty"`
	Measured string   `json:"measured,omitempty"`
	Evidence []string `json:"evidence,omitempty"` // of a verdict
}

// The most of a detail that is kept.
const maxDetail = 4000

// Settle gives each eval of a unit one status, from what its commands did and
// what the judge said. A command's eval is only its command's, a judged eval
// passes only with evidence, and an eval nobody spoke of fails. Where one eval
// is spoken of twice, what does not pass wins. passed is true when none fails.
func Settle(evals []Eval, commands, verdicts []Outcome) (results []store.Result, passed bool) {
	passed = true
	find := func(list []Outcome, id string) (Outcome, bool) {
		found, ok := Outcome{}, false
		for _, o := range list {
			if o.ID == id && (!ok || o.Status != store.StatusPass) {
				found, ok = o, true
			}
		}
		return found, ok
	}
	for _, e := range evals {
		r := store.Result{ID: e.ID, Status: store.StatusFail}
		switch e.Method {
		case NotRun:
			r.Status, r.Detail = store.StatusSkip, e.Why
		case ByCommand:
			if o, ok := find(commands, e.ID); ok {
				r.Status, r.Detail = o.Status, o.Detail
			} else {
				r.Detail = "its command was not run"
			}
		default:
			o, ok := find(verdicts, e.ID)
			switch {
			case !ok:
				r.Detail = "the judge gave no verdict"
			case o.Status != store.StatusPass:
				r.Detail = o.Detail
			case !slices.ContainsFunc(o.Evidence, func(s string) bool { return strings.TrimSpace(s) != "" }):
				r.Detail = "the verdict names no evidence"
			default:
				r.Status, r.Detail, r.Measured = o.Status, o.Detail, o.Measured
			}
		}
		if r.Status != store.StatusPass && r.Status != store.StatusSkip {
			r.Status, passed = store.StatusFail, false
		}
		if len(r.Detail) > maxDetail {
			r.Detail = strings.ToValidUTF8(r.Detail[:maxDetail], "")
		}
		results = append(results, r)
	}
	return results, passed
}

// A command is given no variable that names a tool's home or holds a key of a
// model's vendor. GIT_CONFIG_NOSYSTEM stays: a run sets it to keep the
// machine's git configuration, and its credential helper, from its commands.
var withheld = []string{"FORMA_", "CENTURION_", "PLANAR_", "ANTHROPIC_", "CLAUDE_", "OPENAI_", "CODEX_", "GIT_"}

// RunCommands runs the commands of an eval in dir, one after another, and
// stops at the first that fails. Each runs as this process does, with no
// sandbox, and is ended with all it started after the limit, or when ctx ends.
func RunCommands(ctx context.Context, dir string, e Eval, limit time.Duration) Outcome {
	var env []string
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "GIT_CONFIG_NOSYSTEM=") || !slices.ContainsFunc(withheld, func(p string) bool { return strings.HasPrefix(v, p) }) {
			env = append(env, v)
		}
	}
	out := Outcome{ID: e.ID, Status: store.StatusPass}
	var said []string
	for _, argv := range e.Commands {
		why, tail := runCommand(ctx, dir, env, argv, limit)
		line := "`" + strings.Join(argv, " ") + "` succeeded"
		if why != "" {
			line = "`" + strings.Join(argv, " ") + "` " + why + "\n" + tail
			out.Status = store.StatusFail
		}
		said = append(said, strings.TrimSpace(line))
		if why != "" {
			break
		}
	}
	out.Detail = strings.Join(said, "\n")
	return out
}

func runCommand(ctx context.Context, dir string, env, argv []string, limit time.Duration) (why, output string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	var said tail
	cmd.Stdout, cmd.Stderr = &said, &said
	// A group of its own, so that what it starts ends with it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	kill := func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.Cancel = kill
	cmd.WaitDelay = 5 * time.Second
	err := cmd.Run()
	if cmd.Process != nil {
		kill() // what it left behind
	}
	var exit *exec.ExitError
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		why = fmt.Sprintf("did not end in %s", limit)
	case ctx.Err() != nil:
		why = "was stopped"
	case errors.As(err, &exit):
		why = "failed: " + exit.String()
	case err != nil:
		why = "could not be run: " + err.Error()
	}
	return why, strings.ToValidUTF8(string(said.b), "?")
}

// tail keeps the last of what is written to it.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if len(t.b) > maxDetail/2 {
		t.b = bytes.Clone(t.b[len(t.b)-maxDetail/2:])
	}
	return len(p), nil
}
