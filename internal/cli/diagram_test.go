package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/archview"
	"github.com/locusipse/forma/internal/testutil"
)

var (
	mermaidID    = regexp.MustCompile(`^[A-Za-z0-9_]+$`)
	mermaidBox   = regexp.MustCompile(`^(\w+)(?:\["([^"]*)"\]|\(\["([^"]*)"\]\))$`)
	mermaidSub   = regexp.MustCompile(`^subgraph (\w+)\["([^"]*)"\]$`)
	mermaidEdge  = regexp.MustCompile(`^(\w+) -->(?:\|"([^"]*)"\|)? (\w+)$`)
	mermaidClass = regexp.MustCompile(`^class (\w+(?:,\w+)*) stub$`)
	rawInLabel   = regexp.MustCompile(`["\[\]|(){}]`)
)

// checkMermaid reads a diagram the way a Mermaid flowchart is read, as far
// as this program writes one: the first line, the subgraphs closed, every
// identifier made of letters, digits and underscores and declared once,
// every end of an edge declared, and no label holding a character Mermaid
// would take for syntax.
func checkMermaid(t *testing.T, text string) {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	if lines[0] != "flowchart LR" {
		t.Errorf("first line %q, want flowchart LR", lines[0])
	}
	declared := map[string]bool{}
	var edges [][2]string
	var stubs []string
	depth := 0
	declare := func(id, line string) {
		if !mermaidID.MatchString(id) {
			t.Errorf("identifier %q in %q is not letters, digits and underscores", id, line)
		}
		if declared[id] {
			t.Errorf("identifier %q declared twice (%q)", id, line)
		}
		declared[id] = true
	}
	unsafe := func(label, line string) {
		if rawInLabel.MatchString(label) {
			t.Errorf("label %q holds a character Mermaid reads as syntax (%q)", label, line)
		}
	}
	for _, raw := range lines[1:] {
		if raw != "" && !strings.HasPrefix(raw, "    ") {
			t.Errorf("line %q is not indented", raw)
		}
		line := strings.TrimSpace(raw)
		switch {
		case mermaidSub.MatchString(line):
			m := mermaidSub.FindStringSubmatch(line)
			declare(m[1], line)
			unsafe(m[2], line)
			depth++
		case line == "end":
			if depth--; depth < 0 {
				t.Errorf("end with no subgraph")
			}
		case mermaidBox.MatchString(line):
			m := mermaidBox.FindStringSubmatch(line)
			declare(m[1], line)
			unsafe(m[2]+m[3], line)
		case mermaidEdge.MatchString(line):
			m := mermaidEdge.FindStringSubmatch(line)
			unsafe(m[2], line)
			edges = append(edges, [2]string{m[1], m[3]})
		case line == "classDef stub stroke-dasharray: 4 3":
		case mermaidClass.MatchString(line):
			stubs = strings.Split(mermaidClass.FindStringSubmatch(line)[1], ",")
		default:
			t.Errorf("line %q is none of the lines this program writes", line)
		}
	}
	if depth != 0 {
		t.Errorf("%d subgraphs are not closed", depth)
	}
	for _, e := range edges {
		for _, end := range e {
			if !declared[end] {
				t.Errorf("edge end %q is not declared", end)
			}
		}
	}
	for _, s := range stubs {
		if !declared[s] {
			t.Errorf("class names %q, which is not declared", s)
		}
	}
	if strings.Contains(text, "\\\"") {
		t.Errorf("a label holds a backslash quote, which Mermaid does not read:\n%s", text)
	}
}

func diagramOf(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errw := run(append([]string{"diagram"}, args...)...)
	if code != ExitOK || errw != "" {
		t.Fatalf("diagram %v: exit %d\n%s%s", args, code, out, errw)
	}
	return out
}

// Acceptance check 9: a diagram of one opened component is Mermaid that
// GitHub renders. The structural half is decided here; that GitHub draws
// it is checked by eye on docs/guides/graph-diagram-example.md.
func TestCheck9Diagram(t *testing.T) {
	for _, c := range []struct{ golden, ref string }{
		{"diagram-component.mmd", "catalog.search"},
		{"diagram-system.mmd", "lending"},
		{"diagram-atlas.mmd", ""},
	} {
		t.Run(c.golden, func(t *testing.T) {
			args := []string{graphExample}
			if c.ref != "" {
				args = append(args, c.ref)
			}
			out := diagramOf(t, args...)
			golden(t, c.golden, out)
			checkMermaid(t, out)
		})
	}

	// the opened component holds its nested node; what requires it and what
	// it requires are on the rim, named by what crosses the edge
	out := diagramOf(t, graphExample, "catalog.search")
	for _, want := range []string{
		`subgraph n_catalog_search["catalog.search<br/>library"]`,
		`n_catalog_search_ranking["ranking<br/>library"]`,
		`n_lending_loans(["lending.loans<br/>service"])`,
		`n_lending_loans -->|"find-book"| n_catalog_search`,
		`n_catalog_search -->|"Book"| n_catalog_model`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the diagram of catalog.search lacks %q:\n%s", want, out)
		}
	}
	// never the whole graph: a feature is not drawn, nor a record, nor what
	// is two edges away
	all := out + diagramOf(t, graphExample, "lending")
	for _, bad := range []string{"borrow-a-book", "loan-audit-trail", "use-sqlite", "reminder-timing", "add-reservations"} {
		if strings.Contains(all, bad) {
			t.Errorf("a diagram holds %q", bad)
		}
	}
	if strings.Contains(out, "mailer") {
		t.Errorf("the diagram of catalog.search holds mailer, which is no neighbour of it:\n%s", out)
	}

	// by ID ending, as the other commands take a node
	if byID := diagramOf(t, graphExample, "LIB-01a27f54-e1bd-7800-a951-b0111119df74"); byID != out {
		t.Errorf("a node named by its ID drew another diagram:\n%s", byID)
	}
	byEnding := diagramOf(t, graphExample, "b0111119df74")
	if byEnding != out {
		t.Errorf("a node named by the end of its ID drew another diagram:\n%s", byEnding)
	}
	if atlas := diagramOf(t, graphExample, "atlas"); atlas != diagramOf(t, graphExample) {
		t.Error("the atlas by name is not the atlas by default")
	}
}

// Every architecture node of the example, and of a graph whose names are
// hostile to Mermaid, draws a diagram that reads as one.
func TestCheck9DiagramOfEveryNode(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	appendTo(t, filepath.Join(dir, "graph", "lending.kdl"), fmt.Sprintf(`
node "odd \"one\" [x] (y) | z <b> & #1 %%%% w" kind="library" id=%q {
    pattern "pure-library" version="1"
    intent "Quotes, brackets and pipes in a name."
    invariant "Holds."
    exposes "pick|one" "say \"hi\"" "[a]"
}

node "x-y" kind="library" id=%q {
    pattern "pure-library" version="1"
    intent "Collides with x_y once punctuation is dropped."
    invariant "Holds."
    requires "lending.odd \"one\" [x] (y) | z <b> & #1 %%%% w" {
        uses "pick|one"
        uses "say \"hi\""
        uses "[a]"
        uses "hidden"
    }
    exposes "x"
}

node "x_y" kind="library" id=%q {
    pattern "pure-library" version="1"
    intent "Collides with x-y once punctuation is dropped."
    invariant "Holds."
    requires "lending.x-y" {
        uses "x"
    }
    exposes "x"
}
`, fixedID(t, "library", 7), fixedID(t, "library", 8), fixedID(t, "library", 9)))
	g, problems, err := arch.Load(filepath.Join(dir, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	_ = problems
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Fatalf("lint: exit %d\n%s", code, out)
	}
	drawn := 0
	for _, n := range g.Nodes {
		if f, _ := arch.FamilyOf(n.Kind); f != arch.FamilyArchitecture {
			continue
		}
		text, err := archview.Diagram(g, n.Path)
		if err != nil {
			t.Fatalf("%s: %v", n.Path, err)
		}
		checkMermaid(t, text)
		if again, _ := archview.Diagram(g, n.Path); again != text {
			t.Errorf("%s: two diagrams of one node differ", n.Path)
		}
		drawn++
	}
	if drawn < 10 {
		t.Errorf("only %d nodes drawn", drawn)
	}
	out := diagramOf(t, dir, "lending")
	for _, want := range []string{
		`#quot;one#quot; #91;x#93; #40;y#41; #124; z #lt;b#gt; #amp; #35;1 #37;#37; w`,
		`"pick#124;one, say #quot;hi#quot;, #91;a#93;"`,
		`n_lending_x_y`, `n_lending_x_y_2`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the diagram lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "hidden") {
		t.Errorf("an edge is labelled with a name the required node does not expose:\n%s", out)
	}
}

func TestDiagramOfTheGraphCommand(t *testing.T) {
	// --out writes what would be printed, and prints only that it did
	dir := testutil.Copy(t, graphExample)
	want := diagramOf(t, dir, "lending")
	file := filepath.Join(t.TempDir(), "out", "lending.mmd")
	code, out, errw := run("diagram", dir, "lending", "--out", file)
	if code != ExitOK || errw != "" || !strings.Contains(out, file) {
		t.Fatalf("--out: exit %d\n%s%s", code, out, errw)
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != want {
		t.Errorf("--out wrote %q, %v", got, err)
	}
	// a node with nothing nested in it is one box, and its neighbours
	checkMermaid(t, diagramOf(t, dir, "lending.loans"))
	if !strings.Contains(diagramOf(t, dir, "lending.loans"), `    n_lending_loans["lending.loans<br/>service"]`) {
		t.Error("a node with nothing nested in it is not drawn as one box")
	}
	// the node first or the folder first, and the current folder
	t.Chdir(dir)
	if got := diagramOf(t, "lending"); got != want {
		t.Errorf("diagram lending, in the project folder:\n%s", got)
	}
	if got := diagramOf(t); got != diagramOf(t, ".", "atlas") {
		t.Error("diagram with no argument is not the atlas")
	}
}

// A single argument is a folder only if it holds a graph; otherwise it is a
// node, even where a file or a folder of that name is in the way.
func TestDiagramFirstArgumentIsAFolderOnlyIfItHoldsAGraph(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	want := diagramOf(t, dir, "lending")
	t.Chdir(dir)
	// a folder and a file named like nodes, with no graph in them
	if err := os.Mkdir("lending", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("lending.loans", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := diagramOf(t, "lending"); got != want {
		t.Errorf("diagram lending, with a folder of that name:\n%s", got)
	}
	if got := diagramOf(t, "lending.loans"); !strings.Contains(got, `n_lending_loans["lending.loans<br/>service"]`) {
		t.Errorf("diagram lending.loans, with a file of that name:\n%s", got)
	}
	// an existing folder that is no node is not taken for a project
	code, out, errw := run("diagram", "lending")
	if code != ExitOK || out != want || errw != "" {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
	if err := os.Mkdir("elsewhere", 0o755); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("diagram", "elsewhere"); code != ExitUsage || out != "" {
		t.Errorf("a folder with no graph, named as no node: exit %d %q", code, out)
	}
	// a folder that holds a graph is the project, and the node follows it
	if got := diagramOf(t, ".", "lending"); got != want {
		t.Errorf("diagram . lending:\n%s", got)
	}
}

func TestDiagramOfTheGraphRefusals(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	for name, args := range map[string][]string{
		"a feature":       {dir, "borrow-a-book"},
		"a record":        {dir, "use-sqlite"},
		"no such node":    {dir, "nowhere"},
		"graphviz":        {dir, "lending", "--format", "dot"},
		"an intent flag":  {dir, "lending", "--of", "features"},
		"three arguments": {dir, "lending", "extra"},
	} {
		code, out, _ := run(append([]string{"diagram"}, args...)...)
		if code != ExitUsage || out != "" {
			t.Errorf("%s: exit %d %q", name, code, out)
		}
	}

	bad := testutil.Copy(t, "../arch/testdata/violations")
	file := filepath.Join(t.TempDir(), "d.mmd")
	code, out, errw := run("diagram", bad, "--out", file)
	if code != ExitProblems || out != "" || !strings.Contains(errw, "no diagram is drawn") {
		t.Errorf("violations: exit %d\n%s%s", code, out, errw)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the refused diagram wrote its file")
	}
}

// The intent map's diagram is still the one named by a folder of an intent
// map, whether or not the folder holds an atlas.kdl.
func TestDiagramKeepsTheIntentMap(t *testing.T) {
	dir := copyExample(t)
	code, out, errw := run("diagram", dir)
	if code != ExitOK || !strings.HasPrefix(out, "flowchart TB") {
		t.Errorf("intent map: exit %d\n%s%s", code, out, errw)
	}
	if code, out, _ := run("diagram", dir, "--out", filepath.Join(dir, "x.mmd")); code != ExitUsage || out != "" {
		t.Errorf("--out on an intent map: exit %d %q", code, out)
	}
	// atlas.kdl at the root of an intent map's folder is not a graph's
	code, _, errw = run("diagram", "../../examples/intent-maps/desktop")
	if code != ExitUsage || !strings.Contains(errw, "works on one system") {
		t.Errorf("intent atlas: exit %d\n%s", code, errw)
	}
}

// docs/guides/graph-diagram-example.md holds the diagram of the lending
// system as this program draws it now, so that a person can open it on
// GitHub and see that it renders.
func TestDiagramExampleInTheGuide(t *testing.T) {
	doc, err := os.ReadFile("../../docs/guides/graph-diagram-example.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("(?s)```mermaid\n(.*?)```").FindStringSubmatch(string(doc))
	if m == nil {
		t.Fatal("no mermaid block")
	}
	if want := diagramOf(t, graphExample, "lending"); m[1] != want {
		t.Errorf("the example in the guide is not what forma diagram writes now:\n%s", want)
	}
}
