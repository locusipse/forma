package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

const evalsGolden = "testdata/lending-desk-evals.json"

// readEvals reads the eval data file forma evals wrote in a project.
func readEvals(t *testing.T, dir string) (doc struct {
	Graph string
	Evals []struct{ ID, Node, Name, Kind string }
}, raw []byte) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "generated", "evals.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc, raw
}

// writeEvalsAndResults writes the eval data file of a project and a results
// file for it, a runner's report: the invariant of lending.loans fails, its
// promise is skipped and the rest pass, and a budget measured 14ms. With
// graph set, the file names that graph hash instead of the project's.
// It returns the path of the results file.
func writeEvalsAndResults(t *testing.T, dir, graph string) string {
	t.Helper()
	if code, _, errw := run("evals", dir); code != ExitOK {
		t.Fatalf("evals: exit %d %s", code, errw)
	}
	doc, _ := readEvals(t, dir)
	if graph == "" {
		graph = doc.Graph
	}
	type result struct {
		ID       string `json:"id"`
		Status   string `json:"status"`
		Detail   string `json:"detail,omitempty"`
		Measured string `json:"measured,omitempty"`
	}
	out := struct {
		Forma   string   `json:"forma"`
		Version int      `json:"version"`
		Graph   string   `json:"graph"`
		Runner  string   `json:"runner"`
		Results []result `json:"results"`
	}{"results", 1, graph, "test runner", []result{}}
	for _, e := range doc.Evals {
		r := result{ID: e.ID, Status: "pass"}
		switch {
		case e.Name == "lending.loans" && e.Kind == "invariant":
			r.Status, r.Detail = "fail", "it broke"
		case e.Name == "lending.loans" && e.Kind == "promise":
			r.Status = "skip"
		}
		if e.Kind == "budget" {
			r.Measured = "14ms"
		}
		out.Results = append(out.Results, r)
	}
	return saveJSON(t, filepath.Join(t.TempDir(), "results.json"), out)
}

func saveJSON(t *testing.T, path string, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// Acceptance check 6, first half: the program writes the eval data file. It
// is compared with a kept copy; run this test with -update after a change to
// the format or to the example.
func TestCheck6EvalsFile(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, errw := run("evals", dir)
	if code != ExitOK || errw != "" || !strings.Contains(out, "20 evals") {
		t.Fatalf("evals: exit %d\n%s%s", code, out, errw)
	}
	doc, got := readEvals(t, dir)
	if *update {
		if err := os.WriteFile(evalsGolden, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(evalsGolden)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("generated/evals.json is not %s; run this test with -update and read the difference", evalsGolden)
	}

	// every eval row of the view appears once, in the view's order
	if code, _, errw := run("view", dir); code != ExitOK {
		t.Fatal(errw)
	}
	v, err := store.OpenView(viewFile(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	var ids []string
	// the nodes are those of the view, not a list kept here
	all, err := v.Query("status")
	if err != nil {
		t.Fatal(err)
	}
	var nodes struct{ Nodes []struct{ ID, Name string } }
	if err := json.Unmarshal(all, &nodes); err != nil {
		t.Fatal(err)
	}
	if len(nodes.Nodes) != 15 {
		t.Fatalf("the view has %d nodes, want 15", len(nodes.Nodes))
	}
	for _, node := range nodes.Nodes {
		n := node.ID
		b, err := v.Query("evals", n)
		if err != nil {
			t.Fatalf("%s: %v", node.Name, err)
		}
		var m struct{ Evals []struct{ ID string } }
		json.Unmarshal(b, &m)
		for _, e := range m.Evals {
			ids = append(ids, e.ID)
		}
	}
	seen := map[string]int{}
	for _, e := range doc.Evals {
		seen[e.ID]++
	}
	if len(ids) != 20 || len(doc.Evals) != 20 {
		t.Errorf("the view has %d evals and the file %d, want 20", len(ids), len(doc.Evals))
	}
	for _, id := range ids {
		if seen[id] != 1 {
			t.Errorf("the eval %s is in the file %d times", id, seen[id])
		}
	}
	// a contract for each requires that names what it uses: seven in the example
	contracts := 0
	for _, e := range doc.Evals {
		if e.Kind == "contract" {
			contracts++
			if !strings.HasPrefix(e.ID, e.Node+":contract:") {
				t.Errorf("contract id %s", e.ID)
			}
		}
	}
	if contracts != 7 {
		t.Errorf("%d contracts, want 7", contracts)
	}
}

// The file is the same bytes every time, wherever the project is, and is
// written over the old one.
func TestEvalsFileIsByteStable(t *testing.T) {
	a, b := testutil.Copy(t, graphExample), testutil.Copy(t, graphExample)
	run("evals", a)
	_, first := readEvals(t, a)
	run("evals", a)
	_, second := readEvals(t, a)
	run("evals", filepath.Join(b, "graph"))
	_, other := readEvals(t, b)
	if string(first) != string(second) || string(first) != string(other) {
		t.Error("the eval data file differs between runs")
	}
	// no temporary files are left beside it
	entries, _ := os.ReadDir(filepath.Join(a, "generated"))
	if len(entries) != 1 {
		t.Errorf("generated/ holds %d files", len(entries))
	}
}

func TestEvalsCommandExitCodes(t *testing.T) {
	// a graph with lint errors writes nothing and exits 1
	bad := violations(t)
	if code, out, errw := run("evals", bad); code != ExitProblems || out != "" || !strings.Contains(errw, "[schema]") ||
		!strings.Contains(errw, "the eval data file is not written") {
		t.Errorf("violations: exit %d\n%s%s", code, out, errw)
	}
	if _, err := os.Stat(filepath.Join(bad, "generated")); err == nil {
		t.Error("the refused graph left generated/")
	}
	if code, _, errw := run("evals", t.TempDir()); code != ExitUsage || !strings.Contains(errw, "no graph") {
		t.Errorf("no graph: exit %d %s", code, errw)
	}
	if code, _, _ := run("evals", "a", "b"); code != ExitUsage {
		t.Errorf("two folders: exit %d", code)
	}
}

func queryJSON(t *testing.T, dir string, args ...string) map[string]any {
	t.Helper()
	code, out, errw := run(append([]string{"query", dir}, args...)...)
	if code != ExitOK {
		t.Fatalf("query %v: exit %d %s", args, code, errw)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return m
}

func evalStatuses(t *testing.T, dir, node string) []string {
	t.Helper()
	var out []string
	for _, x := range queryJSON(t, dir, "evals", node)["evals"].([]any) {
		e := x.(map[string]any)
		s := e["kind"].(string) + "=" + e["status"].(string)
		if e["stale"] == true {
			s += "+stale"
		}
		out = append(out, s)
	}
	return out
}

// Acceptance check 6, second half: load a results file and query a node's
// status.
func TestCheck6LoadResults(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	file := writeEvalsAndResults(t, dir, "")
	code, out, errw := run("results", dir, file)
	if code != ExitOK || errw != "" || !strings.Contains(out, `loaded 20 results of "test runner"`) {
		t.Fatalf("results: exit %d\n%s%s", code, out, errw)
	}
	if got := queryJSON(t, dir, "status", "lending.loans"); got["status"] != "fail" {
		t.Errorf("loans: %v", got)
	}
	if r := queryJSON(t, dir, "evals", "lending.loans")["evals"].([]any)[0].(map[string]any)["result"].(map[string]any); r["detail"] != "it broke" {
		t.Errorf("the runner's detail: %v", r)
	}
	if got := evalStatuses(t, dir, "lending.loans"); strings.Join(got, " ") != "invariant=fail promise=skip contract=pass" {
		t.Errorf("loans: %v", got)
	}
	if got := queryJSON(t, dir, "status", "lending.borrow-a-book"); got["status"] != "pass" || got["total"].(float64) != 2 {
		t.Errorf("borrow-a-book: %v", got)
	}
	// by an ending of the ID too, and the budget's measured value is kept
	if got := queryJSON(t, dir, "status", "07be85e8"); got["status"] != "fail" || got["name"] != "lending.loans" {
		t.Errorf("by ID: %v", got)
	}
	search := queryJSON(t, dir, "evals", "catalog.search")["evals"].([]any)
	if r := search[1].(map[string]any)["result"].(map[string]any); r["measured"] != "14ms" {
		t.Errorf("budget: %v", search[1])
	}
	all := queryJSON(t, dir, "status")["nodes"].([]any)
	if len(all) != 15 {
		t.Errorf("status of every node lists %d", len(all))
	}
	if got := queryJSON(t, dir, "node", "lending.loans")["evals"].(map[string]any); got["fail"].(float64) != 1 || got["skip"].(float64) != 1 || got["pass"].(float64) != 1 {
		t.Errorf("node: %v", got)
	}
	// the copy a rebuild reads
	if _, err := os.Stat(filepath.Join(dir, store.Folder, store.ResultsFile)); err != nil {
		t.Error(err)
	}
}

func TestResultsRefusesBadFilesAndLoadsNothing(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	good := writeEvalsAndResults(t, dir, "")
	if code, _, errw := run("results", dir, good); code != ExitOK {
		t.Fatal(errw)
	}
	before := queryJSON(t, dir, "status")
	doc, _ := readEvals(t, dir)
	file := func(v any) string { return saveJSON(t, filepath.Join(t.TempDir(), "r.json"), v) }

	type m = map[string]any
	row := func(status string) []m { return []m{{"id": doc.Evals[0].ID, "status": status}} }
	cases := []struct {
		name string
		path string
		code int
		err  string
	}{
		{"a status outside the set", file(m{"forma": "results", "version": 1, "graph": doc.Graph, "results": row("maybe")}), ExitProblems, `status "maybe" is not one of pass, fail, skip [bad-results]`},
		{"another version", file(m{"forma": "results", "version": 9, "graph": doc.Graph, "results": row("pass")}), ExitProblems, `"version" is 9`},
		{"the evals file itself", filepath.Join(dir, "generated", "evals.json"), ExitProblems, `"forma" is "evals"`},
		{"every id unknown", file(m{"forma": "results", "version": 1, "graph": doc.Graph, "results": []m{{"id": "SVC-x:accept:1", "status": "pass"}}}), ExitProblems, "none of the 1 results names an eval"},
		{"no such file", filepath.Join(t.TempDir(), "nothing.json"), ExitUsage, "no such file"},
	}
	for _, c := range cases {
		code, out, errw := run("results", dir, c.path)
		if code != c.code || out != "" || !strings.Contains(errw, c.err) {
			t.Errorf("%s: exit %d\n%s%s", c.name, code, out, errw)
		}
		after := queryJSON(t, dir, "status")
		if !jsonEqual(before, after) {
			t.Errorf("%s: the refused file changed the answers", c.name)
		}
	}
	// not JSON at all
	junk := filepath.Join(t.TempDir(), "junk.json")
	os.WriteFile(junk, []byte("not json"), 0o644)
	if code, _, errw := run("results", dir, junk); code != ExitProblems || !strings.Contains(errw, "not a results file") {
		t.Errorf("junk: exit %d %s", code, errw)
	}
	for _, args := range [][]string{{"results"}, {"results", "a", "b", "c"}} {
		if code, _, _ := run(args...); code != ExitUsage {
			t.Errorf("%v: exit %d", args, code)
		}
	}
	// a graph with lint errors loads nothing
	bad := violations(t)
	if code, _, errw := run("results", bad, good); code != ExitProblems || !strings.Contains(errw, "no results are loaded") {
		t.Errorf("violations: exit %d %s", code, errw)
	}
	if _, err := os.Stat(filepath.Join(bad, store.Folder)); err == nil {
		t.Error("the refused graph got a .forma folder")
	}
}

func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// A result for an eval the graph does not have is reported and ignored; the
// rest load.
func TestResultsReportsUnknownIDs(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	doc, _ := readEvals(t, func() string { run("evals", dir); return dir }())
	file := saveJSON(t, filepath.Join(t.TempDir(), "r.json"), map[string]any{
		"forma": "results", "version": 1, "graph": doc.Graph, "runner": "x",
		"results": []map[string]any{
			{"id": doc.Evals[0].ID, "status": "pass"},
			{"id": "SVC-old:invariant:1", "status": "fail"},
		},
	})
	code, out, errw := run("results", dir, file)
	if code != ExitOK || !strings.Contains(errw, "SVC-old:invariant:1 is no eval of the graph; ignored [unknown-eval]") ||
		!strings.Contains(out, "loaded 1 results") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if got := queryJSON(t, dir, "status", doc.Evals[0].Name); got["counts"].(map[string]any)["pass"].(float64) != 1 {
		t.Errorf("%v", got)
	}
}

// Results of another graph than the files now say load, are marked stale,
// and a warning says so; they follow a later change of the graph.
func TestResultsOfAnotherGraphAreMarkedStale(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	file := writeEvalsAndResults(t, dir, "0123456789abcdef")
	code, out, errw := run("results", dir, file)
	if code != ExitOK || !strings.Contains(errw, "warning: the results are of graph 01234567") || !strings.Contains(errw, "marked stale") || !strings.Contains(out, "(stale)") {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	if got := evalStatuses(t, dir, "lending.loans"); strings.Join(got, " ") != "invariant=fail+stale promise=skip+stale contract=pass+stale" {
		t.Errorf("loans: %v", got)
	}
	if got := queryJSON(t, dir, "status", "lending.borrow-a-book"); got["status"] != "unknown" || got["counts"].(map[string]any)["stale"].(float64) != 2 {
		t.Errorf("a stale pass: %v", got)
	}

	// results of the graph as it is now, then the graph changes: stale
	file = writeEvalsAndResults(t, dir, "")
	if code, _, errw := run("results", dir, file); code != ExitOK || strings.Contains(errw, "stale") {
		t.Fatalf("exit %d %s", code, errw)
	}
	if got := queryJSON(t, dir, "status", "lending.borrow-a-book"); got["status"] != "pass" {
		t.Fatalf("fresh: %v", got)
	}
	editNode(t, dir, "lending.loans", func(m map[string]any) { m["intent"] = "Records a loan." })
	if got := queryJSON(t, dir, "status", "lending.borrow-a-book"); got["status"] != "unknown" || got["counts"].(map[string]any)["stale"].(float64) != 2 {
		t.Errorf("after a change of the graph: %v", got)
	}
}

// Acceptance check 6, and check 4 with it: results survive a rebuild of the
// view, however it comes about.
func TestCheck6ResultsSurviveRebuild(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatal(errw)
	}
	before := queryJSON(t, dir, "status")
	if err := os.Remove(viewFile(dir)); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := run("view", dir); code != ExitOK {
		t.Fatal(errw)
	}
	if after := queryJSON(t, dir, "status"); !jsonEqual(before, after) {
		t.Error("forma view lost the results")
	}
	// a query that finds no view builds one with the results
	os.Remove(viewFile(dir))
	if after := queryJSON(t, dir, "status"); !jsonEqual(before, after) {
		t.Error("a query's rebuild lost the results")
	}
	// a rebuild after the graph changed keeps them, now stale
	f := nodeByPath(t, dir, "lending.loans").File()
	src, _ := os.ReadFile(f)
	os.WriteFile(f, append(src, []byte("\n")...), 0o644)
	got := queryJSON(t, dir, "status", "lending.loans")
	if got["counts"].(map[string]any)["stale"].(float64) != 3 {
		t.Errorf("after a rebuild of a changed graph: %v", got)
	}
	// loading another file replaces the first
	os.WriteFile(f, src, 0o644)
	doc, _ := readEvals(t, dir)
	second := saveJSON(t, filepath.Join(t.TempDir(), "r2.json"), map[string]any{
		"forma": "results", "version": 1, "graph": doc.Graph, "runner": "second",
		"results": []map[string]any{{"id": doc.Evals[0].ID, "status": "pass"}},
	})
	if code, _, errw := run("results", dir, second); code != ExitOK {
		t.Fatal(errw)
	}
	if got := queryJSON(t, dir, "status", "lending.loans"); got["counts"].(map[string]any)["fail"].(float64) != 0 {
		t.Errorf("the first file's results are still loaded: %v", got)
	}
	// a damaged copy is warned about and left in place; the view is built
	// without results, so every eval is unknown
	damaged := filepath.Join(dir, store.Folder, store.ResultsFile)
	os.WriteFile(damaged, []byte("{"), 0o644)
	os.Remove(viewFile(dir))
	code, _, errw := run("view", dir)
	if code != ExitOK || !strings.Contains(errw, "warning") || !strings.Contains(errw, "results.json") || !strings.Contains(errw, "damaged") {
		t.Errorf("damaged copy: exit %d %s", code, errw)
	}
	if b, _ := os.ReadFile(damaged); string(b) != "{" {
		t.Errorf("the damaged copy was changed: %q", b)
	}
	if got := queryJSON(t, dir, "status", "lending.loans"); got["status"] != "unknown" || got["counts"].(map[string]any)["pass"].(float64) != 0 {
		t.Errorf("with a damaged copy the evals are not unknown: %v", got)
	}
	// a query that finds the view stale builds it the same way
	os.Remove(viewFile(dir))
	if code, _, errw := run("query", dir, "status"); code != ExitOK || !strings.Contains(errw, "damaged") {
		t.Errorf("query with a damaged copy: exit %d %s", code, errw)
	}
	// loading a results file replaces the damaged copy
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatal(errw)
	}
	if got := queryJSON(t, dir, "status", "lending.loans"); got["status"] != "fail" {
		t.Errorf("after replacing the copy: %v", got)
	}
}

// A load that cannot finish changes nothing: the view is built first, and
// the copy of the results is replaced only after the view is in place.
func TestResultsFailedRebuildLeavesOldCopy(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	first := writeEvalsAndResults(t, dir, "")
	if code, _, errw := run("results", dir, first); code != ExitOK {
		t.Fatal(errw)
	}
	copyPath := filepath.Join(dir, store.Folder, store.ResultsFile)
	before, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	// a folder where the view should be makes the rename of the new view fail
	os.Remove(viewFile(dir))
	if err := os.MkdirAll(filepath.Join(viewFile(dir), "in-the-way"), 0o755); err != nil {
		t.Fatal(err)
	}
	doc, _ := readEvals(t, dir)
	second := saveJSON(t, filepath.Join(t.TempDir(), "r2.json"), map[string]any{
		"forma": "results", "version": 1, "graph": doc.Graph, "runner": "second",
		"results": []map[string]any{{"id": doc.Evals[0].ID, "status": "pass"}},
	})
	if code, out, errw := run("results", dir, second); code != ExitUsage || out != "" || errw == "" {
		t.Errorf("a failed rebuild: exit %d\n%s%s", code, out, errw)
	}
	after, err := os.ReadFile(copyPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Error("the failed load replaced the copy of the results")
	}
	if left, _ := filepath.Glob(filepath.Join(dir, store.Folder, ".forma-*")); len(left) != 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestStatusQueryUsage(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	if code, _, errw := run("query", dir, "status", "a", "b"); code != ExitUsage || !strings.Contains(errw, "usage: status [ending]") {
		t.Errorf("exit %d %s", code, errw)
	}
	if code, _, errw := run("query", dir, "status", "nothing-like-it"); code != ExitProblems || !strings.Contains(errw, "no node") {
		t.Errorf("exit %d %s", code, errw)
	}
	// the status is a query, not a command of its own
	if code, _, _ := run("status", t.TempDir()); code == ExitOK {
		t.Error("forma status is not a command")
	}
}

// A parked node and everything under it are left out of the eval data file,
// and the view still answers for them. The count forma evals prints is the
// file's.
func TestEvalsFileLeavesParkedNodesOut(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	const lending = "graph/SYS-01a27f54-e1b5-77bb-8785-15673a631e39/node.json"
	raw, err := os.ReadFile(filepath.Join(dir, lending))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["status"] = "parked"
	parked, _ := json.MarshalIndent(m, "", "  ")
	testutil.Write(t, dir, map[string]string{lending: string(parked) + "\n"})
	if code, _, errw := run("lint", dir); code != ExitOK {
		t.Fatalf("lint: exit %d\n%s", code, errw)
	}

	code, out, errw := run("evals", dir)
	if code != ExitOK || errw != "" {
		t.Fatalf("evals: exit %d\n%s%s", code, out, errw)
	}
	doc, _ := readEvals(t, dir)
	if want := fmt.Sprintf("%d evals", len(doc.Evals)); !strings.Contains(out, want) {
		t.Errorf("the count says %q, the file holds %d", strings.TrimSpace(out), len(doc.Evals))
	}
	if len(doc.Evals) == 0 || len(doc.Evals) >= 20 {
		t.Errorf("the file holds %d evals, want some of the 20 and not all", len(doc.Evals))
	}
	for _, e := range doc.Evals {
		if e.Name == "lending" || strings.HasPrefix(e.Name, "lending.") {
			t.Errorf("the file holds an eval of the parked %s", e.Name)
		}
	}

	// the view still answers for the parked node
	got := queryJSON(t, dir, "evals", "lending")["evals"].([]any)
	if len(got) == 0 {
		t.Error("the evals query is empty for the parked node")
	}
}
