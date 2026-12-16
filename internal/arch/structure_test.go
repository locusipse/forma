package arch

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/testutil"
)

// project writes a project folder: the graph files after giving each node
// its id, the placement file as written, and the source files. It returns
// the project folder.
func project(t *testing.T, graph map[string]string, placement string, src map[string]string) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{}
	for name, text := range graph {
		doc, err := kdl.ParseVersion([]byte(text), kdl.V2)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		files[filepath.Join("graph", name)] = string(Format(doc).Out)
	}
	if placement != "" {
		files[filepath.Join("graph", PlacementFile)] = placement
	}
	for name, text := range src {
		files[name] = text
	}
	testutil.Write(t, root, files)
	return root
}

// structure loads the project's graph and placement, fails the test on a
// graph error, scans the code and returns the findings.
func structure(t *testing.T, root string) []Finding {
	t.Helper()
	g, problems, err := Load(filepath.Join(root, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	pl, more, err := LoadPlacement(g)
	if err != nil || pl == nil {
		t.Fatalf("placement: %v %v", pl, err)
	}
	for _, p := range append(problems, more...) {
		if p.Severity == intent.Error {
			t.Fatalf("the project has an error: %v", p)
		}
	}
	tree, err := code.Scan(root, pl.Langs()...)
	if err != nil {
		t.Fatal(err)
	}
	return CheckStructure(g, pl, tree, "")
}

// Given two nodes with no requires edge between them, the structure check
// fails code in which one imports the other, in each language it reads.
func TestCheck3UndeclaredImport(t *testing.T) {
	cases := []struct {
		name, language string
		src            map[string]string
		file           string // the importing file
		line           int
	}{
		{"go", "go", map[string]string{
			"go.mod":              "module example.test/p\n\ngo 1.22\n",
			"alpha/alpha.go":      "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
			"beta/beta.go":        "package beta\n\nvar B = 1\n",
			"alpha/alpha_test.go": "package alpha\n\nimport \"example.test/p/beta\"\n\nvar _ = beta.B\n",
		}, "alpha/alpha.go", 3},
		{"c", "c", map[string]string{
			"alpha/alpha.c": "#include <stdio.h>\n#include \"../beta/beta.h\"\n",
			"beta/beta.h":   "int b(void);\n",
		}, "alpha/alpha.c", 2},
		{"ts", "ts", map[string]string{
			"alpha/alpha.ts": "// alpha\nimport { b } from \"../beta/beta\";\nexport const a = b;\n",
			"beta/beta.ts":   "export const b = 1;\n",
		}, "alpha/alpha.ts", 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			place := "place \"alpha\" \"alpha/\" language=\"" + c.language + "\"\nplace \"beta\" \"beta/\" language=\"" + c.language + "\"\n"
			root := project(t, map[string]string{"atlas.kdl": lib("alpha") + lib("beta")}, place, c.src)
			got := structure(t, root)
			if len(got) != 1 {
				t.Fatalf("want one finding, got %v", got)
			}
			f := got[0]
			if f.Loc.File != filepath.ToSlash(filepath.Join(root, c.file)) || f.Loc.Line != c.line || f.Loc.Col < 1 || f.Code != "undeclared-import" {
				t.Errorf("finding at %v: %v", f.Loc, f)
			}
			if !strings.Contains(f.Msg, "alpha imports beta without a requires path") {
				t.Errorf("message: %s", f.Msg)
			}
			if !strings.HasSuffix(f.String(), "[undeclared-import]") || !strings.Contains(f.String(), ": error: ") {
				t.Errorf("form: %s", f)
			}

			// the edge makes it pass; it does not make the reverse pass
			root = project(t, map[string]string{"atlas.kdl": lib("alpha", "beta") + lib("beta")}, place, c.src)
			if got := structure(t, root); len(got) != 0 {
				t.Errorf("with the requires edge: %v", got)
			}
		})
	}
}

// The edge runs one way: beta importing alpha is still a finding.
func TestCheck3EdgeIsOneWay(t *testing.T) {
	root := project(t, map[string]string{"atlas.kdl": lib("alpha", "beta") + lib("beta")},
		"place \"alpha\" \"alpha/\" language=\"ts\"\nplace \"beta\" \"beta/\" language=\"ts\"\n",
		map[string]string{
			"alpha/a.ts": "import { b } from \"../beta/b\";\nexport const a = b;\n",
			"beta/b.ts":  "import { a } from \"../alpha/a\";\nexport const b = 1;\n",
		})
	got := structure(t, root)
	if len(got) != 1 || !strings.Contains(got[0].Msg, "beta imports alpha") || got[0].Loc.Line != 1 {
		t.Errorf("findings: %v", got)
	}
}

// A path of requires edges allows the import, however long, and a cycle of
// edges does not hang the check.
func TestCheck3Transitive(t *testing.T) {
	graph := lib("a", "b") + lib("b", "c") + lib("c", "b") + lib("d")
	place := "place \"a\" \"a/\" language=\"ts\"\nplace \"b\" \"b/\" language=\"ts\"\nplace \"c\" \"c/\" language=\"ts\"\nplace \"d\" \"d/\" language=\"ts\"\n"
	root := project(t, map[string]string{"atlas.kdl": graph}, place, map[string]string{
		"a/a.ts": "import { c } from \"../c/c\";\nimport { d } from \"../d/d\";\nexport const a = [c, d];\n",
		"b/b.ts": "export const b = 1;\n",
		"c/c.ts": "export const c = 1;\n",
		"d/d.ts": "export const d = 1;\n",
	})
	got := structure(t, root)
	if len(got) != 1 || !strings.Contains(got[0].Msg, "a imports d") || got[0].Loc.Line != 2 {
		t.Errorf("findings: %v", got)
	}
}

const nestedGraph = `
node "outer" kind="library" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
    requires "dep" { uses "api" }
    node "inner" kind="library" {
        pattern "pure-library" version="1"
        invariant "x"
        exposes "api" { promise "p" }
    }
}
` + `
node "dep" kind="library" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
}
node "stranger" kind="library" {
    pattern "pure-library" version="1"
    invariant "x"
    exposes "api" { promise "p" }
}
`

// A node may import what is nested in it. What is nested may not import what
// it is nested in, but has the requires of the node it is part of. The file
// belongs to the node with the longest placed path.
func TestCheck3Nested(t *testing.T) {
	place := "place \"outer\" \"outer/\" language=\"ts\"\nplace \"outer.inner\" \"outer/inner/\" language=\"ts\"\nplace \"dep\" \"dep/\" language=\"ts\"\nplace \"stranger\" \"stranger/\" language=\"ts\"\n"
	root := project(t, map[string]string{"atlas.kdl": nestedGraph}, place, map[string]string{
		"outer/o.ts":       "import { i } from \"./inner/i\";\nimport { d } from \"../dep/d\";\nexport const o = [i, d];\n",
		"outer/inner/i.ts": "import { o } from \"../o\";\nimport { d } from \"../../dep/d\";\nimport { s } from \"../../stranger/s\";\nexport const i = [o, d, s];\n",
		"dep/d.ts":         "export const d = 1;\n",
		"stranger/s.ts":    "export const s = 1;\n",
	})
	got := structure(t, root)
	var lines []string
	for _, f := range got {
		lines = append(lines, strings.TrimPrefix(f.Loc.File, filepath.ToSlash(root)+"/")+":"+strconv.Itoa(f.Loc.Line)+" "+f.Msg)
	}
	want := []string{
		"outer/inner/i.ts:1 outer.inner imports outer without a requires path",
		"outer/inner/i.ts:3 outer.inner imports stranger without a requires path",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), strings.Join(lines, "\n"))
	}
}

// The nodes of a system are part of it: a requires line of the system
// serves them, and a node requires its sibling to import it.
func TestCheck3System(t *testing.T) {
	atlas := `
node "sys" kind="system" {
    intent "i"
    invariant "x"
    exposes "run" { promise "p" }
    requires "dep" { uses "api" }
}
` + lib("dep")
	sys := lib("one") + lib("two")
	place := "place \"sys.one\" \"one/\" language=\"ts\"\nplace \"sys.two\" \"two/\" language=\"ts\"\nplace \"dep\" \"dep/\" language=\"ts\"\n"
	root := project(t, map[string]string{"atlas.kdl": atlas, "sys.kdl": sys}, place, map[string]string{
		"one/o.ts": "import { d } from \"../dep/d\";\nimport { t } from \"../two/t\";\nexport const o = [d, t];\n",
		"two/t.ts": "export const t = 1;\n",
		"dep/d.ts": "export const d = 1;\n",
	})
	got := structure(t, root)
	if len(got) != 1 || !strings.Contains(got[0].Msg, "sys.one imports sys.two") || got[0].Loc.Line != 2 {
		t.Errorf("findings: %v", got)
	}
}

// A requires line that names a system serves the nodes of the system: the
// requiring node may import any of them.
func TestCheck3RequiresSystemAllowsItsNodes(t *testing.T) {
	atlas := `
node "sys" kind="system" {
    intent "i"
    invariant "x"
    exposes "run" { promise "p" }
}
node "user" kind="library" {
    pattern "pure-library" version="1"
    invariant "x"
    requires "sys" { uses "run" }
}
`
	place := "place \"sys.one\" \"one/\" language=\"ts\"\nplace \"user\" \"user/\" language=\"ts\"\n"
	root := project(t, map[string]string{"atlas.kdl": atlas, "sys.kdl": lib("one")}, place, map[string]string{
		"user/u.ts": "import { o } from \"../one/o\";\nexport const u = o;\n",
		"one/o.ts":  "export const o = 1;\n",
	})
	if got := structure(t, root); len(got) != 0 {
		t.Errorf("findings: %v", got)
	}
}

// A file no node holds is not checked, in either direction, and neither is
// an import of something outside the tree.
func TestCheck3FileOutsideEveryPlacement(t *testing.T) {
	root := project(t, map[string]string{"atlas.kdl": lib("alpha") + lib("beta")},
		"place \"alpha\" \"alpha/\" language=\"ts\"\nplace \"beta\" \"beta/\" language=\"ts\"\n",
		map[string]string{
			"alpha/a.ts":   "import { u } from \"../util/u\";\nimport fs from \"fs\";\nimport { x } from \"../../elsewhere\";\nexport const a = [u, fs, x];\n",
			"beta/b.ts":    "export const b = 1;\n",
			"util/u.ts":    "import { b } from \"../beta/b\";\nexport const u = b;\n",
			"main.ts":      "import { a } from \"./alpha/a\";\nexport const m = a;\n",
			"util/more.ts": "import { u } from \"./u\";\nexport const m = u;\n",
		})
	if got := structure(t, root); len(got) != 0 {
		t.Errorf("findings: %v", got)
	}
}

// One file placed by name goes to its node, though a folder around it is
// another node's.
func TestCheck3PlacedFile(t *testing.T) {
	root := project(t, map[string]string{"atlas.kdl": lib("alpha") + lib("beta")},
		"place \"alpha\" \"src/\" language=\"ts\"\nplace \"beta\" \"src/b.ts\" language=\"ts\"\n",
		map[string]string{
			"src/a.ts": "import { b } from \"./b\";\nexport const a = b;\n",
			"src/b.ts": "export const b = 1;\n",
		})
	got := structure(t, root)
	if len(got) != 1 || !strings.Contains(got[0].Msg, "alpha imports beta") {
		t.Errorf("findings: %v", got)
	}
}

func TestJoinBase(t *testing.T) {
	for _, c := range []struct{ base, rel, want string }{
		{"", "a/b.go", "a/b.go"},
		{".", "a/b/", "a/b/"},
		{"src", "a/b.go", "src/a/b.go"},
		{"src/x", "a/", "src/x/a/"},
		{"src", "./", "src/"},
	} {
		if got := JoinBase(c.base, c.rel); got != c.want {
			t.Errorf("JoinBase(%q, %q) = %q, want %q", c.base, c.rel, got, c.want)
		}
	}
}
