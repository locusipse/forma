package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// impactLost is the lost rules of the JSON report of forma impact.
type impactLost struct {
	LostRules []struct {
		Kind, Text string
		Node       struct{ ID, Kind, Name string }
	}
}

// The three rules the second grain run lost when it collapsed the math
// region, and nothing noticed: the inverse's failure and its promise, and the
// transform's invariant.
var grainLost = []string{
	"fails: Singular (engine.math.matrix)",
	"promise: A matrix times its inverse is the identity within the epsilon. (engine.math.matrix)",
	"invariant: The rotation of a transform always has unit length. (engine.math.transform)",
}

// collapseMath removes the nodes nested under the math of a copy of the game
// engine example, and states their rules on math: all of them, or all but
// the three the grain run lost.
func collapseMath(t *testing.T, dir string, all bool) {
	t.Helper()
	nested := []string{"engine.math.vector", "engine.math.matrix", "engine.math.transform"}
	dropped := map[string]bool{
		"The rotation of a transform always has unit length.": true,
		"Singular": true, // the fails entry, not the term
		"A matrix times its inverse is the identity within the epsilon.": true, // a promise, not an invariant
	}
	var invariants, accept, exposes []any
	var removed []string
	for _, name := range nested {
		n := nodeByPath(t, dir, name)
		removed = append(removed, n.ID)
		b, err := os.ReadFile(n.File())
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		for _, v := range asList(m["invariants"]) {
			if all || !dropped[v.(string)] {
				invariants = append(invariants, v)
			}
		}
		accept = append(accept, asList(m["accept"])...)
		for _, v := range asList(m["exposes"]) {
			ex := v.(map[string]any)
			if !all {
				if _, ok := ex["fails"]; ok {
					delete(ex, "fails")
				}
				if p, _ := ex["promise"].(string); dropped[p] {
					delete(ex, "promise")
				}
			}
			exposes = append(exposes, ex)
		}
	}
	editNode(t, dir, "engine.math", func(m map[string]any) {
		var requires []any
		for _, r := range asList(m["requires"]) {
			id := r.(map[string]any)["node"].(string)
			if !inList(removed, id) {
				requires = append(requires, r)
			}
		}
		if len(requires) == 0 {
			delete(m, "requires")
		} else {
			m["requires"] = requires
		}
		for key, add := range map[string][]any{"invariants": invariants, "accept": accept, "exposes": exposes} {
			if len(add) > 0 {
				m[key] = append(asList(m[key]), add...)
			}
		}
	})
	for _, id := range removed {
		if err := os.RemoveAll(filepath.Join(dir, "graph", id)); err != nil {
			t.Fatal(err)
		}
	}
	// the placement of a removed node goes with it
	file := filepath.Join(dir, "graph", "placement.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var pl map[string]any
	if err := json.Unmarshal(b, &pl); err != nil {
		t.Fatal(err)
	}
	var places []any
	for _, p := range asList(pl["places"]) {
		if !inList(removed, p.(map[string]any)["node"].(string)) {
			places = append(places, p)
		}
	}
	pl["places"] = places
	writeManifest(t, file, pl)
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

func inList(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func lostOf(t *testing.T, dir, base string) []string {
	t.Helper()
	code, out, errw := run("impact", "--json", dir, base)
	if code != ExitOK || errw != "" {
		t.Fatalf("impact: exit %d\n%s%s", code, out, errw)
	}
	var rep impactLost
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	got := []string{}
	for _, l := range rep.LostRules {
		got = append(got, l.Kind+": "+l.Text+" ("+l.Node.Name+")")
	}
	return got
}

// Collapsing the math region into math without stating the rules of its
// nested nodes loses the three rules the grain run lost; stating them loses
// none.
func TestImpactLostRulesOfTheMathCollapse(t *testing.T) {
	base := gameEngineCopy(t)

	t.Run("carried but three", func(t *testing.T) {
		cur := gameEngineCopy(t)
		collapseMath(t, cur, false)
		if code, out, errw := run("lint", cur); code != ExitOK {
			t.Fatalf("the collapsed graph does not lint: exit %d\n%s%s", code, out, errw)
		}
		if got := lostOf(t, cur, base); !reflect.DeepEqual(got, grainLost) {
			t.Errorf("lost rules\n got %q\nwant %q", got, grainLost)
		}
	})

	t.Run("all carried", func(t *testing.T) {
		cur := gameEngineCopy(t)
		collapseMath(t, cur, true)
		if code, out, errw := run("lint", cur); code != ExitOK {
			t.Fatalf("the collapsed graph does not lint: exit %d\n%s%s", code, out, errw)
		}
		if got := lostOf(t, cur, base); len(got) != 0 {
			t.Errorf("lost rules: %q", got)
		}
		// the nodes are gone all the same
		rep := runImpactJSON(t, cur, base)
		if got := rep.names(rep.Nodes.Removed); len(got) != 3 {
			t.Errorf("removed %v", got)
		}
	})

	t.Run("the example itself", func(t *testing.T) {
		if got := lostOf(t, gameEngineCopy(t), base); len(got) != 0 {
			t.Errorf("an unchanged copy loses %q", got)
		}
		// the committed example is not changed by the fixture
		for _, name := range []string{"engine.math.vector", "engine.math.matrix", "engine.math.transform"} {
			nodeByPath(t, gameEngineExample, name)
		}
	})
}

// The text form lists each lost rule under its own heading, the JSON form
// carries them under lostRules, and the report is version 2.
func TestImpactLostRulesTextAndJSON(t *testing.T) {
	base := gameEngineCopy(t)
	cur := gameEngineCopy(t)
	collapseMath(t, cur, false)

	code, out, errw := run("impact", cur, base)
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d %s", code, errw)
	}
	i := strings.Index(out, "rules lost (3)\n")
	if i < 0 {
		t.Fatalf("no 'rules lost (3)' heading:\n%s", out)
	}
	tail := strings.Split(strings.TrimRight(out[i:], "\n"), "\n")
	if len(tail) != 4 {
		t.Fatalf("the heading is followed by %d lines, want 3:\n%s", len(tail)-1, out[i:])
	}
	for n, want := range []string{
		"  fails  Singular  (" + idOf(t, base, "engine.math.matrix") + "  library  engine.math.matrix)",
		"  promise  A matrix times its inverse is the identity within the epsilon.  (" + idOf(t, base, "engine.math.matrix") + "  library  engine.math.matrix)",
		"  invariant  The rotation of a transform always has unit length.  (" + idOf(t, base, "engine.math.transform") + "  library  engine.math.transform)",
	} {
		if tail[n+1] != want {
			t.Errorf("line %d\n got %q\nwant %q", n+1, tail[n+1], want)
		}
	}

	var rep struct {
		Version   int
		LostRules []struct {
			Kind, Text string
			Node       struct{ ID, Kind, Name string }
		}
	}
	_, raw, _ := run("impact", "--json", cur, base)
	if err := json.Unmarshal([]byte(raw), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Version != 2 || len(rep.LostRules) != 3 {
		t.Errorf("version %d with %d lost rules", rep.Version, len(rep.LostRules))
	}
	if l := rep.LostRules[0]; l.Kind != "fails" || l.Text != "Singular" || l.Node.ID != idOf(t, base, "engine.math.matrix") ||
		l.Node.Kind != "library" || l.Node.Name != "engine.math.matrix" {
		t.Errorf("first lost rule %+v", l)
	}
	// and the key is there, empty, when nothing is lost
	_, raw, _ = run("impact", "--json", gameEngineCopy(t), base)
	if !strings.Contains(raw, `"lostRules": []`) {
		t.Errorf("the empty report lacks lostRules:\n%s", raw)
	}
}

// A lost rule is reported and nothing fails: the exit code is 0.
func TestImpactLostRulesDoNotFail(t *testing.T) {
	cur := gameEngineCopy(t)
	collapseMath(t, cur, false)
	if code, _, errw := run("impact", cur, gameEngineCopy(t)); code != ExitOK || errw != "" {
		t.Errorf("exit %d %q", code, errw)
	}
}

// A decision is a whole prose file: the text form shows its first sentence,
// the JSON form its full text.
func TestImpactLostDecisionIsShortInTheTextForm(t *testing.T) {
	base := gameEngineCopy(t)
	cur := gameEngineCopy(t)
	file := filepath.Join(cur, "graph", "ADR-01a27fdb-b6e4-71eb-8370-f0a67aaffb28", "text.md")
	if err := os.WriteFile(file, []byte("Choice: component storage is a table for each component kind.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, out, _ := run("impact", cur, base)
	i := strings.Index(out, "rules lost (1)\n")
	if i < 0 {
		t.Fatalf("no 'rules lost (1)' heading:\n%s", out)
	}
	line := strings.Split(strings.TrimRight(out[i:], "\n"), "\n")[1]
	if !strings.HasPrefix(line, "  decision  Choice: component storage is archetype based.  (") {
		t.Errorf("the decision line is not its first sentence: %q", line)
	}
	if len(line) > 160 {
		t.Errorf("the decision line has %d characters", len(line))
	}

	_, raw, _ := run("impact", "--json", cur, base)
	var rep impactLost
	if err := json.Unmarshal([]byte(raw), &rep); err != nil || len(rep.LostRules) != 1 {
		t.Fatalf("%v: %s", err, raw)
	}
	if got := rep.LostRules[0].Text; !strings.Contains(got, "Budget: it is meant to meet the edge budget") {
		t.Errorf("the JSON text is cut: %q", got)
	}
}
