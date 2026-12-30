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

// stdin is what forma drop reads when it is given - for a file.
var stdin io.Reader = os.Stdin

// runDrop puts a text in the inbox of a project: it adds one node of kind drop
// to the graph and changes no other. With --product it first makes the graph of
// a project that has none. It commits only with --commit, and then the drop
// alone.
func runDrop(args []string, out, errw io.Writer) int {
	fs := newFlags("drop", "[dir] <file | ->", errw)
	name := fs.String("name", "", "the drop's name (default: the file's name, or the end of the drop's ID)")
	product := fs.String("product", "", "for a project with no graph: the product's name, to make graph/ with its product node and this drop")
	commit := fs.Bool("commit", false, "in a project folder, commit the drop alone; with --name, a new drop of that name and text that is there is committed and is the answer")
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
	start := *product != "" && errors.Is(err, arch.ErrNoGraph)
	switch {
	case start:
	case errors.Is(err, arch.ErrNoGraph):
		return fail(errw, fmt.Errorf("%w; to start one with this drop, give the product's name: --product <name>", err))
	case err != nil:
		return fail(errw, err)
	case *product != "":
		fmt.Fprintf(errw, "forma: --product starts a project's graph, and there is one in %s: leave it out\n", dir)
		return ExitProblems
	}
	folder, err := committing(*commit, root)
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
	var id, named string
	if *commit {
		// Held from reading the graph to the commit.
		h, err := project.DefaultHome()
		if err != nil {
			return fail(errw, err)
		}
		unlock, err := h.Lock()
		if err != nil {
			return fail(errw, err)
		}
		defer unlock()
	}
	if start {
		dir, id, named, err = arch.StartWithDrop(root, *product, *name, from, text)
	} else {
		var g *arch.Graph
		if g, _, err = arch.Load(dir); err != nil {
			return fail(errw, err)
		}
		id, named, err = g.AddDrop(*name, from, text)
		if errors.Is(err, arch.ErrDrop) && *commit && *name != "" {
			// Asked again, as after a caller that was stopped.
			if n, findErr := g.Resolve(*name); findErr == nil && n.Kind == arch.DropKind && n.Manifest.Status == arch.StatusNew {
				if was, readErr := n.Prose(); readErr == nil && was == string(text) {
					id, named, err = n.ID, n.Name, nil
				}
			}
		}
	}
	if errors.Is(err, arch.ErrDrop) {
		fmt.Fprintf(errw, "forma: %v\n", err)
		return ExitProblems
	}
	if err != nil {
		return fail(errw, err)
	}
	if start {
		fmt.Fprintf(out, "%s: started (%s)\n", *product, dir)
	}
	if *commit {
		if _, err := keepNamed(folder, dir, id, "Drop: "+named); err != nil {
			return fail(errw, fmt.Errorf("the drop %s is written and not committed: %w; mend that and run the command again", id, err))
		}
	}
	fmt.Fprintf(out, "%s: new (%s)\n", named, filepath.Join(dir, id))
	return ExitOK
}
