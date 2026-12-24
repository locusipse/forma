package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/etui-go"

	"github.com/locusipse/forma/internal/centurion"
	"github.com/locusipse/forma/internal/project"
)

const (
	shelfID = "LIB-01a27f54-f150-72ca-a144-000000000006"
	lateID  = "LIB-01a27f54-f150-72cb-a144-000000000007"
)

// A building drives the steps of one build of buildProject, with more units.
type building struct {
	t                   *testing.T
	p                   project.Project
	code, graph, branch string
	base                string
}

func newBuilding(t *testing.T, more func(project.Project), planArgs ...string) *building {
	t.Helper()
	p, code := buildProject(t)
	if more != nil {
		more(p)
		if exit, out, errs := run("lint", p.Dir); exit != ExitOK {
			t.Fatalf("lint: %s%s", out, errs)
		}
		gitIn(t, p.Dir, "add", "-A")
		gitIn(t, p.Dir, "commit", "-qm", "more")
	}
	plan := buildStepRun(t, "", append([]string{"plan", p.ID}, planArgs...)...)
	return &building{t, p, code, plan["graph"].(string), plan["branch"].(string),
		plan["repositories"].([]any)[0].(map[string]any)["base"].(string)}
}

func (b *building) step(input, what, unit string, more ...string) map[string]any {
	b.t.Helper()
	at := []string{what, b.p.ID, "--unit", unit, "--graph", b.graph, "--branch", b.branch}
	return buildStepRun(b.t, input, append(at, more...)...)
}

// A tried is a unit's work, checked and not yet committed.
type tried struct {
	b        *building
	unit     string
	outcomes string
	at       []string
}

// try writes files, removes those with no content, and checks the unit.
func (b *building) try(unit string, files map[string]string, verdicts string) tried {
	b.t.Helper()
	ready := b.step("", "prepare", unit, "--base", b.base)
	worktree := ready["worktree"].(string)
	for name, content := range files {
		path := filepath.Join(worktree, name)
		var err error
		if content == "" {
			err = os.Remove(path)
		} else if err = os.MkdirAll(filepath.Dir(path), 0o755); err == nil {
			err = os.WriteFile(path, []byte(content), 0o644)
		}
		if err != nil {
			b.t.Fatal(err)
		}
	}
	taken := b.step("", "take", unit)
	at := []string{"--base", taken["base"].(string), "--tree", taken["tree"].(string)}
	checked := b.step("", "check", unit, at...)
	outcomes, err := json.Marshal(map[string]any{"commands": checked["results"], "checked": checked["checked"], "verdicts": json.RawMessage(verdicts)})
	if err != nil {
		b.t.Fatal(err)
	}
	return tried{b, unit, string(outcomes), at}
}

func (w tried) commit() map[string]any {
	w.b.t.Helper()
	return w.b.step(w.outcomes, "commit", w.unit, w.at...)
}

func (b *building) built(unit string, files map[string]string, verdicts string) {
	b.t.Helper()
	if made := b.try(unit, files, verdicts).commit(); made["commit"] == nil {
		b.t.Fatalf("%s: %v", unit, made)
	}
}

// statuses records the build and gives the loaded results by eval ID.
func (b *building) statuses() map[string]string {
	b.t.Helper()
	buildStepRun(b.t, `{"results":[]}`, "record", b.p.ID, "--graph", b.graph, "--branch", b.branch)
	data, err := os.ReadFile(filepath.Join(b.p.Dir, ".forma", "results.json"))
	if err != nil {
		b.t.Fatal(err)
	}
	var loaded struct{ Results []struct{ ID, Status string } }
	if err := json.Unmarshal(data, &loaded); err != nil {
		b.t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range loaded.Results {
		out[r.ID] = r.Status
	}
	return out
}

func shelf(t *testing.T, eval string) func(project.Project) {
	return func(p project.Project) {
		addBuildNode(t, p, shelfID, "library", "shelf", `,"invariants":["`+"`"+eval+"`"+` succeeds"]`)
	}
}

func TestBuildResultsAreOfTheFinalCode(t *testing.T) {
	b := newBuilding(t, func(p project.Project) {
		shelf(t, "grep -q shelf shelf.txt")(p)
		addBuildNode(t, p, lateID, "library", "late", "")
	})
	b.built("shelf", map[string]string{"shelf.txt": "shelf\n"}, `[]`)
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	b.built("search", map[string]string{"search.txt": "find\n"}, searchVerdicts)
	before := b.statuses()
	if before[shelfID+":invariant:1"] != "pass" || before[searchID+":invariant:1"] != "pass" {
		t.Fatalf("before: %v", before)
	}
	b.built("late", map[string]string{"shelf.txt": "other\n", "model.txt": "changed\n"}, `[]`)
	after := b.statuses()
	// The command runs again on the branch; what the judge read has changed.
	if after[shelfID+":invariant:1"] != "fail" || after[searchID+":invariant:1"] != "skip" || after[modelID+":invariant:1"] != "pass" {
		t.Fatalf("after: %v", after)
	}
}

func TestBuildNoticesCodeThatIsGone(t *testing.T) {
	b := newBuilding(t, shelf(t, "test -f shelf.txt"))
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	// A unit that removes what another built is not committed.
	refusedAs(t, b.try("shelf", map[string]string{"shelf.txt": "s\n", "model.txt": ""}, `[]`).commit(), "undoes")

	// Nor is what a person reverted still built.
	gitIn(t, b.code, "merge", "-q", "--ff-only", b.branch)
	if got := planned(buildStepRun(t, "", "plan", b.p.ID, "--node", "model")); got != "" {
		t.Fatalf("merged: %q", got)
	}
	gitIn(t, b.code, "commit", "-qm", "gone", "--allow-empty")
	gitIn(t, b.code, "rm", "-q", "model.txt")
	gitIn(t, b.code, "commit", "-qm", "remove")
	plan := buildStepRun(t, "", "plan", b.p.ID, "--node", "model")
	if planned(plan) != "model" || !strings.Contains(plan["summary"].(string), "removed or reverted") {
		t.Fatalf("reverted: %v", plan)
	}
}

func TestBuildChecksAgainWhenTheBranchMoved(t *testing.T) {
	b := newBuilding(t, shelf(t, "test ! -e model.txt"))
	// shelf passes before model is there, and is committed after.
	work := b.try("shelf", map[string]string{"shelf.txt": "s\n"}, `[]`)
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	refused := work.commit()
	refusedAs(t, refused, "merged")
	if !strings.Contains(refused["why"].(string), "test ! -e model.txt") || len(refused["results"].([]any)) != 1 {
		t.Fatalf("refused: %v", refused)
	}
	if log := gitIn(t, b.code, "log", "--format=%s", b.branch); strings.Contains(log, "Build: shelf") {
		t.Fatalf("committed: %s", log)
	}
}

func TestBuildViewNamesAndHidden(t *testing.T) {
	b := newBuilding(t, nil)
	writeFile := func(name, content string) {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(filepath.Join(b.p.Dir, "graph", "placement.json"), `{"forma":"placement","version":1,"places":[
		{"node":"`+modelID+`","repository":"desk","path":"model/","language":"go"},{"node":"`+searchID+`","repository":"desk","path":"search/","language":"go"}]}`)
	gitIn(t, b.p.Dir, "add", "-A")
	gitIn(t, b.p.Dir, "commit", "-qm", "placed")
	plan := buildStepRun(t, "", "plan", b.p.ID)
	if plan["graph"] == nil {
		t.Fatal(plan)
	}
	b.graph = plan["graph"].(string)
	b.built("model", map[string]string{"model/model.go": "secret\n", "model.txt": "model\n"}, `[]`)
	b.step("", "prepare", "search", "--base", b.base)
	b.step(`{"write":[{"path":"search/café.txt","content":"au lait\n"}]}`, "write", "search")
	task := b.step(`{"open":["model/model.go"]}`, "look", "search")["task"].(string)
	for _, want := range []string{`"path":"search/café.txt","content":"au lait\n"`, `"path":"model/model.go","missing":"it is part of a unit`} {
		if !strings.Contains(task, want) {
			t.Fatalf("no %s in %s", want, task)
		}
	}
	if judged := b.step(`{"open":["model/model.go"]}`, "look", "search", "--judge")["task"].(string); !strings.Contains(judged, "secret") {
		t.Fatalf("the judge reads all: %s", judged)
	}
}

func TestBuildPlanAcrossRepositoriesAndAtTheGate(t *testing.T) {
	p, code := buildProject(t)
	second := filepath.Join(filepath.Dir(code), "two")
	gitIn(t, filepath.Dir(code), "init", "-q", second)
	gitIn(t, second, "commit", "-qm", "start", "--allow-empty")
	gitIn(t, second, "branch", "forma/build-3")
	h, err := project.DefaultHome()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Add(p.ID, second, "two"); err != nil {
		t.Fatal(err)
	}
	var places []string
	for _, id := range []string{modelID, searchID, loansID} {
		places = append(places, `{"node":"`+id+`","repository":"desk","path":"`+strings.ToLower(id[:3])+`/","language":"go"}`)
	}
	placement := filepath.Join(p.Dir, "graph", "placement.json")
	if err := os.WriteFile(placement, []byte(`{"forma":"placement","version":1,"places":[`+strings.Join(places, ",")+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "placed")
	// A branch name no repository holds, also one that this build does not write.
	if plan := buildStepRun(t, "", "plan", p.ID); plan["branch"] != "forma/build-4" {
		t.Fatalf("branch: %v", plan)
	}

}

func TestBuildGateShowsAllOrIsNotAsked(t *testing.T) {
	p, _ := buildProject(t)
	long := "`true " + strings.Repeat("a", 16000) + "` succeeds"
	addBuildNode(t, p, shelfID, "library", "shelf", `,"invariants":["`+long+`","`+"`rm -rf build`"+` succeeds"]`)
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "long")
	refusedAs(t, buildStepRun(t, "", "plan", p.ID), "too-large")
	if got := planned(buildStepRun(t, "", "plan", p.ID, "--node", "model")); got != "model" {
		t.Fatalf("a part of it: %q", got)
	}
}

const (
	bothID  = "FEAT-01a27f54-f150-72cc-a144-000000000008"
	smallID = "LIB-01a27f54-f150-72cd-a144-000000000009"
)

// pair adds two units that need nothing of each other, and a feature that lands
// on both with an accept line that needs the code of both.
func pair(t *testing.T) func(project.Project) {
	return func(p project.Project) {
		addBuildNode(t, p, shelfID, "library", "shelf", `,"exposes":[{"names":["put"]}]`)
		addBuildNode(t, p, lateID, "library", "late", `,"exposes":[{"names":["get"]}]`)
		addBuildNode(t, p, bothID, "feature", "both", `,"audience":"product","requires":[{"node":"`+shelfID+`","uses":[{"name":"put"}]},{"node":"`+lateID+`","uses":[{"name":"get"}]}],`+
			`"accept":[{"name":"Both are there.","given":["a"],"when":["b"],"then":["`+"`test -f shelf.txt`"+` succeeds","`+"`test -f late.txt`"+` succeeds"]}]`)
	}
}

func TestBuildAcceptLineWaitsForAllItNeeds(t *testing.T) {
	accept := bothID + ":accept:1"
	for _, order := range [][2]string{{"shelf", "late"}, {"late", "shelf"}} {
		first, second := order[0], order[1]
		b := newBuilding(t, pair(t))
		summary := buildStepRun(t, "", "plan", b.p.ID, "--node", first)["summary"].(string)
		if !strings.Contains(summary, accept+" needs "+second+", which this build does not build") {
			t.Fatalf("the gate does not say: %s", summary)
		}
		// The other is not built: the accept line is not held against this one.
		b.built(first, map[string]string{first + ".txt": "x\n"}, `[]`)
		// A skip, or, when its own unit is the one not built, no result.
		if got := b.statuses()[accept]; got != "skip" && got != "" {
			t.Fatalf("%s alone: %q", first, got)
		}
		// Once the other is there the line runs, whichever unit owns it.
		refused := b.try(second, map[string]string{"wrong.txt": "x\n"}, `[]`).commit()
		refusedAs(t, refused, "failed")
		b.step("", "prepare", second, "--base", b.base, "--fresh")
		b.built(second, map[string]string{second + ".txt": "x\n"}, `[]`)
		if got := b.statuses()[accept]; got != "pass" {
			t.Fatalf("%s then %s: %q", first, second, got)
		}
	}
}

func TestBuildJudgedPassIsOfTheCodeTheJudgeRead(t *testing.T) {
	invariant := searchID + ":invariant:1"
	// A sibling of the same wave changes, before the commit, what was judged.
	b := newBuilding(t, nil)
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	work := b.try("search", map[string]string{"search.txt": "find\n"}, searchVerdicts)
	other := filepath.Join(t.TempDir(), "w")
	gitIn(t, b.code, "worktree", "add", "-q", "--detach", other, b.branch)
	if err := os.WriteFile(filepath.Join(other, "model.txt"), []byte("UNSAFE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, other, "commit", "-qam", "a sibling")
	gitIn(t, b.code, "update-ref", "refs/heads/"+b.branch, strings.TrimSpace(gitIn(t, other, "rev-parse", "HEAD")))
	gitIn(t, b.code, "worktree", "remove", other)
	if made := work.commit(); made["commit"] == nil {
		t.Fatal(made)
	}
	if got := b.statuses()[invariant]; got != "skip" {
		t.Fatalf("changed before the commit: %q", got)
	}

	// A file that was under a unit's path before its build.
	b = newBuilding(t, shelf(t, "true"))
	if err := os.MkdirAll(filepath.Join(b.code, "search"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b.code, "search", "a.go"), []byte("safe\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, b.code, "add", "-A")
	gitIn(t, b.code, "commit", "-qm", "before")
	if err := os.WriteFile(filepath.Join(b.p.Dir, "graph", "placement.json"), []byte(`{"forma":"placement","version":1,"places":[
		{"node":"`+searchID+`","repository":"desk","path":"search/","language":"go"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, b.p.Dir, "add", "-A")
	gitIn(t, b.p.Dir, "commit", "-qm", "placed")
	plan := buildStepRun(t, "", "plan", b.p.ID)
	b.graph, b.base = plan["graph"].(string), plan["repositories"].([]any)[0].(map[string]any)["base"].(string)
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	b.built("search", map[string]string{"search/a_test.go": "test\n"}, searchVerdicts)
	if got := b.statuses()[invariant]; got != "pass" {
		t.Fatalf("placed: %q", got)
	}
	b.built("shelf", map[string]string{"search/a.go": "UNSAFE\n"}, `[]`)
	if got := b.statuses()[invariant]; got != "skip" {
		t.Fatalf("a file that was there before: %q", got)
	}
}

func TestBuildNoticesCodeOfAnEarlierBuild(t *testing.T) {
	b := newBuilding(t, shelf(t, "true"))
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	replan := func(intent string) {
		t.Helper()
		node := filepath.Join(b.p.Dir, "graph", modelID, "node.json")
		src, err := os.ReadFile(node)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(node, []byte(strings.Replace(string(src), `"intent":"`, `"intent":"`+intent+" ", 1)), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, b.p.Dir, "commit", "-qam", intent)
		plan := buildStepRun(t, "", "plan", b.p.ID)
		b.graph, b.branch = plan["graph"].(string), plan["branch"].(string)
		b.base = plan["repositories"].([]any)[0].(map[string]any)["base"].(string)
	}
	// The rebuild writes another file; what the first build wrote is still the
	// unit's.
	replan("First.")
	b.built("model", map[string]string{"notes.txt": "n\n"}, `[]`)
	refused := b.try("shelf", map[string]string{"shelf.txt": "s\n", "model.txt": ""}, `[]`).commit()
	refusedAs(t, refused, "undoes")

	// What a person removed before the unit was built again is not missed for
	// good.
	gitIn(t, b.code, "merge", "-q", "--ff-only", b.branch)
	gitIn(t, b.code, "rm", "-q", "model.txt")
	gitIn(t, b.code, "commit", "-qm", "remove")
	replan("Second.")
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	gitIn(t, b.code, "merge", "-q", "--ff-only", b.branch)
	gitIn(t, b.code, "rm", "-q", "notes.txt")
	gitIn(t, b.code, "commit", "-qm", "remove notes")
	replan("Third.")
	b.built("model", map[string]string{"model.txt": "model\nagain\n"}, `[]`)
	if got := planned(buildStepRun(t, "", "plan", b.p.ID, "--node", "model")); got != "" {
		t.Fatalf("built again for good: %q", got)
	}
}

func TestBuildGateOfAPartLeavesOutTheRest(t *testing.T) {
	long := func(c string) string { return "`true " + strings.Repeat(c, 8000) + "` succeeds" }
	b := newBuilding(t, func(p project.Project) {
		addBuildNode(t, p, shelfID, "library", "shelf", `,"invariants":["`+long("a")+`"]`)
		addBuildNode(t, p, lateID, "library", "late", `,"invariants":["`+long("b")+`"]`)
		addBuildNode(t, p, smallID, "library", "small", `,"invariants":["`+"`true`"+` succeeds"]`)
	}, "--node", "shelf")
	b.built("shelf", map[string]string{"shelf.txt": "s\n"}, `[]`)
	b.built("late", map[string]string{"late.txt": "l\n"}, `[]`)
	plan := buildStepRun(t, "", "plan", b.p.ID, "--node", "small")
	if planned(plan) != "small" || !strings.Contains(plan["summary"].(string), "they are not run again") {
		t.Fatalf("plan: %v", plan)
	}
	if only, _ := plan["only"].([]any); len(only) != 1 || only[0] != "small" {
		t.Fatalf("only: %v", plan["only"])
	}
}

// prepared commits files of the person's and places units, by node ID to path,
// then plans again.
func (b *building) prepared(files, places map[string]string) {
	b.t.Helper()
	for name, content := range files {
		path := filepath.Join(b.code, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			b.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			b.t.Fatal(err)
		}
	}
	gitIn(b.t, b.code, "add", "-A")
	gitIn(b.t, b.code, "commit", "-qm", "before", "--allow-empty")
	if places != nil {
		var list []string
		for id, path := range places {
			language := "go"
			if strings.HasSuffix(path, ".js") {
				language = "js"
			}
			list = append(list, `{"node":"`+id+`","repository":"desk","path":"`+path+`","language":"`+language+`"}`)
		}
		slices.Sort(list)
		data := `{"forma":"placement","version":1,"places":[` + strings.Join(list, ",") + `]}`
		if err := os.WriteFile(filepath.Join(b.p.Dir, "graph", "placement.json"), []byte(data), 0o644); err != nil {
			b.t.Fatal(err)
		}
		if exit, out, errs := run("lint", b.p.Dir); exit != ExitOK {
			b.t.Fatalf("lint: %s%s", out, errs)
		}
		gitIn(b.t, b.p.Dir, "add", "-A")
		gitIn(b.t, b.p.Dir, "commit", "-qm", "placed")
	}
	plan := buildStepRun(b.t, "", "plan", b.p.ID)
	b.graph, b.branch = plan["graph"].(string), plan["branch"].(string)
	b.base = plan["repositories"].([]any)[0].(map[string]any)["base"].(string)
}

// opened is what a turn is given of the files asked for, by name: the content,
// or why there is none.
func (b *building) opened(unit string, names ...string) map[string]string {
	b.t.Helper()
	ask, _ := json.Marshal(map[string]any{"open": names})
	var task struct {
		Opened []struct{ Path, Content, Missing string }
	}
	if err := json.Unmarshal([]byte(b.step(string(ask), "look", unit)["task"].(string)), &task); err != nil {
		b.t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range task.Opened {
		out[f.Path] = f.Content + f.Missing
	}
	return out
}

// A placed path holds the same files however lint lets it be written.
func TestBuildPlacedPathsAsWritten(t *testing.T) {
	invariant := searchID + ":invariant:1"
	for _, place := range []struct{ path, file string }{
		{"model/", "model/old.go"},
		{"./model/", "model/old.go"},
		{"x//../model/", "model/old.go"},
		{"Model/", "model/old.go"},
		{"model.js", "model.js"},
		{"./model.js", "model.js"},
	} {
		t.Run(place.path, func(t *testing.T) {
			b := newBuilding(t, shelf(t, "true"))
			b.prepared(map[string]string{place.file: "secret\n"}, map[string]string{modelID: place.path})
			b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
			b.step("", "prepare", "search", "--base", b.base)
			if got := b.opened("search", place.file)[place.file]; !strings.HasPrefix(got, "it is part of a unit") {
				t.Fatalf("the builder is given %q", got)
			}
			b.built("search", map[string]string{"search.txt": "find\n"}, searchVerdicts)
			if got := b.statuses()[invariant]; got != "pass" {
				t.Fatalf("before: %q", got)
			}
			b.built("shelf", map[string]string{place.file: "BROKEN\n"}, `[]`)
			if got := b.statuses()[invariant]; got != "skip" {
				t.Fatalf("after its code changed: %q", got)
			}
		})
	}
}

// A file is the code of the unit placed closest above it.
func TestBuildHidesTheCodeOfRequiredUnitsOnly(t *testing.T) {
	for _, c := range []struct {
		name           string
		places         map[string]string
		hidden, opened []string
	}{
		{"required inside the unit", map[string]string{searchID: "app/", modelID: "app/model/"},
			[]string{"app/model/m.go"}, []string{"app/s.go"}},
		{"the unit inside what it requires", map[string]string{modelID: "app/", searchID: "app/search/"},
			[]string{"app/m.go"}, []string{"app/search/s.go"}},
		{"a unit that is not placed", map[string]string{modelID: "app/model/"},
			[]string{"app/model/m.go"}, []string{"app/s.go"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newBuilding(t, nil)
			files := map[string]string{}
			for _, name := range slices.Concat(c.hidden, c.opened) {
				files[name] = "code\n"
			}
			b.prepared(files, c.places)
			b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
			b.step("", "prepare", "search", "--base", b.base)
			got := b.opened("search", slices.Concat(c.hidden, c.opened)...)
			for _, name := range c.hidden {
				if !strings.HasPrefix(got[name], "it is part of a unit") {
					t.Errorf("%s: %q", name, got[name])
				}
			}
			for _, name := range c.opened {
				if got[name] != "code\n" {
					t.Errorf("%s: %q", name, got[name])
				}
			}
		})
	}
}

// given adds to the outcomes what the judge's turn that asked for names was
// given, as the run does.
func (w tried) given(names ...string) tried {
	w.b.t.Helper()
	ask, _ := json.Marshal(map[string]any{"open": names})
	answer := w.b.step(string(ask), "look", w.unit, "--judge")
	var outcomes map[string]any
	if err := json.Unmarshal([]byte(w.outcomes), &outcomes); err != nil {
		w.b.t.Fatal(err)
	}
	outcomes["given"] = answer["given"]
	data, err := json.Marshal(outcomes)
	if err != nil {
		w.b.t.Fatal(err)
	}
	w.outcomes = string(data)
	return w
}

// A judged pass is of the files the judge was given, wherever they are.
func TestBuildJudgedPassIsOfTheFilesTheJudgeWasGiven(t *testing.T) {
	invariant := searchID + ":invariant:1"
	for _, c := range []struct {
		name    string
		changes map[string]string
		want    string
	}{
		{"a file it read", map[string]string{"lib/util": "BROKEN\n"}, "skip"},
		{"a file it asked for that was not there", map[string]string{"lib/later": "BROKEN\n"}, "skip"},
		{"another file", map[string]string{"lib/other": "changed\n"}, "pass"},
	} {
		// Before the unit is committed, by a sibling, and after.
		for _, early := range []bool{true, false} {
			t.Run(fmt.Sprint(c.name, early), func(t *testing.T) {
				b := newBuilding(t, shelf(t, "true"))
				b.prepared(map[string]string{"lib/util": "safe\n", "lib/other": "o\n"},
					map[string]string{modelID: "model/", searchID: "search/", loansID: "loans/", shelfID: "shelf/"})
				b.built("model", map[string]string{"model.txt": "model\n", "model/m.go": "m\n"}, `[]`)
				work := b.try("search", map[string]string{"search/s.go": "find\n"}, searchVerdicts).given("lib/util", "lib/later")
				if !early {
					if made := work.commit(); made["commit"] == nil {
						t.Fatal(made)
					}
				}
				b.built("shelf", c.changes, `[]`)
				if early {
					if made := work.commit(); made["commit"] == nil {
						t.Fatal(made)
					}
				}
				if got := b.statuses()[invariant]; got != c.want {
					t.Fatalf("before the commit %v: %q, want %q", early, got, c.want)
				}
			})
		}
	}
}

// amend changes the files of the tip of the build branch, as a person does.
func (b *building) amend(files map[string]string) {
	b.t.Helper()
	other := filepath.Join(b.t.TempDir(), "w")
	gitIn(b.t, b.code, "worktree", "add", "-q", "--detach", other, b.branch)
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(other, name), []byte(content), 0o644); err != nil {
			b.t.Fatal(err)
		}
	}
	gitIn(b.t, other, "add", "-A")
	gitIn(b.t, other, "commit", "-q", "--amend", "-m", gitIn(b.t, other, "log", "-1", "--format=%B")+"\nAmended.\n")
	gitIn(b.t, b.code, "update-ref", "refs/heads/"+b.branch, strings.TrimSpace(gitIn(b.t, other, "rev-parse", "HEAD")))
	gitIn(b.t, b.code, "worktree", "remove", other)
}

// What passed of a build's commit does not pass of a commit that was amended.
func TestBuildAmendedCommit(t *testing.T) {
	invariant, command := searchID+":invariant:1", shelfID+":invariant:1"
	b := newBuilding(t, shelf(t, "grep -q shelf shelf.txt"))
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	b.built("search", map[string]string{"search.txt": "find\n"}, searchVerdicts)
	b.amend(nil) // the message alone
	if got := b.statuses()[invariant]; got != "pass" {
		t.Fatalf("its message amended: %q", got)
	}
	b.amend(map[string]string{"search.txt": "BROKEN\n"})
	if got := b.statuses()[invariant]; got != "skip" {
		t.Fatalf("judged: %q", got)
	}
	// A command runs again, also on the tip itself.
	b.built("shelf", map[string]string{"shelf.txt": "shelf\n"}, `[]`)
	b.amend(map[string]string{"shelf.txt": "BROKEN\n"})
	if got := b.statuses()[command]; got != "fail" {
		t.Fatalf("command: %q", got)
	}
}

// An accept line of a feature on units in two repositories is run by no build
// and held against no unit.
func TestBuildAcceptLineAcrossRepositories(t *testing.T) {
	for _, line := range []string{"`test -f model.txt` succeeds", "The two work together."} {
		p, code := buildProject(t)
		second := filepath.Join(filepath.Dir(code), "two")
		gitIn(t, filepath.Dir(code), "init", "-q", second)
		gitIn(t, second, "commit", "-qm", "start", "--allow-empty")
		h, err := project.DefaultHome()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Add(p.ID, second, "two"); err != nil {
			t.Fatal(err)
		}
		addBuildNode(t, p, shelfID, "library", "shelf", `,"exposes":[{"names":["put"]}]`)
		addBuildNode(t, p, bothID, "feature", "both", `,"audience":"product","requires":[{"node":"`+modelID+`","uses":[{"name":"Book"}]},{"node":"`+shelfID+`","uses":[{"name":"put"}]}],`+
			`"accept":[{"name":"Both.","given":["a"],"when":["b"],"then":["`+line+`"]}]`)
		var places []string
		for id, repository := range map[string]string{modelID: "desk", searchID: "desk", loansID: "desk", shelfID: "two"} {
			places = append(places, `{"node":"`+id+`","repository":"`+repository+`","path":"`+strings.ToLower(id[:3])+`/","language":"go"}`)
		}
		slices.Sort(places)
		placement := `{"forma":"placement","version":1,"places":[` + strings.Join(places, ",") + `]}`
		if err := os.WriteFile(filepath.Join(p.Dir, "graph", "placement.json"), []byte(placement), 0o644); err != nil {
			t.Fatal(err)
		}
		gitIn(t, p.Dir, "add", "-A")
		gitIn(t, p.Dir, "commit", "-qm", "two")
		accept := bothID + ":accept:1"
		for _, node := range []string{"model", "shelf"} {
			summary := buildStepRun(t, "", "plan", p.ID, "--node", node)["summary"].(string)
			if !strings.Contains(summary, accept+" is about units in more than one repository") {
				t.Fatalf("the gate of %s: %s", node, summary)
			}
		}
		plan := buildStepRun(t, "", "plan", p.ID)
		b := &building{t: t, p: p, code: code, graph: plan["graph"].(string), branch: plan["branch"].(string)}
		for _, r := range plan["repositories"].([]any) {
			r := r.(map[string]any)
			b.base = r["base"].(string)
			if r["name"] == "desk" {
				b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
			}
		}
		for _, r := range plan["repositories"].([]any) {
			if r := r.(map[string]any); r["name"] == "two" {
				b.base = r["base"].(string)
				b.built("shelf", map[string]string{"shelf.txt": "s\n"}, `[]`)
			}
		}
		if got := b.statuses()[accept]; got != "skip" {
			t.Fatalf("%s: %q", line, got)
		}
		data, err := os.ReadFile(filepath.Join(p.Dir, ".forma", "results.json"))
		if err != nil || !strings.Contains(string(data), "units in more than one repository") {
			t.Fatalf("%v: %s", err, data)
		}
	}
}

func TestBuildLooksOnlyAtRepositoriesWithACommit(t *testing.T) {
	result := `{"state":"done","branch":"forma/build-1","repositories":[{"name":"desk","path":"/d"},{"name":"two","path":"/t"}],
		"built":[{"unit":"model","repository":"desk","commit":"abc"}]}`
	said, _ := buildWords(etui.Finished, centurion.Info{Result: json.RawMessage(result)})
	if !strings.Contains(said, "of desk, in /d") || strings.Contains(said, "of two") {
		t.Fatal(said)
	}
}

// loadedBy loads results as another runner than a build.
func (b *building) loadedBy(runner string, statuses map[string]string) {
	b.t.Helper()
	results := []map[string]string{}
	for id, status := range statuses {
		results = append(results, map[string]string{"id": id, "status": status})
	}
	data, _ := json.Marshal(map[string]any{"forma": "results", "version": 1, "graph": b.graph, "runner": runner, "results": results})
	file := filepath.Join(b.t.TempDir(), "results.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		b.t.Fatal(err)
	}
	if exit, out, errs := run("results", b.p.Dir, file); exit != ExitOK {
		b.t.Fatalf("results: %s%s", out, errs)
	}
}

// No build can run a budget that names no command, so none replaces what
// another runner said of it.
func TestBuildKeepsAnotherRunnersResultOfWhatItCannotRun(t *testing.T) {
	budget, command := shelfID+":budget:1", shelfID+":invariant:1"
	for _, status := range []string{"pass", "fail"} {
		b := newBuilding(t, func(p project.Project) {
			addBuildNode(t, p, shelfID, "library", "shelf", `,"exposes":[{"names":["put"],"budget":{"measure":"One put","under":"5ms"}}],"invariants":["`+"`true`"+` succeeds"]`)
		})
		b.built("shelf", map[string]string{"shelf.txt": "s\n"}, `[]`)
		if got := b.statuses(); got[budget] != "skip" || got[command] != "pass" {
			t.Fatalf("before: %v", got)
		}
		b.loadedBy("my ci", map[string]string{budget: status, command: "fail"})
		// Twice: after the first, the file is a build's.
		for range 2 {
			if got := b.statuses(); got[budget] != status || got[command] != "pass" {
				t.Fatalf("after: %v", got)
			}
		}
	}
}

// Code of a unit placed inside another's folder is not the other's.
func TestBuildJudgedPassOutlivesAUnitInsideItsFolder(t *testing.T) {
	invariant := searchID + ":invariant:1"
	b := newBuilding(t, shelf(t, "true"))
	b.prepared(nil, map[string]string{modelID: "model/", searchID: "app/", shelfID: "app/shelf/"})
	b.built("model", map[string]string{"model.txt": "model\n"}, `[]`)
	b.built("search", map[string]string{"app/s.go": "find\n"}, searchVerdicts)
	b.built("shelf", map[string]string{"app/shelf/b.go": "put\n"}, `[]`)
	if got := b.statuses()[invariant]; got != "pass" {
		t.Fatalf("a file of the unit inside: %q", got)
	}
	b.amend(map[string]string{"app/s.go": "BROKEN\n"})
	if got := b.statuses()[invariant]; got != "skip" {
		t.Fatalf("its own file: %q", got)
	}
}

// Accept lines that are not run do not fill the gate.
func TestBuildGateNamesAFewOfWhatIsNotRun(t *testing.T) {
	p, _ := buildProject(t)
	pair(t)(p)
	var lines []string
	for i := range 200 {
		lines = append(lines, fmt.Sprintf(`{"name":"Line %d.","given":["a"],"when":["b"],"then":["It holds."]}`, i))
	}
	node := filepath.Join(p.Dir, "graph", bothID, "node.json")
	src, err := os.ReadFile(node)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(src), `"accept":[`, `"accept":[`+strings.Join(lines, ",")+",", 1)
	if err := os.WriteFile(node, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, p.Dir, "add", "-A")
	gitIn(t, p.Dir, "commit", "-qm", "many")
	summary, _ := buildStepRun(t, "", "plan", p.ID, "--node", "shelf")["summary"].(string)
	if strings.Count(summary, " needs late, which") != 5 || !strings.Contains(summary, "196 more need a unit this build does not build") {
		t.Fatalf("the gate: %q", summary)
	}
}
