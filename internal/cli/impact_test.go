package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// impactReport is the JSON report of forma impact.
type impactReport struct {
	Forma   string
	Version int
	Nodes   struct {
		Added, Removed, Changed []struct{ ID, Kind, Name string }
	}
	Units []struct{ ID, Name string }
	Evals []struct{ ID, Why string }
}

func (r impactReport) names(list []struct{ ID, Kind, Name string }) []string {
	out := []string{}
	for _, n := range list {
		out = append(out, n.Name)
	}
	return out
}

func (r impactReport) unitNames() []string {
	out := []string{}
	for _, u := range r.Units {
		out = append(out, u.Name)
	}
	return out
}

func (r impactReport) evalWhy() map[string]string {
	out := map[string]string{}
	for _, e := range r.Evals {
		out[e.ID] = e.Why
	}
	return out
}

// gameEngineCopy copies the game engine example without the folders a reader
// may have generated in it.
func gameEngineCopy(t *testing.T) string {
	t.Helper()
	dir := testutil.Copy(t, gameEngineExample)
	for _, folder := range []string{".forma", "generated"} {
		if err := os.RemoveAll(filepath.Join(dir, folder)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// edit replaces text in the engine file of a project, once.
func edit(t *testing.T, dir, old, replacement string) {
	t.Helper()
	path := filepath.Join(dir, "graph", "engine.kdl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(b), old) != 1 {
		t.Fatalf("%q is in the engine file %d times, want once", old, strings.Count(string(b), old))
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(b), old, replacement, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runImpactJSON(t *testing.T, dir, base string) impactReport {
	t.Helper()
	code, out, errw := run("impact", "--json", dir, base)
	if code != ExitOK || errw != "" {
		t.Fatalf("impact: exit %d\n%s%s", code, out, errw)
	}
	var rep impactReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("impact --json is not JSON: %v\n%s", err, out)
	}
	if rep.Forma != "impact" || rep.Version != 1 {
		t.Errorf("the report names itself %q version %d", rep.Forma, rep.Version)
	}
	return rep
}

// The units that require the vector library, directly or not, in the game
// engine example, and the vector itself.
var vectorStale = []string{
	"engine.ecs", "engine.ecs.queries", "engine.ecs.scheduler", "engine.ecs.storage", "engine.game-state",
	"engine.math", "engine.math.vector", "engine.renderer", "engine.renderer.draw-queue", "engine.renderer.frame-graph",
}

const newLibrary = `
node "extra" kind="library" class="burn" id="LIB-01a27fdb-b6e4-71ff-8000-000000000001" {
    intent "Something added."
    invariant "It adds nothing."
}
`

// An unchanged copy has no impact. One edited node is reported with the units
// that require it, transitively, and exactly the evals of those units.
func TestImpactGameEngine(t *testing.T) {
	base := gameEngineCopy(t)

	t.Run("unchanged", func(t *testing.T) {
		rep := runImpactJSON(t, gameEngineCopy(t), base)
		if len(rep.Nodes.Added)+len(rep.Nodes.Removed)+len(rep.Nodes.Changed)+len(rep.Units)+len(rep.Evals) != 0 {
			t.Errorf("an unchanged copy has an impact: %+v", rep)
		}
		code, out, errw := run("impact", gameEngineCopy(t), base)
		want := "nodes added (0)\nnodes removed (0)\nnodes changed (0)\nunits gone stale (0)\nevals to redo (0)\n"
		if code != ExitOK || out != want || errw != "" {
			t.Errorf("text: exit %d %q %q", code, out, errw)
		}
		_, raw, _ := run("impact", "--json", gameEngineCopy(t), base)
		for _, empty := range []string{`"added": []`, `"removed": []`, `"changed": []`, `"units": []`, `"evals": []`} {
			if !strings.Contains(raw, empty) {
				t.Errorf("the empty report lacks %s:\n%s", empty, raw)
			}
		}
	})

	t.Run("one node edited", func(t *testing.T) {
		cur := gameEngineCopy(t)
		edit(t, cur, "Vectors of two, three and four scalars.", "Vectors of two and three scalars.")
		rep := runImpactJSON(t, cur, base)
		if got := rep.names(rep.Nodes.Changed); !reflect.DeepEqual(got, []string{"engine.math.vector"}) {
			t.Errorf("changed %v", got)
		}
		if len(rep.Nodes.Added)+len(rep.Nodes.Removed) != 0 {
			t.Errorf("added or removed: %+v", rep.Nodes)
		}
		if got := rep.unitNames(); !reflect.DeepEqual(got, vectorStale) {
			t.Errorf("stale units\n got %v\nwant %v", got, vectorStale)
		}

		// the evals to redo are the evals forma evals gives the stale units: their
		// own, and the accept lines of the features that land on them
		if code, out, errw := run("evals", cur); code != ExitOK {
			t.Fatalf("evals: exit %d %s%s", code, out, errw)
		}
		raw, err := os.ReadFile(filepath.Join(cur, "generated", "evals.json"))
		if err != nil {
			t.Fatal(err)
		}
		var evals struct {
			Evals []struct {
				ID, Node, Kind string
				Lands          []string
			}
		}
		if err := json.Unmarshal(raw, &evals); err != nil {
			t.Fatal(err)
		}
		stale := map[string]bool{}
		for _, u := range rep.Units {
			stale[u.ID] = true
		}
		var want []string
		for _, e := range evals.Evals {
			in := stale[e.Node]
			for _, l := range e.Lands {
				in = in || (e.Kind == "accept" && stale[l])
			}
			if in {
				want = append(want, e.ID)
			}
		}
		sort.Strings(want)
		var got []string
		for _, e := range rep.Evals {
			got = append(got, e.ID)
			if e.Why != "unit" {
				t.Errorf("%s is listed as %q, want unit", e.ID, e.Why)
			}
		}
		if len(want) == 0 || len(want) >= len(evals.Evals) {
			t.Fatalf("%d of %d evals are expected: the check says nothing", len(want), len(evals.Evals))
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("evals to redo\n got %v\nwant %v", got, want)
		}
	})
}

// Each edit of the example, what it reports.
func TestImpactEdits(t *testing.T) {
	tests := []struct {
		name         string
		old, new     string // the edit of the engine file; appended to it when old is empty
		changed      []string
		added        []string
		removed      []string
		units        []string
		evals        map[string]string // by eval ID, the evals that must be listed
		evalsCount   int               // how many evals are listed, when evals is not nil
		swapBaseCurr bool              // compare the other way round
	}{
		{name: "formatting and comments only",
			old: `node "vector" kind="library" class="burn" id="LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab" {`,
			new: "// a comment\nnode   \"vector\"   id=\"LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab\"   class=\"burn\"   kind=\"library\" {"},
		{name: "a property",
			old: `node "ecs" kind="library" class="budget"`, new: `node "ecs" kind="library" class="burn"`,
			changed: []string{"engine.ecs"},
			units:   []string{"engine.ecs", "engine.game-state", "engine.renderer", "engine.renderer.draw-queue", "engine.renderer.frame-graph"}},
		{name: "an accept line of a feature",
			old: "A paused game keeps drawing and stops moving.", new: "A paused game keeps drawing.",
			changed: []string{"engine.pause"},
			units:   []string{"engine.controls", "engine.game-state"},
			evals:   map[string]string{"FEAT-01a27fdb-b6e4-71e9-b1e5-cc707ca9537e:accept:1": "changed"}},
		{name: "a record",
			old: `kind="question" status="open"`, new: `kind="question" status="answered"`,
			changed: []string{"engine.table-allocator"}},
		{name: "a node added",
			old: "", new: newLibrary,
			added: []string{"engine.extra"}, units: []string{"engine.extra"},
			evals: map[string]string{"LIB-01a27fdb-b6e4-71ff-8000-000000000001:invariant:1": "added"}, evalsCount: 1},
		{name: "a node removed",
			old: "", new: newLibrary, swapBaseCurr: true,
			removed: []string{"engine.extra"},
			evals:   map[string]string{"LIB-01a27fdb-b6e4-71ff-8000-000000000001:invariant:1": "removed"}, evalsCount: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, cur := gameEngineCopy(t), gameEngineCopy(t)
			if tt.old == "" {
				path := filepath.Join(cur, "graph", "engine.kdl")
				b, _ := os.ReadFile(path)
				if err := os.WriteFile(path, append(b, tt.new...), 0o644); err != nil {
					t.Fatal(err)
				}
			} else {
				edit(t, cur, tt.old, tt.new)
			}
			if tt.swapBaseCurr {
				base, cur = cur, base
			}
			rep := runImpactJSON(t, cur, base)
			for _, c := range []struct {
				what      string
				got, want []string
			}{
				{"changed", rep.names(rep.Nodes.Changed), tt.changed},
				{"added", rep.names(rep.Nodes.Added), tt.added},
				{"removed", rep.names(rep.Nodes.Removed), tt.removed},
				{"units", rep.unitNames(), tt.units},
			} {
				if c.want == nil {
					c.want = []string{}
				}
				if !reflect.DeepEqual(c.got, c.want) {
					t.Errorf("%s\n got %v\nwant %v", c.what, c.got, c.want)
				}
			}
			why := rep.evalWhy()
			for id, w := range tt.evals {
				if why[id] != w {
					t.Errorf("eval %s is %q, want %q", id, why[id], w)
				}
			}
			if tt.evals == nil && len(tt.units) == 0 && len(rep.Evals) != 0 {
				t.Errorf("evals to redo: %v", rep.Evals)
			}
			if tt.evalsCount != 0 && len(rep.Evals) != tt.evalsCount {
				t.Errorf("%d evals to redo, want %d: %v", len(rep.Evals), tt.evalsCount, rep.Evals)
			}
		})
	}
}

// The same two graphs give the same report, and the command writes nothing.
func TestImpactIsDeterministicAndWritesNothing(t *testing.T) {
	base, cur := gameEngineCopy(t), gameEngineCopy(t)
	edit(t, cur, "Vectors of two, three and four scalars.", "Vectors.")
	_, first, _ := run("impact", cur, base)
	_, second, _ := run("impact", cur, base)
	if first != second || first == "" {
		t.Errorf("two runs differ:\n%s\n%s", first, second)
	}
	for _, dir := range []string{cur, base} {
		for _, folder := range []string{".forma", "generated"} {
			if _, err := os.Stat(filepath.Join(dir, folder)); err == nil {
				t.Errorf("impact wrote %s in %s", folder, dir)
			}
		}
	}
}

func TestImpactRefusals(t *testing.T) {
	cur := gameEngineCopy(t)
	broken := gameEngineCopy(t)
	edit(t, broken, `requires "engine.math.vector" {`, `requires "engine.math.nothing" {`)
	empty := t.TempDir()
	tests := []struct {
		name     string
		args     []string
		code     int
		contains string
	}{
		{"no base", []string{"impact"}, ExitUsage, "Usage: forma impact"},
		{"too many", []string{"impact", cur, cur, cur}, ExitUsage, "Usage: forma impact"},
		{"base is no graph", []string{"impact", cur, empty}, ExitUsage, "no graph in"},
		{"base is missing", []string{"impact", cur, filepath.Join(empty, "none")}, ExitUsage, "no such file"},
		{"base has errors", []string{"impact", cur, broken}, ExitProblems, "the base graph is the one in"},
		{"current has errors", []string{"impact", broken, cur}, ExitProblems, "the current graph is the one in"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errw := run(tt.args...)
			if code != tt.code || !strings.Contains(errw, tt.contains) || out != "" {
				t.Errorf("exit %d, want %d; stdout %q stderr %q", code, tt.code, out, errw)
			}
		})
	}
}
