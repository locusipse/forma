package build

import (
	"regexp"
	"strings"

	"github.com/locusipse/forma/internal/store"
)

// How an eval is run.
const (
	ByCommand = "command" // the commands it names are run
	ByJudge   = "judge"   // another agent than the builder reads the code
	NotRun    = "skip"    // nothing can run it
)

// An Eval is one eval of a unit and how it is run. Forma runs none.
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
