package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/intent"
)

// graphProjectRoot returns the project folder named by the arguments of
// forma check when it holds graph/atlas.kdl, the mark of a project with a
// graph. Without an argument it is the current folder.
func graphProjectRoot(pos []string) (string, bool) {
	root := "."
	switch len(pos) {
	case 0:
	case 1:
		root = pos[0]
	default:
		return "", false
	}
	if _, err := os.Stat(filepath.Join(root, "graph", arch.AtlasFile)); err != nil {
		return "", false
	}
	return root, true
}

// intentOnlyFlags are the flags of forma check that read an intent map.
var intentOnlyFlags = []string{"for", "freeze", "map", "target", "atlas"}

// runStructureCheck is forma check for a project with a graph: the imports
// of the code the placement file names must be ones the graph allows. The
// source tree is codeDir, or the project folder.
func runStructureCheck(fs *flag.FlagSet, root, codeDir string, asJSON bool, out, errw io.Writer) int {
	var misused []string
	fs.Visit(func(f *flag.Flag) {
		for _, name := range intentOnlyFlags {
			if f.Name == name {
				misused = append(misused, "--"+name)
			}
		}
	})
	if len(misused) > 0 {
		return fail(errw, fmt.Errorf("%v read an intent map, and %s holds a graph: forma check takes only --code and --json here", misused, root))
	}
	if codeDir == "" {
		codeDir = root
	}
	g, problems, err := arch.Load(filepath.Join(root, "graph"))
	if err != nil {
		return fail(errw, err)
	}
	pl, placeProblems, err := arch.LoadPlacement(g)
	if err != nil {
		return fail(errw, err)
	}
	if pl == nil {
		return fail(errw, fmt.Errorf("no %s in %s: name the files of each node there (see docs/guides/graph.md)", arch.PlacementFile, g.Dir))
	}
	errs := 0
	for _, p := range append(problems, placeProblems...) {
		if p.Severity == intent.Error {
			fmt.Fprintln(out, p)
			errs++
		}
	}
	if errs > 0 {
		fmt.Fprintf(errw, "forma: the graph has %d %s; fix them first (forma lint lists every problem)\n", errs, plural(errs, "error", "errors"))
		return ExitProblems
	}
	tree, err := code.Scan(codeDir, pl.Langs()...)
	if err != nil {
		return fail(errw, err)
	}
	findings := arch.CheckStructure(g, pl, tree)
	if asJSON {
		type finding struct {
			File string `json:"file"`
			Line int    `json:"line"`
			Col  int    `json:"column"`
			Code string `json:"code"`
			Msg  string `json:"message"`
		}
		list := []finding{}
		for _, f := range findings {
			list = append(list, finding{f.Loc.File, f.Loc.Line, f.Loc.Col, f.Code, f.Msg})
		}
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		enc.Encode(struct {
			Findings []finding `json:"findings"`
		}{list})
	} else {
		for _, f := range findings {
			fmt.Fprintln(out, f)
		}
		fmt.Fprintf(out, "%d %s in %d %s\n", len(findings), plural(len(findings), "finding", "findings"), len(tree.Files), plural(len(tree.Files), "file", "files"))
	}
	if len(findings) > 0 {
		return ExitProblems
	}
	return ExitOK
}
