package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func run(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestValidateExitCodes(t *testing.T) {
	if code, out, _ := run("validate", "../../examples/intent-maps/tic-tac-toe"); code != ExitOK || !strings.Contains(out, "0 errors") {
		t.Errorf("tic-tac-toe: exit %d\n%s", code, out)
	}
	code, out, _ := run("validate", "--json", "../validate/testdata/violations")
	if code != ExitProblems {
		t.Errorf("violations: exit %d", code)
	}
	var res struct {
		Problems []struct {
			File   string `json:"file"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
			Code   string `json:"code"`
		} `json:"problems"`
		Parked []struct{ Feature string } `json:"parked"`
		OK     bool                       `json:"ok"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if res.OK || len(res.Problems) != 9 || len(res.Parked) != 1 || res.Parked[0].Feature != "share-link" {
		t.Errorf("unexpected JSON result: %+v", res)
	}
	for _, p := range res.Problems {
		if p.File == "" || p.Line == 0 || p.Column == 0 {
			t.Errorf("problem without a position: %+v", p)
		}
	}
	if code, _, _ := run("validate", "no/such/dir"); code != ExitUsage {
		t.Errorf("missing folder: exit %d", code)
	}
	if code, _, _ := run("nope"); code != ExitUsage {
		t.Errorf("unknown command: exit %d", code)
	}
}

func TestFmt(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "features.kdl")
	os.WriteFile(path, []byte("feature \"f\" {\n  in \"a\"\n  accept \"x\"\n}\n"), 0o644)
	if code, out, _ := run("fmt", "--check", dir); code != ExitProblems || !strings.Contains(out, path) {
		t.Errorf("--check: exit %d\n%s", code, out)
	}
	if code, out, _ := run("fmt", dir); code != ExitOK || !strings.Contains(out, "assigned id f.1") {
		t.Errorf("fmt: exit %d\n%s", code, out)
	}
	got, _ := os.ReadFile(path)
	if want := "feature \"f\" {\n    in \"a\"\n    accept \"x\" id=\"f.1\"\n}\n"; string(got) != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if code, _, _ := run("fmt", "--check", dir); code != ExitOK {
		t.Errorf("--check after fmt: exit %d", code)
	}
}

func TestPartitionCommand(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"intent/map.kdl", "intent/features.kdl", "targets/terminal-c.kdl", "targets/web.kdl"} {
		b, err := os.ReadFile(filepath.Join("../../examples/intent-maps/tic-tac-toe", f))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	if code, _, errw := run("partition", dir); code != ExitUsage || !strings.Contains(errw, "--for") {
		t.Errorf("two targets and no --for: exit %d %s", code, errw)
	}
	code, out, _ := run("partition", dir, "--for", "terminal-c")
	if code != ExitOK || !strings.Contains(out, "6 units") || !strings.Contains(out, "6 units need cases") {
		t.Fatalf("partition: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "partition", "terminal-c.prompts", "place-mark.md")); err != nil {
		t.Errorf("no prompt bundle: %v", err)
	}
	if code, _, _ := run("partition", dir, "--for", "terminal-c", "--check"); code != ExitOK {
		t.Errorf("--check after partition: exit %d", code)
	}
	if code, out, _ := run("validate", dir); code != ExitOK {
		t.Errorf("validate with a fresh partition: exit %d\n%s", code, out)
	}
	features := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(features)
	os.WriteFile(features, []byte(strings.Replace(string(b), "turn passes", "turn moves on", 1)), 0o644)
	if code, out, _ := run("validate", dir); code != ExitProblems || !strings.Contains(out, "stale-partition") {
		t.Errorf("validate with a stale partition: exit %d\n%s", code, out)
	}
}

func TestProjectCommand(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"intent/map.kdl", "intent/features.kdl", "targets/terminal-c.kdl"} {
		b, _ := os.ReadFile(filepath.Join("../../examples/intent-maps/tic-tac-toe", f))
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitUsage || !strings.Contains(errw, "forma partition") {
		t.Errorf("no partition yet: exit %d %s", code, errw)
	}
	run("partition", dir)
	code, out, errw := run("project", dir, "--shape", "spec-kit")
	if code != ExitOK || !strings.Contains(out, "wrote 19 files") {
		t.Fatalf("project: exit %d\n%s%s", code, out, errw)
	}
	if code, _, errw := run("project", dir, "--shape", "nope"); code != ExitUsage || !strings.Contains(errw, "spec-kit, openspec") {
		t.Errorf("unknown shape: exit %d %s", code, errw)
	}
	features := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(features)
	os.WriteFile(features, []byte(strings.Replace(string(b), "turn passes", "turn moves on", 1)), 0o644)
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitProblems || !strings.Contains(errw, "stale-partition") {
		t.Errorf("stale partition: exit %d %s", code, errw)
	}
	os.WriteFile(features, append([]byte("draft\n"), b...), 0o644)
	if code, _, errw := run("project", dir, "--shape", "spec-kit"); code != ExitProblems || !strings.Contains(errw, "draft") {
		t.Errorf("draft map: exit %d %s", code, errw)
	}
}

func copyExample(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"intent/map.kdl", "intent/features.kdl", "targets/terminal-c.kdl"} {
		b, err := os.ReadFile(filepath.Join("../../examples/intent-maps/tic-tac-toe", f))
		if err != nil {
			t.Fatal(err)
		}
		os.MkdirAll(filepath.Dir(filepath.Join(dir, f)), 0o755)
		os.WriteFile(filepath.Join(dir, f), b, 0o644)
	}
	return dir
}

const tree = "../boundary/testdata/ttt-c"

func TestCheckCommand(t *testing.T) {
	dir := copyExample(t)
	if code, _, errw := run("check", dir); code != ExitUsage || !strings.Contains(errw, "--code") {
		t.Errorf("no --code: exit %d %s", code, errw)
	}
	code, out, errw := run("check", dir, "--code", tree)
	if code != ExitProblems || !strings.Contains(out, "[undeclared-import]") || !strings.Contains(out, "recorded the surface of 1 frozen interface") {
		t.Errorf("check: exit %d\n%s%s", code, out, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, "partition", "terminal-c.frozen.kdl")); err != nil {
		t.Errorf("no frozen snapshot: %v", err)
	}
	code, out, _ = run("check", dir, "--code", tree, "--json")
	if code != ExitProblems || !strings.Contains(out, `"code": "undeclared-import"`) || strings.Contains(out, "recorded") {
		t.Errorf("check --json: exit %d\n%s", code, out)
	}
}

func TestDiagramCommand(t *testing.T) {
	dir := copyExample(t)
	code, out, _ := run("diagram", dir, "--code", tree)
	if code != ExitOK || !strings.Contains(out, "undeclared") {
		t.Errorf("diagram: exit %d\n%s", code, out)
	}
	code, out, _ = run("diagram", dir, "--of", "features", "--format", "dot")
	if code != ExitOK || !strings.HasPrefix(out, "digraph features") || strings.Contains(out, "keyboard") {
		t.Errorf("features without a target: exit %d\n%s", code, out)
	}
	if code, _, _ := run("diagram", dir, "--format", "svg"); code != ExitUsage {
		t.Errorf("an unknown format: exit %d", code)
	}
}

func TestStatusGraphTrace(t *testing.T) {
	dir := copyExample(t)
	if code, out, _ := run("status", dir); code != ExitProblems || !strings.Contains(out, "partition-missing") {
		t.Errorf("status before partition: exit %d\n%s", code, out)
	}
	run("partition", dir)
	run("project", dir, "--shape", "spec-kit")
	if code, out, _ := run("status", dir); code != ExitOK || !strings.Contains(out, "prose-pending") {
		t.Errorf("status after project: exit %d\n%s", code, out)
	}
	graphFile := filepath.Join(t.TempDir(), "graph.json")
	if code, out, errw := run("graph", dir, "--out", graphFile); code != ExitOK {
		t.Errorf("graph: exit %d %s%s", code, out, errw)
	}
	b, _ := os.ReadFile(graphFile)
	if !strings.Contains(string(b), `"status": "current"`) {
		t.Errorf("graph: no current unit:\n%.400s", b)
	}
	code, out, _ := run("trace", dir, "place-mark.2", "board.inv1")
	if code != ExitOK || !strings.Contains(out, "unit  terminal-c: place-mark") || !strings.Contains(out, "place-mark/spec.md") || !strings.Contains(out, "unit  terminal-c: board") {
		t.Errorf("trace: exit %d\n%s", code, out)
	}
	if code, _, errw := run("trace", dir, "nope.1"); code != ExitUsage || !strings.Contains(errw, "nope.1") {
		t.Errorf("an unknown id: exit %d %s", code, errw)
	}
	src := t.TempDir()
	os.MkdirAll(filepath.Join(src, "tests"), 0o755)
	os.WriteFile(filepath.Join(src, "tests", "test_rules.c"), []byte("void test_place_mark_2(void) {}\n"), 0o644)
	code, out, _ = run("trace", dir, "--missing", "--code", src)
	if code != ExitProblems || strings.Contains(out, "place-mark.2 ") || !strings.Contains(out, "17 of 18 rules have no test") {
		t.Errorf("trace --missing: exit %d\n%s", code, out)
	}
	code, out, _ = run("trace", dir, "--missing", "--code", src, "--for", "terminal-c")
	if code != ExitProblems || strings.Contains(out, "click-pick") || !strings.Contains(out, "of 18 rules have no test") {
		t.Errorf("trace --missing --for terminal-c: exit %d\n%s", code, out)
	}
	if code, _, errw := run("trace", dir, "--missing", "--for", "nope"); code == ExitOK {
		t.Errorf("an unknown target: exit %d %s", code, errw)
	}
}

func TestDiffCommand(t *testing.T) {
	dir := copyExample(t)
	old := filepath.Join(t.TempDir(), "intent")
	os.MkdirAll(old, 0o755)
	for _, f := range []string{"map.kdl", "features.kdl"} {
		b, _ := os.ReadFile(filepath.Join(dir, "intent", f))
		os.WriteFile(filepath.Join(old, f), b, 0o644)
	}
	if code, out, _ := run("diff", dir, "--from", old); code != ExitOK || !strings.Contains(out, "0 changes") {
		t.Errorf("no change: exit %d\n%s", code, out)
	}
	f := filepath.Join(dir, "intent", "features.kdl")
	b, _ := os.ReadFile(f)
	os.WriteFile(f, []byte(strings.Replace(string(b), "the turn does not pass", "the turn stays", 1)), 0o644)
	code, out, _ := run("diff", dir, "--from", old)
	if code != ExitOK || !strings.Contains(out, "changed  rule      place-mark.2") || !strings.Contains(out, "units to regenerate for terminal-c: place-mark") {
		t.Errorf("a changed rule: exit %d\n%s", code, out)
	}
	if code, _, _ := run("diff", dir); code != ExitUsage {
		t.Errorf("no earlier version: exit %d", code)
	}
	if code, out, _ := run("diff", dir, "--empty", "--json"); code != ExitOK || !strings.Contains(out, `"kind": "added"`) {
		t.Errorf("from empty: exit %d\n%.300s", code, out)
	}
}

func TestExtractCommand(t *testing.T) {
	out := filepath.Join(t.TempDir(), "map.kdl")
	code, stdout, errw := run("extract", "--code", tree, "--language", "C", "--under", "src", "--system", "ttt", "--out", out)
	if code != ExitOK || !strings.Contains(stdout, "drafted 4 domains on 4 levels") {
		t.Errorf("extract: exit %d\n%s%s", code, stdout, errw)
	}
	b, _ := os.ReadFile(out)
	if !strings.Contains(string(b), "draft\nsystem \"ttt\"") {
		t.Errorf("the draft:\n%s", b)
	}
	if code, _, _ := run("extract", "--code", tree, "--language", "Rust"); code != ExitUsage {
		t.Errorf("an unknown language: exit %d", code)
	}
}

func TestScoreCommand(t *testing.T) {
	dir := copyExample(t)
	run("partition", dir)
	run("project", dir, "--shape", "spec-kit")
	results := filepath.Join(t.TempDir(), "results.xml")
	os.WriteFile(results, []byte(`<testsuite><testcase name="test_place_mark_1"/><testcase name="test_place_mark_2"><failure/></testcase></testsuite>`), 0o644)
	code, out, errw := run("score", dir, "--shape", "spec-kit", "--run", "code="+tree+",results="+results+",tokens=1200,seconds=30", "--run", "code="+tree+",results="+results+",tokens=1800,seconds=50")
	if code != ExitOK || !strings.Contains(out, "1/") || !strings.Contains(out, "spread across runs") || !strings.Contains(out, "tokens               min 1200") {
		t.Errorf("score: exit %d\n%s%s", code, out, errw)
	}
	code, out, _ = run("score", dir, "--shape", "spec-kit", "--json", "--run", "code="+tree+",results="+results)
	if code != ExitOK || !strings.Contains(out, `"boundary_violations": 1`) || !strings.Contains(out, `"tokens": -1`) {
		t.Errorf("score --json: exit %d\n%s", code, out)
	}
	if code, _, _ := run("score", dir, "--shape", "openspec", "--run", "code=x,results=y"); code != ExitUsage {
		t.Errorf("a shape never projected: exit %d", code)
	}
}
