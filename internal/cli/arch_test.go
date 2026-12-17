package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const graphExample = "../../examples/graph/lending-desk"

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
	code, out, _ = run("lint", "../arch/testdata/violations")
	if code != ExitProblems {
		t.Errorf("violations: exit %d", code)
	}
	line := regexp.MustCompile(`(?m)^\S+\.kdl:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		if !line.MatchString(l) && !regexp.MustCompile(`^\d+ errors, \d+ warnings$`).MatchString(l) {
			t.Errorf("line is not file:line:column: severity: message [code]: %q", l)
		}
	}
	for _, want := range []string{"[unknown-kind]", "[no-audience]", "[unknown-reference]", "[uncited-supersede]", "warning:"} {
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
	testutil.Write(t, dir, map[string]string{"graph/atlas.kdl": `node "a" kind="outside" id="OUT-01a27f55-3574-7402-997d-e2304a7a1b68"
node "b" kind="library" id="LIB-01a27f55-3574-7403-9820-8a333249cc26"
`})
	code, out, _ := run("lint", dir)
	if code != ExitOK || !strings.Contains(out, "[no-evals]") || !strings.Contains(out, "0 errors, 2 warnings") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// Acceptance check 7: forma id prints the node an ending names.
func TestIDCommand(t *testing.T) {
	file := filepath.Join(graphExample, "graph", "atlas.kdl")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`node "use-sqlite" kind="decision" status="accepted" id="(ADR-[0-9a-f-]+)"`).FindStringSubmatch(string(src))
	if m == nil {
		t.Fatal("the example has no use-sqlite decision")
	}
	id := m[1]
	for _, ending := range []string{id, shortID(id), shortID(id)[4:], strings.ToUpper(shortID(id)), id[4:]} {
		code, out, errw := run("id", graphExample, ending)
		want := id + "\tdecision\tuse-sqlite\t" + filepath.Join(graphExample, "graph", "atlas.kdl") + ":"
		if code != ExitOK || !strings.HasPrefix(out, want) {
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
	testutil.Write(t, dir, map[string]string{"graph/atlas.kdl": `node "a" kind="library" id="LIB-01a27f55-3574-7402-997d-e2304a7a1b68"
node "b" kind="decision" id="ADR-01a27f55-3574-7403-9820-8a333249cc26" status="accepted"
node "c" kind="decision" id="ADR-01a27f55-3574-7404-9820-ffffffff1b68" status="accepted"
`})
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

// forma fmt on a graph gives each node that has no id one, and writes
// nothing else; on --check it only says which files would change.
func TestFmtGraph(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	file := filepath.Join(dir, "graph", "lending.kdl")
	orig, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	idRe := regexp.MustCompile(` id="[^"]*"`)
	stripped := idRe.ReplaceAllString(string(orig), "")
	if err := os.WriteFile(file, []byte(stripped), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("lint", dir); code != ExitProblems {
		t.Fatalf("a graph with no ids lints: exit %d", code)
	}
	if code, out, _ := run("fmt", "--check", dir); code != ExitProblems || !strings.Contains(out, "lending.kdl") || strings.Contains(out, "atlas.kdl") {
		t.Errorf("--check: exit %d %q", code, out)
	}
	if after, _ := os.ReadFile(file); string(after) != stripped {
		t.Error("--check wrote a file")
	}
	code, out, errw := run("fmt", dir)
	if code != ExitOK || strings.Count(out, "assigned id") != 4 {
		t.Fatalf("fmt: exit %d %q %q", code, out, errw)
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("after fmt: exit %d\n%s", code, out)
	}
	after, _ := os.ReadFile(file)
	if idRe.ReplaceAllString(string(after), "") != stripped {
		t.Errorf("fmt changed more than the ids:\n%s", after)
	}
	// the files that had their ids are as they were
	atlasNow, _ := os.ReadFile(filepath.Join(dir, "graph", "atlas.kdl"))
	atlasThen, _ := os.ReadFile(filepath.Join(graphExample, "graph", "atlas.kdl"))
	if string(atlasNow) != string(atlasThen) {
		t.Error("fmt rewrote a file that had all its ids")
	}
	if code, out, _ := run("fmt", "--check", dir); code != ExitOK || out != "" {
		t.Errorf("--check after fmt: exit %d %q", code, out)
	}
	// a second run mints nothing
	if code, out, _ := run("fmt", dir); code != ExitOK || out != "" {
		t.Errorf("second fmt: exit %d %q", code, out)
	}
}

// A line of a graph file that is no node does not make the file something
// else: fmt still mints the ids and leaves the line alone.
func TestFmtGraphFileWithTypo(t *testing.T) {
	dir := t.TempDir()
	src := "node \"a\" kind=\"outside\"\n  nod \"b\"\n"
	testutil.Write(t, dir, map[string]string{"graph/atlas.kdl": src})
	file := filepath.Join(dir, "graph", "atlas.kdl")
	code, out, errw := run("fmt", dir)
	if code != ExitOK || strings.Count(out, "assigned id") != 1 {
		t.Fatalf("fmt: exit %d %q %q", code, out, errw)
	}
	got, _ := os.ReadFile(file)
	if !strings.Contains(string(got), "  nod \"b\"\n") || !regexp.MustCompile(`node "a" kind="outside" id="OUT-`).Match(got) {
		t.Errorf("fmt changed more than the id:\n%s", got)
	}
	// a typo in a second file of the folder, with no node line at all
	other := filepath.Join(dir, "graph", "core.kdl")
	if err := os.WriteFile(other, []byte("nod \"c\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("fmt", "--check", dir); code != ExitOK || out != "" {
		t.Errorf("--check: exit %d %q", code, out)
	}
	if after, _ := os.ReadFile(other); string(after) != "nod \"c\"\n" {
		t.Errorf("fmt rewrote %q", after)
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

// A path to a file is a pattern file: lint exits 0 on a complete one and 1
// with the missing example named on one whose example file is not there.
func TestLintPatternFile(t *testing.T) {
	example := "../../examples/patterns/bounded-lookup/pattern.kdl"
	if code, out, errw := run("lint", example); code != ExitOK || out != "0 errors, 0 warnings\n" || errw != "" {
		t.Errorf("the example pattern: exit %d\n%s%s", code, out, errw)
	}
	dir := testutil.Copy(t, filepath.Dir(example))
	if err := os.Remove(filepath.Join(dir, "bad", "lookup.go")); err != nil {
		t.Fatal(err)
	}
	code, out, _ := run("lint", filepath.Join(dir, "pattern.kdl"))
	if code != ExitProblems || !strings.Contains(out, "pattern.kdl:") || !strings.Contains(out, "[missing-example]") || !strings.Contains(out, "1 errors, 0 warnings") {
		t.Errorf("a missing example file: exit %d\n%s", code, out)
	}
	if code, _, _ := run("lint", filepath.Join(dir, "none.kdl")); code != ExitUsage {
		t.Errorf("a file that is not there: exit %d", code)
	}
}
