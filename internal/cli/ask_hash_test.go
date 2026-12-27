package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/locusipse/forma/internal/arch"
)

// Nothing is built from a question: asking and answering one leave every result,
// the eval data file, the plan and green of the same graph. A change to a unit
// does not.
func TestAQuestionLeavesResultsCurrent(t *testing.T) {
	askHome(t)
	_, dir := lendingDesk(t)
	hashes := func() (all []string) {
		for _, command := range []string{"evals", "plan"} {
			if code, _, errw := run(command, dir); code != ExitOK {
				t.Fatal(errw)
			}
		}
		doc, _ := readEvals(t, dir)
		var green greenReport
		_, out, errw := run("green", "--json", dir)
		if err := json.Unmarshal([]byte(out), &green); err != nil {
			t.Fatalf("%v %s", err, errw)
		}
		plan, err := os.ReadFile(filepath.Join(dir, "generated", "plan.json"))
		if err != nil {
			t.Fatal(err)
		}
		return []string{doc.Graph, green.Graph, string(plan)}
	}
	was := hashes()
	doc, _ := readEvals(t, dir)
	results := saveJSON(t, filepath.Join(t.TempDir(), "results.json"), map[string]any{
		"forma": "results", "version": 1, "graph": doc.Graph,
		"results": []any{map[string]any{"id": doc.Evals[0].ID, "status": "pass"}},
	})
	if code, _, errw := run("results", dir, results); code != ExitOK {
		t.Fatal(errw)
	}
	stale := func() float64 {
		var n float64
		for _, row := range queryJSON(t, dir, "status")["nodes"].([]any) {
			n += row.(map[string]any)["counts"].(map[string]any)["stale"].(float64)
		}
		return n
	}
	passed := func() float64 {
		var n float64
		for _, row := range queryJSON(t, dir, "status")["nodes"].([]any) {
			n += row.(map[string]any)["counts"].(map[string]any)["pass"].(float64)
		}
		return n
	}
	pass := passed()
	if stale() != 0 || pass == 0 {
		t.Fatalf("before: %v stale, %v pass", stale(), pass)
	}
	mustRun(t, "ask", dir, questionFile(t, map[string]any{"about": []any{doc.Evals[0].Node}}))
	for _, step := range []string{"asked", "answered"} {
		if step == "answered" {
			mustRun(t, "record", "--answer", "up", dir, "zero-length", "answered")
		}
		if got := hashes(); got[0] != was[0] || got[1] != was[1] || got[2] != was[2] {
			t.Errorf("%s: the graph hash or the plan changed: %v, was %v", step, got, was)
		}
		if stale() != 0 || passed() != pass {
			t.Errorf("%s: %v stale, %v pass", step, stale(), passed())
		}
	}
	graph, err := arch.Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, _, err := arch.Load(graph)
	if err != nil {
		t.Fatal(err)
	}
	editNode(t, dir, g.ByID(doc.Evals[0].Node).Path, func(m map[string]any) { m["intent"] = "something else" })
	if stale() == 0 || passed() != 0 {
		t.Errorf("after a change to a unit: %v stale, %v pass", stale(), passed())
	}
}

// Edits may change a question, so those made before one changed are refused.
func TestEditsAreRefusedAfterAQuestionChanged(t *testing.T) {
	askHome(t)
	dir, set := drafted(t)
	mustRun(t, "ask", dir, questionFile(t, nil))
	asked := readIntake(t, dir)["graph"]
	if asked == set["graph"] {
		t.Error("intake gives the same hash after a question was asked")
	}
	refused := func() {
		t.Helper()
		code, out, errw := run("propose", "--edits", editsFile(t, set), "--from", "talk", "--json", dir)
		var a refusal
		if err := json.Unmarshal([]byte(out), &a); err != nil || code != ExitProblems || a.Refused != "graph-changed" {
			t.Errorf("exit %d %s %s", code, out, errw)
		}
	}
	refused()
	set["graph"] = asked
	mustRun(t, "record", "--answer", "up", dir, "zero-length", "answered")
	if readIntake(t, dir)["graph"] == asked {
		t.Error("intake gives the same hash after a question was answered")
	}
	refused()
}
