package cli

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

// writeText writes a file outside any project and returns its path.
func writeText(t *testing.T, name, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// inbox is the drops forma query inbox lists.
func inbox(t *testing.T, dir string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, d := range queryJSON(t, dir, "inbox")["inbox"].([]any) {
		out = append(out, d.(map[string]any))
	}
	return out
}

func dropped(t *testing.T, args ...string) {
	t.Helper()
	if code, _, errw := run(append([]string{"drop"}, args...)...); code != ExitOK {
		t.Fatalf("drop %v: exit %d %s", args, code, errw)
	}
}

// A drop is stored byte for byte, the graph still lints, the drop lists as new
// and nothing else in the graph changes.
func TestDropKeepsTheTextByteForByte(t *testing.T) {
	const text = "  First thought.\r\n\n\tSecond: caf\u00e9 \u2014 \U0001F4A1\n\n\n"
	dir := gameEngineCopy(t)
	before := graphBytes(t, dir)
	_, lintBefore, _ := run("lint", dir)
	code, out, errw := run("drop", dir, writeText(t, "night walk v1.2.txt", text))
	if code != ExitOK || !strings.HasPrefix(out, "night walk v1-2: new (") {
		t.Fatalf("exit %d %q %s", code, out, errw)
	}
	n := nodeByPath(t, dir, "night walk v1-2")
	if n.Kind != "drop" || !strings.HasPrefix(n.ID, "DROP-") || n.Manifest.Status != "new" || n.Parent.Kind != arch.ProductKind {
		t.Errorf("the drop: %+v", n.Manifest)
	}
	after := graphBytes(t, dir)
	if got := after[n.ID+"/text.md"]; got != text {
		t.Errorf("the text is %q, not %q", got, text)
	}
	for file, b := range before {
		if after[file] != b {
			t.Errorf("%s changed", file)
		}
	}
	if len(after) != len(before)+2 {
		t.Errorf("%d files were added, not 2", len(after)-len(before))
	}
	if code, lintAfter, _ := run("lint", dir); code != ExitOK || lintAfter != lintBefore {
		t.Errorf("lint: exit %d\n%s\nwas\n%s", code, lintAfter, lintBefore)
	}
	got := inbox(t, dir)
	if len(got) != 1 || got[0]["status"] != "new" || got[0]["lines"].(float64) != 3 || got[0]["name"] != "night walk v1-2" {
		t.Errorf("the inbox: %v", got)
	}
}

func TestDropFromStdinAndNames(t *testing.T) {
	dir := gameEngineCopy(t)
	old := stdin
	t.Cleanup(func() { stdin = old })
	stdin = strings.NewReader("said aloud\n")
	dropped(t, dir, "-")
	stdin = strings.NewReader("said again\n")
	dropped(t, "--name", "talk", dir, "-")
	file := writeText(t, "engine.md", "x\n") // a system has this name
	dropped(t, dir, file)
	dropped(t, dir, file)
	var names []string
	for _, d := range inbox(t, dir) {
		names = append(names, d["name"].(string))
	}
	if len(names) != 4 || !strings.HasPrefix(names[0], "drop-") || !reflect.DeepEqual(names[1:], []string{"talk", "engine-2", "engine-3"}) {
		t.Errorf("the names are %q", names)
	}
}

func TestDropRefusals(t *testing.T) {
	dir := gameEngineCopy(t)
	ok := writeText(t, "ok.md", "x\n")
	before := graphBytes(t, dir)
	for name, c := range map[string]struct {
		args []string
		code int
		says string
	}{
		"an empty text":       {[]string{dir, writeText(t, "a.md", " \n\n")}, ExitProblems, "empty"},
		"not text":            {[]string{dir, writeText(t, "a.md", "\xff\xfe")}, ExitProblems, "UTF-8"},
		"a name with a dot":   {[]string{"--name", "a.b", dir, ok}, ExitProblems, "cannot be a name"},
		"a name that is used": {[]string{"--name", "engine", dir, ok}, ExitProblems, "already used"},
		"no such file":        {[]string{dir, filepath.Join(dir, "none.md")}, ExitUsage, "none.md"},
		"no graph":            {[]string{t.TempDir(), ok}, ExitUsage, "no graph"},
		"nothing":             {nil, ExitUsage, "Usage"},
	} {
		if code, _, errw := run(append([]string{"drop"}, c.args...)...); code != c.code || !strings.Contains(errw, c.says) {
			t.Errorf("%s: exit %d %q", name, code, errw)
		}
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused drop changed the graph")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "graph", ".drop-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

// A person can put something in the inbox while the graph has errors.
func TestDropIntoAGraphWithErrors(t *testing.T) {
	dir := gameEngineCopy(t)
	addNode(t, dir, "FEAT-01a27fdb-b6e4-71fe-8370-f0a67aaffb30", "feature", "no-audience", "engine", nil, "")
	if code, _, _ := run("lint", dir); code != ExitProblems {
		t.Fatal("the graph has no error")
	}
	dropped(t, dir, writeText(t, "a.md", "x\n"))
	if n := nodeByPath(t, dir, "a"); n.Kind != "drop" {
		t.Errorf("a is a %s", n.Kind)
	}
}

func TestDropEditedFailsLint(t *testing.T) {
	dir := gameEngineCopy(t)
	dropped(t, dir, writeText(t, "a.md", "one\ntwo\n"))
	file := filepath.Join(nodeByPath(t, dir, "a").Manifest.Dir, "text.md")
	if err := os.WriteFile(file, []byte("one\r\ntwo\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("lint", dir); code != ExitProblems || !strings.Contains(out, "[edited-drop]") {
		t.Errorf("exit %d %s", code, out)
	}
}

func TestDropMoves(t *testing.T) {
	dir := gameEngineCopy(t)
	dropped(t, dir, writeText(t, "a.md", "x\n"))
	for _, c := range []struct {
		to   string
		code int
	}{{"processed", ExitProblems}, {"set-aside", ExitOK}, {"processed", ExitProblems}, {"new", ExitOK}} {
		if code, _, errw := run("record", dir, "a", c.to); code != c.code {
			t.Errorf("to %s: exit %d %s", c.to, code, errw)
		}
	}
	if code, _, errw := run("query", dir, "record", "a"); code == ExitOK || !strings.Contains(errw, "not a record a person decides on") {
		t.Errorf("query record: exit %d %s", code, errw)
	}
}

// A drop makes nothing stale: no unit, no result of a runner, no plan. The
// page does not show it, and the queue does not list it.
func TestDropMakesNothingStale(t *testing.T) {
	s, dir := lendingDesk(t)
	base := testutil.Copy(t, dir)
	if code, _, errw := run("evals", dir); code != ExitOK {
		t.Fatal(errw)
	}
	doc, _ := readEvals(t, dir)
	results := saveJSON(t, filepath.Join(t.TempDir(), "results.json"), map[string]any{
		"forma": "results", "version": 1, "graph": doc.Graph,
		"results": []any{map[string]any{"id": doc.Evals[0].ID, "status": "pass"}},
	})
	if code, _, errw := run("results", dir, results); code != ExitOK || strings.Contains(errw, "stale") {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	outputs := func() (all []string) {
		for _, args := range [][]string{{"query", dir, "status"}, {"query", dir, "queue"}, {"query", dir, "gaps"}, {"query", dir, "shape"}} {
			code, out, errw := run(args...)
			if code != ExitOK {
				t.Fatalf("%v: %s", args, errw)
			}
			all = append(all, out)
		}
		if code, _, errw := run("plan", dir); code != ExitOK {
			t.Fatal(errw)
		}
		b, err := os.ReadFile(filepath.Join(dir, "generated", "plan.json"))
		if err != nil {
			t.Fatal(err)
		}
		return append(all, string(b))
	}
	page := func() int {
		var g graphAnswer
		w := ask(s, http.MethodGet, "/api/graph", "")
		wantStatus(t, w, http.StatusOK)
		decode(t, w, &g)
		return len(g.Nodes)
	}
	before, nodes := outputs(), page()
	dropped(t, dir, writeText(t, "a.md", "x\n"))
	after := outputs()
	if !strings.Contains(after[0], `"name": "a"`) || strings.Contains(after[0], `"stale": 1`) {
		t.Errorf("the statuses: %s", after[0])
	}
	if !reflect.DeepEqual(before[1:], after[1:]) {
		t.Errorf("the queue, the gaps, the shape or the plan changed:\n%s", strings.Join(after[1:], "\n"))
	}
	if got := page(); got != nodes {
		t.Errorf("the page has %d nodes, not %d", got, nodes)
	}
	code, out, errw := run("impact", dir, base)
	if code != ExitOK || !strings.Contains(out, "nodes added (1)") || !strings.Contains(out, "units gone stale (0)") || !strings.Contains(out, "evals to redo (0)") {
		t.Errorf("impact: exit %d %s%s", code, out, errw)
	}
}

// The first drop of a project with no graph makes one, from the product's name.
func TestDropStartsAGraph(t *testing.T) {
	dir := t.TempDir()
	file := writeText(t, "notes.txt", "a shelf\r\nfor films\n")
	code, out, errw := run("drop", "--product", "Media Vault", dir, file)
	if code != ExitOK || !strings.HasPrefix(out, "Media Vault: started (") || !strings.Contains(out, "\nnotes: new (") {
		t.Fatalf("exit %d %q %s", code, out, errw)
	}
	n := nodeByPath(t, dir, "notes")
	if n.Parent.Kind != arch.ProductKind || n.Parent.Name != "Media Vault" {
		t.Errorf("the drop is under %+v", n.Parent.Manifest)
	}
	files := graphBytes(t, dir)
	if len(files) != 3 || files[n.ID+"/text.md"] != "a shelf\r\nfor films\n" {
		t.Errorf("the graph: %q", files)
	}
	if code, out, errw := run("lint", dir); code != ExitOK {
		t.Errorf("lint: exit %d %s%s", code, out, errw)
	}
	// fmt has nothing to change in what the program wrote
	if code, _, errw := run("fmt", dir); code != ExitOK || !reflect.DeepEqual(files, graphBytes(t, dir)) {
		t.Errorf("fmt: exit %d %s", code, errw)
	}
	dropped(t, dir, file)
	if got := inbox(t, dir); len(got) != 2 {
		t.Errorf("the inbox: %v", got)
	}
}

func TestDropStartsNoGraph(t *testing.T) {
	ok := writeText(t, "ok.md", "x\n")
	for name, c := range map[string]struct {
		product, file string
		setup         func(dir string) error
		code          int
		says          string
	}{
		"no product's name": {"", ok, nil, ExitUsage, "--product <name>"},
		"a name with a dot": {"media.vault", ok, nil, ExitProblems, "cannot be the product's name"},
		"an empty text":     {"Media Vault", writeText(t, "a.md", "\n"), nil, ExitProblems, "empty"},
		"no such file":      {"Media Vault", filepath.Join(t.TempDir(), "none.md"), nil, ExitUsage, "none.md"},
		"a graph folder with something else in it": {"Media Vault", ok, func(dir string) error {
			return os.MkdirAll(filepath.Join(dir, "graph", "notes"), 0o755)
		}, ExitProblems, "leave it out"},
		"a folder of .kdl files": {"Media Vault", ok, func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "a.kdl"), nil, 0o644)
		}, ExitUsage, ".kdl"},
	} {
		dir := t.TempDir()
		if c.setup != nil {
			if err := c.setup(dir); err != nil {
				t.Fatal(err)
			}
		}
		before, _ := os.ReadDir(dir)
		if code, _, errw := run("drop", "--product", c.product, dir, c.file); code != c.code || !strings.Contains(errw, c.says) {
			t.Errorf("%s: exit %d %q", name, code, errw)
		}
		if after, _ := os.ReadDir(dir); len(after) != len(before) {
			t.Errorf("%s: left behind %v", name, after)
		}
	}
	dir := gameEngineCopy(t)
	before := graphBytes(t, dir)
	if code, _, errw := run("drop", "--product", "Other", dir, ok); code != ExitProblems || !strings.Contains(errw, "leave it out") {
		t.Errorf("a project with a graph: exit %d %q", code, errw)
	}
	if !reflect.DeepEqual(before, graphBytes(t, dir)) {
		t.Error("a refused drop changed the graph")
	}
}
