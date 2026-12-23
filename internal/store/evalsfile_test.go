package store

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

func exampleSnapshot(t *testing.T, dir string) Snapshot {
	t.Helper()
	return buildFrom(t, dir, filepath.Join(t.TempDir(), ViewFile))
}

// The eval data file lists every eval of the view once, in the view's order,
// and the same graph gives the same bytes wherever it is.
func TestEvalsFileHoldsEveryEvalOnce(t *testing.T) {
	snap := exampleSnapshot(t, example)
	b, err := EvalsFile(snap)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Forma   string
		Version int
		Graph   string
		Evals   []map[string]any
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Forma != "evals" || doc.Version != 1 || doc.Graph != snap.Built || len(doc.Evals) != len(snap.Evals) {
		t.Fatalf("%s %d %s %d", doc.Forma, doc.Version, doc.Graph, len(doc.Evals))
	}
	for i, e := range doc.Evals {
		if e["id"] != snap.Evals[i].ID || e["node"] != snap.Evals[i].Node || e["kind"] != snap.Evals[i].Kind {
			t.Errorf("eval %d: %v", i, e)
		}
	}
	byKind := map[string]int{}
	for _, e := range snap.Evals {
		byKind[e.Kind]++
	}
	if byKind["contract"] != 7 || byKind["accept"] != 1 || byKind["budget"] != 1 {
		t.Errorf("kinds %v", byKind)
	}
	find := func(node, kind string) map[string]any {
		for _, e := range doc.Evals {
			if e["name"] == node && e["kind"] == kind {
				return e
			}
		}
		t.Fatalf("no %s of %s", kind, node)
		return nil
	}
	acc := find("lending.borrow-a-book", "accept")
	if acc["given"].([]any)[0] != "a book with one free copy" || acc["then"].([]any)[0] != "the loan has a due date" ||
		len(acc["lands"].([]any)) != 1 || !strings.HasPrefix(acc["lands"].([]any)[0].(string), "SVC-") {
		t.Errorf("accept: %v", acc)
	}
	if _, ok := find("lending.loans", "invariant")["lands"]; ok {
		t.Error("an invariant of a service lands nowhere")
	}
	bud := find("catalog.search", "budget")
	if bud["under"] != "20ms" || bud["subject"].([]any)[0] != "find-book" || bud["text"] != "Search 10,000 books" {
		t.Errorf("budget: %v", bud)
	}
	if s := find("lending.loans", "promise")["subject"].([]any); len(s) != 2 || s[0] != "lend" || s[1] != "return-copy" {
		t.Errorf("promise subject: %v", s)
	}
	desk := find("lending.desk", "contract")
	ex := desk["exposes"].([]any)
	if len(desk["uses"].([]any)) != 2 || desk["provider_name"] != "lending.loans" || len(ex) != 2 ||
		ex[0].(map[string]any)["promises"].([]any)[0] != "A loan is recorded before the call returns." ||
		!strings.HasSuffix(desk["id"].(string), ":contract:"+desk["provider"].(string)) {
		t.Errorf("contract: %v", desk)
	}

	again, err := EvalsFile(exampleSnapshot(t, testutil.Copy(t, example)))
	if err != nil || string(again) != string(b) {
		t.Errorf("the same graph in another folder gives other bytes (%v)", err)
	}
	if b[len(b)-1] != '\n' {
		t.Error("no newline at the end")
	}
}

// A graph with no evals has an empty list, not null.
func TestEvalsFileOfAGraphWithNoEvals(t *testing.T) {
	b, err := EvalsFile(Snapshot{Hash: "h"})
	if err != nil || !strings.Contains(string(b), `"evals": []`) {
		t.Errorf("%v\n%s", err, b)
	}
}
