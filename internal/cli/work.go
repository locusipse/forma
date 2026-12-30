package cli

// The steps of repair, catch-up and onboarding: forma work-step <name>. Their
// workflows run them and no person does. Each reads one JSON value and writes
// one.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/locusipse/forma/internal/project"
)

// workFolder is the folder in the home where the runs of these workflows do
// their work.
const workFolder = "work"

// maxStepInput is what centurion.check@1 gives a command on stdin.
const maxStepInput = 1 << 20

// runSelf runs a command of this program in this process.
func runSelf(input []byte, args ...string) (out []byte, said string, code int) {
	was := stdin
	defer func() { stdin = was }()
	stdin = bytes.NewReader(input)
	var o, e bytes.Buffer
	code = Run(args, &o, &e)
	return o.Bytes(), e.String(), code
}

// workProjectOf is the project with this ID or name.
func workProjectOf(h project.Home, id string) (workProject, error) {
	p, err := h.Get(id)
	if err != nil {
		return workProject{}, err
	}
	return workProject{ID: p.ID, Name: p.Name, Folder: p.Dir}, nil
}

// clean fails when the graph of the project folder has changes no commit
// holds.
func clean(p workProject) error {
	dirty, err := project.Uncommitted(p.Folder, project.GraphDir)
	if err != nil {
		return err
	}
	if dirty {
		return fmt.Errorf("project %s has changes that are not committed: commit or restore them in %s, then run this again", inQuotes(p.Name), p.Folder)
	}
	return nil
}

// Text that a project or a repository gave is worded on one line.
const maxName = 200

func fits(name string) bool { return line(name, maxName) == name }

func inQuotes(name string) string { return strconv.Quote(line(name, maxName)) }

func line(text string, max int) string {
	text = strings.Join(strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	if len(text) <= max {
		return text
	}
	for max > 0 && !utf8.RuneStart(text[max]) {
		max--
	}
	return text[:max] + " [cut]"
}

// marked shows the marks that turn the direction of text: a question must read
// as what it is of.
func marked(text string) string {
	var out strings.Builder
	for _, r := range text {
		if unicode.Is(unicode.Bidi_Control, r) {
			fmt.Fprintf(&out, "[U+%04X]", r)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

// toShow is text as a question shows it, and whether one holds it.
func toShow(text string) (string, bool) {
	text = marked(text)
	return text, len(text) <= maxSummary
}

// digest names a value by its content.
func digest(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err) // only plain values are given
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// A workStep answers one step.
type workStep func(h project.Home, input []byte) (any, error)

// stepOf reads the input of a step as X.
func stepOf[X, A any](do func(project.Home, X) (A, error)) workStep {
	return func(h project.Home, input []byte) (any, error) {
		var x X
		if err := json.Unmarshal(input, &x); err != nil {
			return nil, fmt.Errorf("read the step's input: %w", err)
		}
		return do(h, x)
	}
}

func workSteps() map[string]workStep {
	return map[string]workStep{
		"repair-read": stepOf(func(h project.Home, x struct {
			Projects []string `json:"projects"`
		}) (brokenFound, error) {
			return brokenLinks(h, x.Projects)
		}),
		"repair-check": stepOf(repairCheck),
		"repair-apply": stepOf(repairApply),
		"catch-up-read": stepOf(func(h project.Home, x struct {
			Project string `json:"project"`
		}) (behindProject, error) {
			return behindLinks(h, x.Project)
		}),
		"catch-up-check": stepOf(catchUpCheck),
		"catch-up-apply": stepOf(catchUpApply),
		"onboard-read":   stepOf(onboardRead),
		"onboard-check":  stepOf(onboardCheck),
		"onboard-select": stepOf(onboardSelect),
		"onboard-apply":  stepOf(onboardApply),
	}
}

func runWorkStep(args []string, out, errw io.Writer) int {
	set := newFlags("work-step", "<step>", errw)
	home := set.String("home", "", "Forma's home (default: $FORMA_HOME or ~/.forma)")
	users := set.String("git", "", gitUsage)
	pos, code, ok := parse(set, args)
	if !ok {
		return code
	}
	if len(pos) != 1 {
		set.Usage()
		return ExitUsage
	}
	do, known := workSteps()[pos[0]]
	if !known {
		fmt.Fprintf(errw, "forma: there is no step %q\n", pos[0])
		return ExitUsage
	}
	if err := gitUsers(*users); err != nil {
		return fail(errw, err)
	}
	// The commands a step runs work on the same home.
	if *home != "" {
		if err := os.Setenv("FORMA_HOME", *home); err != nil {
			return fail(errw, err)
		}
	}
	h, err := openHome(errw)
	if err != nil {
		return fail(errw, err)
	}
	input, err := io.ReadAll(io.LimitReader(stdin, maxStepInput+1))
	if err == nil && len(input) > maxStepInput {
		err = errors.New("the step's input is too large")
	}
	if err != nil {
		return fail(errw, err)
	}
	answer, err := do(h, input)
	if err != nil {
		return fail(errw, err)
	}
	return writeAnswer(answer, out, errw)
}
