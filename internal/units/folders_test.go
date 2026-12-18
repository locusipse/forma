package units

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

const folderProject = "testdata/folders"

const (
	shopProd  = "PROD-01a27f60-0000-7000-8000-000000000001"
	shopOrd   = "SVC-01a27f60-0000-7000-8000-000000000003"
	shopRep   = "SVC-01a27f60-0000-7000-8000-000000000005"
	shopBill  = "SVC-01a27f60-0000-7000-8000-000000000006"
	shopFeat  = "FEAT-01a27f60-0000-7000-8000-000000000007"
	shopAdrDB = "ADR-01a27f60-0000-7000-8000-000000000008"
	shopAdr2  = "ADR-01a27f60-0000-7000-8000-000000000009"
)

// loadFolders reads a copy of the shop graph, after change edits its manifests.
func loadFolders(t *testing.T, change func(graph string)) (*Set, *arch.FolderGraph) {
	t.Helper()
	dir := testutil.Copy(t, filepath.Join(folderProject, "graph"))
	if change != nil {
		change(dir)
	}
	g, problems, err := arch.LoadFolders(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("the fixture has an error: %v", p)
		}
	}
	hash, err := g.Hash()
	if err != nil {
		t.Fatal(err)
	}
	snap, err := store.DeriveFolders(g, problems, hash)
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewFolders(g, snap)
	if err != nil {
		t.Fatal(err)
	}
	return s, g
}

func editManifest(t *testing.T, graph, id string, change func(m map[string]any)) {
	t.Helper()
	file := filepath.Join(graph, id, arch.NodeManifestFile)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	if b, err = json.MarshalIndent(m, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The prose file of a decision reaches the level four
// spec of the units it is about, the units under what it is about included,
// and a superseded decision does not.
func TestFolderSpecCarriesTheProseOfBoundDecisions(t *testing.T) {
	s, _ := loadFolders(t, nil)
	orders := s.Unit("store.orders")
	if orders == nil {
		t.Fatalf("no unit store.orders among %v", names(s))
	}
	golden(t, filepath.Join(folderProject, "specs", "store.orders.md"), s.Spec(orders))
	for _, c := range []struct {
		unit  string
		binds map[string]bool // text of a prose file, and whether the spec carries it
	}{
		{"store.orders", map[string]bool{
			"Orders live in one SQLite file.": true, "Money is an integer count of cents.": true,
			"Orders live in plain files.": false, "Reports are CSV.": false,
		}},
		{"store.billing", map[string]bool{
			"Orders live in one SQLite file.": false, "Money is an integer count of cents.": true,
			"Orders live in plain files.": false, "Reports are CSV.": false,
		}},
		{"store.catalog", map[string]bool{
			"Orders live in one SQLite file.": false, "Money is an integer count of cents.": true,
		}},
	} {
		d := section(t, s.spec(t, c.unit), "Decisions")
		for text, want := range c.binds {
			if got := strings.Contains(d, "> "+text); got != want {
				t.Errorf("%s: Decisions carries %q = %v, want %v:\n%s", c.unit, text, got, want, d)
			}
		}
	}
	// the second paragraph of a prose file is kept, with a blank quoted line between
	if d := section(t, s.spec(t, "store.orders"), "Decisions"); !strings.Contains(d, "> Orders live in one SQLite file.\n>\n> It keeps the shop to one process.\n") {
		t.Errorf("the paragraphs of the prose:\n%s", d)
	}
}

func TestFolderSpecNotDecided(t *testing.T) {
	s, _ := loadFolders(t, nil)
	nd := section(t, s.spec(t, "store.billing"), "Not decided")
	for _, want := range []string{"### Question `store.tax-rounding`", "- Undo: cheap", "- Option: Round each line.", "- Recommended: Round the total.", "> Where does tax rounding happen?", "None of them binds"} {
		if !strings.Contains(nd, want) {
			t.Errorf("billing: Not decided lacks %q:\n%s", want, nd)
		}
	}
	if nd := section(t, s.spec(t, "store.orders"), "Not decided"); !strings.Contains(nd, "### Proposal `store.add-refunds`") || strings.Contains(nd, "tax-rounding") {
		t.Errorf("orders: Not decided:\n%s", nd)
	}
	// answering the question and accepting the proposal takes them out
	s, _ = loadFolders(t, func(graph string) {
		editManifest(t, graph, "Q-01a27f60-0000-7000-8000-00000000000c", func(m map[string]any) { m["status"] = "answered" })
		editManifest(t, graph, "PROP-01a27f60-0000-7000-8000-00000000000d", func(m map[string]any) { m["status"] = "rejected" })
	})
	for _, name := range []string{"store.billing", "store.orders"} {
		if nd := section(t, s.spec(t, name), "Not decided"); !strings.HasPrefix(strings.TrimSpace(nd), "None.") {
			t.Errorf("%s: Not decided:\n%s", name, nd)
		}
	}
}

// A decision binds while it is accepted: superseding it takes its prose out.
func TestFolderSpecSupersededDecisionBindsNothing(t *testing.T) {
	s, _ := loadFolders(t, func(graph string) {
		editManifest(t, graph, shopAdrDB, func(m map[string]any) {
			m["status"] = "superseded"
			m["supersededBy"] = "ADR-01a27f60-0000-7000-8000-00000000000a"
		})
	})
	if d := section(t, s.spec(t, "store.orders"), "Decisions"); strings.Contains(d, "SQLite") {
		t.Errorf("a superseded decision binds:\n%s", d)
	}
}

// A parked node is out of the plan and still known.
func TestFolderParkedIsOutOfThePlan(t *testing.T) {
	s, g := loadFolders(t, nil)
	if got := strings.Join(names(s), " "); got != "store.billing store.catalog store.orders" {
		t.Errorf("units: %s", got)
	}
	hash, err := g.Hash()
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Plan(hash)
	if err != nil {
		t.Fatal(err)
	}
	var waves []string
	for _, w := range p.Waves {
		var names []string
		for _, u := range w {
			names = append(names, u.Unit)
		}
		waves = append(waves, strings.Join(names, ","))
	}
	if got := strings.Join(waves, " | "); got != "store.catalog | store.orders | store.billing" {
		t.Errorf("waves: %s", got)
	}
	if strings.Contains(string(p.JSON()), "reports") || strings.Contains(string(p.JSON()), shopRep) {
		t.Errorf("the plan names the parked node:\n%s", p.JSON())
	}
	// still in the graph, found by name and by ending, and its record still binds
	n, err := g.Resolve("store.reports")
	if err != nil || n.ID != shopRep || !n.Parked() {
		t.Errorf("the parked node: %v %v", n, err)
	}
	if m, err := g.Resolve("00000005"); err != nil || m != n {
		t.Errorf("by ending: %v %v", m, err)
	}
	var bound []string
	b, _ := g.RecordsAbout(n)
	for _, r := range b {
		bound = append(bound, r.Path)
	}
	if got := strings.Join(bound, " "); got != "store.money-in-cents store.report-format" {
		t.Errorf("the decisions that bind a parked node: %s", got)
	}
}

// A parked unit is out of the plan, and a parked feature's change with it.
// Nothing active waits on a parked unit: lint refuses a requirement of one.
func TestFolderParkedLeavesWaitsAndChanges(t *testing.T) {
	s, g := loadFolders(t, func(graph string) {
		editManifest(t, graph, shopBill, func(m map[string]any) { m["status"] = "parked" })
		editManifest(t, graph, shopFeat, func(m map[string]any) { m["status"] = "parked" })
	})
	if got := strings.Join(names(s), " "); got != "store.catalog store.orders" {
		t.Errorf("units: %s", got)
	}
	for _, u := range s.Units {
		if len(u.Features) != 0 {
			t.Errorf("%s has the changes %v of a parked feature", u.Name, u.Features)
		}
	}
	hash, _ := g.Hash()
	p, err := s.Plan(hash)
	if err != nil || len(p.Waves) != 2 || len(p.Waves[0]) != 1 || len(p.Waves[1]) != 1 {
		t.Errorf("plan: %v %+v", err, p)
	}
}

// Parking a node parks what is nested under it: a unit nested in a parked
// node is no unit and is not in the plan, and a feature nested in it lands
// nothing.
func TestFolderParkedParentLeavesItsNestedUnitsOut(t *testing.T) {
	s, g := loadFolders(t, func(graph string) {
		editManifest(t, graph, shopBill, func(m map[string]any) { m["parent"] = shopRep })
		editManifest(t, graph, shopFeat, func(m map[string]any) { m["parent"] = shopRep })
	})
	if got := strings.Join(names(s), " "); got != "store.catalog store.orders" {
		t.Errorf("units: %s", got)
	}
	for _, u := range s.Units {
		if len(u.Features) != 0 {
			t.Errorf("%s has the changes %v of a feature under a parked node", u.Name, u.Features)
		}
	}
	if n := g.ByID(shopBill); n == nil || !n.Parked() || n.OwnParked() {
		t.Errorf("billing is parked by the node it is under: %+v", n)
	}
	hash, _ := g.Hash()
	if p, err := s.Plan(hash); err != nil || len(p.Waves) != 2 {
		t.Errorf("plan: %v %+v", err, p)
	}
}

func TestFolderFeaturesLand(t *testing.T) {
	s, _ := loadFolders(t, nil)
	f := s.Unit("store.orders").Features
	if len(f) != 1 || f[0].Name != "store.checkout" || f[0].Row.ID != shopFeat {
		t.Errorf("features of orders: %+v", f)
	}
	hash, _ := s.folder.Hash()
	p, _ := s.Plan(hash)
	if c := p.Waves[1][0].Changes; len(c) != 1 || c[0].Feature != "store.checkout" {
		t.Errorf("changes in the plan: %+v", c)
	}
}

func TestFolderNamesEqualIgnoringCase(t *testing.T) {
	g, _, err := arch.LoadFolders(func() string {
		dir := testutil.Copy(t, filepath.Join(folderProject, "graph"))
		editManifest(t, dir, shopBill, func(m map[string]any) { m["name"] = "Orders" })
		return dir
	}())
	if err != nil {
		t.Fatal(err)
	}
	snap, err := store.DeriveFolders(g, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = NewFolders(g, snap)
	var ce *CaseError
	if !errors.As(err, &ce) {
		t.Errorf("want a CaseError, got %v", err)
	}
}

func TestFolderPlanHashFollowsTheFolders(t *testing.T) {
	_, g := loadFolders(t, nil)
	h1, _ := g.Hash()
	h2, _ := g.Hash()
	if h1 != h2 {
		t.Fatal("the hash differs between two reads")
	}
	if err := os.WriteFile(filepath.Join(g.Dir, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h3, _ := g.Hash(); h3 != h1 {
		t.Error("a dot file changed the hash")
	}
	if err := os.WriteFile(filepath.Join(g.Dir, shopAdrDB, "reason.md"), []byte("Changed.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if h4, _ := g.Hash(); h4 == h1 {
		t.Error("a change to a prose file did not change the hash")
	}
}
