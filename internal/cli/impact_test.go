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

// editText replaces text in the manifest of the node with the dotted name:
// it must be in exactly one string of it.
func editText(t *testing.T, dir, path, old, replacement string) {
	t.Helper()
	count := 0
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			if strings.Contains(x, old) {
				count++
				return strings.Replace(x, old, replacement, 1)
			}
		case []any:
			for i, e := range x {
				x[i] = walk(e)
			}
		case map[string]any:
			for k, e := range x {
				x[k] = walk(e)
			}
		}
		return v
	}
	editNode(t, dir, path, func(m map[string]any) { walk(m) })
	if count != 1 {
		t.Fatalf("%q is in the manifest of %s %d times, want once", old, path, count)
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

const newLibraryID = "LIB-01a27fdb-b6e4-71ff-8000-000000000001"

// addLibrary adds a library to the engine of a project.
func addLibrary(t *testing.T, dir string) {
	t.Helper()
	addNode(t, dir, newLibraryID, "library", "extra", "engine", map[string]any{
		"class": "burn", "intent": "Something added.", "invariants": []any{"It adds nothing."}}, "")
}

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
		editText(t, cur, "engine.math.vector", "Vectors of two, three and four scalars.", "Vectors of two and three scalars.")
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
		edit         func(t *testing.T, dir string) // the edit of the current graph
		changed      []string
		added        []string
		removed      []string
		units        []string
		evals        map[string]string // by eval ID, the evals that must be listed
		evalsCount   int               // how many evals are listed, when evals is not nil
		swapBaseCurr bool              // compare the other way round
	}{
		{name: "a manifest written again",
			// any change in a node's folder stales the node, its formatting too
			edit:    func(t *testing.T, dir string) { editNode(t, dir, "engine.math.vector", func(m map[string]any) {}) },
			changed: []string{"engine.math.vector"}, units: vectorStale},
		{name: "a property",
			edit: func(t *testing.T, dir string) {
				editNode(t, dir, "engine.ecs", func(m map[string]any) { m["class"] = "burn" })
			},
			changed: []string{"engine.ecs"},
			units:   []string{"engine.ecs", "engine.game-state", "engine.renderer", "engine.renderer.draw-queue", "engine.renderer.frame-graph"}},
		{name: "an accept line of a feature",
			edit: func(t *testing.T, dir string) {
				editText(t, dir, "engine.pause", "A paused game keeps drawing and stops moving.", "A paused game keeps drawing.")
			},
			changed: []string{"engine.pause"},
			units:   []string{"engine.controls", "engine.game-state"},
			evals:   map[string]string{"FEAT-01a27fdb-b6e4-71e9-b1e5-cc707ca9537e:accept:1": "changed"}},
		{name: "a record",
			edit: func(t *testing.T, dir string) {
				editNode(t, dir, "engine.table-allocator", func(m map[string]any) { m["status"] = "answered" })
			},
			changed: []string{"engine.table-allocator"}},
		{name: "a node added",
			edit:  addLibrary,
			added: []string{"engine.extra"}, units: []string{"engine.extra"},
			evals: map[string]string{newLibraryID + ":invariant:1": "added"}, evalsCount: 1},
		{name: "a node removed",
			edit: addLibrary, swapBaseCurr: true,
			removed: []string{"engine.extra"},
			evals:   map[string]string{newLibraryID + ":invariant:1": "removed"}, evalsCount: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base, cur := gameEngineCopy(t), gameEngineCopy(t)
			tt.edit(t, cur)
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
	editText(t, cur, "engine.math.vector", "Vectors of two, three and four scalars.", "Vectors.")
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
	vector := idOf(t, broken, "engine.math.vector")
	editNode(t, broken, "engine.math", func(m map[string]any) {
		for _, r := range m["requires"].([]any) {
			if req := r.(map[string]any); req["node"] == vector {
				req["node"] = "LIB-01a27fdb-b6e4-71ff-8000-0000000000ee"
			}
		}
	})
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

// writeUnits writes a project with one system, app, and the nodes under it,
// and returns its folder.
func writeUnits(t *testing.T, nodes ...testutil.Node) string {
	t.Helper()
	dir := t.TempDir()
	testutil.WriteGraph(t, filepath.Join(dir, "graph"), append([]testutil.Node{
		{Name: "app", Kind: "system", ID: "SYS-01a27fdb-b6d9-750d-a22b-3c0baa78587e", Props: map[string]any{"intent": "Holds the units of the test."}},
	}, nodes...)...)
	return dir
}

// Two units whose names are equal ignoring case would share one spec file on a
// case-insensitive file system, so impact reports nothing and exits 1, whichever
// graph has them.
func TestImpactRefusesNamesEqualIgnoringCase(t *testing.T) {
	parser := testutil.Node{Name: "parser", Kind: "library", Parent: "app", ID: "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766", Props: map[string]any{"intent": "Reads text."}}
	other := testutil.Node{Name: "Parser", Kind: "library", Parent: "app", ID: "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab", Props: map[string]any{"intent": "Reads text, too."}}
	plain, clashing := writeUnits(t, parser), writeUnits(t, parser, other)
	for _, tt := range []struct {
		name      string
		dir, base string
	}{
		{"the current graph clashes", clashing, plain},
		{"the base graph clashes", plain, clashing},
		{"both graphs clash", clashing, clashing},
	} {
		for _, flags := range [][]string{{}, {"--json"}} {
			t.Run(tt.name+strings.Join(flags, " "), func(t *testing.T) {
				args := append(append([]string{"impact"}, flags...), tt.dir, tt.base)
				code, out, errw := run(args...)
				if code != ExitProblems {
					t.Errorf("exit %d, want %d", code, ExitProblems)
				}
				if out != "" {
					t.Errorf("a report was written: %q", out)
				}
				for _, want := range []string{`"app.Parser"`, `"app.parser"`, "equal ignoring case", "the impact is not reported"} {
					if !strings.Contains(errw, want) {
						t.Errorf("stderr lacks %q:\n%s", want, errw)
					}
				}
			})
		}
	}
}

// A unit that holds other nodes: a unit nested in it, an outside node nested in
// it and a question about it, nested in it too. The outer unit requires the
// nested unit when requiresInner is set. change sets keys of the nodes
// by name.
func nestedUnits(requiresInner bool, change map[string]map[string]any) []testutil.Node {
	ping := []any{map[string]any{"names": []any{"Ping"}, "promise": "It answers."}}
	outer := map[string]any{"intent": "Holds the others.", "exposes": ping}
	if requiresInner {
		outer["requires"] = []any{map[string]any{"node": "@inner", "uses": []any{map[string]any{"name": "Ping"}}}}
	}
	nodes := []testutil.Node{
		{Name: "outer", Kind: "library", Parent: "app", ID: "LIB-01a27fdb-b6e4-71d7-a702-1b1484378766", Props: outer},
		{Name: "inner", Kind: "library", Parent: "outer", ID: "LIB-01a27fdb-b6e4-71d8-b45e-b6b9580fcdab", Props: map[string]any{"intent": "A part.", "exposes": ping}},
		{Name: "gate", Kind: "outside", Parent: "outer", ID: "OUT-01a27fdb-b6e4-71d9-beb0-5e919304b20e", Props: map[string]any{"intent": "A third-party gate."}},
		{Name: "whether", Kind: "question", Parent: "outer", ID: "Q-01a27fdb-b6e4-71da-abb6-3660624226e8", Props: map[string]any{
			"status": "open", "undo": "cheap", "about": []any{"@outer"}, "options": []any{"Yes.", "No."}}},
		{Name: "caller", Kind: "library", Parent: "app", ID: "LIB-01a27fdb-b6e4-71db-aa44-fd8b2342fddd", Props: map[string]any{
			"intent": "Uses the outer unit.", "requires": []any{map[string]any{"node": "@outer", "uses": []any{map[string]any{"name": "Ping"}}}}}},
	}
	for i := range nodes {
		for k, v := range change[nodes[i].Name] {
			nodes[i].Props[k] = v
		}
	}
	return nodes
}

// A unit nested in another unit is a unit of its own: changing it does not
// change the outer one, which goes stale only when it requires the nested unit.
// Any other node nested in a unit, but a record, changes the unit that holds it.
func TestImpactNestedUnits(t *testing.T) {
	tests := []struct {
		name          string
		requiresInner bool
		change        map[string]map[string]any
		changed       []string
		units         []string
	}{
		{name: "a nested unit changes, the outer unit does not require it",
			change:  map[string]map[string]any{"inner": {"intent": "A part, changed."}},
			changed: []string{"app.outer.inner"},
			units:   []string{"app.outer.inner"}},
		{name: "a nested unit changes, the outer unit requires it",
			requiresInner: true,
			change:        map[string]map[string]any{"inner": {"intent": "A part, changed."}},
			changed:       []string{"app.outer.inner"},
			units:         []string{"app.caller", "app.outer", "app.outer.inner"}},
		{name: "an outside node nested in a unit changes",
			change:  map[string]map[string]any{"gate": {"intent": "A third-party gate, changed."}},
			changed: []string{"app.outer.gate"},
			units:   []string{"app.caller", "app.outer"}},
		{name: "a question nested in a unit changes",
			change:  map[string]map[string]any{"whether": {"status": "answered"}},
			changed: []string{"app.outer.whether"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := writeUnits(t, nestedUnits(tt.requiresInner, nil)...)
			if code, out, errw := run("lint", base); code != ExitOK {
				t.Fatalf("the base graph does not lint: exit %d\n%s%s", code, out, errw)
			}
			cur := writeUnits(t, nestedUnits(tt.requiresInner, tt.change)...)
			rep := runImpactJSON(t, cur, base)
			if got := rep.names(rep.Nodes.Changed); !reflect.DeepEqual(got, tt.changed) {
				t.Errorf("changed\n got %v\nwant %v", got, tt.changed)
			}
			want := tt.units
			if want == nil {
				want = []string{}
			}
			if got := rep.unitNames(); !reflect.DeepEqual(got, want) {
				t.Errorf("stale units\n got %v\nwant %v", got, want)
			}
		})
	}
}
