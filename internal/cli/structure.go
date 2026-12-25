package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/diag"
)

// graphProjectRoot returns the project folder named by the arguments of
// forma check when it holds a graph folder, the mark of a project with a
// graph, or when it is the graph folder itself (a folder called graph that
// holds node folders), in which case the project folder is its parent.
// Without an argument it is the current folder.
func graphProjectRoot(pos []string) (string, bool) {
	root := "."
	switch len(pos) {
	case 0:
	case 1:
		root = pos[0]
	default:
		return "", false
	}
	if arch.IsGraphFolder(filepath.Join(root, "graph")) {
		return root, true
	}
	if parent, ok := graphFolderParent(root); ok {
		return parent, true
	}
	return "", false
}

// graphFolderParent returns the folder above named when named is a graph
// folder: a folder called graph that holds node folders.
func graphFolderParent(named string) (string, bool) {
	if !arch.IsGraphFolder(named) {
		return "", false
	}
	abs, err := filepath.Abs(named)
	if err != nil || filepath.Base(abs) != "graph" {
		return "", false
	}
	return filepath.Join(named, ".."), true
}

// runStructureCheck is forma check for a project with a graph: the imports
// of the code the placement file names must be ones the graph allows. The
// source tree is codeDir, or the project folder; in a project folder of
// Forma's home it is each repository the placement names.
func runStructureCheck(root, codeDir string, asJSON bool, out, errw io.Writer) int {
	g, problems, err := arch.Load(filepath.Join(root, "graph"))
	if err != nil {
		return fail(errw, err)
	}
	// The paths of a project folder's repositories may have been corrected in Planar.
	if isProjectFolder(root) {
		h, err := openHome(errw)
		if err != nil {
			return fail(errw, err)
		}
		h.Sync()
	}
	project, repos, err := placedIn(g)
	if err != nil {
		return fail(errw, err)
	}
	if repos != nil && codeDir != "" {
		return fail(errw, errors.New("--code is not taken in a project folder: the placement names the repositories the code is in"))
	}
	if codeDir == "" {
		codeDir = root
	}
	pl, placeProblems, err := arch.LoadPlacement(g, repos)
	if err != nil {
		return fail(errw, err)
	}
	if pl == nil {
		return fail(errw, fmt.Errorf("no %s in %s: name the files of each node there (see docs/guides/graph.md)", arch.PlacementFile, g.Dir))
	}
	var errList []diag.Problem
	for _, p := range append(problems, placeProblems...) {
		if p.Severity == diag.Error {
			errList = append(errList, p)
		}
	}
	if errs := len(errList); errs > 0 {
		if asJSON {
			if err := writeStructureJSON(out, errList, nil, nil); err != nil {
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
	if repos != nil {
		return checkRepositories(g, pl, project, asJSON, out, errw)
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
		if err := writeStructureJSON(out, nil, findingItems("", findings), nil); err != nil {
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

// A structureItem is a problem or a finding of the JSON result. Repository is
// that of a finding in a project folder, where file is relative to it.
type structureItem struct {
	Repository string `json:"repository,omitempty"`
	File       string `json:"file"`
	Line       int    `json:"line"`
	Col        int    `json:"column"`
	Code       string `json:"code"`
	Msg        string `json:"message"`
}

func findingItems(repository string, findings []arch.Finding) []structureItem {
	out := []structureItem{}
	for _, f := range findings {
		out = append(out, structureItem{repository, f.Loc.File, f.Loc.Line, f.Loc.Col, f.Code, f.Msg})
	}
	return out
}

// writeStructureJSON writes the result of the structure check as one JSON
// document: the errors of the graph and its placement, which stop the check,
// and the findings. Both lists are always present. repositories is there only
// for a check of a project folder that ran.
func writeStructureJSON(out io.Writer, problems []diag.Problem, findings []structureItem, repositories []checkedRepository) error {
	doc := struct {
		Problems     []structureItem     `json:"problems"`
		Findings     []structureItem     `json:"findings"`
		Repositories []checkedRepository `json:"repositories,omitempty"`
	}{[]structureItem{}, []structureItem{}, repositories}
	for _, p := range problems {
		doc.Problems = append(doc.Problems, structureItem{"", p.Loc.File, p.Loc.Line, p.Loc.Col, p.Code, p.Msg})
	}
	doc.Findings = append(doc.Findings, findings...)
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
