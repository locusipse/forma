package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

const graphExample = "../../examples/graph/lending-desk"

// violations writes a graph with a problem of several kinds and a warning.
func violations(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	g := testutil.WriteGraph(t, filepath.Join(dir, "graph"),
		testutil.System("core"),
		testutil.Node{Name: "no-audience", Kind: "feature", Parent: "core", Props: map[string]any{"invariants": []any{"x"}}},
		testutil.Node{Name: "lost", Kind: "library", Parent: "core", Props: map[string]any{
			"requires": []any{map[string]any{"node": "LIB-01a27f60-0000-7000-8000-0000000000ee"}}}},
		testutil.Node{Name: "bare", Kind: "library", Parent: "core"},
		testutil.Node{Name: "new", Kind: "decision", Parent: "core", Props: map[string]any{"status": "accepted", "about": []any{"@core"}, "cites": []any{map[string]any{"ref": "@old"}}}},
		testutil.Node{Name: "old", Kind: "decision", Parent: "core", Props: map[string]any{"status": "superseded", "about": []any{"@core"}, "supersededBy": "@new"}},
	)
	_ = g
	testutil.Write(t, dir, map[string]string{"graph/ZZZ-01a27f60-0000-7000-8000-0000000000aa/node.json": `{"forma":"node","version":1,"id":"ZZZ-01a27f60-0000-7000-8000-0000000000aa","kind":"gadget","name":"odd","files":[]}`})
	return dir
}

// Acceptance check 2, at the command line: lint exits 1 on a graph with
// errors, 0 on one with none, and prints each problem with its place.
func TestLintExitCodes(t *testing.T) {
	code, out, _ := run("lint", graphExample)
	if code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Errorf("example: exit %d\n%s", code, out)
	}
	code, out, _ = run("lint", filepath.Join(graphExample, "graph"))
	if code != ExitOK {
		t.Errorf("the graph folder itself: exit %d\n%s", code, out)
	}
	code, out, _ = run("lint", violations(t))
	if code != ExitProblems {
		t.Errorf("violations: exit %d", code)
	}
	line := regexp.MustCompile(`(?m)^\S+\.json:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !line.MatchString(l) && !regexp.MustCompile(`^\d+ errors, \d+ warnings$`).MatchString(l) {
			t.Errorf("line is not file:line:column: severity: message [code]: %q", l)
		}
	}
	for _, want := range []string{"[schema]", "[unknown-reference]", "[uncited-supersede]", "warning:", "[no-pattern]"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
	if code, _, errw := run("lint", t.TempDir()); code != ExitUsage || !strings.Contains(errw, "no graph") {
		t.Errorf("a folder with no graph: exit %d %q", code, errw)
	}
	if code, _, _ := run("lint", "no/such/folder"); code != ExitUsage {
		t.Errorf("a missing folder: exit %d", code)
	}
	if code, _, _ := run("lint", "a", "b"); code != ExitUsage {
		t.Errorf("two folders: exit %d", code)
	}
}

func TestLintWarningsOnly(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteGraph(t, filepath.Join(dir, "graph"),
		testutil.System("core"),
		testutil.Node{Name: "a", Kind: "outside", Parent: "core"},
		testutil.Node{Name: "b", Kind: "library", Parent: "core"})
	code, out, _ := run("lint", dir)
	if code != ExitOK || !strings.Contains(out, "[no-evals]") || !strings.Contains(out, "0 errors,") || strings.Contains(out, "0 warnings") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Acceptance check 7: forma id prints the node an ending names.
func TestIDCommand(t *testing.T) {
	g, _, err := arch.Load(filepath.Join(graphExample, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	var node *arch.Node
	for _, n := range g.Nodes {
		if n.Path == "use-sqlite" {
			node = n
		}
	}
	if node == nil {
		t.Fatal("the example has no use-sqlite decision")
	}
	id := node.ID
	for _, ending := range []string{id, shortID(id), shortID(id)[4:], strings.ToUpper(shortID(id)), id[4:]} {
		code, out, errw := run("id", graphExample, ending)
		want := id + "\tdecision\tuse-sqlite\t" + filepath.Join(graphExample, "graph", id, "node.json")
		if code != ExitOK || strings.TrimSpace(out) != want {
			t.Errorf("%q: exit %d %q %q", ending, code, out, errw)
		}
	}
	// the folder defaults to the current one
	t.Chdir(graphExample)
	if code, out, _ := run("id", shortID(id)); code != ExitOK || !strings.HasPrefix(out, id) {
		t.Errorf("from the project folder: exit %d %q", code, out)
	}
	// none
	if code, out, errw := run("id", "zzzz"); code != ExitProblems || out != "" || !strings.Contains(errw, "no node") {
		t.Errorf("none: exit %d %q %q", code, out, errw)
	}
	// ambiguous: two ids end alike, and the prefix tells them apart
	dir := t.TempDir()
	testutil.WriteGraph(t, filepath.Join(dir, "graph"),
		testutil.Node{Name: "a", Kind: "library", ID: "LIB-01a27f55-3574-7402-997d-e2304a7a1b68"},
		testutil.Node{Name: "b", Kind: "decision", ID: "ADR-01a27f55-3574-7403-9820-8a333249cc26", Props: map[string]any{"status": "accepted", "about": []any{"@a"}}},
		testutil.Node{Name: "c", Kind: "decision", ID: "ADR-01a27f55-3574-7404-9820-ffffffff1b68", Props: map[string]any{"status": "accepted", "about": []any{"@a"}}})
	code, out, errw := run("id", dir, "1b68")
	if code != ExitProblems || out != "" || !strings.Contains(errw, "ends 2 ids") || !strings.Contains(errw, "ADR-01a27f55-3574-7404") || !strings.Contains(errw, "LIB-01a27f55-3574-7402") {
		t.Errorf("ambiguous: exit %d %q %q", code, out, errw)
	}
	if code, out, _ := run("id", dir, "ADR-1b68"); code != ExitOK || !strings.HasPrefix(out, "ADR-01a27f55-3574-7404") {
		t.Errorf("the prefix settles it: exit %d %q", code, out)
	}
	if code, _, _ := run("id"); code != ExitUsage {
		t.Errorf("no ending: exit %d", code)
	}
}

func TestUsageListsGraphCommands(t *testing.T) {
	_, out, _ := run("help")
	for _, c := range []string{"  lint ", "  id "} {
		if !strings.Contains(out, c) {
			t.Errorf("help does not list %q", c)
		}
	}
}

func shortID(id string) string {
	i := strings.LastIndexByte(id, '-')
	return id[:strings.IndexByte(id, '-')+1] + id[i+1:][len(id[i+1:])-8:]
}

// A path to a pattern folder, or to its pattern.json, is a pattern: lint
// exits 0 on a complete one and 1 with the missing example named on one whose
// example file is not there.
func TestLintPatternFolder(t *testing.T) {
	example := "../../examples/patterns/bounded-lookup"
	for _, path := range []string{example, filepath.Join(example, "pattern.json")} {
		if code, out, errw := run("lint", path); code != ExitOK || out != "0 errors, 0 warnings\n" || errw != "" {
			t.Errorf("the example pattern %s: exit %d\n%s%s", path, code, out, errw)
		}
	}
	dir := filepath.Join(t.TempDir(), "bounded-lookup")
	if err := os.Rename(testutil.Copy(t, example), dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "bad", "lookup.go")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("lint", dir)
	if code != ExitProblems || !strings.Contains(out, "pattern.json:") || !strings.Contains(out, "[missing-file]") || !strings.Contains(out, "1 errors, 0 warnings") {
		t.Errorf("a missing example file: exit %d\n%s", code, out)
	}
	if code, _, _ := run("lint", filepath.Join(dir, "none")); code != ExitUsage {
		t.Errorf("a folder that is not there: exit %d", code)
	}
}

// A graph folder that still holds the KDL files that forma read before node
// folders gets a one-line hint to the converter, whether it holds node
// folders too, none, or is not a graph folder at all.
func TestLintHintsAtTheConverterForKDLFiles(t *testing.T) {
	const hint = "tools/convert"
	kdl := []byte("node \"a\" kind=\"system\"\n")

	// beside node folders: a warning, and the graph is read as it is
	dir := testutil.Copy(t, graphExample)
	if err := os.WriteFile(filepath.Join(dir, "graph", "atlas.kdl"), kdl, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("lint", dir)
	if code != ExitOK || !strings.Contains(out, "[kdl-files]") || !strings.Contains(out, "1 .kdl file,") || !strings.Contains(out, hint) {
		t.Errorf("node folders and a KDL file: exit %d\n%s", code, out)
	}

	// with no node folder at all
	only := t.TempDir()
	if err := os.MkdirAll(filepath.Join(only, "graph"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"atlas.kdl", "engine.kdl"} {
		if err := os.WriteFile(filepath.Join(only, "graph", f), kdl, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, _ = run("lint", only)
	if code != ExitProblems || !strings.Contains(out, "[no-product]") || !strings.Contains(out, "2 .kdl files") || !strings.Contains(out, hint) {
		t.Errorf("only KDL files: exit %d\n%s", code, out)
	}

	// a folder that is not a graph folder: the error that names no graph
	bare := t.TempDir()
	if err := os.WriteFile(filepath.Join(bare, "atlas.kdl"), kdl, 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, errw := run("lint", bare)
	if code != ExitUsage || !strings.Contains(errw, "no graph in") || !strings.Contains(errw, hint) {
		t.Errorf("a folder of KDL files: exit %d %q", code, errw)
	}
	if lines := strings.Count(strings.TrimSpace(errw), "\n") + 1; lines != 1 {
		t.Errorf("the hint is %d lines, want one: %q", lines, errw)
	}

	// no hint where there is no KDL file
	if _, out, _ := run("lint", graphExample); strings.Contains(out, hint) {
		t.Errorf("the example graph gets a hint:\n%s", out)
	}
}
