package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

func viewFile(dir string) string { return filepath.Join(dir, store.Folder, store.ViewFile) }

// forma view refuses a graph with lint errors, prints them, and writes no view.
func TestViewRefusesGraphWithErrors(t *testing.T) {
	dir := testutil.Copy(t, "../arch/testdata/violations")
	code, out, errw := run("view", dir)
	if code != ExitProblems || out != "" {
		t.Errorf("violations: exit %d\n%s%s", code, out, errw)
	}
	line := regexp.MustCompile(`(?m)^\S+\.kdl:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	if got := len(line.FindAllString(errw, -1)); got < 25 || !strings.Contains(errw, "[unknown-kind]") || !strings.Contains(errw, "the view is not built") {
		t.Errorf("%d problem lines in\n%s", got, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder)); err == nil {
		t.Error("the refused view left a .forma folder")
	}
	// and the same for a query, which would otherwise build the view
	if code, out, _ := run("query", dir, "gaps"); code != ExitProblems || out != "" {
		t.Errorf("query on violations: exit %d %q", code, out)
	}
}

func TestViewBuildsAndExits(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, errw := run("view", dir)
	if code != ExitOK || !strings.Contains(out, "14 nodes, 14 edges, 20 evals, 0 gaps") || errw != "" {
		t.Fatalf("view: exit %d\n%s%s", code, out, errw)
	}
	if _, err := os.Stat(viewFile(dir)); err != nil {
		t.Error(err)
	}
	// the graph folder itself names the project too: the databases are the
	// project folder's, beside graph/, not in it
	if code, _, _ := run("view", filepath.Join(dir, "graph")); code != ExitOK {
		t.Errorf("view of the graph folder: exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph", store.Folder)); err == nil {
		t.Error("a .forma folder inside the graph folder")
	}
	if _, err := os.Stat(viewFile(dir)); err != nil {
		t.Errorf("no .forma beside the graph folder: %v", err)
	}
	if code, _, errw := run("view", t.TempDir()); code != ExitUsage || !strings.Contains(errw, "no graph") {
		t.Errorf("no graph: exit %d %s", code, errw)
	}
	if code, _, _ := run("view", "a", "b"); code != ExitUsage {
		t.Errorf("two folders: exit %d", code)
	}
	// the graph is not changed
	want := testutil.Copy(t, graphExample)
	for _, f := range []string{"atlas.kdl", "catalog.kdl", "lending.kdl"} {
		a, _ := os.ReadFile(filepath.Join(dir, "graph", f))
		b, _ := os.ReadFile(filepath.Join(want, "graph", f))
		if string(a) != string(b) {
			t.Errorf("%s changed", f)
		}
	}
}

func TestQueryCommand(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, errw := run("query", dir, "node", "lending.loans")
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil || m["name"] != "lending.loans" {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := os.Stat(viewFile(dir)); err != nil {
		t.Errorf("the query built no view: %v", err)
	}
	// the folder may be left out when it is the working folder
	t.Chdir(dir)
	if code, out2, _ := run("query", "node", "lending.loans"); code != ExitOK || out2 != out {
		t.Errorf("working folder: exit %d\n%s", code, out2)
	}
	if code, out2, _ := run("query", "gaps"); code != ExitOK || !strings.Contains(out2, `"gaps": []`) {
		t.Errorf("gaps: exit %d\n%s", code, out2)
	}
	if code, out2, _ := run("query", "shape"); code != ExitOK || !strings.Contains(out2, `"shape": [`) ||
		!strings.Contains(out2, `"code": "cross-system"`) || strings.Contains(out2, `"code": "orphan"`) {
		t.Errorf("shape: exit %d\n%s", code, out2)
	}
	// exit codes
	cases := []struct {
		args []string
		code int
		err  string
	}{
		{[]string{"query"}, ExitUsage, "thread"},
		{[]string{"query", "nope"}, ExitUsage, "not a query"},
		{[]string{"query", "node"}, ExitUsage, "usage: node"},
		{[]string{"query", "node", "a", "b"}, ExitUsage, "usage: node"},
		{[]string{"query", "node"}, ExitUsage, "Usage: forma query"},
		{[]string{"query", "node", "a", "b"}, ExitUsage, "closure"},
		{[]string{"query", "node", "nothing-like-it"}, ExitProblems, "no node"},
		{[]string{"query", "thread", "lending.loans"}, ExitProblems, "a thread is of a feature"},
		{[]string{"query", "dependents", "lending.borrow-a-book"}, ExitProblems, "dependents are of a component"},
		{[]string{"query", t.TempDir(), "gaps"}, ExitUsage, "no graph"},
	}
	for _, c := range cases {
		code, out, errw := run(c.args...)
		if code != c.code || out != "" || !strings.Contains(errw, c.err) {
			t.Errorf("%v: exit %d, out %q, err %q", c.args, code, out, errw)
		}
	}
}

// A query builds the view when there is none, and again when a graph file
// has changed since it was built; the answer follows the file.
func TestQueryRebuildsAStaleView(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	file := filepath.Join(dir, "graph", "lending.kdl")
	intentOf := func() string {
		t.Helper()
		code, out, errw := run("query", dir, "node", "lending.loans")
		if code != ExitOK {
			t.Fatalf("exit %d\n%s", code, errw)
		}
		var m struct{ Intent string }
		json.Unmarshal([]byte(out), &m)
		return m.Intent
	}
	if got := intentOf(); got != "Records a loan and its due date." {
		t.Fatalf("intent %q", got)
	}
	b, _ := os.ReadFile(file)
	os.WriteFile(file, []byte(strings.Replace(string(b), "Records a loan and its due date.", "Records a loan.", 1)), 0o644)
	if got := intentOf(); got != "Records a loan." {
		t.Errorf("stale view: intent %q", got)
	}
	// a graph that no longer lints is refused, and the old view is kept
	oldView, err := os.ReadFile(viewFile(dir))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(file, []byte(strings.Replace(string(b), `kind="service"`, `kind="gadget"`, 1)), 0o644)
	if code, _, errw := run("query", dir, "node", "lending.loans"); code != ExitProblems || !strings.Contains(errw, "[unknown-kind]") {
		t.Errorf("broken graph: exit %d %s", code, errw)
	}
	if kept, err := os.ReadFile(viewFile(dir)); err != nil || string(kept) != string(oldView) {
		t.Errorf("the refused rebuild did not keep the old view (read error %v)", err)
	}
	if v, err := store.OpenView(viewFile(dir)); err != nil {
		t.Errorf("the kept view does not open: %v", err)
	} else {
		defer v.Close()
		gotHash, _ := v.Meta("graph_hash")
		wantHash, err := store.GraphHash(filepath.Join(dir, "graph"))
		if err != nil {
			t.Fatal(err)
		}
		if gotHash == "" || gotHash == wantHash {
			t.Errorf("the kept view's hash %q should be that of the old files, not %q", gotHash, wantHash)
		}
		if ans, _ := v.Query("node", "lending.loans"); !strings.Contains(string(ans), "Records a loan.") {
			t.Errorf("the kept view does not answer from the old graph:\n%s", ans)
		}
	}
}

// Acceptance check 4, at the command line: delete the whole .forma folder's
// view and every query answers as before.
func TestCheck4RebuildAtTheCommandLine(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	queries := [][]string{
		{"node", "lending"}, {"neighbours", "lending.loans"}, {"closure", "lending.desk"},
		{"thread", "lending.borrow-a-book"}, {"dependents", "catalog.search"}, {"evals", "catalog.search"},
		{"evals", "lending.loans"}, {"status"}, {"status", "lending.loans"}, {"queue"}, {"gaps"},
	}
	ask := func() []string {
		var out []string
		for _, q := range queries {
			code, o, errw := run(append([]string{"query", dir}, q...)...)
			if code != ExitOK {
				t.Fatalf("%v: exit %d %s", q, code, errw)
			}
			out = append(out, o)
		}
		return out
	}
	// the answers include a runner's results, which the rebuild loads again
	evalsFile := writeEvalsAndResults(t, dir, "")
	if code, _, errw := run("results", dir, evalsFile); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	before := ask()
	if err := os.Remove(viewFile(dir)); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("view", dir); code != ExitOK {
		t.Fatal("rebuild failed")
	}
	for i, a := range ask() {
		if a != before[i] {
			t.Errorf("%v differs after a rebuild", queries[i])
		}
	}
}

func notesList(t *testing.T, dir string, args ...string) string {
	t.Helper()
	code, out, errw := run(append([]string{"note", dir, "list"}, args...)...)
	if code != ExitOK {
		t.Fatalf("note list: exit %d\n%s%s", code, out, errw)
	}
	return out
}

func TestNotesSurviveRebuild(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	if code, out, errw := run("note", dir, "add", "lending.loans", "needs", "a", "budget"); code != ExitOK || !strings.Contains(out, "note 1 on SVC-07be85e8 lending.loans") {
		t.Fatalf("add: exit %d\n%s%s", code, out, errw)
	}
	if code, out, errw := run("note", dir, "add", "borrow-a-book", "line"); code != ExitProblems || !strings.Contains(errw, "no node") {
		t.Fatalf("add on a bad name: exit %d\n%s%s", code, out, errw)
	}
	run("note", dir, "add", "07be85e8", "second")
	before := notesList(t, dir)
	if strings.Count(before, "\n") != 2 || !strings.Contains(before, "needs a budget") {
		t.Fatalf("list:\n%s", before)
	}
	os.Remove(viewFile(dir))
	run("view", dir)
	run("view", dir)
	run("query", dir, "gaps")
	if after := notesList(t, dir); after != before {
		t.Errorf("notes changed over a rebuild:\n%s\n%s", before, after)
	}
	// the notes of one node, by any ending that names it
	if one := notesList(t, dir, "SVC-07be85e8"); one != before {
		t.Errorf("one node:\n%s", one)
	}
	if none := notesList(t, dir, "lending.desk"); none != "" {
		t.Errorf("another node:\n%s", none)
	}
	if code, _, errw := run("note", dir, "list", "nothing-like-it"); code != ExitProblems || !strings.Contains(errw, "no node or note") {
		t.Errorf("list of an unknown node: exit %d %s", code, errw)
	}
}

func TestNotesExportJSON(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, _ := run("note", dir, "export")
	if code != ExitOK || strings.TrimSpace(out) != "[]" {
		t.Errorf("no notes yet: exit %d %q", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder, store.NotesFile)); err == nil {
		t.Error("listing made a notes file")
	}
	run("note", dir, "add", "lending.loans", "first")
	run("note", dir, "add", "lending.borrow-a-book", "second")
	code, out, errw := run("note", dir, "export")
	if code != ExitOK || errw != "" {
		t.Fatalf("export: exit %d %s", code, errw)
	}
	var notes []struct {
		ID       int    `json:"id"`
		Node     string `json:"node"`
		Text     string `json:"text"`
		At       string `json:"at"`
		Orphaned bool   `json:"orphaned"`
	}
	if err := json.Unmarshal([]byte(out), &notes); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(notes) != 2 || notes[0].Node != "SVC-01a27f54-f150-72c7-b4e4-686007be85e8" || notes[0].Text != "first" ||
		notes[1].Text != "second" || notes[0].Orphaned || !regexp.MustCompile(`^\d{4}-\d\d-\d\dT[\d:.]+Z$`).MatchString(notes[0].At) {
		t.Errorf("export: %+v", notes)
	}
	if code, _, _ := run("note", dir, "export", "extra"); code != ExitUsage {
		t.Errorf("export with an argument: exit %d", code)
	}
	for _, args := range [][]string{{"note"}, {"note", dir}, {"note", dir, "add"}, {"note", dir, "add", "lending.loans"}, {"note", dir, "remove"}, {"note", dir, "list", "a", "b"}} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

func TestNotesFlaggedWhenNodeDeleted(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	run("note", dir, "add", "lending.loan-audit-trail", "to be removed")
	run("note", dir, "add", "lending.loans", "stays")
	file := filepath.Join(dir, "graph", "lending.kdl")
	src, _ := os.ReadFile(file)
	text := string(src)
	start := strings.Index(text, `node "loan-audit-trail"`)
	if start < 0 {
		t.Fatal("the fixture has no loan-audit-trail")
	}
	os.WriteFile(file, []byte(text[:start]), 0o644)
	if code, _, errw := run("view", dir); code != ExitOK {
		t.Fatalf("view: exit %d %s", code, errw)
	}
	list := notesList(t, dir)
	if lines := strings.Split(strings.TrimSpace(list), "\n"); len(lines) != 2 ||
		!strings.Contains(lines[0], "\torphaned\t") || !strings.Contains(lines[0], "to be removed") || !strings.Contains(lines[0], "FEAT-") ||
		strings.Contains(lines[1], "orphaned") || !strings.Contains(lines[1], "lending.loans") {
		t.Errorf("list:\n%s", list)
	}
	// the orphan is still found by an ending of its ID, and is in the export, flagged
	if one := notesList(t, dir, "4a201200"); !strings.Contains(one, "orphaned") {
		t.Errorf("orphan by ending:\n%s", one)
	}
	_, out, _ := run("note", dir, "export")
	if !strings.Contains(out, `"orphaned": true`) || !strings.Contains(out, "to be removed") || !strings.Contains(out, `"orphaned": false`) {
		t.Errorf("export:\n%s", out)
	}
	// the node comes back: the flag clears
	os.WriteFile(file, src, 0o644)
	if list := notesList(t, dir); strings.Contains(list, "orphaned") {
		t.Errorf("after the node came back:\n%s", list)
	}
}

// A graph with errors may have lost nodes (a file that does not parse gives
// none), so the notes are not checked against it: no note is flagged, and a
// warning says why.
func TestNotesNotFlaggedWhileTheGraphHasErrors(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	run("note", dir, "add", "lending.loans", "stays")
	file := filepath.Join(dir, "graph", "lending.kdl")
	src, _ := os.ReadFile(file)
	os.WriteFile(file, append([]byte("node {{{\n"), src...), 0o644)
	if code, _, errw := run("lint", dir); code == ExitOK {
		t.Fatalf("the broken file lints clean:\n%s", errw)
	}
	for _, verb := range []string{"list", "export"} {
		code, out, errw := run("note", dir, verb)
		if code != ExitOK || !strings.Contains(errw, "the graph has errors") || strings.Contains(out, "orphaned\t") || strings.Contains(out, `"orphaned": true`) || !strings.Contains(out, "stays") {
			t.Errorf("%s: exit %d\n%s%s", verb, code, out, errw)
		}
	}
	// the flags were not written either: with the file mended, nothing is orphaned
	os.WriteFile(file, src, 0o644)
	code, out, errw := run("note", dir, "list")
	if code != ExitOK || errw != "" || strings.Contains(out, "orphaned") {
		t.Errorf("after mending: exit %d\n%s%s", code, out, errw)
	}
}

func TestUsageListsTheViewCommands(t *testing.T) {
	_, out, _ := run("help")
	for _, name := range []string{"view", "query", "note", "evals", "results"} {
		if !strings.Contains(out, "  "+name+" ") {
			t.Errorf("usage does not list %s", name)
		}
	}
}
