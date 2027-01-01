package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGreen(t *testing.T) {
	p, _ := designProject(t)
	green := func(node string) (int, map[string]any) {
		t.Helper()
		code, out, errs := run("green", p.Dir, node, "--json")
		var answer map[string]any
		if err := json.Unmarshal([]byte(out), &answer); err != nil {
			t.Fatalf("green %s: %d %v %s %s", node, code, err, out, errs)
		}
		return code, answer
	}
	missing := func(answer map[string]any, what string) int {
		return len(answer["missing"].(map[string]any)[what].([]any))
	}
	code, answer := green("search")
	if code != ExitProblems || answer["green"] != false || missing(answer, "specs") != 1 {
		t.Fatalf("with no spec: %d %v", code, answer)
	}
	if code, _, errs := run("spec", p.Dir); code != ExitOK {
		t.Fatal(errs)
	}
	if code, answer := green("model"); code != ExitOK {
		t.Fatalf("model: %d %v", code, answer)
	}
	// A feature answers for the units it lands on: loans has no eval.
	if code, answer := green("borrow"); code != ExitProblems || missing(answer, "gaps") != 1 {
		t.Fatalf("borrow: %d %v", code, answer)
	}
	addDesignNode(t, p, "Q-01a27f54-f150-72c9-a144-000000000005", "question", "which",
		`,"status":"open","about":["`+searchID+`"],"options":["a","b"]`)
	if code, answer := green("borrow"); code != ExitProblems || missing(answer, "records") != 1 {
		t.Fatalf("a question about a unit of the feature: %d %v", code, answer)
	}
	spec := filepath.Join(p.Dir, "generated", "specs", "search.md")
	if err := os.WriteFile(spec, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out, _ := run("green", p.Dir, "search"); code != ExitProblems || !strings.Contains(out, "spec stale: generated/specs/search.md") || !strings.Contains(out, "judged gaps") {
		t.Fatalf("stale: %d %s", code, out)
	}
	if code, _, _ := run("green", p.Dir, "nothing"); code != ExitUsage {
		t.Fatalf("no such node: %d", code)
	}
	code, out, _ := run("green", "../../examples/graph/lending-desk", "lending-desk", "--json")
	var whole struct {
		Missing struct{ Records []struct{ Kind string } }
	}
	if err := json.Unmarshal([]byte(out), &whole); err != nil || code != ExitProblems || len(whole.Missing.Records) == 0 {
		t.Fatalf("open records: %d %v %s", code, err, out)
	}
}

func TestGreenOfTheWholeGraph(t *testing.T) {
	p, _ := designProject(t)
	whole := func(args ...string) (int, greenReport) {
		t.Helper()
		code, out, errs := run(append([]string{"green", "--json"}, args...)...)
		var answer greenReport
		if err := json.Unmarshal([]byte(out), &answer); err != nil {
			t.Fatalf("green %v: %d %v %s %s", args, code, err, out, errs)
		}
		return code, answer
	}
	code, a := whole(p.Dir)
	if code != ExitProblems || a.Green || a.Node != nil || a.Graph == "" || len(a.Missing.Specs) != 3 || len(a.Missing.Gaps) == 0 {
		t.Fatalf("%d %+v", code, a)
	}
	addDesignNode(t, p, "Q-01a27f54-f150-72c9-a144-000000000005", "question", "which",
		`,"status":"open","about":["`+modelID+`"],"options":["a","b"]`)
	mustRun(t, "spec", p.Dir)
	_, b := whole(p.Dir)
	if len(b.Missing.Specs) != 0 || len(b.Missing.Records) != 1 || b.Missing.Records[0].Name != "which" {
		t.Fatalf("%+v", b.Missing)
	}
	// The folder is the current one when none is named.
	t.Chdir(p.Dir)
	if _, c := whole(); c.Graph != b.Graph || c.Node != nil {
		t.Fatalf("%+v", c)
	}
	if code, out, _ := run("green"); code != ExitProblems || !strings.HasPrefix(out, "the graph is not green:\n") {
		t.Fatalf("%d %s", code, out)
	}
	if _, d := whole("model"); d.Node == nil || d.Node.Name != "model" {
		t.Fatalf("a node of the current folder: %+v", d)
	}

	// A name that is also a folder with a graph is the folder; with the folder
	// given too, it is the node.
	if err := os.CopyFS(filepath.Join(p.Dir, "model", "graph"), os.DirFS(filepath.Join(p.Dir, "graph"))); err != nil {
		t.Fatal(err)
	}
	if _, e := whole("model"); e.Node != nil {
		t.Fatalf("the folder: %+v", e.Node)
	}
	if _, f := whole(".", "model"); f.Node == nil || f.Node.Name != "model" {
		t.Fatalf("the node: %+v", f.Node)
	}
}

// No library of patterns is built, so no node can be given one: a node that
// follows none is still warned of and does not keep the design from being green.
func TestGreenDoesNotCountANodeWithNoPattern(t *testing.T) {
	p, _ := designProject(t)
	const id = "LIB-01a27f54-f150-72c9-a144-000000000006"
	addDesignNode(t, p, id, "library", "plain", `,"invariants":["It is plain."]`)
	replaceIn(t, filepath.Join(p.Dir, "graph", id, "node.json"), `,"pattern":{"name":"plain","version":"1"}`, "")
	mustRun(t, "spec", p.Dir)
	if out := mustRun(t, "lint", p.Dir); !strings.Contains(out, "no-pattern") {
		t.Fatalf("lint: %s", out)
	}
	if code, out, _ := run("green", p.Dir, "plain"); code != ExitOK {
		t.Fatalf("%d %s", code, out)
	}
}
