package units

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/store"
)

var update = flag.Bool("update", false, "write the expected specs and plan under testdata from the current output")

const example = "../../examples/graph/lending-desk"

// load reads the graph of a project folder as the commands do and returns
// its units and the hash of its files.
func load(t *testing.T, project string) (*Set, string) {
	t.Helper()
	dir, err := arch.Dir(project)
	if err != nil {
		t.Fatal(err)
	}
	g, hash := loadGraph(t, dir)
	snap, err := store.Derive(g, nil, hash)
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(g, snap)
	if err != nil {
		t.Fatal(err)
	}
	return s, hash
}

// loadGraph reads the graph folder and fails the test on a lint error.
func loadGraph(t *testing.T, dir string) (*arch.Graph, string) {
	t.Helper()
	hash, err := store.GraphHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	g, problems, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("the fixture has an error: %v", p)
		}
	}
	return g, hash
}

func names(s *Set) []string {
	var out []string
	for _, u := range s.Units {
		out = append(out, u.Name)
	}
	return out
}

// section returns the text under the "## <title>" heading of a spec, up to
// the next heading of that level.
func section(t *testing.T, spec, title string) string {
	t.Helper()
	_, rest, ok := strings.Cut(spec, "\n## "+title+"\n")
	if !ok {
		t.Fatalf("no section %q in\n%s", title, spec)
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

func (s *Set) spec(t *testing.T, name string) string {
	t.Helper()
	u := s.Unit(name)
	if u == nil {
		t.Fatalf("no unit %q among %v", name, names(s))
	}
	return string(s.Spec(u))
}

// golden compares data with the file under testdata, or writes it with -update.
func golden(t *testing.T, path string, data []byte) {
	t.Helper()
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (go test ./internal/units -update writes it)", err)
	}
	if string(want) != string(data) {
		t.Errorf("%s differs from the output (go test ./internal/units -update rewrites it)\n--- want\n%s\n--- got\n%s", path, want, data)
	}
}

// Acceptance check 5: one level four spec per component, and none for a
// system, an outside node, a feature or a record. Each is compared with the
// spec kept under testdata, which only -update rewrites.
func TestCheck5SpecPerComponent(t *testing.T) {
	s, _ := load(t, example)
	want := []string{"catalog.model", "catalog.search", "catalog.search.ranking", "lending.desk", "lending.loans"}
	if got := names(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("units %v, want %v", got, want)
	}
	// the units are exactly the nodes of the four component kinds
	g, _, err := arch.Load(filepath.Join(example, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	var comps []string
	for _, n := range g.Nodes {
		if IsUnitKind(n.Kind) {
			comps = append(comps, n.Path)
		}
	}
	sort.Strings(comps)
	if !reflect.DeepEqual(comps, want) {
		t.Errorf("components %v, units %v", comps, want)
	}
	for _, u := range s.Units {
		spec := s.Spec(u)
		if !strings.HasPrefix(string(spec), "# "+u.Name+"\n") || !strings.Contains(string(spec), u.Row.ID) {
			t.Errorf("%s: spec does not start with the unit's name or hold its ID", u.Name)
		}
		golden(t, filepath.Join("testdata", "lending-desk", "specs", u.Name+".md"), spec)
	}
	if *update {
		return
	}
	// no kept spec is left for anything that is not a unit
	files, err := filepath.Glob(filepath.Join("testdata", "lending-desk", "specs", "*.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(want) {
		t.Errorf("%d kept specs for %d units: %v", len(files), len(want), files)
	}
	for _, kind := range []string{"system", "outside", "feature", "decision", "proposal", "question"} {
		for _, n := range g.Nodes {
			if n.Kind == kind && s.Unit(n.Path) != nil {
				t.Errorf("%s %s is a unit", kind, n.Path)
			}
		}
	}
}

// The spec of a unit holds its pattern, its evals and its own lines, and of
// what it requires only what that node exposes.
func TestCheck5SpecHoldsTheNode(t *testing.T) {
	s, _ := load(t, example)
	loans := s.spec(t, "lending.loans")
	for _, want := range []string{
		"`service`, version `1`",
		"another repository",
		"SVC-01a27f54-f150-72c7-b4e4-686007be85e8:invariant:1",
		"SVC-01a27f54-f150-72c7-b4e4-686007be85e8:promise:1",
		"FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14:accept:1` accept (feature `lending.borrow-a-book`)",
	} {
		if !strings.Contains(loans, want) {
			t.Errorf("lending.loans lacks %q", want)
		}
	}
	// the accept lines of a feature belong to the feature; its other lines do not
	if strings.Contains(loans, "Every change to a loan leaves one audit entry") {
		t.Error("an invariant of a feature is an eval of the unit")
	}
	model := s.spec(t, "catalog.model")
	for _, want := range []string{"## Entities", "`Book`", "Field `isbn`: text, unique", "Belongs to `Book`"} {
		if !strings.Contains(model, want) {
			t.Errorf("catalog.model lacks %q", want)
		}
	}
	if strings.Contains(loans, "## Entities") {
		t.Error("a service has entities")
	}
}

// Acceptance check 5: a unit's spec has, of what it requires, only its
// exposed interface: nothing of its intent, invariants, owns, entities or
// nested nodes.
func TestCheck5OnlyExposedInterface(t *testing.T) {
	s, _ := load(t, "testdata/exposed")
	secrets := []string{"SECRET", "SecretEntity", "secret-field", "inner-call", "app.store.inner", "relational-model", "keyed-store", "Nested in"}

	// uses "get": the names it exposes in the same line as get and put are
	// not given, nor is purge; the unit requires rows too, with no uses
	client := s.spec(t, "app.client")
	req := section(t, client, "Requires")
	for _, want := range []string{
		"### `app.store`", "Uses: `get`", "#### `get`", "Get returns what put stored.", "Get one key, under 5ms",
		"Takes: Key", "Gives: Value", "Fails: Missing",
		"### `app.rows`", "Names nothing it uses", "#### `Row`", "Gives: RowShape",
	} {
		if !strings.Contains(req, want) {
			t.Errorf("app.client Requires lacks %q:\n%s", want, req)
		}
	}
	for _, not := range append([]string{"purge", "`put`"}, secrets...) {
		if strings.Contains(client, not) {
			t.Errorf("app.client has %q", not)
		}
	}
	if strings.Contains(client, "STORE-DECISION") {
		t.Error("a decision about a required node binds the requiring unit")
	}

	// uses two names, one with access; the used names only, in the order written
	tool := section(t, s.spec(t, "app.tool"), "Requires")
	if !strings.Contains(tool, "Uses: `purge`, `put` (write)") {
		t.Errorf("uses missing:\n%s", tool)
	}
	if strings.Index(tool, "#### `purge`") > strings.Index(tool, "#### `put`") || !strings.Contains(tool, "#### `purge`") {
		t.Errorf("exposes not in the order of the uses:\n%s", tool)
	}
	if strings.Contains(tool, "#### `get`") || !strings.Contains(tool, "SECRET-PURGE-PROMISE") {
		t.Errorf("wrong exposes for uses purge and put:\n%s", tool)
	}
	for _, not := range []string{"SECRET-INTENT", "SECRET-INVARIANT", "SECRET-OWNS", "SECRET-CHILD", "inner-call"} {
		if strings.Contains(tool, not) {
			t.Errorf("app.tool Requires has %q", not)
		}
	}

	// the node's own spec does have its own lines
	store := s.spec(t, "app.store")
	for _, want := range []string{"SECRET-INTENT", "SECRET-OWNS/store/**", "SECRET-INVARIANT", "`get`, `put`", "keyed-store"} {
		if !strings.Contains(store, want) {
			t.Errorf("app.store lacks %q", want)
		}
	}
	for _, not := range []string{"SECRET-CHILD", "inner-call"} {
		if strings.Contains(store, not) {
			t.Errorf("app.store has the nested node's %q", not)
		}
	}
	inner := s.spec(t, "app.store.inner")
	if !strings.Contains(inner, "Nested in: `app.store`") || !strings.Contains(inner, "SECRET-CHILD-INTENT") || strings.Contains(inner, "SECRET-INTENT") {
		t.Errorf("app.store.inner:\n%s", inner)
	}
	rows := s.spec(t, "app.rows")
	for _, want := range []string{"SecretEntity", "secret-field", "- Class: burn", "- State: kept", "- Flagged: yes"} {
		if !strings.Contains(rows, want) {
			t.Errorf("app.rows lacks %q", want)
		}
	}
}

// Acceptance check 5: an accepted decision binds the units it is about, the
// units nested in what it is about and the units of its system; a superseded
// decision binds nothing; an open question or proposal is given as not
// decided, and an answered question or a closed proposal is not given.
func TestCheck5DecisionsBind(t *testing.T) {
	s, _ := load(t, example)
	for _, name := range []string{"catalog.model", "catalog.search", "catalog.search.ranking"} {
		spec := s.spec(t, name)
		if d := section(t, spec, "Decisions"); !strings.Contains(d, "### Decision `use-sqlite`") || !strings.Contains(d, "> The catalog is kept in one SQLite file.") {
			t.Errorf("%s: use-sqlite does not bind:\n%s", name, d)
		}
		if strings.Contains(spec, "plain-files") || strings.Contains(spec, "one text file per book") {
			t.Errorf("%s: a superseded decision appears", name)
		}
	}
	// the open question and proposal are about the lending system
	for _, name := range []string{"lending.loans", "lending.desk"} {
		spec := s.spec(t, name)
		if d := section(t, spec, "Decisions"); strings.Contains(d, "reminder-timing") || strings.Contains(d, "add-reservations") || strings.Contains(d, "### Decision") {
			t.Errorf("%s: Decisions holds an undecided record:\n%s", name, d)
		}
		nd := section(t, spec, "Not decided")
		for _, want := range []string{"### Question `reminder-timing`", "- Undo: cheap", "- Option: Send one reminder on the due date.", "- Recommended: Send one reminder two days before the due date.", "### Proposal `add-reservations`", "None of them binds"} {
			if !strings.Contains(nd, want) {
				t.Errorf("%s: Not decided lacks %q", name, want)
			}
		}
	}
	if nd := section(t, s.spec(t, "catalog.model"), "Not decided"); !strings.HasPrefix(strings.TrimSpace(nd), "None.") {
		t.Errorf("catalog.model: Not decided:\n%s", nd)
	}

	// every status, and the scope: the system, the node, the node it is nested in
	e, _ := load(t, "testdata/exposed")
	for _, name := range []string{"app.store", "app.store.inner", "app.client"} {
		spec := e.spec(t, name)
		d := section(t, spec, "Decisions")
		if !strings.Contains(d, "SYSTEM-DECISION") {
			t.Errorf("%s: the decision about the system does not bind", name)
		}
		bindsStore := name != "app.client"
		if got := strings.Contains(d, "STORE-DECISION"); got != bindsStore {
			t.Errorf("%s: store decision binds = %v, want %v", name, got, bindsStore)
		}
		nd := section(t, spec, "Not decided")
		for _, rec := range []string{"OPEN-PROPOSAL", "OPEN-QUESTION"} {
			if got := strings.Contains(nd, rec); got != bindsStore {
				t.Errorf("%s: %s in Not decided = %v, want %v", name, rec, got, bindsStore)
			}
		}
		for _, gone := range []string{"OLD-STORE-DECISION", "REJECTED-PROPOSAL", "ACCEPTED-PROPOSAL", "ANSWERED-QUESTION"} {
			if strings.Contains(spec, gone) {
				t.Errorf("%s has %s", name, gone)
			}
		}
	}
	if sp := e.spec(t, "app.store"); !strings.Contains(sp, "About: `app.store`") {
		t.Errorf("a record does not say what it is about:\n%s", section(t, sp, "Decisions"))
	}
}

// The same graph gives the same bytes, and a spec holds no time.
func TestSpecByteStable(t *testing.T) {
	for _, project := range []string{example, "testdata/exposed", "testdata/order"} {
		a, ha := load(t, project)
		b, hb := load(t, project)
		if ha != hb {
			t.Fatal("the hash changed")
		}
		for i, u := range a.Units {
			if string(a.Spec(u)) != string(b.Spec(b.Units[i])) || string(a.Spec(u)) != string(a.Spec(u)) {
				t.Errorf("%s: two runs differ", u.Name)
			}
		}
		pa, _ := a.Plan(ha)
		pb, _ := b.Plan(hb)
		if string(pa.JSON()) != string(pb.JSON()) {
			t.Errorf("%s: the plan differs between runs", project)
		}
	}
}

// The waves follow the requires lines, a wave is in the order of the names
// and a feature is one change to each unit it requires.
func TestPlanOrder(t *testing.T) {
	s, hash := load(t, "testdata/order")
	p, err := s.Plan(hash)
	if err != nil {
		t.Fatal(err)
	}
	if p.Forma != "plan" || p.Version != 1 || p.Graph != hash {
		t.Errorf("header %q %d %q", p.Forma, p.Version, p.Graph)
	}
	var got [][]string
	wave := map[string]int{}
	for i, w := range p.Waves {
		var row []string
		for _, u := range w {
			row = append(row, u.Unit)
			wave[u.Unit] = i
		}
		got = append(got, row)
	}
	// alpha, mid and zeta require nothing, whatever the order of the file;
	// top waits on alpha and zeta (the outside node is not a unit); apex on top
	want := [][]string{{"shop.alpha", "shop.mid", "shop.zeta"}, {"shop.top"}, {"shop.apex"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("waves %v, want %v", got, want)
	}
	byName := map[string]PlanUnit{}
	for _, w := range p.Waves {
		for _, u := range w {
			byName[u.Unit] = u
			for _, dep := range u.Waits {
				if wave[dep] >= wave[u.Unit] {
					t.Errorf("%s is in wave %d, not after %s in wave %d", u.Unit, wave[u.Unit], dep, wave[dep])
				}
			}
			if u.Spec != "generated/specs/"+u.Unit+".md" {
				t.Errorf("%s: spec %s", u.Unit, u.Spec)
			}
		}
	}
	if w := byName["shop.apex"].Waits; !reflect.DeepEqual(w, []string{"shop.mid", "shop.top"}) {
		t.Errorf("apex waits on %v", w)
	}
	if w := byName["shop.top"].Waits; !reflect.DeepEqual(w, []string{"shop.alpha", "shop.zeta"}) {
		t.Errorf("top waits on %v", w)
	}
	// checkout requires top, mid (twice), the outside node and the system:
	// one change each to top and mid; audit lands on no unit
	changes := map[string][]string{}
	for name, u := range byName {
		for _, c := range u.Changes {
			changes[name] = append(changes[name], c.Feature)
			if !strings.HasPrefix(c.ID, "FEAT-") {
				t.Errorf("change id %q", c.ID)
			}
		}
	}
	if want := map[string][]string{"shop.top": {"shop.checkout"}, "shop.mid": {"shop.checkout"}}; !reflect.DeepEqual(changes, want) {
		t.Errorf("changes %v, want %v", changes, want)
	}
	if !strings.Contains(s.spec(t, "shop.mid"), "- `shop.checkout` (`FEAT-") || strings.Contains(s.spec(t, "shop.zeta"), "checkout") {
		t.Error("a unit does not list the features that land on it")
	}
	if got := strings.Count(s.spec(t, "shop.mid"), "- `shop.checkout`"); got != 1 {
		t.Errorf("a feature required twice is listed %d times", got)
	}

	// the lending desk is a chain with one wave of two beside it
	l, lhash := load(t, example)
	lp, err := l.Plan(lhash)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, filepath.Join("testdata", "lending-desk", "plan.json"), lp.JSON())
	if len(lp.Waves) != 4 || len(lp.Waves[0]) != 2 {
		t.Errorf("lending desk waves: %d, first %d", len(lp.Waves), len(lp.Waves[0]))
	}
	for _, w := range lp.Waves {
		for _, u := range w {
			if u.Waits == nil || u.Changes == nil {
				t.Errorf("%s: a list is null in the file", u.Unit)
			}
		}
	}
}

// A ring of requires lines among units refuses the plan and names the ring,
// starting at its first unit by name; the units waiting on it are not in it.
func TestPlanCycleRefused(t *testing.T) {
	s, hash := load(t, "testdata/cycle")
	_, err := s.Plan(hash)
	var cycle *CycleError
	if !errors.As(err, &cycle) {
		t.Fatalf("err = %v", err)
	}
	if want := []string{"ring.a", "ring.b", "ring.c", "ring.a"}; !reflect.DeepEqual(cycle.Units, want) {
		t.Errorf("cycle %v, want %v", cycle.Units, want)
	}
	if !strings.Contains(err.Error(), "ring.a -> ring.b -> ring.c -> ring.a") {
		t.Error(err)
	}
	// the specs do not need an order
	if spec := s.spec(t, "ring.d"); !strings.Contains(spec, "### `ring.a`") {
		t.Error("spec of ring.d")
	}
}

func TestIsUnitKind(t *testing.T) {
	for _, k := range arch.Kinds() {
		want := k == "service" || k == "library" || k == "data-model" || k == "command-line"
		if IsUnitKind(k) != want {
			t.Errorf("IsUnitKind(%q) = %v", k, !want)
		}
	}
}

// The Requires section names a required node by its name and short ID and
// then gives its interface; it does not say what kind the node is.
func TestRequiresHeadingHasNoKind(t *testing.T) {
	s, _ := load(t, "testdata/merged")
	req := section(t, s.spec(t, "app.client"), "Requires")
	store := s.Unit("app.store")
	if !strings.Contains(req, "### `app.store` (`"+store.Row.Short+"`)\n\nUses:") {
		t.Errorf("heading of the required node:\n%s", req)
	}
	if strings.Contains(req, "Kind") || strings.Contains(req, "library") {
		t.Errorf("the Requires section says the kind of the required node:\n%s", req)
	}
}

// Two requires lines to one node are one entry: the union of the uses in
// the order first written, or everything the node exposes when a line has
// no uses.
func TestRequiresSameNodeIsOneEntry(t *testing.T) {
	s, _ := load(t, "testdata/merged")
	req := section(t, s.spec(t, "app.client"), "Requires")
	if n := strings.Count(req, "### `app.store`"); n != 1 {
		t.Fatalf("app.store is listed %d times:\n%s", n, req)
	}
	if !strings.Contains(req, "Uses: `put` (write), `get`, `purge`\n") {
		t.Errorf("uses are not the union in first-seen order:\n%s", req)
	}
	if n := strings.Count(req, "#### `get`"); n != 1 {
		t.Errorf("get is given %d times:\n%s", n, req)
	}
	if i, j, k := strings.Index(req, "#### `put`"), strings.Index(req, "#### `get`"), strings.Index(req, "#### `purge`"); i < 0 || i > j || j > k {
		t.Errorf("exposes not in the order of the uses:\n%s", req)
	}

	// a line with no uses makes it all the node exposes, and says so
	req = section(t, s.spec(t, "app.reader"), "Requires")
	if n := strings.Count(req, "### `app.store`"); n != 1 {
		t.Fatalf("app.store is listed %d times:\n%s", n, req)
	}
	if !strings.Contains(req, "Names nothing it uses") || strings.Contains(req, "Uses:") {
		t.Errorf("a line with no uses:\n%s", req)
	}
	for _, name := range []string{"get", "put", "purge"} {
		if !strings.Contains(req, "#### `"+name+"`") {
			t.Errorf("%s is not given:\n%s", name, req)
		}
	}
}

// A budget prints its measure and its limit, in the exposed interface and in
// the evals, with no dangling text.
func TestBudgetPrintsMeasureAndLimit(t *testing.T) {
	s, _ := load(t, "testdata/merged")
	store := s.spec(t, "app.store")
	if !strings.Contains(store, "- Budget: Put one key, under 9ms\n") || !strings.Contains(store, "- Budget: Get one key, under 5ms\n") {
		t.Errorf("budgets of app.store:\n%s", store)
	}
	if !strings.Contains(store, "budget (exposes put): Put one key, under 9ms\n") {
		t.Errorf("the eval of the budget:\n%s", store)
	}
	for _, text := range []string{store, s.spec(t, "app.client")} {
		for _, line := range strings.Split(text, "\n") {
			if strings.HasSuffix(strings.TrimRight(line, " "), "under") || strings.HasSuffix(line, " ") {
				t.Errorf("dangling text in %q", line)
			}
		}
	}
}

// Two units whose names are equal ignoring case are refused, naming both.
func TestNewRefusesNamesEqualIgnoringCase(t *testing.T) {
	dir, err := arch.Dir("testdata/casefold")
	if err != nil {
		t.Fatal(err)
	}
	g, hash := loadGraph(t, dir)
	snap, err := store.Derive(g, nil, hash)
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(g, snap)
	var clash *CaseError
	if !errors.As(err, &clash) {
		t.Fatalf("err = %v", err)
	}
	if clash.A != "app.Store" || clash.B != "app.store" || !strings.Contains(err.Error(), `"app.Store"`) || !strings.Contains(err.Error(), `"app.store"`) {
		t.Errorf("error %q does not name both units", err)
	}
}
