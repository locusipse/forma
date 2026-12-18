package cli

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

// structureNodes are two libraries, alpha and beta, that require nothing, or
// whose alpha requires beta.
func structureNodes(alphaRequiresBeta bool) []testutil.Node {
	if alphaRequiresBeta {
		return []testutil.Node{testutil.Lib("alpha", "", "beta"), testutil.Lib("beta", "")}
	}
	return []testutil.Node{testutil.Lib("alpha", ""), testutil.Lib("beta", "")}
}

// writeStructureGraph writes the graph of structureNodes into the graph folder
// of a project and the placement of the two nodes at the paths, and returns the
// graph.
func writeStructureGraph(t *testing.T, dir string, requires bool, alphaPath, betaPath string) testutil.Graph {
	t.Helper()
	g := testutil.WriteGraph(t, filepath.Join(dir, "graph"), structureNodes(requires)...)
	testutil.Write(t, dir, map[string]string{"graph/placement.json": testutil.Placement(g, [3]string{"alpha", alphaPath, "go"}, [3]string{"beta", betaPath, "go"})})
	return g
}

// structureProject is a Go project of two nodes whose alpha imports beta.
func structureProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeStructureGraph(t, dir, false, "alpha/", "beta/")
	testutil.Write(t, dir, map[string]string{
		"go.mod":              "module example.test/p\n\ngo 1.22\n",
		"alpha/alpha.go":      "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
		"beta/beta.go":        "package beta\n\nvar B = 1\n",
		"elsewhere/notes.txt": "not code\n",
	})
	return dir
}

// withUnknownPlacement places a node that is not in the graph.
func withUnknownPlacement(t *testing.T, dir string) {
	t.Helper()
	g, _, err := arch.Load(filepath.Join(dir, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	var alpha string
	for _, n := range g.Nodes {
		if n.Path == "alpha" {
			alpha = n.ID
		}
	}
	testutil.Write(t, dir, map[string]string{"graph/placement.json": `{"forma":"placement","version":1,"places":[
{"node":"` + alpha + `","path":"alpha/","language":"go"},
{"node":"LIB-01a27f60-0000-7000-8000-0000000000ee","path":"beta/","language":"go"}]}`})
}

// The structure check fails code in which one node imports another with no
// requires path between them, and passes when the edge is written.
func TestCheck3StructureExitCodes(t *testing.T) {
	dir := structureProject(t)
	code, out, errw := run("check", dir)
	want := regexp.MustCompile(`(?m)^\S+/alpha/alpha\.go:3:8: error: alpha imports beta without a requires path \[undeclared-import\]$`)
	if code != ExitProblems || !want.MatchString(out) || !strings.Contains(out, "1 finding in 2 files") {
		t.Errorf("no edge: exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("check", dir, "--json"); code != ExitProblems || !strings.Contains(out, `"code": "undeclared-import"`) || !strings.Contains(out, `"line": 3`) {
		t.Errorf("--json: exit %d\n%s", code, out)
	}
	writeStructureGraph(t, dir, true, "alpha/", "beta/")
	code, out, errw = run("check", dir)
	if code != ExitOK || !strings.Contains(out, "0 findings in 2 files") || errw != "" {
		t.Errorf("with the edge: exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("check", dir, "--json"); code != ExitOK || !strings.Contains(out, `"findings": []`) {
		t.Errorf("--json without findings: exit %d\n%s", code, out)
	}
}

// The placed paths are relative to the project folder, whatever --code
// names: --code only chooses which part of the project is read.
func TestCheck3StructureCodeFolder(t *testing.T) {
	dir := t.TempDir()
	writeStructureGraph(t, dir, false, "src/alpha/", "src/beta/")
	testutil.Write(t, dir, map[string]string{
		"src/go.mod":         "module example.test/p\n\ngo 1.22\n",
		"src/alpha/alpha.go": "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
		"src/beta/beta.go":   "package beta\n\nvar B = 1\n",
		"elsewhere/notes.go": "package elsewhere\n",
	})
	src := filepath.Join(dir, "src")
	code, out, errw := run("check", dir, "--code", src)
	if code != ExitProblems || !strings.Contains(out, "alpha imports beta without a requires path") || !strings.Contains(out, "1 finding in 2 files") || errw != "" {
		t.Errorf("--code a subfolder: exit %d\n%s%s", code, out, errw)
	}
	// An import that leaves the folder read but stays in the project is checked:
	// alpha imports beta, which the folder src/alpha does not hold.
	if code, out, _ := run("check", dir, "--code", filepath.Join(src, "alpha")); code != ExitProblems || !strings.Contains(out, "alpha imports beta") || !strings.Contains(out, "1 finding in 1 file") {
		t.Errorf("--code a package of the tree: exit %d\n%s", code, out)
	}

	// The default code folder is the project folder, which has no go.mod.
	if code, _, errw := run("check", dir); code != ExitOK || !strings.Contains(errw, "no go.mod") {
		t.Errorf("no go.mod at the project folder: exit %d %q", code, errw)
	}
	// A folder none of whose files is placed passes, with a warning.
	if code, _, errw := run("check", dir, "--code", filepath.Join(dir, "elsewhere")); code != ExitOK || !strings.Contains(errw, "belongs to a node") {
		t.Errorf("--code a folder no node holds: exit %d %q", code, errw)
	}
	if code, _, errw := run("check", dir, "--code", t.TempDir()); code != ExitUsage || !strings.Contains(errw, "outside the project folder") {
		t.Errorf("--code outside the project: exit %d %q", code, errw)
	}
}

func TestCheck3StructureUsage(t *testing.T) {
	dir := structureProject(t)
	for _, flag := range []string{"--for", "--target", "--map", "--atlas", "--freeze"} {
		if code, _, errw := run("check", dir, flag, "x"); code != ExitUsage || !strings.Contains(errw, "not defined") {
			t.Errorf("%s: exit %d %q", flag, code, errw)
		}
	}
	if code, _, _ := run("check", dir, "--bogus"); code != ExitUsage {
		t.Errorf("an unknown flag: exit %d", code)
	}

	none := t.TempDir()
	testutil.WriteGraph(t, filepath.Join(none, "graph"), structureNodes(false)...)
	if code, _, errw := run("check", none); code != ExitUsage || !strings.Contains(errw, "placement.json") {
		t.Errorf("no placement file: exit %d %q", code, errw)
	}
}

// A graph or placement with an error is reported, and nothing is checked.
func TestCheck3StructureGraphErrors(t *testing.T) {
	dir := structureProject(t)
	withUnknownPlacement(t, dir)
	code, out, errw := run("check", dir)
	if code != ExitProblems || !strings.Contains(out, "[unknown-reference]") || strings.Contains(out, "undeclared-import") || !strings.Contains(errw, "fix them first") {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
	// and lint reports the same line, with the warning for the node left out
	code, out, _ = run("lint", dir)
	if code != ExitProblems || !strings.Contains(out, "placement.json:1:1: error: places[1].node") || !strings.Contains(out, "[no-placement]") {
		t.Errorf("lint: exit %d\n%s", code, out)
	}
}

// The example holds a placement file and a small source tree, and passes.
func TestCheck3StructureExample(t *testing.T) {
	code, out, errw := run("check", graphExample)
	if code != ExitOK || !strings.Contains(out, "0 findings in 5 files") {
		t.Errorf("example: exit %d\n%s%s", code, out, errw)
	}
	// an import the example's graph does not allow fails
	dir := testutil.Copy(t, graphExample)
	testutil.Write(t, dir, map[string]string{"src/catalog/model/model.go": "package model\n\nimport _ \"example.test/lending/src/lending/loans\"\n"})
	code, out, _ = run("check", dir)
	if code != ExitProblems || !strings.Contains(out, "catalog.model imports lending.loans without a requires path") {
		t.Errorf("a planted import: exit %d\n%s", code, out)
	}
}

// Naming the graph folder itself checks the project above it, as naming the
// project does.
func TestCheck3StructureGraphFolderNamed(t *testing.T) {
	dir := structureProject(t)
	code, out, errw := run("check", filepath.Join(dir, "graph"))
	if code != ExitProblems || !strings.Contains(out, "alpha imports beta without a requires path") || !strings.Contains(out, "1 finding in 2 files") {
		t.Errorf("the graph folder: exit %d\n%s%s", code, out, errw)
	}
	// a folder called graph with no node folder is not one
	empty := filepath.Join(t.TempDir(), "graph")
	testutil.Write(t, empty, map[string]string{"notes.txt": "x\n"})
	if _, ok := graphProjectRoot([]string{empty}); ok {
		t.Errorf("a folder called graph without node folders is a graph folder")
	}
}

// With --json the output is one JSON document, whatever happens.
func TestCheck3StructureJSONErrors(t *testing.T) {
	dir := structureProject(t)
	withUnknownPlacement(t, dir)
	code, out, errw := run("check", dir, "--json")
	var doc struct {
		Problems []struct {
			File string
			Line int
			Code string
		}
		Findings []any
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, out)
	}
	if code != ExitProblems || len(doc.Problems) != 1 || doc.Problems[0].Code != "unknown-reference" || doc.Problems[0].Line != 1 || doc.Findings == nil || len(doc.Findings) != 0 || !strings.Contains(errw, "fix them first") {
		t.Errorf("exit %d %+v\n%s%s", code, doc, out, errw)
	}
}

// A go.mod at the project folder serves --code a subfolder: the imports of
// the folder resolve, and a violation in it is found.
func TestCheck3StructureModuleAboveCode(t *testing.T) {
	dir := t.TempDir()
	writeStructureGraph(t, dir, false, "src/alpha/", "src/beta/")
	testutil.Write(t, dir, map[string]string{
		"go.mod":             "module example.test/p\n\ngo 1.22\n",
		"src/alpha/alpha.go": "package alpha\n\nimport \"example.test/p/src/beta\"\n\nvar _ = beta.B\n",
		"src/beta/beta.go":   "package beta\n\nvar B = 1\n",
	})
	code, out, errw := run("check", dir, "--code", filepath.Join(dir, "src"))
	if code != ExitProblems || !strings.Contains(out, "alpha imports beta without a requires path") || !strings.Contains(out, "1 finding in 2 files") || strings.Contains(errw, "go.mod") {
		t.Errorf("--code src: exit %d\n%s%s", code, out, errw)
	}
	writeStructureGraph(t, dir, true, "src/alpha/", "src/beta/")
	if code, out, errw := run("check", dir, "--code", filepath.Join(dir, "src")); code != ExitOK || !strings.Contains(out, "0 findings in 2 files") || errw != "" {
		t.Errorf("--code src with the edge: exit %d\n%s%s", code, out, errw)
	}
}

// A folder with no graph is not checked: the command says so.
func TestCheckWithoutAGraph(t *testing.T) {
	if code, _, errw := run("check", t.TempDir()); code != ExitUsage || !strings.Contains(errw, "no graph folder") {
		t.Errorf("exit %d %q", code, errw)
	}
}
