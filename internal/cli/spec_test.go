package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/testutil"
)

const (
	unitsTestdata = "../units/testdata"
	cycleExample  = unitsTestdata + "/cycle"
)

func specFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "generated", "specs", "*"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(f)] = string(b)
	}
	return out
}

// forma spec writes one spec per component into generated/specs/ of the
// project, from the project folder or from its graph folder.
func TestSpecCommand(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, errw := run("spec", dir)
	if code != ExitOK || errw != "" || !strings.Contains(out, "5 specs, 5 changed, 0 removed") {
		t.Fatalf("spec: exit %d\n%s%s", code, out, errw)
	}
	specs := specFiles(t, dir)
	var got []string
	for name := range specs {
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"catalog.model.md", "catalog.search.md", "catalog.search.ranking.md", "lending.desk.md", "lending.loans.md"}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("spec files %v, want %v", got, want)
	}
	if !strings.Contains(specs["lending.loans.md"], "# lending.loans\n") {
		t.Error("lending.loans.md")
	}
	// nothing is written beside the graph but generated/
	if _, err := os.Stat(filepath.Join(dir, "graph", "generated")); err == nil {
		t.Error("a generated folder inside the graph folder")
	}

	// the same graph: the same bytes, and no file rewritten
	path := filepath.Join(dir, "generated", "specs", "lending.loans.md")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run("spec", filepath.Join(dir, "graph"))
	if code != ExitOK || !strings.Contains(out, "5 specs, 0 changed, 0 removed") {
		t.Errorf("second spec: exit %d\n%s", code, out)
	}
	for name, text := range specFiles(t, dir) {
		if text != specs[name] {
			t.Errorf("%s differs between runs", name)
		}
	}
	if info, err := os.Stat(path); err != nil || !info.ModTime().Equal(old) {
		t.Errorf("an unchanged spec was written again: %v", err)
	}

	// a spec no unit owns is removed; other files stay
	stale := filepath.Join(dir, "generated", "specs", "gone.unit.md")
	keep := filepath.Join(dir, "generated", "specs", "notes.txt")
	for _, f := range []string{stale, keep} {
		if err := os.WriteFile(f, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, _ = run("spec", dir)
	if code != ExitOK || !strings.Contains(out, "removed "+stale) || !strings.Contains(out, "5 specs, 0 changed, 1 removed") {
		t.Errorf("stale spec: exit %d\n%s", code, out)
	}
	if _, err := os.Stat(stale); err == nil {
		t.Error("the stale spec is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("a file that is no spec was removed")
	}

	// a change to a node's intent changes its own spec only; a change to
	// what it exposes changes the specs of what requires it too
	file := filepath.Join(dir, "graph", "catalog.kdl")
	b, _ := os.ReadFile(file)
	edit := func(from, to string) {
		t.Helper()
		if !strings.Contains(string(b), from) {
			t.Fatalf("no %q to edit", from)
		}
		b = []byte(strings.Replace(string(b), from, to, 1))
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edit("Turns search text into a list of books.", "Finds books.")
	if _, out, _ := run("spec", dir); !strings.Contains(out, "5 specs, 1 changed, 0 removed") {
		t.Errorf("after an edit of the intent of catalog.search:\n%s", out)
	}
	edit("Every word of a title finds the book.", "Every word of a title or an author finds the book.")
	if _, out, _ := run("spec", dir); !strings.Contains(out, "5 specs, 2 changed, 0 removed") {
		t.Errorf("after an edit of what catalog.search exposes:\n%s", out)
	}
}

// Both commands refuse a graph with lint errors: exit 1, the problems on
// stderr, nothing on stdout and nothing written.
func TestSpecAndPlanRefuseGraphWithErrors(t *testing.T) {
	for _, command := range []string{"spec", "plan"} {
		dir := testutil.Copy(t, "../arch/testdata/violations")
		code, out, errw := run(command, dir)
		if code != ExitProblems || out != "" {
			t.Errorf("%s: exit %d\n%s%s", command, code, out, errw)
		}
		line := regexp.MustCompile(`(?m)^\S+\.kdl:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
		if got := len(line.FindAllString(errw, -1)); got < 25 || !strings.Contains(errw, "[unknown-kind]") || !strings.Contains(errw, "is not built") {
			t.Errorf("%s: %d problem lines in\n%s", command, got, errw)
		}
		if _, err := os.Stat(filepath.Join(dir, "generated")); err == nil {
			t.Errorf("%s: a refused graph left generated/", command)
		}
	}
}

func TestSpecAndPlanUsage(t *testing.T) {
	for _, command := range []string{"spec", "plan"} {
		if code, _, _ := run(command, "a", "b"); code != ExitUsage {
			t.Errorf("%s with two folders: exit %d", command, code)
		}
		if code, _, errw := run(command, t.TempDir()); code != ExitUsage || !strings.Contains(errw, "no graph") {
			t.Errorf("%s with no graph: exit %d %s", command, code, errw)
		}
	}
	code, out, _ := run("help")
	if code != ExitOK || !strings.Contains(out, "\n  spec ") || !strings.Contains(out, "\n  plan ") {
		t.Errorf("help does not list spec and plan:\n%s", out)
	}
}

// forma plan writes generated/plan.json: the waves, each unit with its spec,
// what it waits on and its feature changes.
func TestPlanCommand(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	code, out, errw := run("plan", dir)
	if code != ExitOK || errw != "" || !strings.Contains(out, "5 units in 4 waves, 2 feature changes") {
		t.Fatalf("plan: exit %d\n%s%s", code, out, errw)
	}
	path := filepath.Join(dir, "generated", "plan.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Forma   string
		Version int
		Graph   string
		Waves   [][]struct {
			Unit, ID, Spec string
			Waits          []string
			Changes        []struct{ Feature, ID string }
		}
	}
	if err := json.Unmarshal(b, &plan); err != nil {
		t.Fatal(err)
	}
	if plan.Forma != "plan" || plan.Version != 1 || len(plan.Graph) != 64 || len(plan.Waves) != 4 {
		t.Errorf("plan %+v", plan)
	}
	loans := plan.Waves[2][0]
	if loans.Unit != "lending.loans" || loans.Spec != "generated/specs/lending.loans.md" || len(loans.Changes) != 2 || loans.Waits[0] != "catalog.search" {
		t.Errorf("lending.loans: %+v", loans)
	}
	// the spec path the plan names is where forma spec writes it
	if code, _, _ := run("spec", dir); code != ExitOK {
		t.Fatal("spec")
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(loans.Spec))); err != nil {
		t.Error(err)
	}
	// the same graph gives the same file
	again, _, _ := run("plan", filepath.Join(dir, "graph"))
	b2, _ := os.ReadFile(path)
	if again != ExitOK || string(b) != string(b2) {
		t.Error("the plan differs between runs")
	}
}

// A ring of requires lines refuses the plan with exit 1 and names the ring;
// the specs, which need no order, are still written.
func TestPlanCycleExit(t *testing.T) {
	dir := testutil.Copy(t, cycleExample)
	code, out, errw := run("plan", dir)
	if code != ExitProblems || out != "" || !strings.Contains(errw, "ring.a -> ring.b -> ring.c -> ring.a") || !strings.Contains(errw, "the plan is not built") {
		t.Errorf("plan on a cycle: exit %d\n%s%s", code, out, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, "generated", "plan.json")); err == nil {
		t.Error("a refused plan was written")
	}
	if code, _, _ := run("spec", dir); code != ExitOK {
		t.Errorf("spec on a cycle: exit %d", code)
	}
}

// Two units whose names are equal ignoring case are refused by both
// commands with exit 1, naming both, and nothing is written.
func TestSpecAndPlanRefuseNamesEqualIgnoringCase(t *testing.T) {
	for _, command := range []string{"spec", "plan"} {
		dir := testutil.Copy(t, unitsTestdata+"/casefold")
		code, out, errw := run(command, dir)
		if code != ExitProblems || out != "" || !strings.Contains(errw, `"app.Store"`) || !strings.Contains(errw, `"app.store"`) || !strings.Contains(errw, "is not built") && !strings.Contains(errw, "are not built") {
			t.Errorf("%s: exit %d\n%s%s", command, code, out, errw)
		}
		if _, err := os.Stat(filepath.Join(dir, "generated")); err == nil {
			t.Errorf("%s: a refused graph left generated/", command)
		}
	}
}

// The help line of plan says what it refuses.
func TestPlanHelpSaysWhatItRefuses(t *testing.T) {
	_, out, _ := run("help")
	if !strings.Contains(out, "lint errors or a requires cycle") {
		t.Errorf("help:\n%s", out)
	}
}
