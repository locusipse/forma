package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

const example = "../../examples/graph/lending-desk"

// buildFrom reads the graph in dir and builds its view at view.
func buildFrom(t *testing.T, dir, view string) Snapshot {
	t.Helper()
	return buildWith(t, dir, view, nil)
}

// sampleResults is a runner's report on a snapshot: every fourth eval is not
// reported, the others pass, fail and skip in turn, and a budget has a
// measured value. It is of the graph the snapshot was derived from.
func sampleResults(s Snapshot) *Results {
	r := &Results{Forma: ResultsKind, Version: FormatVersion, Graph: s.Built, Runner: "test runner", Results: []Result{}}
	for i, e := range s.Evals {
		x := Result{ID: e.ID}
		switch i % 4 {
		case 0:
			x.Status = StatusPass
		case 1:
			x.Status, x.Detail = StatusFail, "it broke"
		case 2:
			x.Status = StatusSkip
		default:
			continue
		}
		if e.Kind == "budget" {
			x.Measured = "14ms"
		}
		r.Results = append(r.Results, x)
	}
	return r
}

// buildWith is buildFrom with the results a runner reported on the graph:
// results(snapshot) is called after the graph is read, or nil for none.
func buildWith(t *testing.T, dir, view string, results func(Snapshot) *Results) Snapshot {
	t.Helper()
	gdir, err := arch.Dir(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := GraphHash(gdir)
	if err != nil {
		t.Fatal(err)
	}
	g, problems, err := arch.Load(gdir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatalf("the graph has an error: %v", p)
		}
	}
	snap, err := Derive(g, problems, hash)
	if err != nil {
		t.Fatal(err)
	}
	var r *Results
	if results != nil {
		r = results(snap)
	}
	if err := BuildViewWith(view, snap, r); err != nil {
		t.Fatal(err)
	}
	return snap
}

// exampleView builds the view of the lending desk in a new folder.
func exampleView(t *testing.T) View {
	t.Helper()
	path := filepath.Join(t.TempDir(), Folder, ViewFile)
	buildFrom(t, example, path)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	return v
}

// ask runs a query and decodes its answer into a generic value.
func ask(t *testing.T, v View, name string, args ...string) map[string]any {
	t.Helper()
	b, err := v.Query(name, args...)
	if err != nil {
		t.Fatalf("%s %v: %v", name, args, err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, b)
	}
	return m
}

// names lists the "name" of each object in a list of the answer.
func names(m map[string]any, key string) []string {
	out := []string{}
	for _, x := range m[key].([]any) {
		out = append(out, x.(map[string]any)["name"].(string))
	}
	return out
}

func depths(m map[string]any, key string) map[string]int {
	out := map[string]int{}
	for _, x := range m[key].([]any) {
		o := x.(map[string]any)
		out[o["name"].(string)] = int(o["depth"].(float64))
	}
	return out
}

func wantList(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

// every named query, with arguments that name nodes of the lending desk.
var exampleQueries = [][]string{
	{"node", "lending"}, {"node", "lending.loans"}, {"node", "catalog.search"}, {"node", "lending.borrow-a-book"},
	{"node", "use-sqlite"}, {"node", "mailer"},
	{"neighbours", "lending.loans"}, {"neighbours", "catalog.model"}, {"neighbours", "lending"},
	{"closure", "lending.desk"}, {"closure", "lending"}, {"closure", "catalog.model"},
	{"thread", "lending.borrow-a-book"}, {"thread", "lending.loan-audit-trail"},
	{"dependents", "catalog.search"}, {"dependents", "lending.loans"}, {"dependents", "mailer"},
	{"evals", "lending.loans"}, {"evals", "lending.borrow-a-book"}, {"evals", "catalog.search"}, {"evals", "mailer"},
	{"evals", "lending.desk"}, {"status"}, {"status", "lending.loans"}, {"status", "catalog.search"}, {"status", "mailer"},
	{"queue"}, {"queue", "lending"}, {"queue", "catalog"},
	{"record"}, {"record", "use-sqlite"}, {"inbox"},
	{"gaps"}, {"shape"},
}

func answers(t *testing.T, v View) []string {
	t.Helper()
	var out []string
	for _, q := range exampleQueries {
		b, err := v.Query(q[0], q[1:]...)
		if err != nil {
			t.Fatalf("%v: %v", q, err)
		}
		out = append(out, string(b))
	}
	return out
}

// Acceptance check 4: deleting the view and building it again from the same
// files gives the same answers to the same queries, byte for byte. The
// builds load the same results, so the answers about status are compared too.
func TestCheck4RebuildSameAnswers(t *testing.T) {
	for _, q := range Queries {
		found := false
		for _, e := range exampleQueries {
			found = found || e[0] == q.Name
		}
		if !found {
			t.Errorf("the check asks no %s query", q.Name)
		}
	}
	// Copy the graph so the rebuild reads files at another place: the
	// answers must not depend on where the folder is.
	first := testutil.Copy(t, example)
	path := filepath.Join(t.TempDir(), "one", ViewFile)
	snap := buildWith(t, first, path, sampleResults)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	before := answers(t, v)
	hashBefore, _ := v.Meta("graph_hash")
	v.Close()

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenView(path); !errors.Is(err, ErrNoSuchView) {
		t.Fatalf("the deleted view opens: %v", err)
	}
	second := testutil.Copy(t, example)
	path2 := filepath.Join(t.TempDir(), "two", ViewFile)
	snap2 := buildWith(t, second, path2, sampleResults)
	v2, err := OpenView(path2)
	if err != nil {
		t.Fatal(err)
	}
	defer v2.Close()
	after := answers(t, v2)
	if hashAfter, _ := v2.Meta("graph_hash"); hashAfter != hashBefore || hashBefore != snap.Hash || snap.Hash != snap2.Hash {
		t.Errorf("the hash of the same files differs: %s %s", hashBefore, hashAfter)
	}
	for i := range before {
		if before[i] != after[i] {
			t.Errorf("%v differs after a rebuild:\n%s\n%s", exampleQueries[i], before[i], after[i])
		}
	}
	// the view file deleted above, built again at the same path from the
	// same example
	if _, err := os.Stat(path); err == nil {
		t.Fatal("the deleted view is back")
	}
	buildWith(t, first, path, sampleResults)
	vSame, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer vSame.Close()
	if hashSame, _ := vSame.Meta("graph_hash"); hashSame != hashBefore {
		t.Errorf("the hash differs after a rebuild at the same path: %s %s", hashBefore, hashSame)
	}
	for i, a := range answers(t, vSame) {
		if before[i] != a {
			t.Errorf("%v differs after a rebuild at the same path:\n%s\n%s", exampleQueries[i], before[i], a)
		}
	}
	// and again over the same file
	buildWith(t, second, path2, sampleResults)
	v3, err := OpenView(path2)
	if err != nil {
		t.Fatal(err)
	}
	defer v3.Close()
	for i, a := range answers(t, v3) {
		if before[i] != a {
			t.Errorf("%v differs after a second rebuild", exampleQueries[i])
		}
	}
}

func TestCurrentFollowsTheFiles(t *testing.T) {
	dir := testutil.Copy(t, example)
	path := filepath.Join(t.TempDir(), ViewFile)
	snap := buildFrom(t, dir, path)
	if !Current(path, snap.Hash) {
		t.Error("a fresh view is not current")
	}
	if Current(path, "other") || Current(filepath.Join(t.TempDir(), "none"), snap.Hash) {
		t.Error("a view is current for another hash, or a missing view is")
	}
	file := filepath.Join(dir, "graph", "SYS-01a27f54-e1b5-77bb-8785-15673a631e39", "node.json")
	b, _ := os.ReadFile(file)
	os.WriteFile(file, append(b, "\n"...), 0o644)
	hash, err := GraphHash(filepath.Join(dir, "graph"))
	if err != nil || hash == snap.Hash || Current(path, hash) {
		t.Errorf("a changed file leaves the hash %s (was %s) err %v", hash, snap.Hash, err)
	}
}

func TestQueryNode(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "node", "lending.loans")
	if m["kind"] != "service" || m["system"] != "lending" || m["class"] != "budget" || m["pattern"] != "service" ||
		m["pattern_version"] != "1" || m["file"] != "SVC-01a27f54-f150-72c7-b4e4-686007be85e8/node.json" || m["intent"] != "Records a loan and its due date." {
		t.Errorf("fields: %v", m)
	}
	if p := m["parent"].(map[string]any); p["name"] != "lending" {
		t.Errorf("parent: %v", p)
	}
	if m["requires"].(float64) != 1 || m["required_by"].(float64) != 3 {
		t.Errorf("edge counts: %v %v", m["requires"], m["required_by"])
	}
	if e := m["evals"].(map[string]any); e["unknown"].(float64) != 3 {
		t.Errorf("evals: %v", e)
	}
	// an ending of the ID finds the same node, with or without the prefix
	for _, ending := range []string{"07be85e8", "SVC-07be85e8", "svc-07be85e8"} {
		if got := ask(t, v, "node", ending); got["id"] != m["id"] {
			t.Errorf("%s found %v", ending, got["id"])
		}
	}
	// children are the nodes whose parent field names the node
	sys := ask(t, v, "node", "catalog")
	wantList(t, "children of catalog", names(sys, "children"), []string{"catalog.model", "catalog.search"})
	if p, ok := sys["parent"].(map[string]any); !ok || p["kind"] != "product" || sys["system"] != "catalog" {
		t.Errorf("catalog: parent %v system %v", sys["parent"], sys["system"])
	}
	wantList(t, "children of search", names(ask(t, v, "node", "catalog.search"), "children"), []string{"catalog.search.ranking"})
	if rec := ask(t, v, "node", "use-sqlite"); rec["status"] != "accepted" || rec["system"] != nil && rec["system"] != "" || !strings.Contains(rec["text"].(string), "SQLite") {
		t.Errorf("record: %v", rec)
	}
	// the product answers with its background, the prose file its manifest lists
	if p := ask(t, v, "node", "lending-desk"); true {
		text, _ := p["text"].(string)
		if p["kind"] != "product" || !strings.Contains(text, "small lending library") || strings.HasSuffix(text, "\n") {
			t.Errorf("product: %v", p)
		}
	}
	if q := ask(t, v, "node", "reminder-timing"); q["undo"] != "cheap" || q["minted_at"] != "2026-12-16T14:49:58.965Z" {
		t.Errorf("question: %v", q)
	}
	if f := ask(t, v, "node", "lending.borrow-a-book"); f["audience"] != "product" {
		t.Errorf("feature: %v", f)
	}
	if _, err := v.Query("node", "no-such-node"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a missing node: %v", err)
	}
	if _, err := v.Query("node", "5"); !errors.Is(err, ErrNotFound) || !strings.Contains(err.Error(), "ends") {
		t.Errorf("an ending of many IDs: %v", err)
	}
}

func TestQueryNeighbours(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "neighbours", "lending.loans")
	wantList(t, "requires", names(m, "requires"), []string{"catalog.search"})
	wantList(t, "required by", names(m, "required_by"), []string{"lending.borrow-a-book", "lending.desk", "lending.loan-audit-trail"})
	uses := m["requires"].([]any)[0].(map[string]any)["uses"].([]any)
	if len(uses) != 1 || uses[0].(map[string]any)["name"] != "find-book" {
		t.Errorf("uses: %v", uses)
	}
	m = ask(t, v, "neighbours", "lending")
	wantList(t, "system requires", names(m, "requires"), []string{"catalog", "mailer"})
	wantList(t, "system required by", names(m, "required_by"), []string{})
}

func TestQueryClosure(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "closure", "lending.desk")
	wantList(t, "closure", names(m, "requires"), []string{"lending.loans", "catalog.search", "catalog.model"})
	if d := depths(m, "requires"); d["lending.loans"] != 1 || d["catalog.search"] != 2 || d["catalog.model"] != 3 {
		t.Errorf("depths: %v", d)
	}
	wantList(t, "closure of a leaf", names(ask(t, v, "closure", "catalog.model"), "requires"), []string{})
}

func TestQueryClosureStopsOnACycle(t *testing.T) {
	dir := t.TempDir()
	testutil.WriteGraph(t, dir, testutil.Lib("a", "", "b"), testutil.Lib("b", "", "a"))
	path := filepath.Join(dir, ViewFile)
	buildFrom(t, dir, path)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	wantList(t, "closure of a", names(ask(t, v, "closure", "a"), "requires"), []string{"b"})
}

func TestQueryThread(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "thread", "lending.borrow-a-book")
	wantList(t, "thread", names(m, "components"), []string{"lending.loans", "catalog.search", "catalog.model"})
	if d := depths(m, "components"); d["lending.loans"] != 1 || d["catalog.model"] != 3 {
		t.Errorf("depths: %v", d)
	}
	if m["feature"].(map[string]any)["name"] != "lending.borrow-a-book" {
		t.Errorf("feature: %v", m["feature"])
	}
	if _, err := v.Query("thread", "lending.loans"); !errors.Is(err, ErrWrongKind) {
		t.Errorf("the thread of a component: %v", err)
	}
}

func TestQueryDependents(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "dependents", "catalog.search")
	wantList(t, "dependents of search", names(m, "features"), []string{"lending.borrow-a-book", "lending.loan-audit-trail"})
	if d := depths(m, "features"); d["lending.borrow-a-book"] != 2 {
		t.Errorf("depths: %v", d)
	}
	m = ask(t, v, "dependents", "lending.loans")
	if d := depths(m, "features"); len(d) != 2 || d["lending.borrow-a-book"] != 1 {
		t.Errorf("dependents of loans: %v", d)
	}
	wantList(t, "dependents of an outside node", names(ask(t, v, "dependents", "mailer"), "features"), []string{})
	if _, err := v.Query("dependents", "lending.borrow-a-book"); !errors.Is(err, ErrWrongKind) {
		t.Errorf("the dependents of a feature: %v", err)
	}
}

func TestQueryEvals(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "evals", "lending.borrow-a-book")
	list := m["evals"].([]any)
	if len(list) != 2 {
		t.Fatalf("borrow-a-book: %v", list)
	}
	e := list[0].(map[string]any)
	detail := e["detail"].(map[string]any)
	if e["kind"] != "accept" || e["status"] != "unknown" || !strings.HasSuffix(e["id"].(string), ":accept:1") ||
		!strings.HasPrefix(e["id"].(string), "FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14:") ||
		detail["when"].([]any)[0] != "a member borrows it" || detail["then"].([]any)[0] != "the loan has a due date" {
		t.Errorf("accept: %v", e)
	}
	m = ask(t, v, "evals", "lending.loans")
	var kinds []string
	for _, x := range m["evals"].([]any) {
		kinds = append(kinds, x.(map[string]any)["kind"].(string))
	}
	wantList(t, "kinds of loans", kinds, []string{"invariant", "promise", "contract"})
	if p := m["evals"].([]any)[1].(map[string]any); p["subject"] != "lend, return-copy" {
		t.Errorf("promise: %v", p)
	}
	var search []map[string]any
	for _, x := range ask(t, v, "evals", "catalog.search")["evals"].([]any) {
		search = append(search, x.(map[string]any))
	}
	if len(search) != 3 || search[0]["kind"] != "promise" || search[1]["kind"] != "budget" || search[2]["kind"] != "contract" || search[1]["under"] != "20ms" ||
		search[1]["text"] != "Search 10,000 books" || search[1]["subject"] != "find-book" {
		t.Errorf("search: %v", search)
	}
	// a contract hangs off the node that requires, and says what the provider
	// promises of the names used
	contract := search[2]
	detail = contract["detail"].(map[string]any)
	if contract["subject"] != "Book" || !strings.HasSuffix(contract["id"].(string), ":contract:"+detail["provider"].(string)) ||
		detail["provider_name"] != "catalog.model" || len(detail["exposes"].([]any)) != 1 {
		t.Errorf("contract: %v", contract)
	}
	if evs := ask(t, v, "evals", "mailer")["evals"].([]any); len(evs) != 1 || evs[0].(map[string]any)["kind"] != "promise" {
		t.Errorf("mailer: %v", evs)
	}
	if evs := ask(t, v, "evals", "use-sqlite")["evals"].([]any); len(evs) != 0 {
		t.Errorf("a record has no evals: %v", evs)
	}
	// every eval of the graph has its own id
	seen := map[string]bool{}
	snap := buildFrom(t, example, filepath.Join(t.TempDir(), ViewFile))
	for _, e := range snap.Evals {
		if seen[e.ID] {
			t.Errorf("the id %s is used twice", e.ID)
		}
		seen[e.ID] = true
		if e.Status != StatusUnknown {
			t.Errorf("%s has status %s", e.ID, e.Status)
		}
	}
	if len(snap.Evals) != 20 {
		t.Errorf("the lending desk has %d evals, want 20", len(snap.Evals))
	}
}

// Two programs may find the view out of date at the same time.
func TestBuildViewsAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), ViewFile)
	done := make(chan error)
	const builds = 8
	for range builds {
		go func() { done <- BuildView(path, Snapshot{Hash: "h"}) }()
	}
	for range builds {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
	if left, _ := filepath.Glob(path + ".building*"); len(left) != 0 || !Current(path, "h") {
		t.Errorf("files left %v, or no current view", left)
	}
}

func TestQueryQueue(t *testing.T) {
	v := exampleView(t)
	m := ask(t, v, "queue")
	wantList(t, "queue", names(m, "queue"), []string{"add-reservations", "reminder-timing"})
	wantList(t, "queue of lending", names(ask(t, v, "queue", "lending"), "queue"), []string{"add-reservations", "reminder-timing"})
	wantList(t, "queue of catalog", names(ask(t, v, "queue", "catalog"), "queue"), []string{})
	if _, err := v.Query("queue", "lending.loans"); !errors.Is(err, ErrWrongKind) {
		t.Errorf("the queue of a component: %v", err)
	}
	if _, err := v.Query("queue", "lending", "catalog"); !errors.Is(err, ErrUsage) {
		t.Errorf("two systems: %v", err)
	}
}

// The queue is oldest first by the time in the ID, not by name or prefix,
// and holds only what is open.
func TestQueryQueueOrder(t *testing.T) {
	dir := t.TempDir()
	rec := func(name, kind, id, status string) testutil.Node {
		props := map[string]any{"status": status, "about": []any{"@core"}}
		if kind == "question" {
			props["undo"] = "cheap"
			props["options"] = []any{"yes"}
		}
		return testutil.Node{Name: name, Kind: kind, ID: id, Props: props}
	}
	testutil.WriteGraph(t, dir, testutil.System("core"),
		rec("newer-proposal", "proposal", "PROP-01a27f60-0000-7000-8000-000000000001", "open"),
		rec("older-question", "question", "Q-01a27f50-0000-7000-8000-000000000002", "open"),
		rec("oldest-closed", "question", "Q-01a27f40-0000-7000-8000-000000000003", "answered"),
		rec("middle-proposal", "proposal", "PROP-01a27f55-0000-7000-8000-000000000004", "open"),
		rec("taken-proposal", "proposal", "PROP-01a27f45-0000-7000-8000-000000000005", "accepted"))
	path := filepath.Join(dir, ViewFile)
	buildFrom(t, dir, path)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	wantList(t, "queue", names(ask(t, v, "queue"), "queue"), []string{"older-question", "middle-proposal", "newer-proposal"})
	wantList(t, "queue of core", names(ask(t, v, "queue", "core"), "queue"), []string{"older-question", "middle-proposal", "newer-proposal"})
}

// A record is answered with all a person needs to decide on it, and its hash
// changes with its folder and with nothing else.
func TestQueryRecord(t *testing.T) {
	dir := t.TempDir()
	graph := func(option string) {
		testutil.WriteGraph(t, dir,
			testutil.Node{Name: "core", Kind: "system", Props: map[string]any{"intent": "Keeps the books."}},
			testutil.Node{Name: "rounding", Kind: "question", ID: "Q-01a27f50-0000-7000-8000-000000000002", Props: map[string]any{
				"status": "open", "about": []any{"@core"}, "undo": "costly", "options": []any{option, "Down."}, "recommend": "Down."}},
			testutil.Node{Name: "refunds", Kind: "proposal", ID: "PROP-01a27f40-0000-7000-8000-000000000001", Props: map[string]any{
				"status": "open", "about": []any{"@core"}}},
			testutil.Node{Name: "settled", Kind: "question", ID: "Q-01a27f30-0000-7000-8000-000000000003", Props: map[string]any{
				"status": "answered", "about": []any{"@core"}, "undo": "cheap", "options": []any{"Yes."}}})
	}
	read := func(args ...string) []any {
		path := filepath.Join(t.TempDir(), ViewFile)
		buildFrom(t, dir, path)
		v, err := OpenView(path)
		if err != nil {
			t.Fatal(err)
		}
		defer v.Close()
		if _, err := v.Query("record", "core"); !errors.Is(err, ErrWrongKind) {
			t.Errorf("the record of a system: %v", err)
		}
		return ask(t, v, "record", args...)["records"].([]any)
	}
	graph("Up.")
	open := read()
	if len(open) != 2 {
		t.Fatalf("%d open records, want 2: %v", len(open), open)
	}
	proposal, question := open[0].(map[string]any), open[1].(map[string]any)
	if proposal["name"] != "refunds" || len(proposal["options"].([]any)) != 2 || proposal["undo"] != nil {
		t.Errorf("proposal: %v", proposal)
	}
	about := question["about"].([]any)[0].(map[string]any)
	if question["recommend"] != "Down." || question["undo"] != "costly" || question["options"].([]any)[0] != "Up." ||
		about["name"] != "core" || about["intent"] != "Keeps the books." {
		t.Errorf("question: %v", question)
	}
	if one := read("settled"); len(one) != 1 || one[0].(map[string]any)["status"] != "answered" {
		t.Errorf("one settled record: %v", one)
	}
	graph("Up, always.")
	after := read()
	if after[0].(map[string]any)["hash"] != proposal["hash"] || after[1].(map[string]any)["hash"] == question["hash"] {
		t.Errorf("hashes before %v and after %v", open, after)
	}
}

// A record names the accepted decisions about a node it is about or above one,
// oldest first, and the answer holds each of them once.
func TestQueryRecordDecisions(t *testing.T) {
	dir := t.TempDir()
	decision := func(name, id, about, status string) testutil.Node {
		props := map[string]any{"status": status, "about": []any{about}}
		if status == "superseded" {
			props["supersededBy"] = "@utc"
		}
		return testutil.Node{Name: name, Kind: "decision", ID: id, Props: props}
	}
	question := func(name, id string, about ...any) testutil.Node {
		return testutil.Node{Name: name, Kind: "question", ID: id, Props: map[string]any{
			"status": "open", "about": about, "undo": "cheap", "options": []any{"Yes.", "No."}}}
	}
	testutil.WriteGraph(t, dir,
		testutil.Node{Name: "core", Kind: "system"},
		testutil.Node{Name: "clock", Parent: "core", Kind: "service"},
		testutil.Node{Name: "other", Kind: "system"},
		decision("on-other", "ADR-01a27f10-0000-7000-8000-000000000001", "@other", "accepted"),
		decision("on-clock", "ADR-01a27f12-0000-7000-8000-000000000002", "@clock", "accepted"),
		decision("utc", "ADR-01a27f11-0000-7000-8000-000000000003", "@core", "accepted"),
		decision("local-time", "ADR-01a27f09-0000-7000-8000-000000000004", "@core", "superseded"),
		question("on-the-clock", "Q-01a27f50-0000-7000-8000-000000000005", "@clock", "@core"),
		question("on-core", "Q-01a27f51-0000-7000-8000-000000000006", "@core"))
	path := filepath.Join(dir, ViewFile)
	buildFrom(t, dir, path)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	answer := ask(t, v, "record")
	of := map[string]string{}
	for _, r := range answer["records"].([]any) {
		of[r.(map[string]any)["name"].(string)] = fmt.Sprint(r.(map[string]any)["decisions"])
	}
	if of["on-the-clock"] != "[ADR-01a27f11-0000-7000-8000-000000000003 ADR-01a27f12-0000-7000-8000-000000000002]" ||
		of["on-core"] != "[ADR-01a27f11-0000-7000-8000-000000000003]" {
		t.Errorf("the decisions of each record: %v", of)
	}
	wantList(t, "decisions", names(answer, "decisions"), []string{"utc", "on-clock"})
	if about := answer["decisions"].([]any)[1].(map[string]any)["about"]; fmt.Sprint(about) != "[core.clock]" {
		t.Errorf("what on-clock is about: %v", about)
	}
	if one := ask(t, v, "record", "utc"); one["decisions"] != nil || one["records"].([]any)[0].(map[string]any)["decisions"] != nil {
		t.Errorf("a decision is bound by none: %v", one)
	}
}

func TestQueryGaps(t *testing.T) {
	v := exampleView(t)
	if gaps := ask(t, v, "gaps")["gaps"].([]any); len(gaps) != 0 {
		t.Errorf("the lending desk has gaps: %v", gaps)
	}
	dir := t.TempDir()
	testutil.WriteGraph(t, dir,
		testutil.Node{Name: "core", Kind: "system", Props: map[string]any{"exposes": []any{map[string]any{"names": []any{"run"}}}}},
		testutil.Node{Name: "lib", Kind: "library", Props: map[string]any{
			"requires": []any{map[string]any{"node": "@core", "uses": []any{map[string]any{"name": "missing"}}}}}},
		testutil.Node{Name: "svc", Kind: "service", Props: map[string]any{"requires": []any{map[string]any{"node": "@core"}}}})
	path := filepath.Join(dir, ViewFile)
	snap := buildFrom(t, dir, path)
	gv, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer gv.Close()
	rows := ask(t, gv, "gaps")["gaps"].([]any)
	var got []string
	for _, r := range rows {
		o := r.(map[string]any)
		if !strings.HasSuffix(o["file"].(string), "/node.json") || o["line"].(float64) < 1 || o["col"].(float64) < 1 || o["message"] == "" {
			t.Errorf("a gap without its place: %v", o)
		}
		got = append(got, o["code"].(string))
	}
	_, problems, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(snap.Gaps); got == 0 {
		t.Fatal("no gap")
	}
	var want []string
	for _, p := range problems {
		if p.Severity == diag.Warning {
			want = append(want, p.Code)
		}
	}
	// the query orders by file, lint by the order of its checks
	sort.Strings(got)
	sort.Strings(want)
	wantList(t, "gaps are the warnings of lint", got, want)
	for _, code := range []string{"no-evals", "no-pattern", "no-contract", "unexposed"} {
		found := false
		for _, c := range got {
			found = found || c == code
		}
		if !found {
			t.Errorf("no %s among %v", code, got)
		}
	}
	if len(snap.Gaps) != len(want) {
		t.Errorf("the snapshot has %d gaps, lint %d warnings", len(snap.Gaps), len(want))
	}
}

func TestQueryUsage(t *testing.T) {
	v := exampleView(t)
	for _, q := range [][]string{{"nope"}, {"node"}, {"node", "a", "b"}, {"gaps", "x"}, {"shape", "x"}, {"queue", "a", "b"}} {
		if _, err := v.Query(q[0], q[1:]...); !errors.Is(err, ErrUsage) {
			t.Errorf("%v: %v", q, err)
		}
	}
}

func TestViewIsDerivedFromTheGraphOnly(t *testing.T) {
	// the same files in two folders give the same snapshot
	a := testutil.Copy(t, example)
	b := testutil.Copy(t, example)
	ga, pa, _ := arch.Load(filepath.Join(a, "graph"))
	gb, pb, _ := arch.Load(filepath.Join(b, "graph"))
	ha, _ := GraphHash(filepath.Join(a, "graph"))
	hb, _ := GraphHash(filepath.Join(b, "graph"))
	sa, err := Derive(ga, nil, ha)
	if err != nil {
		t.Fatal(err)
	}
	sb, err := Derive(gb, nil, hb)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = pa, pb
	if !reflect.DeepEqual(sa, sb) {
		t.Error("the snapshot depends on where the graph is")
	}
}

func TestNotesSurviveRebuild(t *testing.T) {
	dir := t.TempDir()
	viewPath := filepath.Join(dir, Folder, ViewFile)
	notesPath := filepath.Join(dir, Folder, NotesFile)
	snap := buildFrom(t, example, viewPath)
	id := snap.Nodes[2].ID
	notes, err := OpenNotes(notesPath)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 16, 9, 30, 0, 123e6, time.FixedZone("x", 3600))
	added, err := notes.Add(id, "check the due date", at)
	if err != nil || added.ID != 1 || added.At != "2026-12-16T08:30:00.123Z" {
		t.Fatalf("add: %+v %v", added, err)
	}
	notes.Close()

	if err := os.Remove(viewPath); err != nil {
		t.Fatal(err)
	}
	buildFrom(t, example, viewPath)
	buildFrom(t, example, viewPath)

	notes, err = OpenNotes(notesPath)
	if err != nil {
		t.Fatal(err)
	}
	defer notes.Close()
	got, err := notes.List(id)
	if err != nil || len(got) != 1 || got[0] != (Note{ID: 1, Node: id, Text: "check the due date", At: "2026-12-16T08:30:00.123Z"}) {
		t.Errorf("after a rebuild: %+v %v", got, err)
	}
}

func TestNotesExportJSON(t *testing.T) {
	notes, err := OpenNotes(filepath.Join(t.TempDir(), Folder, NotesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer notes.Close()
	base := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	notes.Add("SVC-01a27f54-f150-72c7-b4e4-686007be85e8", "second <b>&", base.Add(time.Minute))
	notes.Add("FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14", "first\nline two", base)
	all, err := notes.List("")
	if err != nil {
		t.Fatal(err)
	}
	b, err := EncodeJSON(all)
	if err != nil {
		t.Fatal(err)
	}
	var back []Note
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	// in the order written in time, not the order added
	if len(back) != 2 || back[0].Text != "first\nline two" || back[1].Text != "second <b>&" || back[0].Node != "FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14" {
		t.Errorf("export: %+v", back)
	}
	for _, key := range []string{`"id"`, `"node"`, `"text"`, `"at"`, `"orphaned"`} {
		if !strings.Contains(string(b), key) {
			t.Errorf("no %s in\n%s", key, b)
		}
	}
	if strings.Contains(string(b), `\u003c`) {
		t.Errorf("the export escapes HTML:\n%s", b)
	}
	if one, _ := notes.List("SVC-01a27f54-f150-72c7-b4e4-686007be85e8"); len(one) != 1 || one[0].Text != "second <b>&" {
		t.Errorf("one node: %+v", one)
	}
}

func TestNotesFlaggedWhenNodeDeleted(t *testing.T) {
	notes, err := OpenNotes(filepath.Join(t.TempDir(), NotesFile))
	if err != nil {
		t.Fatal(err)
	}
	defer notes.Close()
	kept, gone := "FEAT-01a27f54-f150-72c8-a144-90fa4b9d1a14", "FEAT-01a27f54-f150-72c9-87e4-811d4a201200"
	notes.Add(kept, "stays", time.Now())
	notes.Add(gone, "its node is deleted", time.Now())
	flags := func(live map[string]bool) []bool {
		t.Helper()
		if err := notes.Reconcile(live); err != nil {
			t.Fatal(err)
		}
		all, err := notes.List("")
		if err != nil {
			t.Fatal(err)
		}
		var out []bool
		for _, n := range all {
			out = append(out, n.Orphaned)
		}
		return out
	}
	if got := flags(map[string]bool{kept: true, gone: true}); !reflect.DeepEqual(got, []bool{false, false}) {
		t.Errorf("both live: %v", got)
	}
	if got := flags(map[string]bool{kept: true}); !reflect.DeepEqual(got, []bool{false, true}) {
		t.Errorf("one deleted: %v", got)
	}
	// nothing is deleted, and the flag clears when the node comes back
	if got := flags(map[string]bool{}); !reflect.DeepEqual(got, []bool{true, true}) {
		t.Errorf("none live: %v", got)
	}
	if got := flags(map[string]bool{kept: true, gone: true}); !reflect.DeepEqual(got, []bool{false, false}) {
		t.Errorf("both back: %v", got)
	}
}

// One storage layer: no package but this one imports the SQLite driver.
func TestOnlyStoreImportsTheDriver(t *testing.T) {
	err := filepath.WalkDir("../..", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "vendor" || d.Name() == "node_modules" || path == "." || d.Name() == "store" && filepath.Base(filepath.Dir(path)) == "internal") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "ncruces/go-sqlite3") || strings.Contains(string(b), `"database/sql"`) {
			t.Errorf("%s reaches the database without the store", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// shapeOf builds the view of a graph and returns the code and the node of
// each shape row, in the order the query gives them.
func shapeOf(t *testing.T, nodes ...testutil.Node) []string {
	t.Helper()
	dir := t.TempDir()
	testutil.WriteGraph(t, dir, nodes...)
	path := filepath.Join(dir, ViewFile)
	buildFrom(t, dir, path)
	v, err := OpenView(path)
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	var out []string
	for _, r := range ask(t, v, "shape")["shape"].([]any) {
		o := r.(map[string]any)
		if o["file"] == "" || o["line"].(float64) < 1 || o["col"].(float64) < 1 || o["message"] == "" {
			t.Errorf("a shape row without its place: %v", o)
		}
		out = append(out, o["code"].(string)+" "+firstQuoted(o["message"].(string)))
	}
	return out
}

// lib, feature and the others make the nodes of the shape tests.
func comp(name, kind, parent string, exposes string, requires ...string) testutil.Node {
	props := map[string]any{}
	if exposes != "" {
		props["exposes"] = []any{map[string]any{"names": []any{exposes}}}
	}
	for _, r := range requires {
		to, use, _ := strings.Cut(r, ":")
		props["requires"] = append(propList(props["requires"]), map[string]any{"node": "@" + to, "uses": []any{map[string]any{"name": use}}})
	}
	return testutil.Node{Name: name, Kind: kind, Parent: parent, Props: props}
}

func propList(v any) []any {
	l, _ := v.([]any)
	return l
}

func feature(name string, requires ...string) testutil.Node {
	n := comp(name, "feature", "", "", requires...)
	n.Props["audience"] = "product"
	n.Props["accept"] = []any{map[string]any{"name": "x", "given": []any{"a"}, "when": []any{"b"}, "then": []any{"c"}}}
	return n
}

// firstQuoted is the first double-quoted word of a message: the node it is about.
func firstQuoted(msg string) string {
	i := strings.Index(msg, `"`)
	j := strings.Index(msg[i+1:], `"`)
	return msg[i+1 : i+1+j]
}

func TestQueryShapeRows(t *testing.T) {
	nodes := []testutil.Node{
		comp("core", "system", "", "run"),
		comp("other", "system", "", "go"),
		comp("clock", "outside", "", "now"),
		feature("dry-run"),
		feature("run-it", "hub:serve", "agg:all"),
		comp("hub", "library", "core", "serve"),
		comp("agg", "library", "core", "all"),
	}
	for _, p := range []string{"a", "b", "c", "d", "e"} {
		nodes = append(nodes, comp(p, "library", "agg", "", "hub:serve"))
	}
	nodes = append(nodes,
		comp("f", "library", "agg", "", "hub:serve", "inner:peek"),
		comp("loner", "library", "core", "x"),
		comp("entry", "command-line", "core", "", "hub:serve"),
		comp("inner", "library", "other", "peek"),
		comp("outer", "library", "other", "", "clock:now"),
		comp("part", "library", "outer", "z"))
	got := shapeOf(t, nodes...)
	want := []string{
		"hub core.hub",
		"orphan core.loner",
		"cross-system core.agg.f",
		"unlanded dry-run",
		"orphan other.outer",
	}
	sort.Strings(got)
	sort.Strings(want)
	wantList(t, "shape rows", got, want)
}

func TestQueryShapeCleanGraph(t *testing.T) {
	got := shapeOf(t,
		comp("core", "system", "", "run"),
		comp("clock", "outside", "", "now"),
		feature("run-it", "engine:go"),
		comp("engine", "library", "core", "go", "clock:now"),
		comp("part", "library", "engine", "z"),
		comp("tool", "command-line", "core", "", "engine:go"))
	wantList(t, "shape rows of a clean graph", got, nil)
}

func TestQueryShapeHubThreshold(t *testing.T) {
	nodes := func(n int) []testutil.Node {
		out := []testutil.Node{comp("hub", "library", "", "serve"), feature("feat", "hub:serve")}
		for i := 0; i < n; i++ {
			out = append(out, comp(fmt.Sprintf("user-%d", i), "library", "", "", "hub:serve"))
		}
		return out
	}
	for _, c := range []struct {
		users int
		hub   bool
	}{{HubThreshold, false}, {HubThreshold + 1, true}} {
		hub := false
		for _, r := range shapeOf(t, nodes(c.users)...) {
			hub = hub || r == "hub hub"
		}
		if hub != c.hub {
			t.Errorf("%d requiring nodes: hub row is %v, want %v", c.users, hub, c.hub)
		}
	}
}

func TestQueryShapeOfTheLendingDesk(t *testing.T) {
	v := exampleView(t)
	rows := ask(t, v, "shape")["shape"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["code"] != "cross-system" {
		t.Errorf("the lending desk's loans reach into the catalog, and nothing else: %v", rows)
	}
}
