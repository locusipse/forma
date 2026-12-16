package cli

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/intent"
)

// graphProjectRoot returns the project folder named by the arguments of
// forma check when it holds graph/atlas.kdl, the mark of a project with a
// graph, or when it is the graph folder itself (a folder called graph that
// holds atlas.kdl), in which case the project folder is its parent. Without
// an argument it is the current folder.
func graphProjectRoot(pos []string) (string, bool) {
	root := "."
	switch len(pos) {
	case 0:
	case 1:
		root = pos[0]
	default:
		return "", false
	}
	if _, err := os.Stat(filepath.Join(root, "graph", arch.AtlasFile)); err == nil {
		return root, true
	}
	if parent, ok := graphFolderParent(root); ok {
		return parent, true
	}
	return "", false
}

// graphFolderParent returns the folder above named when named is a graph
// folder: a folder called graph that holds atlas.kdl.
func graphFolderParent(named string) (string, bool) {
	if _, err := os.Stat(filepath.Join(named, arch.AtlasFile)); err != nil {
		return "", false
	}
	abs, err := filepath.Abs(named)
	if err != nil || filepath.Base(abs) != "graph" {
		return "", false
	}
	return filepath.Join(named, ".."), true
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
	var errList []intent.Problem
	for _, p := range append(problems, placeProblems...) {
		if p.Severity == intent.Error {
			errList = append(errList, p)
		}
	}
	if errs := len(errList); errs > 0 {
		if asJSON {
			if err := writeStructureJSON(out, errList, nil); err != nil {
				return fail(errw, err)
			}
		} else {
			for _, p := range errList {
				fmt.Fprintln(out, p)
			}
		}
		fmt.Fprintf(errw, "forma: the graph has %d %s; fix them first (forma lint lists every problem)\n", errs, plural(errs, "error", "errors"))
		return ExitProblems
	}
	base, err := codeBase(root, codeDir)
	if err != nil {
		return fail(errw, err)
	}
	tree, err := code.ScanWithin(codeDir, root, pl.Langs()...)
	if err != nil {
		return fail(errw, err)
	}
	for _, l := range pl.Langs() {
		if l == code.Go && tree.Module() == "" {
			fmt.Fprintf(errw, "forma: warning: no go.mod in %s or in the folders above it up to the project folder, so no Go import is resolved; name the folder that holds it with --code\n", codeDir)
			break
		}
	}
	if len(tree.Files) > 0 {
		held := false
		for _, f := range tree.Files {
			if pl.Owner(arch.JoinBase(base, f)) != nil {
				held = true
				break
			}
		}
		if !held {
			fmt.Fprintf(errw, "forma: warning: no file under %s belongs to a node of %s; is --code the right folder?\n", codeDir, arch.PlacementFile)
		}
	}
	findings := arch.CheckStructure(g, pl, tree, base)
	if asJSON {
		if err := writeStructureJSON(out, nil, findings); err != nil {
			return fail(errw, err)
		}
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

// writeStructureJSON writes the result of the structure check as one JSON
// document: the errors of the graph and its placement, which stop the check,
// and the findings. Both lists are always present.
func writeStructureJSON(out io.Writer, problems []intent.Problem, findings []arch.Finding) error {
	type item struct {
		File string `json:"file"`
		Line int    `json:"line"`
		Col  int    `json:"column"`
		Code string `json:"code"`
		Msg  string `json:"message"`
	}
	doc := struct {
		Problems []item `json:"problems"`
		Findings []item `json:"findings"`
	}{[]item{}, []item{}}
	for _, p := range problems {
		doc.Problems = append(doc.Problems, item{p.Loc.File, p.Loc.Line, p.Loc.Col, p.Code, p.Msg})
	}
	for _, f := range findings {
		doc.Findings = append(doc.Findings, item{f.Loc.File, f.Loc.Line, f.Loc.Col, f.Code, f.Msg})
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(doc)
}

// codeBase returns the path of codeDir relative to the project folder, with
// slashes: the folder the placed paths are written from, seen from the code.
// It is an error for codeDir to lie outside the project folder, where no
// placed path can name a file.
func codeBase(root, codeDir string) (string, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	absCode, err := filepath.Abs(codeDir)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absCode)
	if err != nil || rel == ".." || strings.HasPrefix(filepath.ToSlash(rel), "../") {
		return "", fmt.Errorf("--code %s is outside the project folder %s: the placed paths are relative to the project folder", codeDir, root)
	}
	return filepath.ToSlash(rel), nil
}
