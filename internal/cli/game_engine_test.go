package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

const gameEngineExample = "../../examples/graph/game-engine"

// The game engine example is the graph the grain experiment starts from. It
// lints with no error and no warning, every command that reads a graph
// accepts it, the parts of the math are built in the first wave and the math
// itself in the second, and every component has a spec and at least one
// eval. The commands run on a copy, so a .forma/ or generated/ folder that a
// reader left in the example does not change the result.
func TestGameEngineExample(t *testing.T) {
	dir := testutil.Copy(t, gameEngineExample)
	for _, folder := range []string{".forma", "generated"} {
		if err := os.RemoveAll(filepath.Join(dir, folder)); err != nil {
			t.Fatal(err)
		}
	}
	g, problems, err := arch.Load(filepath.Join(dir, "graph"))
	if err != nil || len(problems) != 0 {
		t.Fatalf("the example has problems: %v %v", problems, err)
	}
	perKind := map[string]int{}
	var components []string
	for _, n := range g.Nodes {
		perKind[n.Kind]++
		switch n.Kind {
		case "service", "library", "data-model", "command-line":
			components = append(components, n.Path)
		}
	}
	for kind, want := range map[string]int{"product": 1, "system": 1, "outside": 2, "library": 15, "data-model": 1,
		"feature": 4, "decision": 1, "question": 1, "proposal": 1} {
		if perKind[kind] != want {
			t.Errorf("the example has %d nodes of kind %s, want %d", perKind[kind], kind, want)
		}
	}
	sort.Strings(components)

	if code, out, errw := run("lint", dir); code != ExitOK || errw != "" || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Fatalf("lint: exit %d\n%s%s", code, out, errw)
	}
	for _, cmd := range []string{"view", "spec", "plan", "evals"} {
		if code, out, errw := run(cmd, dir); code != ExitOK || errw != "" {
			t.Fatalf("%s: exit %d\n%s%s", cmd, code, out, errw)
		}
	}

	// the plan: the parts of the math first, one spec for each component
	raw, err := os.ReadFile(filepath.Join(dir, "generated", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Waves [][]struct{ Unit, Spec string }
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Waves) < 2 {
		t.Fatalf("the plan has %d waves", len(plan.Waves))
	}
	if wave2 := plan.Waves[1]; len(wave2) != 1 || wave2[0].Unit != "engine.math" {
		t.Errorf("the second wave is not the math alone: %v", wave2)
	}
	first := map[string]bool{}
	for _, u := range plan.Waves[0] {
		first[u.Unit] = true
	}
	for _, math := range []string{"engine.math.vector", "engine.math.matrix", "engine.math.transform"} {
		if !first[math] {
			t.Errorf("%s is not in the first wave: %v", math, plan.Waves[0])
		}
	}
	var units []string
	for _, wave := range plan.Waves {
		for _, u := range wave {
			units = append(units, u.Unit)
			if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(u.Spec))); err != nil {
				t.Errorf("%s has no spec: %v", u.Unit, err)
			}
		}
	}
	sort.Strings(units)
	if strings.Join(units, " ") != strings.Join(components, " ") {
		t.Errorf("the plan's units are\n%v\nthe components are\n%v", units, components)
	}
	// a component is built after the components it requires, so the math
	// comes after its three parts, the opened ECS after its four parts and the
	// math, and the renderer after the ECS
	wave := map[string]int{}
	for i, w := range plan.Waves {
		for _, u := range w {
			wave[u.Unit] = i
		}
	}
	for _, order := range [][2]string{{"engine.math.vector", "engine.math"}, {"engine.math.matrix", "engine.math"},
		{"engine.math.transform", "engine.math"}, {"engine.math", "engine.ecs.storage"}, {"engine.ecs.storage", "engine.ecs"}, {"engine.ecs.scheduler", "engine.ecs"},
		{"engine.ecs", "engine.renderer.draw-queue"}, {"engine.ecs", "engine.game-state"}} {
		if wave[order[0]] >= wave[order[1]] {
			t.Errorf("%s (wave %d) is not before %s (wave %d)", order[0], wave[order[0]]+1, order[1], wave[order[1]]+1)
		}
	}

	// every node but a record and the product has an eval, and the edge of the ECS carries
	// its budget
	doc, _ := readEvals(t, dir)
	have := map[string]bool{}
	for _, e := range doc.Evals {
		have[e.Name] = true
	}
	for _, n := range g.Nodes {
		if k := n.Kind; k == "decision" || k == "proposal" || k == "question" || k == "product" {
			continue
		}
		if !have[n.Path] {
			t.Errorf("%s has no eval", n.Path)
		}
	}
	edge := false
	for _, e := range doc.Evals {
		if e.Name == "engine.ecs" && e.Kind == "budget" {
			edge = true
		}
	}
	if !edge {
		t.Error("the ECS has no budget on its edge")
	}
}
