package arch

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/diag"
	"github.com/locusipse/forma/internal/testutil"
)

func loadWithPlacement(t *testing.T, graph testutil.Graph, placement string) (*Placement, []diag.Problem) {
	t.Helper()
	testutil.Write(t, graph.Dir, map[string]string{PlacementFile: placement})
	g, problems, err := Load(graph.Dir)
	if err != nil {
		t.Fatal(err)
	}
	pl, more, err := LoadPlacement(g, nil)
	if err != nil {
		t.Fatal(err)
	}
	return pl, append(problems, more...)
}

func TestPlacementOwner(t *testing.T) {
	graph := testutil.WriteGraph(t, t.TempDir(), lib("root"), lib("a"), lib("ab"), lib("file"))
	pl, problems := loadWithPlacement(t, graph, testutil.Placement(graph,
		[3]string{"root", ".", "go"}, [3]string{"a", "x/a", "go"}, [3]string{"ab", "x/a/b/", "go"}, [3]string{"file", "x/a/f.go", "ts"}))
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Fatal(p)
		}
	}
	for path, want := range map[string]string{
		"main.go": "root", "./": "root", "x/other.go": "root", "x/ax.go": "root",
		"x/a/g.go": "a", "x/a/": "a", "x/a/b/h.go": "ab", "x/a/b/": "ab", "x/a/f.go": "file", "x/a/f.go/": "a",
	} {
		got := ""
		if n := pl.Owner(path); n != nil {
			got = n.Path
		}
		if got != want {
			t.Errorf("Owner(%q) = %q, want %q", path, got, want)
		}
	}
}

// Each entry of the placement file that is wrong has the problem its code
// names, said at the entry it is in, and places nothing.
func TestPlacementViolations(t *testing.T) {
	nodes := []testutil.Node{
		testutil.System("shop"), lib("ledger"), lib("report"), lib("audit"),
		{Name: "wire", Kind: "outside", Props: map[string]any{"exposes": []any{map[string]any{"names": []any{"send"}}}}},
		{Name: "feat", Kind: "feature", Props: map[string]any{"audience": "internal", "invariants": []any{"x"}}},
		{Name: "note", Kind: "decision", Props: map[string]any{"status": "accepted", "about": []any{"@shop"}}},
	}
	for _, n := range []string{"lib1", "lib2", "lib3", "lib4", "lib5", "lib6", "lib7"} {
		nodes = append(nodes, lib(n))
	}
	graph := testutil.WriteGraph(t, t.TempDir(), nodes...)
	id := graph.ID
	entry := func(node, path, extra string) string {
		return `{"node":"` + id(node) + `","path":"` + path + `","language":"go"` + extra + `}`
	}
	cases := []struct{ name, entry, code, key string }{
		{"a node placed twice", entry("ledger", "other/", ""), "duplicate-placement", "node"},
		{"a node that does not exist", `{"node":"LIB-01a27f60-0000-7000-8000-0000000000ee","path":"ghost/","language":"go"}`, "unknown-reference", "node"},
		{"an outside node", entry("wire", "wire/", ""), "wrong-kind", "node"},
		{"a decision", entry("note", "note/", ""), "wrong-kind", "node"},
		{"a feature", entry("feat", "feat/", ""), "wrong-kind", "node"},
		{"a language that is none", strings.Replace(entry("lib1", "a/", ""), `"go"`, `"rust"`, 1), "unknown-language", "language"},
		{"no language", `{"node":"` + id("lib2") + `","path":"b/"}`, "bad-value", "language"},
		{"a key of no place", entry("lib3", "c/", `,"mode":"fast"`), "unknown-property", "mode"},
		{"an absolute path", entry("lib4", "/etc/shop", ""), "bad-path", "path"},
		{"a path out of the project", entry("lib5", "../shop", ""), "bad-path", "path"},
		{"an empty path", entry("lib6", "", ""), "bad-path", "path"},
		{"no path", `{"node":"` + id("shop") + `","language":"go"}`, "bad-value", "path"},
		{"a path that is a number", `{"node":"` + id("shop") + `","path":7,"language":"go"}`, "bad-value", "path"},
		{"a place that is no object", `"shop"`, "bad-value", ""},
		{"a path used twice", entry("lib7", "ledger/", ""), "duplicate-path", "path"},
	}
	places := []string{entry("ledger", "ledger/", ""), entry("report", "report/", "")}
	for _, c := range cases {
		places = append(places, c.entry)
	}
	places = append(places, entry("shop", "shop/", ""))
	doc := `{"forma":"placement","version":1,"places":[` + strings.Join(places, ",") + `]}`
	pl, problems := loadWithPlacement(t, graph, doc)

	var got, want []string
	for _, p := range problems {
		if p.Severity == diag.Error {
			got = append(got, p.Code+" "+strings.SplitN(p.Msg, ":", 2)[0])
		} else if p.Code != "no-placement" {
			t.Errorf("unexpected warning: %v", p)
		}
	}
	for i, c := range cases {
		field := fmt.Sprintf("places[%d]", i+2) // the two valid entries come first
		if c.key != "" {
			field += "." + c.key
		}
		want = append(want, c.code+" "+field)
	}
	sort.Strings(got)
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems differ\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	var warned []string
	for _, p := range problems {
		if p.Code == "no-placement" {
			warned = append(warned, p.Msg)
		}
	}
	if len(warned) != 1 || !strings.Contains(warned[0], `"audit"`) {
		t.Errorf("only audit is placed in no entry: %v", warned)
	}
	// the entries with an error place nothing; the two valid ones and the last place
	var placed []string
	for _, p := range pl.Places {
		placed = append(placed, p.Node.Path)
	}
	if strings.Join(placed, " ") != "ledger report shop" {
		t.Errorf("placed %v", placed)
	}
}

// A warning never fails: no-placement is a warning, and without a placement
// file nothing is asked of the nodes.
func TestPlacementNoPlacementFile(t *testing.T) {
	graph := testutil.WriteGraph(t, t.TempDir(), lib("alpha"))
	g, _, err := Load(graph.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if pl, problems, err := LoadPlacement(g, nil); pl != nil || problems != nil || err != nil {
		t.Errorf("no file: %v %v %v", pl, problems, err)
	}
}

// The placement file is not a node folder: it sits beside them and the graph
// reads it as no node.
func TestPlacementFileIsNoNode(t *testing.T) {
	graph := testutil.WriteGraph(t, t.TempDir(), lib("alpha"))
	testutil.Write(t, graph.Dir, map[string]string{PlacementFile: testutil.Placement(graph, [3]string{"alpha", "alpha/", "go"})})
	_, problems, err := Load(graph.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == diag.Error {
			t.Errorf("%v", p)
		}
	}
}

// A Go node is placed on a package folder: a Go import names a package, so a
// node placed on one file could never be the target of an import.
func TestPlacementGoFile(t *testing.T) {
	graph := testutil.WriteGraph(t, t.TempDir(), lib("pkg"), lib("one"), lib("two"))
	pl, problems := loadWithPlacement(t, graph, testutil.Placement(graph,
		[3]string{"pkg", "x/pkg/", "go"}, [3]string{"one", "x/one/main.go", "go"}, [3]string{"two", "x/two.ts", "ts"}))
	var errs []diag.Problem
	for _, p := range problems {
		if p.Severity == diag.Error {
			errs = append(errs, p)
		}
	}
	if len(errs) != 1 || errs[0].Code != "bad-path" || !strings.HasPrefix(errs[0].Msg, "places[1].path") || !strings.Contains(errs[0].Msg, "package folder") {
		t.Errorf("problems: %v", problems)
	}
	for _, p := range pl.Places {
		if p.Node.Path == "one" {
			t.Errorf("the entry with the error is part of the placement")
		}
	}
}

func TestPlacementSyntax(t *testing.T) {
	graph := testutil.WriteGraph(t, t.TempDir(), lib("alpha"))
	for name, doc := range map[string]string{
		"not json":       "place \"alpha\"",
		"not an object":  "[]",
		"wrong forma":    `{"forma":"nodes","version":1,"places":[]}`,
		"wrong version":  `{"forma":"placement","version":2,"places":[]}`,
		"no places":      `{"forma":"placement","version":1}`,
		"another key":    `{"forma":"placement","version":1,"places":[],"extra":1}`,
		"a repeated key": `{"forma":"placement","version":1,"places":[],"places":[]}`,
	} {
		_, problems := loadWithPlacement(t, graph, doc)
		errs := 0
		for _, p := range problems {
			if p.Severity == diag.Error {
				errs++
				if !strings.HasSuffix(filepath.ToSlash(p.Loc.File), "/"+PlacementFile) {
					t.Errorf("%s: a problem of another file: %v", name, p)
				}
			}
		}
		if errs == 0 {
			t.Errorf("%s: no error", name)
		}
	}
}
