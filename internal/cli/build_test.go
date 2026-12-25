package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
)

const (
	modelID   = "DM-01a27f54-e1bd-77ff-b96b-000000000001"
	searchID  = "LIB-01a27f54-e1bd-7800-a951-000000000002"
	loansID   = "SVC-01a27f54-f150-72c7-b4e4-000000000003"
	featureID = "FEAT-01a27f54-f150-72c8-a144-000000000004"
)

// addBuildNode writes a node of the project's graph, a child of its product.
func addBuildNode(t *testing.T, p project.Project, id, kind, name, more string) {
	t.Helper()
	products, err := filepath.Glob(filepath.Join(p.Dir, "graph", "PROD-*"))
	if err != nil || len(products) != 1 {
		t.Fatal(products, err)
	}
	dir := filepath.Join(p.Dir, "graph", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	head := fmt.Sprintf(`{"forma":"node","version":1,"id":%q,"kind":%q,"name":%q`, id, kind, name)
	switch kind {
	case "question":
		head += fmt.Sprintf(`,"parent":%q,"intent":"It asks.","files":[],"undo":"cheap"`, filepath.Base(products[0]))
	case "feature":
		head += fmt.Sprintf(`,"parent":%q,"intent":"It is %s.","files":[]`, filepath.Base(products[0]), name)
	default:
		head += fmt.Sprintf(`,"parent":%q,"intent":"It is %s.","files":[],"pattern":{"name":"plain","version":"1"}`, filepath.Base(products[0]), name)
	}
	if err := os.WriteFile(filepath.Join(dir, "node.json"), []byte(head+more+"}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// searchVerdicts is what a judge says of the two judged evals of search.
const searchVerdicts = `[{"id":"` + searchID + `:invariant:1","status":"pass","evidence":["a:1"]},
	{"id":"` + searchID + `:contract:` + modelID + `","status":"pass","evidence":["a:2"]}]`

// buildProject is a project of one repository with three units: search
// requires model and loans requires search, and a feature lands on search and
// loans.
func buildProject(t *testing.T) (project.Project, string) {
	t.Helper()
	h, _ := projectSetup(t)
	code := filepath.Join(realDir(t), "desk")
	gitIn(t, realDir(t), "init", "-q", code)
	gitIn(t, code, "commit", "-qm", "start", "--allow-empty")
	p, err := h.Create(code, "desk", "")
	if err != nil {
		t.Fatal(err)
	}
	node := func(id, kind, name, more string) {
		t.Helper()
		addBuildNode(t, p, id, kind, name, more)
	}
	node(modelID, "data-model", "model", ",\"exposes\":[{\"names\":[\"Book\"]}],\"invariants\":[\"`test -f model.txt` succeeds\"]")
	node(searchID, "library", "search", `,"requires":[{"node":"`+modelID+`","uses":[{"name":"Book"}]}],"exposes":[{"names":["find"]}],"invariants":["Search never writes."]`)
	node(loansID, "service", "loans", `,"requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]}],"exposes":[{"names":["lend"]}]`)
	node(featureID, "feature", "borrow", `,"audience":"product","requires":[{"node":"`+searchID+`","uses":[{"name":"find"}]},{"node":"`+loansID+`","uses":[{"name":"lend"}]}],"accept":[{"name":"A loan is made.","given":["a book"],"when":["it is borrowed"],"then":["there is a loan"]}]`)
	if exit, out, errs := run("lint", p.Dir); exit != ExitOK {
		t.Fatalf("lint: %s%s", out, errs)
	}
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "graph")
	return p, code
}

func buildStepRun(t *testing.T, input string, args ...string) map[string]any {
	t.Helper()
	old := stdin
	stdin = strings.NewReader(input)
	defer func() { stdin = old }()
	code, out, errs := run(append([]string{"build-step"}, args...)...)
	if code != ExitOK {
		t.Fatalf("build-step %v: exit %d: %s", args, code, errs)
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("build-step %v: %v: %s", args, err, out)
	}
	return answer
}

func refusedAs(t *testing.T, answer map[string]any, kind string) {
	t.Helper()
	if answer["refused"] != kind {
		t.Fatalf("got %v, want a refusal of kind %s", answer, kind)
	}
}

// planned is the waves of a plan, as names.
func planned(plan map[string]any) string {
	var waves []string
	list, _ := plan["waves"].([]any)
	for _, w := range list {
		var names []string
		for _, u := range w.([]any) {
			names = append(names, u.(map[string]any)["unit"].(string))
		}
		waves = append(waves, strings.Join(names, " "))
	}
	return strings.Join(waves, ", ")
}

// built runs the steps of one unit up to its commit: the builder writes file.
func buildUnit(t *testing.T, id, graph, branch, base, unit, file, verdicts string) (map[string]any, []string) {
	t.Helper()
	at := []string{id, "--unit", unit, "--graph", graph, "--branch", branch}
	step := func(input, what string, more ...string) map[string]any {
		return buildStepRun(t, input, append(append([]string{what}, at...), more...)...)
	}
	ready := step("", "prepare", "--base", base)
	if ready["worktree"] == nil {
		t.Fatalf("prepare: %v", ready)
	}
	worktree, tip := ready["worktree"].(string), ready["tip"].(string)
	if err := os.WriteFile(filepath.Join(worktree, file), []byte(unit+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if again := step("", "prepare", "--base", base); again["tip"] != tip {
		t.Fatalf("prepare again: %v", again)
	}
	taken := step("", "take")
	if taken["base"] != tip {
		t.Fatalf("take: %v", taken)
	}
	tree := taken["tree"].(string)
	checked := step("", "check", "--base", tip, "--tree", tree)
	outcomes, err := json.Marshal(map[string]any{"commands": checked["results"], "verdicts": json.RawMessage(verdicts)})
	if err != nil {
		t.Fatal(err)
	}
	commit := []string{"--base", tip, "--tree", tree}
	return step(string(outcomes), "commit", commit...), append([]string{string(outcomes)}, commit...)
}

func TestBuildStepsCommitOnceAndRecordOnlyWhatIsThere(t *testing.T) {
	p, code := buildProject(t)
	head := gitIn(t, code, "rev-parse", "HEAD")
	plan := buildStepRun(t, "", "plan", p.ID)
	if got := planned(plan); got != "model, search, loans" {
		t.Fatalf("plan: %q %v", got, plan)
	}
	if s := plan["summary"].(string); !strings.Contains(s, "  test -f model.txt") || !strings.Contains(s, "new branch forma/build-1") {
		t.Fatalf("summary: %s", s)
	}
	if refs := gitIn(t, code, "for-each-ref", "--format=%(refname)"); strings.Contains(refs, "forma") {
		t.Fatalf("plan wrote: %s", refs)
	}
	graph, branch := plan["graph"].(string), plan["branch"].(string)
	base := plan["repositories"].([]any)[0].(map[string]any)["base"].(string)

	// A feature's accept line is one unit's: the last it lands on.
	unit := buildStepRun(t, "", "unit", p.ID, "--unit", "loans", "--graph", graph)
	if s := unit["spec"].(string); !strings.Contains(s, "# loans") {
		t.Fatalf("spec: %s", s)
	}
	accept := featureID + ":accept:1"
	evals := func(name string) string {
		b, _ := json.Marshal(buildStepRun(t, "", "unit", p.ID, "--unit", name, "--graph", graph)["unit"].(map[string]any)["evals"])
		return string(b)
	}
	if !strings.Contains(evals("loans"), accept) || strings.Contains(evals("search"), accept) {
		t.Fatalf("who owns %s: %s / %s", accept, evals("search"), evals("loans"))
	}

	// A unit whose command fails is not committed.
	failed, _ := buildUnit(t, p.ID, graph, branch, base, "model", "wrong.txt", `[]`)
	refusedAs(t, failed, "failed")
	buildStepRun(t, "", "clean", p.ID, "--branch", branch)
	// Nor is one that requires a unit that is not built.
	early, _ := buildUnit(t, p.ID, graph, branch, base, "search", "search.txt",
		searchVerdicts)
	refusedAs(t, early, "waits")
	buildStepRun(t, "", "clean", p.ID, "--branch", branch)

	made, again := buildUnit(t, p.ID, graph, branch, base, "model", "model.txt", `[]`)
	if made["already"] != false {
		t.Fatalf("commit: %v", made)
	}
	second := buildStepRun(t, again[0], append([]string{"commit", p.ID, "--unit", "model", "--graph", graph, "--branch", branch}, again[1:]...)...)
	if second["already"] != true || second["commit"] != made["commit"] {
		t.Fatalf("committed twice: %v", second)
	}
	message := gitIn(t, code, "log", "-1", "--format=%B", branch)
	for _, want := range []string{"Build: model", "Forma-Unit: " + modelID, "Forma-Key: ", "Forma-Eval: " + modelID + ":invariant:1 pass"} {
		if !strings.Contains(message, want) {
			t.Fatalf("message: %s", message)
		}
	}
	if gitIn(t, code, "rev-parse", "HEAD") != head || gitIn(t, code, "status", "--porcelain", "--ignored") != "" {
		t.Fatal("the person's checkout changed")
	}

	failure := `{"results":[{"id":"` + searchID + `:invariant:1","status":"fail","detail":"it writes"},
		{"id":"` + accept + `","status":"pass"}]}`
	for range 2 {
		recorded := buildStepRun(t, failure, "record", p.ID, "--graph", graph, "--branch", branch)
		// The pass that no commit holds is not taken. The feature's contracts
		// are of no unit, and are skipped.
		if recorded["loaded"] != 4.0 || recorded["pass"] != 1.0 || recorded["fail"] != 1.0 || recorded["skip"] != 2.0 {
			t.Fatalf("record: %v", recorded)
		}
	}

	removed := buildStepRun(t, "", "clean", p.ID, "--branch", branch)
	if len(removed["removed"].([]any)) != 1 || strings.Count(gitIn(t, code, "worktree", "list"), "\n") != 1 {
		t.Fatalf("clean: %v", removed)
	}
	buildStepRun(t, "", "clean", p.ID, "--branch", branch)

	// The next build goes on from the branch, and builds only what is left.
	next := buildStepRun(t, "", "plan", p.ID)
	from := next["repositories"].([]any)[0].(map[string]any)["from"]
	if planned(next) != "search, loans" || next["branch"] != "forma/build-2" || from != "forma/build-1" {
		t.Fatalf("next: %v", next)
	}
	only := buildStepRun(t, "", "plan", p.ID, "--node", "model")
	if planned(only) != "" || !strings.HasPrefix(only["summary"].(string), "Nothing to build") {
		t.Fatalf("model only: %v", only)
	}
	if got := planned(buildStepRun(t, "", "plan", p.ID, "--node", "borrow")); got != "search, loans" {
		t.Fatalf("a feature: %s", got)
	}
	// A branch the checkout has moved past is not gone on from, and said so.
	gitIn(t, code, "commit", "-qm", "mine", "--allow-empty")
	moved := buildStepRun(t, "", "plan", p.ID)
	if planned(moved) != "model, search, loans" || !strings.Contains(moved["summary"].(string), "forma/build-1 is not merged") {
		t.Fatalf("after the checkout moved: %v", moved)
	}
	// A branch that is gone holds nothing: the unit was never built.
	gitIn(t, code, "branch", "-q", "-D", branch)
	if got := planned(buildStepRun(t, "", "plan", p.ID)); got != "model, search, loans" {
		t.Fatalf("after the branch is gone: %s", got)
	}
}

func TestBuildStepRefusals(t *testing.T) {
	p, code := buildProject(t)
	plan := buildStepRun(t, "", "plan", p.ID)
	graph, branch := plan["graph"].(string), plan["branch"].(string)
	base := plan["repositories"].([]any)[0].(map[string]any)["base"].(string)
	prepare := []string{"prepare", p.ID, "--unit", "model", "--graph", graph, "--branch", branch, "--base", base}
	refusedAs(t, buildStepRun(t, "", "plan", p.ID, "--node", "nothing"), "node")

	mine := filepath.Join(code, "mine.txt")
	if err := os.WriteFile(mine, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refusedAs(t, buildStepRun(t, "", "plan", p.ID), "dirty")
	refusedAs(t, buildStepRun(t, "", prepare...), "dirty")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}

	// The person's own branch is never written.
	if exit, _, errs := run("build-step", "prepare", p.ID, "--unit", "model", "--graph", graph, "--branch", "main", "--base", base); exit != ExitUsage {
		t.Fatalf("a branch of the person's: %d %s", exit, errs)
	}
	gitIn(t, code, "checkout", "-q", "-b", branch)
	refusedAs(t, buildStepRun(t, "", prepare...), "branch")
	gitIn(t, code, "checkout", "-q", "-")
	gitIn(t, code, "branch", "-q", "-d", branch)

	// A turn's reply writes inside the unit's worktree and nowhere else.
	if ready := buildStepRun(t, "", prepare...); ready["worktree"] == nil {
		t.Fatal(ready)
	}
	worktree := buildStepRun(t, "", prepare...)["worktree"].(string)
	if err := os.Symlink(code, filepath.Join(worktree, "out")); err != nil {
		t.Fatal(err)
	}
	at := []string{p.ID, "--unit", "model", "--graph", graph, "--branch", branch}
	written := buildStepRun(t, `{"write":[{"path":"../x","content":"x"},{"path":"/tmp/x","content":"x"},{"path":".git","content":"x"},
		{"path":"a/.GIT/config","content":"x"},{"path":"out/mine","content":"x"},{"path":"sub/model.txt","content":"m\n"}]}`,
		append([]string{"write"}, at...)...)
	if n := len(written["not_written"].([]any)); n != 5 {
		t.Fatalf("write: %v", written)
	}
	if status := gitIn(t, code, "status", "--porcelain", "--ignored"); status != "" {
		t.Fatalf("written into the checkout: %s", status)
	}
	task := buildStepRun(t, `{"open":["sub/model.txt","out","nothing"],"failures":"it failed"}`, append([]string{"look"}, at...)...)["task"].(string)
	for _, want := range []string{`"task":"build"`, `"path":"sub/model.txt","content":"m\n"`, `"path":"out","missing":"it is no regular file"`,
		`"path":"nothing","missing":"there is no such file"`, `"failures":"it failed"`, "# model"} {
		if !strings.Contains(task, want) {
			t.Fatalf("no %s in the builder's task: %s", want, task)
		}
	}
	if strings.Contains(task, `"evals"`) {
		t.Fatalf("the builder is given the judge's evals: %s", task)
	}
	judged := buildStepRun(t, `{"open":[]}`, "look", p.ID, "--unit", "search", "--graph", graph, "--branch", branch, "--judge")
	refusedAs(t, judged, "worktree")
	removed := buildStepRun(t, "", "clean", p.ID)
	if len(removed["removed"].([]any)) != 1 || strings.Count(gitIn(t, code, "worktree", "list"), "\n") != 1 {
		t.Fatalf("clean: %v", removed)
	}

	// Two units that write one file differently do not merge.
	if _, again := buildUnit(t, p.ID, graph, branch, base, "model", "model.txt", `[]`); again == nil {
		t.Fatal("no commit")
	}
	buildStepRun(t, "", "clean", p.ID, "--branch", branch)
	other := []string{p.ID, "--unit", "search", "--graph", graph, "--branch", branch}
	ready := buildStepRun(t, "", append([]string{"prepare", "--base", base}, other...)...)
	// As if it had been prepared before the other unit was committed.
	gitIn(t, ready["worktree"].(string), "checkout", "-q", "--detach", base)
	buildStepRun(t, `{"write":[{"path":"model.txt","content":"another\n"}]}`, append([]string{"write"}, other...)...)
	clash := buildStepRun(t, "", append([]string{"take"}, other...)...)
	verdict := `{"verdicts":` + searchVerdicts + `}`
	refusedAs(t, buildStepRun(t, verdict, "commit", p.ID, "--unit", "search", "--graph", graph, "--branch", branch, "--base", base, "--tree", clash["tree"].(string)), "conflict")

	// A graph that changed since the plan is noticed before writing.
	nodes := filepath.Join(p.Dir, "graph", loansID, "node.json")
	src, err := os.ReadFile(nodes)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(nodes, []byte(strings.Replace(string(src), "It is loans.", "It lends.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	refusedAs(t, buildStepRun(t, "", prepare...), "graph-changed")
	refusedAs(t, buildStepRun(t, `{}`, "record", p.ID, "--graph", graph, "--branch", branch), "graph-changed")
	refusedAs(t, buildStepRun(t, "", "plan", p.ID), "uncommitted")
}

func TestGreen(t *testing.T) {
	p, _ := buildProject(t)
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
	addBuildNode(t, p, "Q-01a27f54-f150-72c9-a144-000000000005", "question", "which",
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
