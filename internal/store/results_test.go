package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func resultsView(t *testing.T, build func(Snapshot) *Results) (View, Snapshot) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ViewFile)
	snap := buildWith(t, example, path, build)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return v, snap
}

func evalOf(t *testing.T, v View, node, kind string) map[string]any {
	t.Helper()
	for _, x := range ask(t, v, "evals", node)["evals"].([]any) {
		if e := x.(map[string]any); e["kind"] == kind {
			return e
		}
	}
	t.Fatalf("%s has no %s eval", node, kind)
	return nil
}

// Acceptance check 6: a node's eval status can be queried after a results
// file is loaded, and a node's roll-up follows its evals.
func TestCheck6StatusFollowsResults(t *testing.T) {
	// no results: everything is unknown
	v, snap := resultsView(t, nil)
	all := ask(t, v, "status")["nodes"].([]any)
	if len(all) != len(snap.Nodes) {
		t.Fatalf("status lists %d nodes, the graph has %d", len(all), len(snap.Nodes))
	}
	for _, x := range all {
		if n := x.(map[string]any); n["status"] != "unknown" {
			t.Errorf("without results %v is %v", n["name"], n["status"])
		}
	}

	pick := func(s Snapshot) *Results {
		r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: s.Built, Runner: "r", Results: []Result{}}
		for _, e := range s.Evals {
			switch {
			case strings.HasPrefix(e.Node, "SVC-") && e.Kind == "invariant":
				r.Results = append(r.Results, Result{ID: e.ID, Status: StatusPass})
			case strings.HasPrefix(e.Node, "SVC-") && e.Kind == "promise":
				r.Results = append(r.Results, Result{ID: e.ID, Status: StatusFail, Detail: "no entry written"})
			case e.Kind == "budget":
				r.Results = append(r.Results, Result{ID: e.ID, Status: StatusPass, Measured: "14ms"})
			case e.Kind == "accept":
				r.Results = append(r.Results, Result{ID: e.ID, Status: StatusPass})
			}
		}
		r.Results = append(r.Results, Result{ID: "SVC-nothing:accept:1", Status: StatusPass})
		return r
	}
	v, _ = resultsView(t, pick)
	if e := evalOf(t, v, "lending.loans", "invariant"); e["status"] != "pass" || e["stale"] != false {
		t.Errorf("invariant: %v", e)
	}
	e := evalOf(t, v, "lending.loans", "promise")
	if res, _ := e["result"].(map[string]any); e["status"] != "fail" || res["detail"] != "no entry written" {
		t.Errorf("promise: %v", e)
	}
	if e := evalOf(t, v, "catalog.search", "budget"); e["status"] != "pass" || e["result"].(map[string]any)["measured"] != "14ms" {
		t.Errorf("budget: %v", e)
	}
	if e := evalOf(t, v, "lending.loans", "contract"); e["status"] != "unknown" || e["result"] != nil {
		t.Errorf("an eval nobody reported: %v", e)
	}
	loans := ask(t, v, "status", "lending.loans")
	counts := loans["counts"].(map[string]any)
	if loans["status"] != "fail" || loans["total"].(float64) != 3 || counts["pass"].(float64) != 1 ||
		counts["fail"].(float64) != 1 || counts["unknown"].(float64) != 1 || counts["skip"].(float64) != 0 || counts["stale"].(float64) != 0 {
		t.Errorf("loans: %v", loans)
	}
	// one passing accept and an unreported contract: not done
	if s := ask(t, v, "status", "lending.borrow-a-book"); s["status"] != "unknown" || s["total"].(float64) != 2 {
		t.Errorf("borrow-a-book: %v", s)
	}
	// an eval nobody reported on leaves the node unknown
	if s := ask(t, v, "status", "catalog.search.ranking"); s["status"] != "unknown" || s["total"].(float64) != 1 {
		t.Errorf("ranking: %v", s)
	}
	// a node with no evals has nothing to pass
	if s := ask(t, v, "status", "use-sqlite"); s["status"] != "unknown" || s["total"].(float64) != 0 {
		t.Errorf("record: %v", s)
	}
	// the counts of a node
	if n := ask(t, v, "node", "lending.loans")["evals"].(map[string]any); n["pass"].(float64) != 1 || n["fail"].(float64) != 1 || n["unknown"].(float64) != 1 {
		t.Errorf("node evals: %v", n)
	}
	// a result for an eval the graph does not have is not kept
	var n int
	if err := v.(*sqliteView).db.QueryRow(`SELECT COUNT(*) FROM results WHERE id LIKE 'SVC-nothing%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a result of no eval is kept: %d %v", n, err)
	}
	if _, err := v.Query("status", "a", "b"); err == nil || !strings.Contains(err.Error(), "usage: status") {
		t.Errorf("status of two nodes: %v", err)
	}
}

// A node is pass when every one of its evals passed.
func TestStatusPassWhenEveryEvalPasses(t *testing.T) {
	v, _ := resultsView(t, func(s Snapshot) *Results {
		r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: s.Built, Results: []Result{}}
		for _, e := range s.Evals {
			r.Results = append(r.Results, Result{ID: e.ID, Status: StatusPass})
		}
		return r
	})
	for _, x := range ask(t, v, "status")["nodes"].([]any) {
		n := x.(map[string]any)
		want := "pass"
		if n["total"].(float64) == 0 {
			want = "unknown"
		}
		if n["status"] != want {
			t.Errorf("%v: %v", n["name"], n["status"])
		}
	}
	// a skip is not a pass
	v, _ = resultsView(t, func(s Snapshot) *Results {
		r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: s.Built, Results: []Result{}}
		for _, e := range s.Evals {
			st := StatusPass
			if e.Kind == "invariant" {
				st = StatusSkip
			}
			r.Results = append(r.Results, Result{ID: e.ID, Status: st})
		}
		return r
	})
	if s := ask(t, v, "status", "lending.loans"); s["status"] != "unknown" || s["counts"].(map[string]any)["skip"].(float64) != 1 {
		t.Errorf("a skipped invariant: %v", s)
	}
}

// Results of another graph than the one in the files are flagged stale and
// never make a node pass.
func TestResultsOfAnotherGraphAreStale(t *testing.T) {
	v, _ := resultsView(t, func(s Snapshot) *Results {
		r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: "an older hash", Results: []Result{}}
		for _, e := range s.Evals {
			r.Results = append(r.Results, Result{ID: e.ID, Status: StatusPass})
		}
		return r
	})
	for _, x := range ask(t, v, "evals", "lending.loans")["evals"].([]any) {
		if e := x.(map[string]any); e["stale"] != true || e["status"] != "pass" {
			t.Errorf("%v", e)
		}
	}
	s := ask(t, v, "status", "lending.loans")
	if s["status"] != "unknown" || s["counts"].(map[string]any)["stale"].(float64) != 3 || s["counts"].(map[string]any)["pass"].(float64) != 0 {
		t.Errorf("loans: %v", s)
	}
	if n := ask(t, v, "node", "lending.loans")["evals"].(map[string]any); n["stale"].(float64) != 3 || n["pass"] != nil {
		t.Errorf("node evals: %v", n)
	}
}

// A stale result that said fail is counted in stale and in stale_fail, never
// as fail, so the node does not fail and the failure is not lost.
func TestStaleFailIsCounted(t *testing.T) {
	v, _ := resultsView(t, func(s Snapshot) *Results {
		r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: "an older hash", Results: []Result{}}
		loans := ""
		for _, n := range s.Nodes {
			if n.Name == "lending.loans" {
				loans = n.ID
			}
		}
		failed := false
		for _, e := range s.Evals {
			st := StatusPass
			if e.Node == loans && !failed {
				st, failed = StatusFail, true
			}
			r.Results = append(r.Results, Result{ID: e.ID, Status: st})
		}
		return r
	})
	var failed int
	for _, x := range ask(t, v, "evals", "lending.loans")["evals"].([]any) {
		if e := x.(map[string]any); e["stale"] != true {
			t.Errorf("%v", e)
		} else if e["status"] == "fail" {
			failed++
		}
	}
	if failed != 1 {
		t.Errorf("evals of lending.loans: %d failed results, want 1", failed)
	}
	c := ask(t, v, "status", "lending.loans")
	counts := c["counts"].(map[string]any)
	if c["status"] == "fail" || counts["fail"].(float64) != 0 || counts["stale"].(float64) != 3 || counts["stale_fail"].(float64) != 1 {
		t.Errorf("loans: %v", c)
	}
}

func TestParseResults(t *testing.T) {
	ok := `{"forma":"results","version":1,"graph":"abc","runner":"x","results":[
		{"id":"a","status":"pass"},{"id":"b","status":"fail","detail":"d"},{"id":"c","status":"skip"}],"extra":true}`
	r, bad := ParseResults([]byte(ok))
	if bad != nil || len(r.Results) != 3 || r.Runner != "x" || r.Results[1].Detail != "d" {
		t.Fatalf("%v %v", r, bad)
	}
	cases := []struct{ name, src, want string }{
		{"not json", `{`, "not a results file"},
		{"another file", `{"forma":"evals","version":1,"graph":"g","results":[]}`, `"forma" is "evals"`},
		{"another version", `{"forma":"results","version":2,"graph":"g","results":[]}`, `"version" is 2`},
		{"no graph", `{"forma":"results","version":1,"results":[]}`, `"graph" is missing`},
		{"bad status", `{"forma":"results","version":1,"graph":"g","results":[{"id":"a","status":"maybe"}]}`, `status "maybe" is not one of pass, fail, skip`},
		{"no status", `{"forma":"results","version":1,"graph":"g","results":[{"id":"a"}]}`, `status ""`},
		{"no id", `{"forma":"results","version":1,"graph":"g","results":[{"status":"pass"}]}`, "has no id"},
		{"twice", `{"forma":"results","version":1,"graph":"g","results":[{"id":"a","status":"pass"},{"id":"a","status":"fail"}]}`, "reported twice"},
	}
	for _, c := range cases {
		r, bad := ParseResults([]byte(c.src))
		if r != nil || len(bad) == 0 || !strings.Contains(strings.Join(bad, "\n"), c.want) {
			t.Errorf("%s: %v %v", c.name, r, bad)
		}
	}
	// no results at all is a valid report, with a list and not null
	r, bad = ParseResults([]byte(`{"forma":"results","version":1,"graph":"g"}`))
	if bad != nil || r.Results == nil {
		t.Errorf("empty: %v %v", r, bad)
	}
}
