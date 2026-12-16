package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/archview"
	"github.com/locusipse/forma/internal/atomicfile"
	"github.com/locusipse/forma/internal/intent"
)

// loadChecked reads the graph of a project for a command that writes a
// projection. A graph with lint errors gives no projection: its problems are
// written to errw, then the refusal, and ok is false.
func loadChecked(p graphProject, errw io.Writer, refusal string) (g *arch.Graph, problems []intent.Problem, code int, ok bool) {
	g, problems, err := arch.Load(p.dir)
	if err != nil {
		return nil, nil, fail(errw, err), false
	}
	errors, warnings := 0, 0
	for _, pr := range problems {
		if pr.Severity == intent.Error {
			errors++
		} else {
			warnings++
		}
	}
	if errors > 0 {
		for _, pr := range problems {
			fmt.Fprintln(errw, pr)
		}
		fmt.Fprintf(errw, "%d errors, %d warnings\nforma: the graph has errors, so %s\n", errors, warnings, refusal)
		return nil, nil, ExitProblems, false
	}
	return g, problems, ExitOK, true
}

// runRender writes one quick view of the graph as a document in the
// project's generated folder.
func runRender(args []string, out, errw io.Writer) int {
	fs := newFlags("render", "[dir] <view>", errw)
	pos, code, ok := parse(fs, args)
	if !ok {
		return code
	}
	root, name := ".", ""
	switch len(pos) {
	case 1:
		name = pos[0]
	case 2:
		root, name = pos[0], pos[1]
	default:
		fs.Usage()
		fmt.Fprintf(errw, "views: %s\n", strings.Join(archview.Names(), ", "))
		return ExitUsage
	}
	view, found := archview.Lookup(name)
	if !found {
		return fail(errw, fmt.Errorf("no view is named %q (the views are %s)", name, strings.Join(archview.Names(), ", ")))
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	g, _, code, ok := loadChecked(p, errw, "nothing is rendered")
	if !ok {
		return code
	}
	page := view.Render(g)
	path := filepath.Join(p.root, archview.Folder, view.File)
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, []byte(page.Text)) {
		fmt.Fprintf(out, "%s is up to date: %s\n", path, page.Held)
		return ExitOK
	}
	if err := atomicfile.Write(path, []byte(page.Text)); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %s: %s\n", path, page.Held)
	return ExitOK
}

// isGraphProject reports whether a folder holds an architecture graph:
// a graph/ folder, or an atlas.kdl written for the graph and not an intent
// map's.
func isGraphProject(path string) bool {
	dir, err := arch.Dir(path)
	if err != nil {
		return false
	}
	return dir != path || arch.InGraphFolder(filepath.Join(dir, arch.AtlasFile))
}

// graphDiagramArgs says whether forma diagram was asked to draw the
// architecture graph, and of which folder and node. The intent map's
// diagram takes one folder; the graph's takes `[dir] [node]`. The first
// argument is a folder only if it holds a graph (graph/atlas.kdl, or it is a
// graph folder itself); otherwise, when the current folder holds a graph, it
// is a node, whatever files or folders of that name exist.
func graphDiagramArgs(pos []string) (root, node string, ok bool) {
	switch {
	case len(pos) == 0 && isGraphProject("."):
		return ".", "", true
	case len(pos) == 1 && isGraphProject(pos[0]):
		return pos[0], "", true
	case len(pos) == 1 && isGraphProject("."):
		return ".", pos[0], true
	case len(pos) == 2 && isGraphProject(pos[0]):
		return pos[0], pos[1], true
	}
	return "", "", false
}

// runGraphDiagram prints the Mermaid diagram of one opened node, or writes
// it to outFile.
func runGraphDiagram(root, node, format, outFile string, other []string, out, errw io.Writer) int {
	if format != "mermaid" {
		return fail(errw, fmt.Errorf("the graph's diagram is Mermaid; --format %s is for an intent map", format))
	}
	if len(other) > 0 {
		return fail(errw, fmt.Errorf("--%s is for an intent map, not the graph", strings.Join(other, ", --")))
	}
	p, err := openGraphProject(root)
	if err != nil {
		return fail(errw, err)
	}
	g, _, code, ok := loadChecked(p, errw, "no diagram is drawn")
	if !ok {
		return code
	}
	text, err := archview.Diagram(g, node)
	if err != nil {
		return fail(errw, err)
	}
	if outFile == "" {
		fmt.Fprint(out, text)
		return ExitOK
	}
	if err := atomicfile.Write(outFile, []byte(text)); err != nil {
		return fail(errw, err)
	}
	fmt.Fprintf(out, "wrote %s\n", outFile)
	return ExitOK
}
