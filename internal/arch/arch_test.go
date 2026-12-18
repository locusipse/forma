package arch

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

const example = "../../examples/graph/lending-desk"

// build writes the files into a new graph folder after giving each node its
// id, so a case need not write them, and loads the folder.
func build(t *testing.T, files map[string]string) (*Graph, []diag.Problem) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "graph")
	raw := map[string]string{}
	for name, src := range files {
		doc, err := kdl.ParseVersion([]byte(src), kdl.V2)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw[name] = string(Format(doc).Out)
	}
	testutil.Write(t, dir, raw)
	g, problems, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return g, problems
}

func codes(problems []diag.Problem, sev diag.Severity) []string {
	var out []string
	for _, p := range problems {
		if p.Severity == sev {
			out = append(out, p.Code)
		}
	}
	sort.Strings(out)
	return out
}

func has(problems []diag.Problem, code string) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
}

// The program reads a graph written with the starting set of kinds.
func TestCheck1Example(t *testing.T) {
	g, problems, err := Load(filepath.Join(example, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 {
		t.Fatalf("the example has problems: %v", problems)
	}
	seen := map[string]bool{}
	for _, n := range g.Nodes {
		seen[n.Kind] = true
	}
	for _, k := range Kinds() {
		if k == ProductKind {
			continue // the product is a node folder; no KDL graph holds it
		}
		if !seen[k] {
			t.Errorf("the example has no node of kind %s", k)
		}
	}
	for path, kind := range map[string]string{"catalog.search.ranking": "library", "lending.loans": "service", "catalog": "system"} {
		if n, err := g.Resolve(path); err != nil || n.Kind != kind {
			t.Errorf("%s: %v %v", path, n, err)
		}
	}
}

func TestCheck1EveryKind(t *testing.T) {
	want := []string{"product", "feature", "system", "service", "library", "data-model", "command-line", "outside", "decision", "proposal", "question"}
	if strings.Join(Kinds(), " ") != strings.Join(want, " ") {
		t.Fatalf("kinds: %v", Kinds())
	}
	prefixes := map[string]string{"product": "PROD", "feature": "FEAT", "system": "SYS", "service": "SVC", "library": "LIB", "data-model": "DM",
		"command-line": "CLI", "outside": "OUT", "decision": "ADR", "proposal": "PROP", "question": "Q"}
	for kind, prefix := range prefixes {
		if p, _ := Prefix(kind); p != prefix {
			t.Errorf("prefix of %s is %s, not %s", kind, p, prefix)
		}
		id, ok := Mint(kind)
		if !ok || !strings.HasPrefix(id, prefix+"-") {
			t.Errorf("mint %s: %q %v", kind, id, ok)
		}
	}
	if _, ok := Mint("widget"); ok {
		t.Error("an ID was minted for a kind outside the set")
	}
}

func TestCheck1ProductIsNoKDLLine(t *testing.T) {
	_, problems := build(t, map[string]string{"atlas.kdl": `node "desk" kind="product"` + "\n"})
	if !has(problems, "unknown-kind") {
		t.Errorf("a product line in KDL: %v", problems)
	}
}

func TestCheck1UnknownKind(t *testing.T) {
	_, problems := build(t, map[string]string{"atlas.kdl": `
node "core" kind="system" { invariant "x" }
node "gizmo" kind="widget"
`})
	var got []diag.Problem
	for _, p := range problems {
		if p.Code == "unknown-kind" {
			got = append(got, p)
		}
	}
	if len(got) != 1 || got[0].Severity != diag.Error || got[0].Loc.Line != 3 {
		t.Fatalf("want one unknown-kind error on line 3, got %v", problems)
	}
	// a node with no kind at all is no kind of the set either
	_, problems = build(t, map[string]string{"atlas.kdl": `node "core"` + "\n"})
	if !has(problems, "bad-value") {
		t.Errorf("a node with no kind: %v", problems)
	}
}

func TestCheck1Syntax(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "graph")
	testutil.Write(t, dir, map[string]string{"atlas.kdl": "node \"a\" kind=\"system\" {\n"})
	_, problems, err := Load(dir)
	if err != nil || !has(problems, "syntax") {
		t.Fatalf("%v %v", problems, err)
	}
}

func TestCheck1Layout(t *testing.T) {
	// The atlas is required; a system file must be named for a system; the
	// system's own node may sit in its file.
	dir := filepath.Join(t.TempDir(), "graph")
	testutil.Write(t, dir, map[string]string{"core.kdl": ""})
	if _, problems, _ := Load(dir); !has(problems, "missing-atlas") {
		t.Errorf("no atlas: %v", problems)
	}
	_, problems := build(t, map[string]string{
		"atlas.kdl": `node "core" kind="system" { invariant "x" }`,
		"stray.kdl": `node "lib" kind="library" { pattern "p" version="1"; invariant "x" }`,
		"other.kdl": ``,
	})
	if n := len(codes(problems, diag.Error)); n != 1 || !has(problems, "unknown-system-file") {
		t.Errorf("a file named for no system: %v", problems)
	}
	g, problems := build(t, map[string]string{
		"atlas.kdl": `node "core" kind="outside"`,
		"app.kdl": `
node "app" kind="system" { invariant "x"
    node "inner" kind="library" { pattern "p" version="1"; invariant "x" }
}
node "tool" kind="library" { pattern "p" version="1"; invariant "x" }`,
	})
	if len(problems) != 0 {
		t.Fatalf("%v", problems)
	}
	for _, path := range []string{"app", "app.inner", "app.tool", "core"} {
		if _, err := g.Resolve(path); err != nil {
			t.Error(err)
		}
	}
}

// Each line a marker names is reported at that line, and nothing else is.
var marker = regexp.MustCompile(`// VIOLATION ([a-z -]+)`)

func TestCheck2Violations(t *testing.T) {
	dir := "testdata/violations/graph"
	var want []string
	files, err := diag.KDLFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if m := marker.FindStringSubmatch(line); m != nil {
				for _, code := range strings.Fields(m[1]) {
					want = append(want, key(path, i+1, code))
				}
			}
		}
	}
	if len(want) < 25 {
		t.Fatalf("the fixture plants %d problems; it should plant many", len(want))
	}
	_, problems, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		if p.Loc.Line < 1 || p.Loc.Col < 1 {
			t.Errorf("no position: %v", p)
		}
		got = append(got, key(p.Loc.File, p.Loc.Line, p.Code))
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems differ\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	// every code the slice names is planted
	for _, code := range []string{"unknown-kind", "unknown-child", "unknown-property", "no-audience", "bad-value", "unknown-reference",
		"bad-id", "id-kind-mismatch", "duplicate-id", "duplicate-name", "record-template", "uncited-supersede",
		"no-evals", "no-contract", "unexposed", "no-pattern", "wrong-kind", "unknown-system-file", "unknown-type", "nested-reach"} {
		if !strings.Contains(strings.Join(want, "\n"), " "+code) {
			t.Errorf("the fixture plants no %s", code)
		}
	}
}

func key(path string, line int, code string) string {
	return path + ":" + strconv.Itoa(line) + " " + code
}

const clean = `
node "core" kind="system" {
    invariant "x"
    exposes "run" { promise "p" }
}
node "dec" kind="decision" status="accepted" { about "core" }
node "old" kind="decision" status="superseded" {
    about "core"
    superseded-by "dec"
}
`

func with(extra string) map[string]string { return map[string]string{"atlas.kdl": clean + extra} }

func TestCheck2Rules(t *testing.T) {
	cases := []struct {
		name, extra string
		code        string // the error it must produce; "" for none
		sev         diag.Severity
	}{
		{"clean", ``, "", ""},
		{"feature with no audience", `node "f" kind="feature" { invariant "x" }`, "no-audience", diag.Error},
		{"feature for the product", `node "f" kind="feature" audience="product" { invariant "x" }`, "", ""},
		{"feature for the inside", `node "f" kind="feature" audience="internal" { invariant "x" }`, "", ""},
		{"audience on a library", `node "l" kind="library" audience="product" { pattern "p" version="1"; invariant "x" }`, "unknown-property", diag.Error},
		{"requires a missing name", `node "l" kind="library" { pattern "p" version="1"; invariant "x"; requires "nothing" { uses "run" } }`, "unknown-reference", diag.Error},
		{"requires a missing id", `node "l" kind="library" { pattern "p" version="1"; invariant "x"; requires "SYS-0123abcd" { uses "run" } }`, "unknown-reference", diag.Error},
		{"about a missing id", `node "d" kind="decision" status="accepted" { about "ADR-deadbeef" }`, "unknown-reference", diag.Error},
		{"cites a superseded decision unmarked", `node "p" kind="proposal" status="open" { cites "old" }`, "uncited-supersede", diag.Error},
		{"cites a superseded decision marked", `node "p" kind="proposal" status="open" { cites "old" superseded=#true }`, "", ""},
		{"cites a superseded decision, marked false", `node "p" kind="proposal" status="open" { cites "old" superseded=#false }`, "uncited-supersede", diag.Error},
		{"cites an accepted decision", `node "p" kind="proposal" status="open" { cites "dec" }`, "", ""},
		{"decision with no about", `node "d" kind="decision" status="accepted"`, "record-template", diag.Error},
		{"decision with no status", `node "d" kind="decision" { about "core" }`, "record-template", diag.Error},
		{"superseded with no successor", `node "d" kind="decision" status="superseded" { about "core" }`, "record-template", diag.Error},
		{"bad status", `node "d" kind="decision" status="done" { about "core" }`, "bad-value", diag.Error},
		{"proposal with no status", `node "p" kind="proposal"`, "record-template", diag.Error},
		{"question with no option", `node "q" kind="question" status="open" undo="cheap"`, "record-template", diag.Error},
		{"question with no undo", `node "q" kind="question" status="open" { option "a" }`, "record-template", diag.Error},
		{"question with a bad undo", `node "q" kind="question" status="open" undo="never" { option "a" }`, "bad-value", diag.Error},
		{"question with two recommends", `node "q" kind="question" status="open" undo="cheap" { option "a"; option "b"; recommend "a"; recommend "b" }`, "record-template", diag.Error},
		{"supersedes a service", `node "d" kind="decision" status="accepted" { about "core"; supersedes "core" }`, "wrong-kind", diag.Error},
		{"superseded-by an outside node", `node "o" kind="outside"
node "d" kind="decision" status="superseded" { about "core"; superseded-by "o" }`, "wrong-kind", diag.Error},
		{"supersedes a decision", `node "d" kind="decision" status="accepted" { about "core"; supersedes "old" }`, "", ""},
		{"requires a decision", `node "l" kind="library" { pattern "p" version="1"; invariant "x"; requires "dec" { uses "run" } }`, "wrong-kind", diag.Error},
		{"requires a feature", `node "f" kind="feature" audience="product" { invariant "x" }
node "l" kind="library" { pattern "p" version="1"; invariant "x"; requires "f" { uses "run" } }`, "wrong-kind", diag.Error},
		{"requires an outside node", `node "o" kind="outside" { exposes "send" }
node "l" kind="library" { pattern "p" version="1"; invariant "x"; requires "o" { uses "send" } }`, "", ""},
		{"about a feature", `node "f" kind="feature" audience="product" { invariant "x" }
node "d" kind="decision" status="accepted" { about "f" "dec" }`, "", ""},
		{"complete question", `node "q" kind="question" status="answered" undo="one-way" { option "a"; option "b"; recommend "a" }`, "", ""},
		{"a node with no evals", `node "n" kind="service" { pattern "p" version="1" }`, "no-evals", diag.Warning},
		{"requires with no uses", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; requires "core" }`, "no-contract", diag.Warning},
		{"uses what is not exposed", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; requires "core" { uses "walk" } }`, "unexposed", diag.Warning},
		{"a library with no pattern", `node "n" kind="library" { invariant "x" }`, "no-pattern", diag.Warning},
		{"takes a neutral type", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "text" "whole" "number" "truth" "bytes"; gives "text" } }`, "", ""},
		{"takes an exposed term", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "Thing"; exposes "f" { takes "Thing"; gives "Thing"; fails "Thing" } }`, "", ""},
		{"takes a term another node exposes", `node "m" kind="outside" { exposes "Thing" }
node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "Thing" } }`, "", ""},
		{"takes a list of an exposed term", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "Thing"; exposes "f" { takes "list-of Thing"; gives "optional list-of text" } }`, "", ""},
		{"takes an unknown type", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "Thing" } }`, "unknown-type", diag.Error},
		{"gives an unknown type", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { gives "Thing" } }`, "unknown-type", diag.Error},
		{"fails with an unknown type", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { fails "Thing" } }`, "unknown-type", diag.Error},
		{"takes a list of an unknown type", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "list-of Thing" } }`, "unknown-type", diag.Error},
		{"takes a neutral type in capitals", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "Text" } }`, "unknown-type", diag.Error},
		{"takes a wrapper alone", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "optional" } }`, "unknown-type", diag.Error},
		{"takes two types in one word", `node "n" kind="service" { pattern "p" version="1"; invariant "x"; exposes "f" { takes "text whole" } }`, "unknown-type", diag.Error},
		{"a field of a neutral type", `node "d" kind="data-model" { pattern "p" version="1"; invariant "x"; entity "E" { field "a" type="text" } }`, "", ""},
		{"a field of an exposed entity", `node "d" kind="data-model" { pattern "p" version="1"; invariant "x"; exposes "E"; entity "E" { field "a" type="list-of E" } }`, "", ""},
		{"a field of an entity that is not exposed", `node "d" kind="data-model" { pattern "p" version="1"; invariant "x"; entity "E" { field "a" type="E" } }`, "unknown-type", diag.Error},
		{"a field of an unknown type", `node "d" kind="data-model" { pattern "p" version="1"; invariant "x"; entity "E" { field "a" type="Thing" } }`, "unknown-type", diag.Error},
		{"requires a part of another node", `node "p" kind="library" { pattern "p" version="1"; invariant "x"; exposes "e"; node "c" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" } }
node "o" kind="library" { pattern "p" version="1"; invariant "x"; requires "p.c" { uses "f" } }`, "nested-reach", diag.Error},
		{"a feature requires a part of another node", `node "p" kind="library" { pattern "p" version="1"; invariant "x"; node "c" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" } }
node "f" kind="feature" audience="product" { invariant "x"; requires "p.c" { uses "f" } }`, "nested-reach", diag.Error},
		{"requires the parent of a part", `node "p" kind="library" { pattern "p" version="1"; invariant "x"; exposes "e"; node "c" kind="library" { pattern "p" version="1"; invariant "x"; requires "p" { uses "e" } } }
node "o" kind="library" { pattern "p" version="1"; invariant "x"; requires "p" { uses "e" } }`, "", ""},
		{"a parent requires its part", `node "p" kind="library" { pattern "p" version="1"; invariant "x"; requires "p.c" { uses "f" }; node "c" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" } }`, "", ""},
		{"a part requires its sibling", `node "p" kind="library" { pattern "p" version="1"; invariant "x"
    node "a" kind="library" { pattern "p" version="1"; invariant "x"; requires "p.b" { uses "f" } }
    node "b" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" } }`, "", ""},
		{"a descendant requires a part of its ancestor", `node "p" kind="library" { pattern "p" version="1"; invariant "x"
    node "a" kind="library" { pattern "p" version="1"; invariant "x"; node "d" kind="library" { pattern "p" version="1"; invariant "x"; requires "p.b" { uses "f" } } }
    node "b" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" } }`, "", ""},
		{"a node of a system requires its own part", `node "s" kind="system" { invariant "x"; node "c" kind="library" { pattern "p" version="1"; invariant "x"; exposes "f" }; node "u" kind="library" { pattern "p" version="1"; invariant "x"; requires "s.c" { uses "f" } } }`, "", ""},
		{"an outside node needs neither", `node "o" kind="outside"`, "", ""},
		{"a record under a record", `node "d" kind="decision" status="accepted" { about "core"; node "x" kind="library" }`, "unknown-child", diag.Error},
		{"a name with a dot", `node "a.b" kind="outside"`, "bad-value", diag.Error},
		{"a flagged service", `node "n" kind="service" class="migrate" flagged=#true state="kept" { pattern "p" version="1"; invariant "x" }`, "", ""},
		{"a bad class", `node "n" kind="service" class="forever" { pattern "p" version="1"; invariant "x" }`, "bad-value", diag.Error},
		{"a bad id", `node "n" kind="outside" id="OUT-1234"`, "bad-id", diag.Error},
		{"an upper case id", `node "n" kind="outside" id="OUT-01A27F55-3574-7402-997D-E2304A7A1B68"`, "bad-id", diag.Error},
		{"a version 4 id", `node "n" kind="outside" id="OUT-01a27f55-3574-4402-997d-e2304a7a1b68"`, "bad-id", diag.Error},
		{"a prefix that is no kind's", `node "n" kind="outside" id="XYZ-01a27f55-3574-7402-997d-e2304a7a1b68"`, "bad-id", diag.Error},
		{"a commented-out node is ignored", `/-node "n" kind="widget"`, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, problems := build(t, with(c.extra))
			if c.code == "" {
				if len(problems) != 0 {
					t.Errorf("want none, got %v", problems)
				}
				return
			}
			var found bool
			for _, p := range problems {
				if p.Code == c.code && p.Severity == c.sev {
					found = true
				}
			}
			if !found {
				t.Errorf("want %s %s, got %v", c.sev, c.code, problems)
			}
			if c.sev == diag.Warning && len(codes(problems, diag.Error)) > 0 {
				t.Errorf("a warning must not come with errors: %v", problems)
			}
		})
	}
}

// The same system written in atlas.kdl and in its own file is one duplicate
// name, on the second.
func TestCheck2SystemInBothFiles(t *testing.T) {
	_, problems := build(t, map[string]string{
		"atlas.kdl": clean,
		"core.kdl":  `node "core" kind="system" { invariant "x" }`,
	})
	if got := codes(problems, diag.Error); len(got) != 1 || got[0] != "duplicate-name" {
		t.Fatalf("want one duplicate-name, got %v", problems)
	}
	for _, p := range problems {
		if p.Code == "duplicate-name" && filepath.Base(p.Loc.File) != "core.kdl" {
			t.Errorf("reported on %s, not on the second", p.Loc.File)
		}
	}
}

// A file named for no system has its own code.
func TestCheck2UnknownSystemFile(t *testing.T) {
	_, problems := build(t, map[string]string{
		"atlas.kdl": clean,
		"stray.kdl": `node "x" kind="outside"`,
	})
	if !has(problems, "unknown-system-file") || has(problems, "unknown-reference") {
		t.Errorf("%v", problems)
	}
}

// A warning never fails the graph: lint exits 0 on a graph with only warnings.
func TestCheck2WarningsDoNotFail(t *testing.T) {
	_, problems := build(t, with(`node "n" kind="library" { }`))
	if len(codes(problems, diag.Warning)) == 0 || len(codes(problems, diag.Error)) != 0 {
		t.Fatalf("%v", problems)
	}
}

// The location of a problem is the line and column of the element.
func TestCheck2Positions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "graph")
	testutil.Write(t, dir, map[string]string{"atlas.kdl": "node \"a\" kind=\"outside\" id=\"OUT-0\"\n\n  node \"f\" kind=\"feature\"\n"})
	_, problems, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range problems {
		got = append(got, p.String())
	}
	f := filepath.Join(dir, "atlas.kdl")
	want := []string{
		f + ":1:25: error: \"OUT-0\" is not a prefix and a lowercase version 7 UUID [bad-id]",
		f + ":3:3: error: the node has no id; forma fmt gives it one [no-id]",
		f + ":3:3: error: a feature needs audience=\"product\" or audience=\"internal\" [no-audience]",
		f + ":3:3: warning: \"f\" has no accept, invariant, budget or promise [no-evals]",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("want\n%s\ngot\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
}
