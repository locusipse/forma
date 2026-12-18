package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

const shopGraph = "../units/testdata/folders/graph"

// shopView builds the view of the shop, a graph of node folders with one
// parked service.
func shopView(t *testing.T) (View, Snapshot) {
	t.Helper()
	g, problems, err := arch.Load(shopGraph)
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
	snap, err := Derive(g, problems, hash)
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

func TestDeriveRows(t *testing.T) {
	_, snap := shopView(t)
	rows := map[string]NodeRow{}
	for _, r := range snap.Nodes {
		rows[r.Name] = r
	}
	if r := rows["store.orders-in-sqlite"]; r.Status != "accepted" || r.Text != "Orders live in one SQLite file.\n\nIt keeps the shop to one process." ||
		r.Parent != rows["store"].ID || r.System != "store" {
		t.Errorf("a decision: %+v", r)
	}
	if r := rows["store.tax-rounding"]; r.Status != "open" || r.Undo != "cheap" || r.Text != "Where does tax rounding happen?" {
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
	// in the order the nodes were minted: the service, the library, then the feature
	want := []string{"contract:contract:LIB-01a27f60-0000-7000-8000-000000000004", "promise:promise:1", "accept:accept:1"}
	if len(evals) != len(want) {
		t.Fatalf("evals: %v", evals)
	}
	for i := range want {
		if evals[i] != want[i] {
			t.Errorf("eval %d: %s, want %s", i, evals[i], want[i])
		}
	}
}

// A budget is a measure and may have no limit: its row has an empty under,
// as a budget written with no under did.
func TestDeriveBudgetWithoutUnder(t *testing.T) {
	dir := t.TempDir()
	lib := testutil.Lib("cache", "")
	lib.Props["exposes"] = []any{map[string]any{"names": []any{"get"}, "budget": map[string]any{"measure": "Read 1,000 tokens"}}}
	testutil.WriteGraph(t, dir, lib)
	g, problems, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("a budget with no under has an error: %v", p)
		}
	}
	snap, err := Derive(g, problems, "h")
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, e := range snap.Evals {
		if e.Kind == "budget" {
			found = true
			if e.Text != "Read 1,000 tokens" || e.Under != "" || e.Subject != "get" {
				t.Errorf("budget row: %+v", e)
			}
		}
	}
	if !found {
		t.Error("no budget row")
	}
	if len(snap.Exposes) != 1 || len(snap.Exposes[0].Budgets) != 1 || snap.Exposes[0].Budgets[0].Text != "Read 1,000 tokens" || snap.Exposes[0].Budgets[0].Under != "" {
		t.Errorf("exposes: %+v", snap.Exposes)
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

// The warnings of lint are the gap rows, and the shape rows are made from the
// rows. A parked node has neither: it is left out, and a node nested under a
// parked one is parked with it.
func TestDeriveGapsAndShapeRows(t *testing.T) {
	_, snap := shopView(t)
	var gaps []string
	for _, g := range snap.Gaps {
		if !strings.HasSuffix(g.File, "/node.json") || g.Line != 1 {
			t.Errorf("a gap has no place: %+v", g)
		}
		gaps = append(gaps, g.Code+" "+g.Msg)
	}
	want := []string{
		`no-contract requires "store.orders" names nothing it uses`,
		`no-pattern "store.catalog" follows no pattern`,
		`no-evals "store.orders" has no accept, invariant, budget or promise`,
		`no-pattern "store.orders" follows no pattern`,
		`no-contract requires "store.orders" names nothing it uses`,
		`no-evals "store.billing" has no accept, invariant, budget or promise`,
		`no-pattern "store.billing" follows no pattern`,
		`no-evals "store" has no accept, invariant, budget or promise`,
	}
	if strings.Join(gaps, "\n") != strings.Join(want, "\n") {
		t.Errorf("gaps:\n%s\nwant:\n%s", strings.Join(gaps, "\n"), strings.Join(want, "\n"))
	}
	if len(snap.Shape) != 1 || snap.Shape[0].Code != ShapeOrphan || !strings.Contains(snap.Shape[0].Msg, "store.billing") {
		t.Errorf("shape: %+v", snap.Shape)
	}
}

func TestDeriveParkedRowsAreLeftOutOfGapsAndShape(t *testing.T) {
	dir := testutil.Copy(t, shopGraph)
	nest := func(id string, change func(m map[string]any)) {
		file := filepath.Join(dir, id, arch.NodeManifestFile)
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		change(m)
		b, _ = json.MarshalIndent(m, "", "  ")
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	const rep, bill = "SVC-01a27f60-0000-7000-8000-000000000005", "SVC-01a27f60-0000-7000-8000-000000000006"
	nest(bill, func(m map[string]any) { m["parent"] = rep }) // under the parked reports
	g, problems, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := Derive(g, problems, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range snap.Nodes {
		if r.Name == "store.reports.billing" && r.Status != arch.StatusParked {
			t.Errorf("billing is under a parked node and its row says %q", r.Status)
		}
	}
	for _, g := range snap.Gaps {
		if strings.Contains(g.Msg, "billing") || strings.Contains(g.Msg, "reports") {
			t.Errorf("a parked node has a gap: %+v", g)
		}
	}
	if len(snap.Shape) != 0 {
		t.Errorf("a parked node has a shape row: %+v", snap.Shape)
	}
}
