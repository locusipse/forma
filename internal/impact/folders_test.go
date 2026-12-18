package impact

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

const shop = "../units/testdata/folders/graph"

const (
	sysID  = "SYS-01a27f60-0000-7000-8000-000000000002"
	catID  = "LIB-01a27f60-0000-7000-8000-000000000004"
	ordID  = "SVC-01a27f60-0000-7000-8000-000000000003"
	repID  = "SVC-01a27f60-0000-7000-8000-000000000005"
	billID = "SVC-01a27f60-0000-7000-8000-000000000006"
	featID = "FEAT-01a27f60-0000-7000-8000-000000000007"
	adrID  = "ADR-01a27f60-0000-7000-8000-000000000008"
	qID    = "Q-01a27f60-0000-7000-8000-00000000000c"
	propID = "PROP-01a27f60-0000-7000-8000-00000000000d"
	prodID = "PROD-01a27f60-0000-7000-8000-000000000001"
)

func readGraph(t *testing.T, dir string) *arch.FolderGraph {
	t.Helper()
	g, problems, err := arch.LoadFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("the graph has an error: %v", p)
		}
	}
	return g
}

func editJSON(t *testing.T, dir, id string, change func(m map[string]any)) {
	t.Helper()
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
	if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// compare reads the shop graph, the same graph after change, and compares them.
func compare(t *testing.T, change func(dir string)) FolderReport {
	t.Helper()
	dir := testutil.Copy(t, shop)
	change(dir)
	rep, err := CompareFolders(readGraph(t, shop), readGraph(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func staleNames(r FolderReport) string {
	var out []string
	for _, u := range r.Units {
		out = append(out, u.Name)
	}
	return strings.Join(out, " ")
}

func nodeNames(list []Node) string {
	var out []string
	for _, n := range list {
		out = append(out, n.Name)
	}
	return strings.Join(out, " ")
}

func TestCompareFoldersSameGraph(t *testing.T) {
	rep := compare(t, func(string) {})
	if !rep.Empty() {
		t.Errorf("the same graph differs: %+v", rep)
	}
}

// A change to anything in a node's folder makes the node stale, and the units
// that require it with it.
func TestCompareFoldersAChangeInTheFolderStalesTheNode(t *testing.T) {
	rep := compare(t, func(dir string) {
		editJSON(t, dir, ordID, func(m map[string]any) { m["intent"] = "Takes orders." })
	})
	if got := nodeNames(rep.Nodes.Changed); got != "store.orders" {
		t.Errorf("changed: %s", got)
	}
	if got := staleNames(rep); got != "store.billing store.orders" {
		t.Errorf("stale: %s", got)
	}
	// the library below it stays clean
	rep = compare(t, func(dir string) {
		editJSON(t, dir, billID, func(m map[string]any) { m["intent"] = "Bills." })
	})
	if got := staleNames(rep); got != "store.billing" {
		t.Errorf("stale: %s", got)
	}
}

// A file the manifest lists counts like the manifest: a change to its bytes
// changes the folder.
func TestCompareFoldersAProseFileChangeStalesTheNodeItNames(t *testing.T) {
	rep := compare(t, func(dir string) {
		if err := os.WriteFile(filepath.Join(dir, adrID, "reason.md"), []byte("Orders live in a server.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if got := nodeNames(rep.Nodes.Changed); got != "store.orders-in-sqlite" {
		t.Errorf("changed: %s", got)
	}
	if got := staleNames(rep); got != "store.billing store.orders" {
		t.Errorf("stale: %s", got)
	}
}

func TestCompareFoldersDotNamesChangeNothing(t *testing.T) {
	rep := compare(t, func(dir string) {
		testutil.Write(t, dir, map[string]string{
			".DS_Store": "x", ordID + "/.DS_Store": "x", ordID + "/.cache/a": "x",
		})
	})
	if !rep.Empty() {
		t.Errorf("a dot name changed the report: %+v", rep)
	}
}

// An added decision stales the nodes it names, and every unit under them.
func TestCompareFoldersDecisionStalesWhatItNames(t *testing.T) {
	const newID = "ADR-01a27f60-0000-7000-8000-0000000000aa"
	add := func(about string) func(dir string) {
		return func(dir string) {
			testutil.Write(t, dir, map[string]string{newID + "/node.json": `{"forma":"node","version":1,"id":"` + newID +
				`","kind":"decision","name":"new-rule","parent":"` + sysID + `","status":"accepted","about":["` + about + `"],"files":[]}`})
		}
	}
	for _, c := range []struct{ about, want string }{
		{billID, "store.billing"},
		{ordID, "store.billing store.orders"},
		{catID, "store.billing store.catalog store.orders"},
		{sysID, "store.billing store.catalog store.orders"},
		{prodID, "store.billing store.catalog store.orders"},
		{featID, "store.billing store.orders"}, // a feature's decision reaches the units it lands on
	} {
		rep := compare(t, add(c.about))
		if got := nodeNames(rep.Nodes.Added); got != "store.new-rule" {
			t.Errorf("about %s: added %s", c.about, got)
		}
		if got := staleNames(rep); got != c.want {
			t.Errorf("a decision about %s: stale %q, want %q", c.about, got, c.want)
		}
	}
}

func TestCompareFoldersSupersededDecisionStalesWhatItNames(t *testing.T) {
	rep := compare(t, func(dir string) {
		editJSON(t, dir, adrID, func(m map[string]any) {
			m["status"] = "superseded"
			m["supersededBy"] = "ADR-01a27f60-0000-7000-8000-00000000000a"
		})
	})
	if got := nodeNames(rep.Nodes.Changed); got != "store.orders-in-sqlite" {
		t.Errorf("changed: %s", got)
	}
	if got := staleNames(rep); got != "store.billing store.orders" {
		t.Errorf("stale: %s", got)
	}
}

func TestCompareFoldersRemovedDecisionStalesWhatItNamed(t *testing.T) {
	rep := compare(t, func(dir string) {
		if err := os.RemoveAll(filepath.Join(dir, adrID)); err != nil {
			t.Fatal(err)
		}
		// the decision it replaced pointed at it
		editJSON(t, dir, "ADR-01a27f60-0000-7000-8000-000000000009", func(m map[string]any) {
			m["supersededBy"] = "ADR-01a27f60-0000-7000-8000-00000000000a"
		})
	})
	if got := nodeNames(rep.Nodes.Removed); got != "store.orders-in-sqlite" {
		t.Errorf("removed: %s", got)
	}
	if got := staleNames(rep); !strings.Contains(got, "store.orders") {
		t.Errorf("stale: %s", got)
	}
}

// A proposal or a question stales nothing, whatever happens to it.
func TestCompareFoldersProposalsAndQuestionsStaleNothing(t *testing.T) {
	const newQ = "Q-01a27f60-0000-7000-8000-0000000000bb"
	rep := compare(t, func(dir string) {
		editJSON(t, dir, qID, func(m map[string]any) { m["status"] = "answered" })
		editJSON(t, dir, propID, func(m map[string]any) { m["status"] = "accepted" })
		testutil.Write(t, dir, map[string]string{newQ + "/node.json": `{"forma":"node","version":1,"id":"` + newQ +
			`","kind":"question","name":"new-question","parent":"` + sysID + `","status":"open","undo":"cheap","about":["` + ordID +
			`"],"options":["a"],"files":[]}`})
	})
	if got := nodeNames(rep.Nodes.Changed); got != "store.add-refunds store.tax-rounding" {
		t.Errorf("changed: %s", got)
	}
	if got := nodeNames(rep.Nodes.Added); got != "store.new-question" {
		t.Errorf("added: %s", got)
	}
	if len(rep.Units) != 0 {
		t.Errorf("stale: %s", staleNames(rep))
	}
}

// A feature stales the units it lands on.
func TestCompareFoldersFeatureStalesWhatItLandsOn(t *testing.T) {
	rep := compare(t, func(dir string) {
		editJSON(t, dir, featID, func(m map[string]any) { m["intent"] = "Pays." })
	})
	if got := staleNames(rep); got != "store.billing store.orders" {
		t.Errorf("stale: %s", got)
	}
}

// A parked node is built nowhere: changing it stales nothing; parking and
// unparking change what the units that require it wait on.
func TestCompareFoldersParked(t *testing.T) {
	rep := compare(t, func(dir string) {
		editJSON(t, dir, repID, func(m map[string]any) { m["intent"] = "Reports." })
	})
	if got := nodeNames(rep.Nodes.Changed); got != "store.reports" || len(rep.Units) != 0 {
		t.Errorf("a change to a parked node: changed %s, stale %s", got, staleNames(rep))
	}
	rep = compare(t, func(dir string) {
		editJSON(t, dir, repID, func(m map[string]any) { delete(m, "status") })
	})
	if got := staleNames(rep); got != "store.reports" {
		t.Errorf("unparked: stale %q", got)
	}
	rep = compare(t, func(dir string) {
		editJSON(t, dir, ordID, func(m map[string]any) { m["status"] = "parked" })
	})
	// orders left the plan; what waited on it is rebuilt
	if got := staleNames(rep); got != "store.billing" {
		t.Errorf("parked: stale %q", got)
	}
}

// A new name for a system is a new name for every node under it, and a spec
// is named by it.
func TestCompareFoldersRenameChangesTheNamesBelow(t *testing.T) {
	rep := compare(t, func(dir string) {
		editJSON(t, dir, sysID, func(m map[string]any) { m["name"] = "shop-floor" })
	})
	if got := staleNames(rep); got != "shop-floor.billing shop-floor.catalog shop-floor.orders" {
		t.Errorf("stale: %s", got)
	}
}
