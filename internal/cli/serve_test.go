package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/testutil"
)

// serveOf starts a server on a copy of the lending desk example, or on dir.
func serveOf(t *testing.T, dir string) *server {
	t.Helper()
	p, err := openGraphProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	s, err := newServer(p, "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func lendingDesk(t *testing.T) (*server, string) {
	t.Helper()
	dir := testutil.Copy(t, graphExample)
	return serveOf(t, dir), dir
}

// ask sends a request to a handler without a socket. The host is the one a
// browser sends to the default address.
func ask(h http.Handler, method, target, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7457"+target, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func jsonNote(h http.Handler, node, text string, header ...string) *httptest.ResponseRecorder {
	b, _ := json.Marshal(map[string]string{"node": node, "text": text})
	return ask(h, http.MethodPost, "/api/notes", string(b), append([]string{"Content-Type", "application/json"}, header...)...)
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("%v\n%s", err, w.Body.String())
	}
}

func wantStatus(t *testing.T, w *httptest.ResponseRecorder, status int) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status %d, want %d\n%s", w.Code, status, w.Body.String())
	}
}

func wantError(t *testing.T, w *httptest.ResponseRecorder, status int, text string) {
	t.Helper()
	wantStatus(t, w, status)
	var e struct {
		Error string `json:"error"`
	}
	decode(t, w, &e)
	if !strings.Contains(e.Error, text) {
		t.Errorf("error %q does not say %q", e.Error, text)
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("an error with content type %q", ct)
	}
}

// What /api/graph answers for the lending desk, with the results of a runner
// loaded, is internal/cli/testdata/serve/lending-desk.graph-view.json, so that a page's
// tests can read it. Run go test ./internal/cli -run TestServeGraphFixture
// -update after a change to the graph or to the format.
func TestServeGraphFixture(t *testing.T) {
	t.Chdir("../..")
	const fixture = "internal/cli/testdata/serve/lending-desk.graph-view.json"
	dir := testutil.Copy(t, "examples/graph/lending-desk")
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	w := ask(serveOf(t, dir), http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	if *update {
		if err := os.WriteFile(fixture, w.Body.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != w.Body.String() {
		t.Errorf("%s is not what /api/graph answers now; run this test with -update and check the page's tests", fixture)
	}
}

// The answers of the queries the page asks, for the lending desk with the
// same results loaded, are internal/cli/testdata/serve/lending-desk.queries.json: one
// object whose keys are the request paths. The page's tests read it the way
// they read the graph document. Run go test ./internal/cli -run
// TestServeQueryFixture -update after a change to a query or to the example.
func TestServeQueryFixture(t *testing.T) {
	t.Chdir("../..")
	const fixture = "internal/cli/testdata/serve/lending-desk.queries.json"
	paths := []string{
		"/api/query/node?ref=lending",
		"/api/query/node?ref=PROD-01a27f54-e1b4-7c16-8ac0-73e3b151f328",
		"/api/query/neighbours?ref=lending",
		"/api/query/neighbours?ref=catalog.search",
		"/api/query/thread?ref=lending.borrow-a-book",
		"/api/query/dependents?ref=lending.loans",
		"/api/query/evals?ref=lending.loans",
		"/api/query/queue",
		"/api/query/queue?ref=lending",
	}
	dir := testutil.Copy(t, "examples/graph/lending-desk")
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	h := serveOf(t, dir)
	answers := map[string]json.RawMessage{}
	for _, path := range paths {
		w := ask(h, http.MethodGet, path, "")
		wantStatus(t, w, http.StatusOK)
		answers[path] = json.RawMessage(w.Body.Bytes())
	}
	got, err := store.EncodeJSON(answers)
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(fixture, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(got) {
		t.Errorf("%s is not what the queries answer now; run this test with -update and check the page's tests", fixture)
	}
}

// The game engine example, with no results, is the second graph the page's
// tests read: internal/cli/testdata/serve/game-engine.graph-view.json is what /api/graph
// answers for it, and internal/cli/testdata/serve/game-engine.queries.json the product and
// the thread of each feature. Run go test ./internal/cli -run
// TestServeGameEngineFixtures -update after a change to the example, a query
// or the format.
func TestServeGameEngineFixtures(t *testing.T) {
	t.Chdir("../..")
	const graphFixture, queryFixture = "internal/cli/testdata/serve/game-engine.graph-view.json", "internal/cli/testdata/serve/game-engine.queries.json"
	h := serveOf(t, testutil.Copy(t, "examples/graph/game-engine"))
	w := ask(h, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	answers := map[string]json.RawMessage{}
	for _, path := range []string{
		"/api/query/node?ref=PROD-01a27fdb-b6d8-7d7f-8ffd-952adceb4b41",
		"/api/query/thread?ref=engine.move-entity",
		"/api/query/thread?ref=engine.render-frame",
		"/api/query/thread?ref=engine.pause",
		"/api/query/thread?ref=engine.frame-trace",
	} {
		a := ask(h, http.MethodGet, path, "")
		wantStatus(t, a, http.StatusOK)
		answers[path] = json.RawMessage(a.Body.Bytes())
	}
	queries, err := store.EncodeJSON(answers)
	if err != nil {
		t.Fatal(err)
	}
	for fixture, got := range map[string][]byte{graphFixture: w.Body.Bytes(), queryFixture: queries} {
		if *update {
			if err := os.WriteFile(fixture, got, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if string(want) != string(got) {
			t.Errorf("%s is not what the server answers now; run this test with -update and check the page's tests", fixture)
		}
	}
}

type graphAnswer struct {
	Forma   string `json:"forma"`
	Version int    `json:"version"`
	Hash    string `json:"hash"`
	Product *struct {
		ID, Short, Name string
	} `json:"product"`
	Nodes []struct {
		ID, Short, Name, Kind, Parent, System string
		Level, Depth                          *int
		Audience, Class, State, Status        string
		Flagged                               bool
		Evals                                 struct {
			Status string
			Total  int
			Counts store.Counts
		}
		Inside *struct {
			Status       string
			Counts       store.Counts
			Failing      []string
			Stale        []string
			StaleFailing []string `json:"stale_failing"`
		}
	} `json:"nodes"`
	Edges []struct {
		From, To, Kind string
		Uses           []store.Use
		Superseded     bool
	} `json:"edges"`
}

func (g graphAnswer) node(name string) int {
	for i, n := range g.Nodes {
		if n.Name == name {
			return i
		}
	}
	return -1
}

// A page draws a level from /api/graph alone: every node with its place, its
// audience and its eval roll-up, and every edge with the names it uses.
func TestServeGraphShape(t *testing.T) {
	s, dir := lendingDesk(t)
	w := ask(s, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("cache control %q", cc)
	}
	var g graphAnswer
	decode(t, w, &g)
	hash, err := store.GraphHash(filepath.Join(dir, "graph"))
	if err != nil {
		t.Fatal(err)
	}
	if g.Forma != "graph-view" || g.Version != 1 || g.Hash != hash || len(g.Nodes) != 14 || len(g.Edges) != 14 {
		t.Fatalf("%s v%d %s: %d nodes, %d edges", g.Forma, g.Version, g.Hash, len(g.Nodes), len(g.Edges))
	}
	level := func(name string) string {
		n := g.Nodes[g.node(name)]
		if n.Level == nil || n.Depth == nil {
			return "none"
		}
		return fmt.Sprintf("%d/%d", *n.Level, *n.Depth)
	}
	// level is the spec's (atlas 1, system 2, component 3, nested or not);
	// depth is the number of nodes from the top, itself included
	for name, want := range map[string]string{
		"lending": "2/1", "catalog": "2/1", "mailer": "1/1", "use-sqlite": "1/1",
		"lending.loans": "3/2", "catalog.search": "3/2", "catalog.search.ranking": "3/3",
		"lending.borrow-a-book": "none",
	} {
		if got := level(name); got != want {
			t.Errorf("level/depth of %s is %s, want %s", name, got, want)
		}
	}
	// the product is the root of the graph: named beside the nodes, not among them
	if g.Product == nil || g.Product.Name != "lending-desk" || g.Product.Short != "PROD-b151f328" || !strings.HasPrefix(g.Product.ID, "PROD-") {
		t.Errorf("product: %+v", g.Product)
	}
	if g.node("lending-desk") >= 0 {
		t.Errorf("the product is among the nodes")
	}
	loans := g.Nodes[g.node("lending.loans")]
	if loans.Kind != "service" || loans.System != "lending" || loans.Class != "budget" || loans.Short != "SVC-07be85e8" ||
		loans.Parent != g.Nodes[g.node("lending")].ID || loans.Evals.Status != "unknown" || loans.Evals.Total != 3 || loans.Evals.Counts.Unknown != 3 {
		t.Errorf("loans: %+v", loans)
	}
	if got := g.Nodes[g.node("lending.borrow-a-book")].Audience; got != "product" {
		t.Errorf("audience of a feature: %q", got)
	}
	if got := g.Nodes[g.node("use-sqlite")].Status; got != "accepted" {
		t.Errorf("status of a decision: %q", got)
	}
	var uses []string
	for _, e := range g.Edges {
		if e.From == loans.ID && e.Kind == "requires" {
			for _, u := range e.Uses {
				uses = append(uses, e.To+" "+u.Name)
			}
		}
	}
	if len(uses) != 1 || !strings.HasSuffix(uses[0], " find-book") {
		t.Errorf("what loans uses: %v", uses)
	}
	kinds := map[string]bool{}
	for _, e := range g.Edges {
		kinds[e.Kind] = true
	}
	if !kinds["requires"] || !kinds["about"] {
		t.Errorf("edge kinds %v", kinds)
	}
}

// A record sits on the level of its parent, in the atlas when it has none; an
// outside node is in the atlas wherever it is written.
func TestGraphViewLevels(t *testing.T) {
	snap := store.Snapshot{Hash: "h", Nodes: []store.NodeRow{
		{ID: "SYS-1", Kind: "system", Name: "s"},
		{ID: "SVC-1", Kind: "service", Name: "s.a", Parent: "SYS-1"},
		{ID: "LIB-1", Kind: "library", Name: "s.a.b", Parent: "SVC-1"},
		{ID: "LIB-2", Kind: "library", Name: "s.a.b.c", Parent: "LIB-1"},
		{ID: "ADR-1", Kind: "decision", Name: "d1", Parent: "SYS-1"},
		{ID: "ADR-2", Kind: "decision", Name: "d2", Parent: "LIB-2"},
		{ID: "ADR-3", Kind: "decision", Name: "d3"},
		{ID: "OUT-1", Kind: "outside", Name: "o", Parent: "SYS-1"},
		{ID: "FEAT-1", Kind: "feature", Name: "f", Parent: "SYS-1"},
	}}
	want := map[string]string{"SYS-1": "2/1", "SVC-1": "3/2", "LIB-1": "3/3", "LIB-2": "3/4", "ADR-1": "2/2", "ADR-2": "3/5",
		"ADR-3": "1/1", "OUT-1": "1/2", "FEAT-1": "none"}
	for _, n := range newGraphView(snap, nil).Nodes {
		got := "none"
		if n.Level != nil && n.Depth != nil {
			got = fmt.Sprintf("%d/%d", *n.Level, *n.Depth)
		}
		if got != want[n.ID] {
			t.Errorf("level/depth of %s is %s, want %s", n.ID, got, want[n.ID])
		}
	}
}

// The view names the product when the snapshot has one, and the product is
// not among the nodes; a snapshot with none has no product.
func TestGraphViewProduct(t *testing.T) {
	snap := store.Snapshot{Hash: "h", Nodes: []store.NodeRow{
		{ID: "PROD-1", Short: "PROD-0001", Kind: "product", Name: "shop"},
		{ID: "SYS-1", Kind: "system", Name: "s", Parent: "PROD-1"},
	}}
	g := newGraphView(snap, nil)
	if g.Product == nil || g.Product.ID != "PROD-1" || g.Product.Short != "PROD-0001" || g.Product.Name != "shop" {
		t.Errorf("product: %+v", g.Product)
	}
	if len(g.Nodes) != 1 || g.Nodes[0].ID != "SYS-1" {
		t.Errorf("nodes: %+v", g.Nodes)
	}
	snap.Nodes = snap.Nodes[1:]
	if g := newGraphView(snap, nil); g.Product != nil {
		t.Errorf("product of a snapshot with none: %+v", g.Product)
	}
}

// viewHash is the hash of the graph files the view on disk was built from.
func viewHash(t *testing.T, dir string) string {
	t.Helper()
	v, err := store.OpenView(viewFile(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	h, err := v.Meta("graph_hash")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// editLoans replaces text of the manifest of lending.loans, once.
func editLoans(t *testing.T, dir, from, to string) {
	t.Helper()
	editText(t, dir, "lending.loans", from, to)
}

// The graph is read once for an answer, so its hash is the hash of the view
// its roll-up came from, whether the view was current, stale or gone, and
// even when the files change or the view vanishes between the check and the
// query.
func TestServeGraphHashIsTheViewsHash(t *testing.T) {
	const text, edited = "Records a loan and its due date.", "Records a loan."
	graphHash := func(s *server) string {
		var g graphAnswer
		decode(t, ask(s, http.MethodGet, "/api/graph", ""), &g)
		return g.Hash
	}
	s, dir := lendingDesk(t)
	for _, step := range []struct {
		name string
		do   func()
	}{
		{"a first request", func() {}},
		{"the same files", func() {}},
		{"a changed file", func() { editLoans(t, dir, text, edited) }},
		{"a deleted view", func() { os.Remove(viewFile(dir)) }},
		{"a file changed back", func() { editLoans(t, dir, edited, text) }},
	} {
		step.do()
		if got, want := graphHash(s), func() string { return viewHash(t, dir) }(); got != want {
			t.Errorf("%s: /api/graph is of %s, its view of %s", step.name, got, want)
		}
	}
	if got, want := graphHash(serveOf(t, dir)), viewHash(t, dir); got != want {
		t.Errorf("a new server: /api/graph is of %s, its view of %s", got, want)
	}

	// the files change after the view is checked: the answer is of the view
	// it read, whole, and the next request is of the new files
	before := viewHash(t, dir)
	once := true
	s.betweenReads = func() {
		if once {
			once = false
			editLoans(t, dir, text, edited)
		}
	}
	if got := graphHash(s); got != before || got != viewHash(t, dir) {
		t.Errorf("a change between the reads: /api/graph is of %s, its view of %s, from %s", got, viewHash(t, dir), before)
	}
	s.betweenReads = nil
	if got := graphHash(s); got == before || got != viewHash(t, dir) {
		t.Errorf("after the change: /api/graph is of %s, its view of %s", got, viewHash(t, dir))
	}
}

// A person may delete .forma while the server runs, even between the check
// of the view and the query on it: the request builds the view again.
func TestServeViewDeletedMidRequest(t *testing.T) {
	for _, route := range []string{"/api/graph", "/api/query/status", "/api/query/node?ref=lending.loans"} {
		s, dir := lendingDesk(t)
		wantStatus(t, ask(s, http.MethodGet, "/api/graph", ""), http.StatusOK)
		once := true
		s.betweenReads = func() {
			if once {
				once = false
				os.RemoveAll(filepath.Join(dir, ".forma"))
			}
		}
		if w := ask(s, http.MethodGet, route, ""); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", route, w.Code, w.Body.String())
		}
		if _, err := os.Stat(viewFile(dir)); err != nil {
			t.Errorf("%s: the view was not built again: %v", route, err)
		}
		// a view that keeps vanishing is a failure of the server, not a loop
		s.betweenReads = func() { os.RemoveAll(filepath.Join(dir, ".forma")) }
		if w := ask(s, http.MethodGet, route, ""); w.Code != http.StatusInternalServerError {
			t.Errorf("%s with a view that keeps vanishing: %d", route, w.Code)
		}
	}
}

// The eval roll-up of /api/graph is the view's status query, so a runner's
// results show on the nodes they are for.
func TestServeGraphRollsUpResults(t *testing.T) {
	s, dir := lendingDesk(t)
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	var g graphAnswer
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &g)
	for name, want := range map[string]string{"lending.loans": "fail", "lending.borrow-a-book": "pass"} {
		if got := g.Nodes[g.node(name)].Evals.Status; got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	if c := g.Nodes[g.node("lending.loans")].Evals.Counts; c.Fail != 1 || c.Skip != 1 || c.Pass != 1 {
		t.Errorf("loans counts: %+v", c)
	}
}

// A node with nodes nested in it says what is inside: the evals of every
// descendant counted together, and the descendants that fail or are stale. The
// node's own colour is unchanged by it.
func TestServeGraphInside(t *testing.T) {
	s, dir := lendingDesk(t)
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "")); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	var g graphAnswer
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &g)
	lending := g.Nodes[g.node("lending")]
	if lending.Inside == nil || lending.Inside.Status != "fail" || strings.Join(lending.Inside.Failing, ",") != "lending.loans" {
		t.Fatalf("lending inside: %+v", lending.Inside)
	}
	if c := lending.Inside.Counts; c.Fail != 1 || c.Skip != 1 || c.Pass < 1 || len(lending.Inside.Stale) != 0 {
		t.Errorf("lending inside counts: %+v", lending.Inside)
	}
	if lending.Evals.Status == "fail" {
		t.Errorf("lending's own status is %s: what is inside is not its own", lending.Evals.Status)
	}
	if in := g.Nodes[g.node("catalog")].Inside; in == nil || in.Status != "pass" || len(in.Failing) != 0 {
		t.Errorf("catalog inside: %+v", in)
	}
	for _, name := range []string{"lending.loans", "lending.desk", "lending.borrow-a-book", "catalog.search.ranking"} {
		if n := g.Nodes[g.node(name)]; n.Inside != nil {
			t.Errorf("%s has no node inside it and carries inside %+v", name, n.Inside)
		}
	}
	// a leaf has no inside field at all, not an empty one
	var raw struct {
		Nodes []map[string]json.RawMessage `json:"nodes"`
	}
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &raw)
	for i, n := range raw.Nodes {
		if _, has := n["inside"]; has != (g.Nodes[i].Inside != nil) {
			t.Errorf("%s: inside present is %v", g.Nodes[i].Name, has)
		}
	}
	// results of another graph are all stale, and stale shows inside too
	if code, _, errw := run("results", dir, writeEvalsAndResults(t, dir, "0000")); code != ExitOK {
		t.Fatalf("results: exit %d %s", code, errw)
	}
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &g)
	if in := g.Nodes[g.node("lending")].Inside; in == nil || in.Status != "stale" || len(in.Failing) != 0 || len(in.Stale) == 0 {
		t.Errorf("stale lending inside: %+v", in)
	}
	// the stale result of an eval that failed is a stale fail: counted in
	// stale and in stale_fail, not as fail, and listed under stale_failing
	loans := g.Nodes[g.node("lending.loans")]
	if c := loans.Evals.Counts; c.StaleFail != 1 || c.Stale < 1 || c.Fail != 0 || loans.Evals.Status == "fail" {
		t.Errorf("lending.loans after a graph change: %+v status %s", c, loans.Evals.Status)
	}
	if in := g.Nodes[g.node("lending")].Inside; in.Counts.StaleFail != 1 || strings.Join(in.StaleFailing, ",") != "lending.loans" {
		t.Errorf("stale lending inside: %+v", in)
	}
	if in := g.Nodes[g.node("catalog")].Inside; in == nil || len(in.StaleFailing) != 0 || in.Counts.StaleFail != 0 {
		t.Errorf("catalog inside: %+v", in)
	}
}

// Inside reaches every depth and the systems above: a failure three levels
// down shows on each node above it, stale shows when nothing fails, and
// features and records are not inside anything.
func TestGraphViewInside(t *testing.T) {
	snap := store.Snapshot{Hash: "h", Nodes: []store.NodeRow{
		{ID: "SYS-1", Kind: "system", Name: "s"},
		{ID: "SVC-1", Kind: "service", Name: "s.a", Parent: "SYS-1"},
		{ID: "LIB-1", Kind: "library", Name: "s.a.b", Parent: "SVC-1"},
		{ID: "LIB-2", Kind: "library", Name: "s.a.b.c", Parent: "LIB-1"},
		{ID: "LIB-3", Kind: "library", Name: "s.a.d", Parent: "SVC-1"},
		{ID: "SVC-2", Kind: "service", Name: "s.e", Parent: "SYS-1"},
		{ID: "LIB-4", Kind: "library", Name: "s.e.f", Parent: "SVC-2"},
		{ID: "ADR-1", Kind: "decision", Name: "d", Parent: "SYS-1"},
		{ID: "FEAT-1", Kind: "feature", Name: "f", Parent: "SYS-1"},
	}}
	evals := map[string]viewEvals{
		"LIB-2":  {Status: "fail", Total: 2, Counts: store.Counts{Pass: 1, Fail: 1}},
		"LIB-3":  {Status: "unknown", Total: 1, Counts: store.Counts{Stale: 1}},
		"LIB-4":  {Status: "unknown", Total: 2, Counts: store.Counts{Stale: 2, StaleFail: 1}},
		"ADR-1":  {Status: "fail", Total: 1, Counts: store.Counts{Fail: 1}},
		"FEAT-1": {Status: "fail", Total: 1, Counts: store.Counts{Fail: 1}},
		"SVC-1":  {Status: "pass", Total: 1, Counts: store.Counts{Pass: 1}},
	}
	type want struct {
		status           string
		failing, stale   string
		fail, stalecount int
		staleFailing     string
		staleFail        int
	}
	for id, w := range map[string]want{
		"SYS-1": {"fail", "s.a.b.c", "s.a.d,s.e.f", 1, 3, "s.e.f", 1},
		"SVC-1": {"fail", "s.a.b.c", "s.a.d", 1, 1, "", 0},
		"LIB-1": {"fail", "s.a.b.c", "", 1, 0, "", 0},
		"SVC-2": {"stale", "", "s.e.f", 0, 2, "s.e.f", 1},
	} {
		var got *viewInside
		for _, n := range newGraphView(snap, evals).Nodes {
			if n.ID == id {
				got = n.Inside
			}
		}
		if got == nil {
			t.Fatalf("%s has no inside", id)
		}
		if got.Status != w.status || strings.Join(got.Failing, ",") != w.failing || strings.Join(got.Stale, ",") != w.stale ||
			got.Counts.Fail != w.fail || got.Counts.Stale != w.stalecount ||
			strings.Join(got.StaleFailing, ",") != w.staleFailing || got.Counts.StaleFail != w.staleFail {
			t.Errorf("%s inside: %+v", id, got)
		}
	}
	for _, n := range newGraphView(snap, evals).Nodes {
		switch n.ID {
		case "LIB-2", "LIB-3", "LIB-4", "ADR-1", "FEAT-1":
			if n.Inside != nil {
				t.Errorf("%s carries inside %+v", n.ID, n.Inside)
			}
		}
	}
	// failing, stale and stale_failing are lists, never null
	raw, _ := json.Marshal(newGraphView(snap, nil).Nodes[0])
	if !strings.Contains(string(raw), `"failing":[]`) || !strings.Contains(string(raw), `"stale":[]`) || !strings.Contains(string(raw), `"stale_failing":[]`) || !strings.Contains(string(raw), `"status":"unknown"`) {
		t.Errorf("a node with nothing run inside: %s", raw)
	}
}

// Acceptance: /api/query/<name> answers what forma query <name> prints, byte
// for byte, because both are the same code.
func TestServeQueriesAreTheCommands(t *testing.T) {
	s, dir := lendingDesk(t)
	cases := []struct {
		name  string
		refs  []string
		query string
	}{
		{"node", []string{"lending.loans"}, "?ref=lending.loans"},
		{"neighbours", []string{"lending.loans"}, "?ref=lending.loans"},
		{"closure", []string{"lending.desk"}, "?ref=lending.desk"},
		{"thread", []string{"lending.borrow-a-book"}, "?ref=lending.borrow-a-book"},
		{"dependents", []string{"catalog.search"}, "?ref=catalog.search"},
		{"evals", []string{"07be85e8"}, "?ref=07be85e8"},
		{"status", nil, ""},
		{"status", []string{"lending.loans"}, "?ref=lending.loans"},
		{"queue", nil, ""},
		{"queue", []string{"lending"}, "?ref=lending"},
		{"record", nil, ""},
		{"record", []string{"use-sqlite"}, "?ref=use-sqlite"},
		{"inbox", nil, ""},
		{"gaps", nil, ""},
		{"shape", nil, ""},
	}
	seen := map[string]bool{}
	for _, c := range cases {
		seen[c.name] = true
		code, want, errw := run(append([]string{"query", dir, c.name}, c.refs...)...)
		if code != ExitOK {
			t.Fatalf("query %s: exit %d %s", c.name, code, errw)
		}
		w := ask(s, http.MethodGet, "/api/query/"+c.name+c.query, "")
		wantStatus(t, w, http.StatusOK)
		if w.Body.String() != want {
			t.Errorf("%s%s differs from forma query:\n%s\n%s", c.name, c.query, w.Body.String(), want)
		}
		if w.Header().Get("Cache-Control") != "no-store" || !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
			t.Errorf("%s: headers %v", c.name, w.Header())
		}
	}
	for _, q := range store.Queries {
		if !seen[q.Name] {
			t.Errorf("query %s is not checked", q.Name)
		}
	}
}

func TestServeQueryErrors(t *testing.T) {
	s, dir := lendingDesk(t)
	for _, c := range []struct {
		target string
		status int
		text   string
	}{
		{"/api/query/nothing", http.StatusNotFound, `"nothing" is not a query`},
		{"/api/query/", http.StatusNotFound, "is not a query"},
		{"/api/query/node/extra?ref=lending", http.StatusNotFound, "is not a query"},
		{"/api/query/node?ref=no-such-node", http.StatusBadRequest, "no node is named"},
		{"/api/query/node", http.StatusBadRequest, "usage: node <ending>"},
		{"/api/query/node?ref=a&ref=b", http.StatusBadRequest, "usage: node"},
		{"/api/query/gaps?ref=lending", http.StatusBadRequest, "usage: gaps"},
		{"/api/query/thread?ref=lending.loans", http.StatusBadRequest, "feature"},
		{"/api/query/node?ref=lending&format=xml", http.StatusBadRequest, `"format" is not a parameter`},
		{"/api/nothing", http.StatusNotFound, "no such route"},
	} {
		wantError(t, ask(s, http.MethodGet, c.target, ""), c.status, c.text)
	}
	// the answer of a bad ref is the same error forma query gives
	_, _, errw := run("query", dir, "node", "no-such-node")
	if !strings.Contains(errw, "no node is named") {
		t.Errorf("forma query: %s", errw)
	}
}

func TestServeMethods(t *testing.T) {
	s, dir := lendingDesk(t)
	for _, c := range []struct{ method, target, allow string }{
		{http.MethodPost, "/api/graph", "GET"},
		{http.MethodPut, "/api/query/gaps", "GET"},
		{http.MethodDelete, "/api/notes", "GET, POST"},
		{http.MethodPut, "/api/notes", "GET, POST"},
		{http.MethodPost, "/", "GET"},
	} {
		w := ask(s, c.method, c.target, `{"node":"lending.loans","text":"x"}`, "Content-Type", "application/json")
		if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != c.allow {
			t.Errorf("%s %s: status %d allow %q", c.method, c.target, w.Code, w.Header().Get("Allow"))
		}
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder, store.NotesFile)); err == nil {
		t.Error("a refused method wrote a note")
	}
	if w := ask(s, http.MethodHead, "/api/query/gaps", ""); w.Code != http.StatusOK {
		t.Errorf("HEAD: %d", w.Code)
	}
}

// A graph with lint errors is answered with 409 and its problems, writes no
// view, and the server answers again once the graph is fixed.
func TestServeRefusesAGraphWithErrorsAndRecovers(t *testing.T) {
	s, dir := lendingDesk(t)
	loans := nodeByPath(t, dir, "lending.loans")
	good, err := os.ReadFile(loans.File())
	if err != nil {
		t.Fatal(err)
	}
	editNode(t, dir, "lending.loans", func(m map[string]any) {
		m["requires"].([]any)[0].(map[string]any)["node"] = "LIB-01a27f54-e1bd-77ff-bfff-ffffffffffff"
	})
	for _, target := range []string{"/api/graph", "/api/query/status", "/api/query/node?ref=lending"} {
		w := ask(s, http.MethodGet, target, "")
		wantStatus(t, w, http.StatusConflict)
		var e struct {
			Error    string
			Errors   int
			Warnings int
			Problems []problemJSON
		}
		decode(t, w, &e)
		if e.Errors != 1 || len(e.Problems) != 1 || e.Problems[0].File != loans.ID+"/node.json" || e.Problems[0].Line != 1 || e.Problems[0].Col != 1 ||
			e.Problems[0].Severity != "error" || e.Problems[0].Code != "unknown-reference" || !strings.Contains(e.Problems[0].Message, "is the ID of no node") {
			t.Errorf("%s: %+v", target, e)
		}
		if !strings.Contains(e.Error, "the graph has errors") {
			t.Errorf("%s: %q", target, e.Error)
		}
	}
	if _, err := os.Stat(viewFile(dir)); err == nil {
		t.Error("a refused graph was built into a view")
	}
	// a node an edge still resolves to gets its note while the graph has errors
	wantStatus(t, jsonNote(s, "lending.loans", "still writable"), http.StatusCreated)
	if err := os.WriteFile(loans.File(), good, 0o644); err != nil {
		t.Fatal(err)
	}
	var g graphAnswer
	w := ask(s, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusOK)
	decode(t, w, &g)
	if len(g.Nodes) != 14 {
		t.Errorf("after the fix: %d nodes", len(g.Nodes))
	}
	wantStatus(t, ask(s, http.MethodGet, "/api/query/gaps", ""), http.StatusOK)
}

// The violations fixture has many problems of both severities; the answer
// lists each, with its file relative to the graph, as forma lint does.
func TestServeRefusesTheViolationsFixture(t *testing.T) {
	dir := violations(t)
	s := serveOf(t, dir)
	w := ask(s, http.MethodGet, "/api/graph", "")
	wantStatus(t, w, http.StatusConflict)
	var e struct {
		Errors, Warnings int
		Problems         []problemJSON
	}
	decode(t, w, &e)
	_, lint, _ := run("lint", dir)
	line := regexp.MustCompile(`(?m)^\S+\.json:\d+:\d+: (error|warning): .+ \[[a-z-]+\]$`)
	if want := len(line.FindAllString(lint, -1)); want < 5 || len(e.Problems) != want {
		t.Errorf("%d problems, forma lint prints %d", len(e.Problems), want)
	}
	var errs int
	for _, p := range e.Problems {
		if p.Severity == "error" {
			errs++
		}
		if filepath.IsAbs(p.File) || !strings.HasSuffix(p.File, ".json") || p.Line == 0 || p.Code == "" {
			t.Errorf("problem %+v", p)
		}
	}
	if errs != e.Errors || errs+e.Warnings != len(e.Problems) {
		t.Errorf("counts %d errors %d warnings of %d problems", e.Errors, e.Warnings, len(e.Problems))
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder)); err == nil {
		t.Error("the refusal left a .forma folder")
	}
}

// Every request checks the graph files, so a change to them, or a deleted
// view, is answered as the new graph.
func TestServeRebuildsAStaleView(t *testing.T) {
	s, dir := lendingDesk(t)
	var before, after graphAnswer
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &before)
	editLoans(t, dir, "Records a loan and its due date.", "Records a loan.")
	w := ask(s, http.MethodGet, "/api/query/node?ref=lending.loans", "")
	if !strings.Contains(w.Body.String(), `"intent": "Records a loan."`) {
		t.Errorf("the query answered the old graph:\n%s", w.Body.String())
	}
	decode(t, ask(s, http.MethodGet, "/api/graph", ""), &after)
	if after.Hash == before.Hash || len(after.Nodes) != len(before.Nodes) {
		t.Errorf("hash %s then %s", before.Hash, after.Hash)
	}
	os.Remove(viewFile(dir))
	wantStatus(t, ask(s, http.MethodGet, "/api/query/gaps", ""), http.StatusOK)
	if _, err := os.Stat(viewFile(dir)); err != nil {
		t.Errorf("the view was not built again: %v", err)
	}
	// a server started on a current view answers /api/graph as well
	fresh := serveOf(t, dir)
	var again graphAnswer
	decode(t, ask(fresh, http.MethodGet, "/api/graph", ""), &again)
	if again.Hash != after.Hash || len(again.Nodes) != 14 {
		t.Errorf("a new server: %s %d nodes", again.Hash, len(again.Nodes))
	}
}

func TestServeNotesRoundTrip(t *testing.T) {
	s, dir := lendingDesk(t)
	w := ask(s, http.MethodGet, "/api/notes", "")
	wantStatus(t, w, http.StatusOK)
	if strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("no notes yet: %q", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder, store.NotesFile)); err == nil {
		t.Error("listing made a notes file")
	}
	w = jsonNote(s, "lending.loans", "needs a budget")
	wantStatus(t, w, http.StatusCreated)
	var n store.Note
	decode(t, w, &n)
	if n.ID != 1 || n.Node != "SVC-01a27f54-f150-72c7-b4e4-686007be85e8" || n.Text != "needs a budget" || n.Orphaned {
		t.Errorf("note: %+v", n)
	}
	wantStatus(t, jsonNote(s, "07be85e8", "by an ID ending"), http.StatusCreated)
	wantStatus(t, jsonNote(s, "lending.borrow-a-book", "on a feature"), http.StatusCreated)

	// the page and the command read the same notes database
	_, export, _ := run("note", dir, "export")
	all := ask(s, http.MethodGet, "/api/notes", "")
	if all.Body.String() != export || strings.Count(export, `"id"`) != 3 {
		t.Errorf("the API and forma note export differ:\n%s\n%s", all.Body.String(), export)
	}
	var one []store.Note
	decode(t, ask(s, http.MethodGet, "/api/notes?node=SVC-07be85e8", ""), &one)
	if len(one) != 2 || one[0].Text != "needs a budget" || one[1].Text != "by an ID ending" {
		t.Errorf("one node: %+v", one)
	}
	if w := ask(s, http.MethodGet, "/api/notes?node=lending.desk", ""); strings.TrimSpace(w.Body.String()) != "[]" {
		t.Errorf("a node with no notes: %q", w.Body.String())
	}
	wantError(t, ask(s, http.MethodGet, "/api/notes?node=nothing-like-it", ""), http.StatusBadRequest, "no node or note")
	wantError(t, ask(s, http.MethodGet, "/api/notes?nodes=lending", ""), http.StatusBadRequest, "not a parameter")
	// a note made by the command shows in the page
	run("note", dir, "add", "lending.desk", "from the command")
	var desk []store.Note
	decode(t, ask(s, http.MethodGet, "/api/notes?node=lending.desk", ""), &desk)
	if len(desk) != 1 || desk[0].Text != "from the command" {
		t.Errorf("desk: %+v", desk)
	}
}

// A note on a node the graph no longer has is flagged, not deleted, and the
// flag clears when the node returns.
func TestServeNotesFollowTheGraph(t *testing.T) {
	s, dir := lendingDesk(t)
	wantStatus(t, jsonNote(s, "lending.desk", "about the command"), http.StatusCreated)
	desk := nodeByPath(t, dir, "lending.desk")
	moved := filepath.Join(t.TempDir(), "desk")
	if err := os.Rename(filepath.Dir(desk.File()), moved); err != nil {
		t.Fatal(err)
	}
	var notes []store.Note
	decode(t, ask(s, http.MethodGet, "/api/notes?node=CLI-71c8e46b", ""), &notes)
	if len(notes) != 1 || !notes[0].Orphaned {
		t.Errorf("after the node left: %+v", notes)
	}
	if err := os.Rename(moved, filepath.Dir(desk.File())); err != nil {
		t.Fatal(err)
	}
	decode(t, ask(s, http.MethodGet, "/api/notes", ""), &notes)
	if len(notes) != 1 || notes[0].Orphaned {
		t.Errorf("after the node came back: %+v", notes)
	}
}

func TestServeNoteBodies(t *testing.T) {
	s, dir := lendingDesk(t)
	json := "Content-Type"
	for _, c := range []struct {
		name, body string
		status     int
		text       string
	}{
		{"not JSON", `node=lending.loans&text=x`, http.StatusBadRequest, "not {"},
		{"empty", ``, http.StatusBadRequest, "not {"},
		{"an array", `[]`, http.StatusBadRequest, "not {"},
		{"an unknown field", `{"node":"lending.loans","text":"x","by":"me"}`, http.StatusBadRequest, "unknown field"},
		{"two values", `{"node":"lending.loans","text":"x"}{"node":"lending.loans","text":"y"}`, http.StatusBadRequest, "more than one"},
		{"no node", `{"text":"x"}`, http.StatusBadRequest, "needs a node and a text"},
		{"no text", `{"node":"lending.loans"}`, http.StatusBadRequest, "needs a node and a text"},
		{"a blank text", `{"node":"lending.loans","text":"  \n"}`, http.StatusBadRequest, "needs a node and a text"},
		{"an unknown node", `{"node":"no-such-node","text":"x"}`, http.StatusBadRequest, "no node"},
		{"too long", `{"node":"lending.loans","text":"` + strings.Repeat("x", maxNoteBody) + `"}`, http.StatusRequestEntityTooLarge, "larger"},
	} {
		wantError(t, ask(s, http.MethodPost, "/api/notes", c.body, json, "application/json"), c.status, c.text)
	}
	if _, err := os.Stat(filepath.Join(dir, store.Folder, store.NotesFile)); err == nil {
		t.Error("a refused note made a notes file")
	}
}

// A page on another site can send a request to 127.0.0.1 but cannot set
// the headers a write needs, and cannot claim this server's origin.
func TestServeWritesNeedTheOwnOrigin(t *testing.T) {
	s, dir := lendingDesk(t)
	body := `{"node":"lending.loans","text":"x"}`
	for _, c := range []struct {
		name   string
		header []string
		status int
	}{
		{"no origin, as a script", []string{"Content-Type", "application/json"}, http.StatusCreated},
		{"its own origin", []string{"Content-Type", "application/json", "Origin", "http://127.0.0.1:7457"}, http.StatusCreated},
		{"with a charset", []string{"Content-Type", "application/json; charset=utf-8"}, http.StatusCreated},
		{"another site", []string{"Content-Type", "application/json", "Origin", "https://example.org"}, http.StatusForbidden},
		{"another local port", []string{"Content-Type", "application/json", "Origin", "http://127.0.0.1:3000"}, http.StatusForbidden},
		{"localhost for 127.0.0.1", []string{"Content-Type", "application/json", "Origin", "http://localhost:7457"}, http.StatusForbidden},
		{"its own origin in other case", []string{"Content-Type", "application/json", "Origin", "HTTP://127.0.0.1:7457"}, http.StatusCreated},
		{"a null origin", []string{"Content-Type", "application/json", "Origin", "null"}, http.StatusForbidden},
		{"a form post", []string{"Content-Type", "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"plain text", []string{"Content-Type", "text/plain"}, http.StatusUnsupportedMediaType},
		{"no content type", nil, http.StatusUnsupportedMediaType},
		{"a form post from another site", []string{"Content-Type", "text/plain", "Origin", "https://example.org"}, http.StatusForbidden},
	} {
		if w := ask(s, http.MethodPost, "/api/notes", body, c.header...); w.Code != c.status {
			t.Errorf("%s: status %d, want %d\n%s", c.name, w.Code, c.status, w.Body.String())
		}
	}
	_, out, _ := run("note", dir, "export")
	if got := strings.Count(out, `"id"`); got != 4 {
		t.Errorf("%d notes written, want the 4 allowed ones", got)
	}
	// reading is not guarded by the origin: a page of another site cannot
	// read the answer without a CORS header, which the server never sends
	w := ask(s, http.MethodGet, "/api/notes", "", "Origin", "https://example.org")
	wantStatus(t, w, http.StatusOK)
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("the server sent a CORS header")
	}
}

func TestServeAnswersThisMachineOnly(t *testing.T) {
	s, _ := lendingDesk(t)
	for host, status := range map[string]int{
		"127.0.0.1:7457": http.StatusOK, "127.0.0.1": http.StatusOK, "localhost:7457": http.StatusOK, "LOCALHOST": http.StatusOK,
		"[::1]:7457": http.StatusOK, "127.1.2.3:80": http.StatusOK,
		"example.org": http.StatusForbidden, "example.org:7457": http.StatusForbidden, "10.0.0.5:7457": http.StatusForbidden,
		"0.0.0.0:7457": http.StatusForbidden, "localhost.example.org": http.StatusForbidden, "": http.StatusForbidden,
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/query/gaps", nil)
		r.Host = host
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status {
			t.Errorf("Host %q: status %d, want %d", host, w.Code, status)
		}
		if status == http.StatusForbidden && w.Header().Get("Content-Type") != "application/json; charset=utf-8" {
			t.Errorf("Host %q: refused with %q", host, w.Header().Get("Content-Type"))
		}
	}
}

func TestServeWithNoPage(t *testing.T) {
	s, _ := lendingDesk(t)
	w := ask(s, http.MethodGet, "/", "")
	wantStatus(t, w, http.StatusOK)
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("headers %v", w.Header())
	}
	for _, say := range []string{"--page", "npm", "/api/graph"} {
		if !strings.Contains(w.Body.String(), say) {
			t.Errorf("the note does not say %q:\n%s", say, w.Body.String())
		}
	}
	for _, target := range []string{"/index.html", "/app.js", "/../x"} {
		if w := ask(s, http.MethodGet, target, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", target, w.Code)
		}
	}
}

// pageFolder is a page folder with a secret file beside it.
func pageFolder(t *testing.T) (page string, s *server) {
	t.Helper()
	root := t.TempDir()
	page = filepath.Join(root, "page")
	testutil.Write(t, root, map[string]string{
		"secret.txt":              "the secret",
		"page/index.html":         "<h1>the page</h1>",
		"page/app.js":             "console.log(1)",
		"page/assets/a.css":       "body {}",
		"page/docs/index.html":    "<h1>docs</h1>",
		"page/docs/readme.txt":    "docs",
		"page/.hidden/inside.txt": "inside",
	})
	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(page, "link.txt")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if err := os.Symlink(page, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	p, err := openGraphProject(testutil.Copy(t, graphExample))
	if err != nil {
		t.Fatal(err)
	}
	// the page is named by a path that goes through a link, as a user might
	s, err = newServer(p, filepath.Join(root, "alias"), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	return page, s
}

func TestServePage(t *testing.T) {
	_, s := pageFolder(t)
	for target, want := range map[string]string{
		"/": "<h1>the page</h1>", "/index.html": "<h1>the page</h1>", "/app.js": "console.log(1)",
		"/assets/a.css": "body {}", "/docs": "<h1>docs</h1>", "/docs/": "<h1>docs</h1>", "/docs/readme.txt": "docs",
		"/assets/../app.js": "console.log(1)",
	} {
		w := ask(s, http.MethodGet, target, "")
		if target == "/assets/../app.js" {
			// a .. segment is refused even where it stays inside
			wantStatus(t, w, http.StatusForbidden)
			continue
		}
		if w.Code != http.StatusOK && w.Code != http.StatusMovedPermanently || (w.Code == http.StatusOK && !strings.Contains(w.Body.String(), want)) {
			t.Errorf("%s: status %d %q", target, w.Code, w.Body.String())
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: cache control %q", target, w.Header().Get("Cache-Control"))
		}
	}
	if w := ask(s, http.MethodGet, "/app.js", ""); !strings.Contains(w.Header().Get("Content-Type"), "javascript") {
		t.Errorf("content type of app.js: %q", w.Header().Get("Content-Type"))
	}
	if w := ask(s, http.MethodHead, "/app.js", ""); w.Code != http.StatusOK {
		t.Errorf("HEAD: %d", w.Code)
	}
	for _, target := range []string{"/missing.js", "/assets", "/assets/", "/docs/missing/"} {
		if w := ask(s, http.MethodGet, target, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", target, w.Code)
		}
	}
	// the API is still the API beside a page
	wantStatus(t, ask(s, http.MethodGet, "/api/query/gaps", ""), http.StatusOK)
	wantStatus(t, ask(s, http.MethodGet, "/api/graph", ""), http.StatusOK)
	wantError(t, ask(s, http.MethodGet, "/api/app.js", ""), http.StatusNotFound, "no such route")
}

// Nothing outside the page folder is served, by any spelling of its path or
// through a link inside the folder.
func TestServePageRefusesTraversal(t *testing.T) {
	_, s := pageFolder(t)
	for _, target := range []string{
		"/../secret.txt", "/../page/index.html", "/%2e%2e/secret.txt", "/%2E%2E/secret.txt", "/assets/../../secret.txt",
		"/..%2fsecret.txt", "/..\\secret.txt", "/assets/..%5c..%5csecret.txt", "//..//secret.txt", "/./../secret.txt",
		"/link.txt", "/%00", "/docs/%2e%2e/%2e%2e/secret.txt",
	} {
		w := ask(s, http.MethodGet, target, "")
		if w.Code == http.StatusOK || strings.Contains(w.Body.String(), "the secret") {
			t.Errorf("%s: status %d, served %q", target, w.Code, w.Body.String())
		}
		if w.Code != http.StatusForbidden && w.Code != http.StatusNotFound && w.Code != http.StatusBadRequest {
			t.Errorf("%s: status %d", target, w.Code)
		}
	}
	// the link, and a ".." that is a plain segment, are refused with 403
	for _, target := range []string{"/link.txt", "/../secret.txt", "/%2e%2e/secret.txt"} {
		if w := ask(s, http.MethodGet, target, ""); w.Code != http.StatusForbidden {
			t.Errorf("%s: status %d, want 403", target, w.Code)
		}
	}
	if w := ask(s, http.MethodPost, "/app.js", "x"); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST to a file: status %d", w.Code)
	}
}

func TestServeAFolderThatIsNotAPage(t *testing.T) {
	p, err := openGraphProject(testutil.Copy(t, graphExample))
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, []byte("x"), 0o644)
	for _, page := range []string{filepath.Join(t.TempDir(), "missing"), file} {
		if _, err := newServer(p, page, io.Discard); err == nil {
			t.Errorf("%s was taken for a page folder", page)
		}
	}
}

func TestServeCommandRefusals(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	for _, c := range []struct {
		args []string
		text string
	}{
		{[]string{"--host", "0.0.0.0", graphExample}, "127.0.0.1 only"},
		{[]string{"--host", "localhost", graphExample}, "127.0.0.1 only"},
		{[]string{"--host=192.168.1.5", graphExample}, "127.0.0.1 only"},
		{[]string{"--port", "70000", graphExample}, "is not a port"},
		{[]string{"--port", "-1", graphExample}, "is not a port"},
		{[]string{"--port", "http", graphExample}, "invalid value"},
		{[]string{"--page", missing, graphExample}, "no such file"},
		{[]string{"--page", filepath.Join(graphExample, "go.mod"), graphExample}, "is not a folder"},
		{[]string{"--nope", graphExample}, "flag provided but not defined"},
		{[]string{t.TempDir()}, "no graph"},
		{[]string{"a", "b"}, "Usage: forma serve"},
	} {
		code, out, errw := run(append([]string{"serve"}, c.args...)...)
		if code != ExitUsage || out != "" || !strings.Contains(errw, c.text) {
			t.Errorf("serve %v: exit %d\n%s%s", c.args, code, out, errw)
		}
	}
	if code, _, errw := run("serve", "-h"); code != ExitOK || !strings.Contains(errw, "-port") || !strings.Contains(errw, "-page") {
		t.Errorf("serve -h: exit %d\n%s", code, errw)
	}
}

func TestUsageListsServe(t *testing.T) {
	_, out, _ := run("help")
	if !strings.Contains(out, "  serve ") {
		t.Error("usage does not list serve")
	}
}

// memListener is a listener with no socket: the clients of a test dial it.
type memListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newMemListener() *memListener {
	return &memListener{conns: make(chan net.Conn), closed: make(chan struct{})}
}

func (l *memListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *memListener) Close() error { l.once.Do(func() { close(l.closed) }); return nil }
func (l *memListener) Addr() net.Addr {
	return &net.TCPAddr{IP: net.ParseIP(serveHost), Port: servePort}
}

func (l *memListener) dial(context.Context, string, string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case l.conns <- server:
		return client, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

// serveOn prints the address, answers over a connection, and stops when told.
func TestServeOnStartsAndStops(t *testing.T) {
	s, _ := lendingDesk(t)
	ln := newMemListener()
	ctx, stop := context.WithCancel(context.Background())
	var out, errw bytes.Buffer
	done := make(chan int)
	go func() { done <- serveOn(ctx, ln, s, &out, &errw, 0) }()
	client := &http.Client{Transport: &http.Transport{DialContext: ln.dial}, Timeout: 10 * time.Second}
	res, err := client.Get("http://127.0.0.1:7457/api/query/gaps")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusOK || !strings.Contains(string(body), "[]") {
		t.Errorf("status %d %s", res.StatusCode, body)
	}
	client.CloseIdleConnections()
	stop()
	select {
	case code := <-done:
		if code != ExitOK {
			t.Errorf("exit %d %s", code, errw.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serveOn did not stop")
	}
	if got := out.String(); got != "forma: serving at http://127.0.0.1:7457/ (Ctrl-C stops it)\n" {
		t.Errorf("out: %q", got)
	}
}

// A listener that fails ends the command with the error.
func TestServeOnReportsAFailedListener(t *testing.T) {
	ln := newMemListener()
	ln.Close()
	var out, errw bytes.Buffer
	if code := serveOn(context.Background(), ln, http.NotFoundHandler(), &out, &errw, 0); code != ExitUsage || !strings.Contains(errw.String(), "forma:") {
		t.Errorf("exit %d %s", code, errw.String())
	}
}

// Requests that rebuild the view and write notes run together without
// harm; run with -race to see the locking decide it.
func TestServeRequestsTogether(t *testing.T) {
	s, dir := lendingDesk(t)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if i%2 == 0 {
				// under the server's lock, so that no request is between
				// its check of the view and its query when the file goes; a
				// deletion in that window is TestServeViewDeletedMidRequest
				s.mu.Lock()
				os.Remove(viewFile(dir))
				s.mu.Unlock()
			}
			if w := ask(s, http.MethodGet, "/api/graph", ""); w.Code != http.StatusOK {
				t.Errorf("graph: %d %s", w.Code, w.Body.String())
			}
			if w := jsonNote(s, "lending.loans", "together"); w.Code != http.StatusCreated {
				t.Errorf("note: %d %s", w.Code, w.Body.String())
			}
			if w := ask(s, http.MethodGet, "/api/query/status", ""); w.Code != http.StatusOK {
				t.Errorf("query: %d %s", w.Code, w.Body.String())
			}
		}()
	}
	wg.Wait()
	var notes []store.Note
	decode(t, ask(s, http.MethodGet, "/api/notes", ""), &notes)
	if len(notes) != 8 {
		t.Errorf("%d notes, want 8", len(notes))
	}
}

func TestServeIdleExit(t *testing.T) {
	if code, _, msg := run("serve", "--idle-exit=-1s"); code != ExitUsage || !strings.Contains(msg, "idle-exit") {
		t.Fatalf("negative duration: %d %s", code, msg)
	}
	ln := newMemListener()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var out, errw bytes.Buffer
	done := make(chan int, 1)
	started := make(chan struct{})
	release := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
		}
		fmt.Fprint(w, "ok")
	})
	const idle = 500 * time.Millisecond
	go func() { done <- serveOn(ctx, ln, handler, &out, &errw, idle) }()
	client := &http.Client{Transport: &http.Transport{DialContext: ln.dial}, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	read := func(path string) error {
		res, err := client.Get("http://127.0.0.1:7457" + path)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		_, err = io.Copy(io.Discard, res.Body)
		return err
	}
	slow := make(chan error, 1)
	go func() { slow <- read("/slow") }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("no request")
	}
	if err := read("/fast"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ln.closed:
		t.Fatal("stopped during active request")
	case <-time.After(idle + 100*time.Millisecond):
	}
	close(release)
	if err := <-slow; err != nil {
		t.Fatal(err)
	}
	time.Sleep(idle / 2)
	if err := read("/again"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ln.closed:
		t.Fatal("new request did not restart cooldown")
	case <-time.After(3 * idle / 4):
	}
	select {
	case code := <-done:
		if code != ExitOK || !strings.Contains(out.String(), "stopping after inactivity") {
			t.Fatalf("exit %d %s %s", code, out.String(), errw.String())
		}
	case <-time.After(3 * time.Second):
		t.Fatal("idle keep-alive connections prevented shutdown")
	}
}
