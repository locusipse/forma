package cli

import (
	"fmt"
	"io"
)

func runCheck(args []string, out, errw io.Writer) int {
	fs := newFlags("check", "[dir] [--code <folder>]", errw)
	codeDir := fs.String("code", "", "the root of the source tree the placed paths are relative to (default: the project folder)")
	asJSON := fs.Bool("json", false, "print the findings as JSON")
	pos, rc, ok := parse(fs, args)
	if !ok {
		return rc
	}
	root, ok := graphProjectRoot(pos)
	if !ok {
		return fail(errw, fmt.Errorf("no graph folder in the folder given (or the current folder): forma check reads the architecture graph"))
	}
	return runStructureCheck(root, *codeDir, *asJSON, out, errw)
}

func runDiagram(args []string, out, errw io.Writer) int {
	fs := newFlags("diagram", "[dir] [node]", errw)
	outFile := fs.String("out", "", "write the diagram to this file instead of standard output")
	pos, rc, ok := parse(fs, args)
	if !ok {
		return rc
	}
	root, node, ok := graphDiagramArgs(pos)
	if !ok {
		return fail(errw, fmt.Errorf("no architecture graph in the folder given (or the current folder): forma diagram reads the node folders of graph/"))
	}
	return runGraphDiagram(root, node, *outFile, out, errw)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
