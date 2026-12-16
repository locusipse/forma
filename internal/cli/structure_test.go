package cli

import (
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const structureAtlas = `node "alpha" kind="library" id="LIB-01a27f55-3574-7403-9820-8a333249cc26" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
}
node "beta" kind="library" id="LIB-01a27f55-3574-7403-9820-8a333249cc27" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
}
`

const structureRequires = `node "alpha" kind="library" id="LIB-01a27f55-3574-7403-9820-8a333249cc26" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
    requires "beta" { uses "api" }
}
node "beta" kind="library" id="LIB-01a27f55-3574-7403-9820-8a333249cc27" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
}
`

// structureProject is a Go project of two nodes whose alpha imports beta.
func structureProject(t *testing.T, atlas string) string {
	t.Helper()
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"graph/atlas.kdl":     atlas,
		"graph/placement.kdl": "place \"alpha\" \"alpha/\" language=\"go\"\nplace \"beta\" \"beta/\" language=\"go\"\n",
		"go.mod":              "module example.test/p\n\ngo 1.22\n",
		"alpha/alpha.go":      "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
		"beta/beta.go":        "package beta\n\nvar B = 1\n",
		"elsewhere/notes.txt": "not code\n",
	})
	return dir
}

// The structure check fails code in which one node imports another with no
// requires path between them, and passes when the edge is written.
func TestCheck3StructureExitCodes(t *testing.T) {
	dir := structureProject(t, structureAtlas)
	code, out, errw := run("check", dir)
	want := regexp.MustCompile(`(?m)^\S+/alpha/alpha\.go:3:8: error: alpha imports beta without a requires path \[undeclared-import\]$`)
	if code != ExitProblems || !want.MatchString(out) || !strings.Contains(out, "1 finding in 2 files") {
		t.Errorf("no edge: exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("check", dir, "--json"); code != ExitProblems || !strings.Contains(out, `"code": "undeclared-import"`) || !strings.Contains(out, `"line": 3`) {
		t.Errorf("--json: exit %d\n%s", code, out)
	}
	testutil.Write(t, dir, map[string]string{"graph/atlas.kdl": structureRequires})
	code, out, errw = run("check", dir)
	if code != ExitOK || !strings.Contains(out, "0 findings in 2 files") || errw != "" {
		t.Errorf("with the edge: exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("check", dir, "--json"); code != ExitOK || !strings.Contains(out, `"findings": []`) {
		t.Errorf("--json without findings: exit %d\n%s", code, out)
	}
}

// --code names the folder the placed paths are relative to.
func TestCheck3StructureCodeFolder(t *testing.T) {
	dir := structureProject(t, structureAtlas)
	if code, out, _ := run("check", dir, "--code", filepath.Join(dir, "alpha")); code != ExitOK || !strings.Contains(out, "0 findings") {
		t.Errorf("a folder that holds none of the placed paths: exit %d\n%s", code, out)
	}
	if code, _, _ := run("check", dir, "--code", dir); code != ExitProblems {
		t.Errorf("--code the project folder: exit %d", code)
	}
}

func TestCheck3StructureUsage(t *testing.T) {
	dir := structureProject(t, structureAtlas)
	for _, flag := range []string{"--for", "--target", "--map", "--atlas"} {
		code, _, errw := run("check", dir, flag, "x")
		if code != ExitUsage || !strings.Contains(errw, flag) {
			t.Errorf("%s: exit %d %q", flag, code, errw)
		}
	}
	if code, _, errw := run("check", dir, "--freeze"); code != ExitUsage || !strings.Contains(errw, "--freeze") {
		t.Errorf("--freeze: exit %d %q", code, errw)
	}
	if code, _, _ := run("check", dir, "--bogus"); code != ExitUsage {
		t.Errorf("an unknown flag: exit %d", code)
	}

	none := t.TempDir()
	testutil.Write(t, none, map[string]string{"graph/atlas.kdl": structureAtlas})
	if code, _, errw := run("check", none); code != ExitUsage || !strings.Contains(errw, "placement.kdl") {
		t.Errorf("no placement file: exit %d %q", code, errw)
	}
}

// A graph or placement with an error is reported, and nothing is checked.
func TestCheck3StructureGraphErrors(t *testing.T) {
	dir := structureProject(t, structureAtlas)
	testutil.Write(t, dir, map[string]string{"graph/placement.kdl": "place \"alpha\" \"alpha/\" language=\"go\"\nplace \"gamma\" \"beta/\" language=\"go\"\n"})
	code, out, errw := run("check", dir)
	if code != ExitProblems || !strings.Contains(out, "[unknown-reference]") || strings.Contains(out, "undeclared-import") || !strings.Contains(errw, "fix them first") {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
	// and lint reports the same line, with the warning for the node left out
	code, out, _ = run("lint", dir)
	if code != ExitProblems || !strings.Contains(out, "placement.kdl:2:7: error:") || !strings.Contains(out, "[no-placement]") {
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
