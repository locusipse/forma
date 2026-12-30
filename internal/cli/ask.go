package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/project"
)

// An askAnswer is the answer of forma ask --json. Another program reads it.
type askAnswer struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Status  string `json:"status"`
	Existed bool   `json:"existed"` // the question was there, and nothing was written
	Commit  string `json:"commit,omitempty"`
}

// runAsk adds one open question to the graph and changes no other node. It
// commits only with --commit, and then that node alone. It holds the home's lock from reading the graph to writing it, as
// accepting a change in a project folder and extract do, so that none of them
// writes in between.
func runAsk(args []string, out, errw io.Writer) int {
	fs := newFlags("ask", "[dir] <file | ->", errw)
	asJSON := fs.Bool("json", false, "write the answer as JSON")
	commit := fs.Bool("commit", false, "in a project folder, commit the question alone, also one that was there and is open and not committed")
	usage := fs.Usage
	fs.Usage = func() {
		usage()
		fmt.Fprintln(errw, "\nThe input is one JSON object:")
		fmt.Fprintln(errw, `  {"name": "...", "text": "...", "about": ["<name or ID ending>"], "options": ["..."], "recommend": "...", "undo": "cheap|costly|one-way"}`)
		fmt.Fprintln(errw, "about, options and undo are needed; name, text and recommend are not.")
		fmt.Fprintln(errw, "Exit codes: 0 asked, or it was there, 1 refused, 2 usage or I/O error.")
	}
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, from := ".", ""
	switch len(pos) {
	case 1:
		from = pos[0]
	case 2:
		root, from = pos[0], pos[1]
	default:
		fs.Usage()
		return ExitUsage
	}
	dir, err := arch.Dir(root)
	if err != nil {
		return fail(errw, err)
	}
	folder, err := committing(*commit, root)
	if err != nil {
		return fail(errw, err)
	}
	var raw []byte
	if from == "-" {
		raw, err = io.ReadAll(stdin)
	} else {
		raw, err = os.ReadFile(from)
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read the question: %w", err))
	}
	q, err := arch.ReadQuestion(raw)
	var asked arch.Asked
	var made string
	if err == nil {
		h, homeErr := project.DefaultHome()
		if homeErr != nil {
			return fail(errw, homeErr)
		}
		unlock, lockErr := h.Lock() // released by the system when the process ends
		if lockErr != nil {
			return fail(errw, lockErr)
		}
		defer unlock()
		g, problems, loadErr := arch.Load(dir)
		if loadErr != nil {
			return fail(errw, loadErr)
		}
		asked, err = g.Ask(q, problems)
		if err == nil && *commit && asked.Status == arch.StatusOpen {
			if made, err = keepNamed(folder, dir, asked.ID, "Ask: "+asked.Name); err != nil {
				return fail(errw, fmt.Errorf("the question %s is written and not committed: %w; mend that and run the command again", asked.ID, err))
			}
		}
	}
	var refused *arch.Refusal
	switch {
	case errors.As(err, &refused):
		if *asJSON {
			if code := writeAnswer(refusal{refused.Kind, refused.Why}, out, errw); code != ExitOK {
				return code
			}
		}
		fmt.Fprintf(errw, "forma: %s\n", refused.Why)
		return ExitProblems
	case err != nil:
		return fail(errw, err)
	}
	answer := askAnswer{asked.ID, asked.Name, filepath.Join(dir, asked.ID), asked.Status, asked.Existed, made}
	if *asJSON {
		return writeAnswer(answer, out, errw)
	}
	before := ""
	if answer.Existed {
		before = ", asked before"
	}
	fmt.Fprintf(out, "%s: %s%s (%s)\n", answer.Name, answer.Status, before, answer.Folder)
	return ExitOK
}
