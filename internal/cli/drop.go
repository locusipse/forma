package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
)

// stdin is what forma drop reads when it is given - for a file.
var stdin io.Reader = os.Stdin

// runDrop puts a text in the inbox of a project: it adds one node of kind drop
// to the graph and changes no other. It does not commit.
func runDrop(args []string, out, errw io.Writer) int {
	fs := newFlags("drop", "[dir] <file | ->", errw)
	name := fs.String("name", "", "the drop's name (default: the file's name, or the end of the drop's ID)")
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
	var text []byte
	if from == "-" {
		from = ""
		text, err = io.ReadAll(stdin)
	} else {
		text, err = os.ReadFile(from)
	}
	if err != nil {
		return fail(errw, fmt.Errorf("read what is dropped: %w", err))
	}
	g, _, err := arch.Load(dir)
	if err != nil {
		return fail(errw, err)
	}
	id, named, err := g.AddDrop(*name, from, text)
	if errors.Is(err, arch.ErrDrop) {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	if err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "%s: new (%s)\n", named, filepath.Join(dir, id))
	return ExitOK
}
