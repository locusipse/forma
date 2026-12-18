package store

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

const shopGraph = "../units/testdata/folders/graph"

// shopView builds the view of the shop, a graph of node folders with one
// parked service.
func shopView(t *testing.T) (View, Snapshot) {
	t.Helper()
	g, problems, err := arch.LoadFolders(shopGraph)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("the graph has an error: %v", p)
		}
	}
	hash, err := g.Hash()
	if err != nil {
		t.Fatal(err)
	}
	snap, err := DeriveFolders(g, hash)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), Folder, ViewFile)
	if err := BuildViewWith(path, snap, nil); err != nil {
		t.Fatal(err)
	}
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return v, snap
}

func TestDeriveFoldersRows(t *testing.T) {
	_, snap := shopView(t)
	rows := map[string]NodeRow{}
	for _, r := range snap.Nodes {
		rows[r.Name] = r
	}
	if r := rows["store.orders-in-sqlite"]; r.Status != "accepted" || r.Text != "Orders live in one SQLite file.\n\nIt keeps the shop to one process.\n" ||
		r.Parent != rows["store"].ID || r.System != "store" {
		t.Errorf("a decision: %+v", r)
	}
	if r := rows["store.tax-rounding"]; r.Status != "open" || r.Undo != "cheap" || r.Text != "Where does tax rounding happen?\n" {
		t.Errorf("a question: %+v", r)
	}
	if r := rows["shop"]; r.Kind != "product" || r.Parent != "" || r.System != "" {
		t.Errorf("the product: %+v", r)
	}
	if r := rows["store"]; r.Parent != rows["shop"].ID || r.System != "store" {
		t.Errorf("the system: %+v", r)
	}
	if !strings.HasSuffix(rows["store.orders"].File, "/node.json") {
		t.Errorf("file: %q", rows["store.orders"].File)
	}
	var edges []string
	for _, e := range snap.Edges {
		if e.Src == rows["store.orders-in-sqlite"].ID || e.Src == rows["store.plain-files"].ID {
			edges = append(edges, e.Rel)
		}
	}
	if got := strings.Join(edges, " "); got != "about about superseded-by" {
		t.Errorf("edges of two decisions: %s", got)
	}
	var evals []string
	for _, e := range snap.Evals {
		if e.Node == rows["store.orders"].ID || e.Node == rows["store.checkout"].ID || e.Node == rows["store.catalog"].ID {
			evals = append(evals, e.Kind+":"+e.ID[strings.Index(e.ID, ":")+1:])
		}
	}
	// by node ID: the feature, the library, then the service
	want := []string{"accept:accept:1", "promise:promise:1", "contract:contract:LIB-01a27f60-0000-7000-8000-000000000004"}
	if len(evals) != len(want) {
		t.Fatalf("evals: %v", evals)
	}
	for i := range want {
		if evals[i] != want[i] {
			t.Errorf("eval %d: %s, want %s", i, evals[i], want[i])
		}
	}
}

// A parked node is a row like any other, so every query
// still answers for it.
func TestParkedNodeStillAnswersQueries(t *testing.T) {
	v, _ := shopView(t)
	n := ask(t, v, "node", "store.reports")
	if n["kind"] != "service" || n["status"] != "parked" || n["intent"] != "Reports on sales." {
		t.Errorf("node: %v", n)
	}
	if got := ask(t, v, "node", "00000005"); got["id"] != n["id"] {
		t.Errorf("by ending: %v", got["id"])
	}
	wantList(t, "requires of the parked node", names(ask(t, v, "neighbours", "store.reports"), "requires"), []string{"store.orders"})
	wantList(t, "closure of the parked node", names(ask(t, v, "closure", "store.reports"), "requires"), []string{"store.orders", "store.catalog"})
	if m := ask(t, v, "status", "store.reports"); m["status"] != "unknown" {
		t.Errorf("status of the parked node: %v", m)
	}
	var found bool
	for _, x := range ask(t, v, "status")["nodes"].([]any) {
		if x.(map[string]any)["name"] == "store.reports" {
			found = true
		}
	}
	if !found {
		t.Error("the status of every node leaves the parked node out")
	}
	// a decision about it is still a record of the graph
	if d := ask(t, v, "node", "store.report-format"); d["status"] != "accepted" {
		t.Errorf("decision: %v", d)
	}
}

func TestFolderQueue(t *testing.T) {
	v, _ := shopView(t)
	wantList(t, "queue", names(ask(t, v, "queue"), "queue"), []string{"store.tax-rounding", "store.add-refunds"})
	wantList(t, "queue of store", names(ask(t, v, "queue", "store"), "queue"), []string{"store.tax-rounding", "store.add-refunds"})
}
