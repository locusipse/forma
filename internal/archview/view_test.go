package archview

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/testutil"
)

func feature(name, parent string, props map[string]any) testutil.Node {
	p := map[string]any{
		"audience": "product", "intent": "Does " + name + ".",
		"accept": []any{map[string]any{"name": "it works", "given": []any{"a"}, "when": []any{"b"}, "then": []any{"c"}}},
	}
	for k, v := range props {
		p[k] = v
	}
	return testutil.Node{Name: name, Kind: "feature", Parent: parent, Props: p}
}

func requiring(name, parent, to string, props map[string]any) testutil.Node {
	n := testutil.Lib(name, parent, to)
	for k, v := range props {
		n.Props[k] = v
	}
	return n
}

func load(t *testing.T, nodes ...testutil.Node) *arch.Graph {
	t.Helper()
	dir := t.TempDir()
	testutil.WriteGraph(t, dir, nodes...)
	g, problems, err := arch.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		if p.Severity == "error" {
			t.Fatalf("the fixture has an error: %v", p)
		}
	}
	return g
}

// The product view leaves out the features that are
// parked, those under a parked system, and the open questions about them.
func TestRenderProductLeavesOutWhatIsParked(t *testing.T) {
	g := load(t,
		testutil.Node{Name: "shop", Kind: "product"},
		testutil.System("orders"),
		testutil.System("billing"),
		feature("place-order", "orders", nil),
		feature("old-checkout", "orders", map[string]any{"status": "parked"}),
		feature("send-invoice", "billing", nil),
		testutil.Node{Name: "when-to-bill", Kind: "question", Parent: "send-invoice", Props: map[string]any{
			"status": "open", "undo": "cheap", "options": []any{"a"}, "about": []any{"@send-invoice"}}},
		testutil.Node{Name: "how-to-ship", Kind: "question", Parent: "old-checkout", Props: map[string]any{
			"status": "open", "undo": "cheap", "options": []any{"a"}, "about": []any{"@old-checkout"}}},
	)
	whole := renderProduct(g).Text
	for _, want := range []string{"### place-order", "### old-checkout"} {
		if want == "### old-checkout" {
			if strings.Contains(whole, want) || strings.Contains(whole, "how-to-ship") {
				t.Errorf("a parked feature or its question is in the view:\n%s", whole)
			}
			continue
		}
		if !strings.Contains(whole, want) {
			t.Errorf("no %s:\n%s", want, whole)
		}
	}

	// parking a system parks the features under it
	g = load(t,
		testutil.Node{Name: "shop", Kind: "product"},
		testutil.Node{Name: "orders", Kind: "system", Props: map[string]any{"status": "parked", "intent": "i", "invariants": []any{"x"}}},
		testutil.System("billing"),
		feature("place-order", "orders", nil),
		feature("send-invoice", "billing", nil),
	)
	page := renderProduct(g)
	if strings.Contains(page.Text, "place-order") || strings.Contains(page.Text, "## orders") || !strings.Contains(page.Text, "### send-invoice") {
		t.Errorf("a feature under a parked system is in the view:\n%s", page.Text)
	}
	if page.Held != "1 feature in 1 group" {
		t.Errorf("held %q", page.Held)
	}
}

// The diagram leaves out the nodes that are parked, those under a parked
// node, and the edges that end in one; a parked node cannot be opened.
func TestDiagramLeavesOutWhatIsParked(t *testing.T) {
	g := load(t,
		testutil.System("core"),
		testutil.Lib("kept", "core"),
		testutil.Lib("shelved", "core"),
		requiring("old-client", "core", "shelved", map[string]any{"status": "parked"}),
		requiring("nested-under-parked", "old-client", "kept", nil),
		requiring("client", "core", "kept", nil),
	)
	out, err := Diagram(g, "core")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"n_core_kept[", "n_core_client[", "n_core_shelved["} {
		if !strings.Contains(out, want) {
			t.Errorf("no %s in\n%s", want, out)
		}
	}
	for _, gone := range []string{"old-client", "nested-under-parked"} {
		if strings.Contains(out, gone) {
			t.Errorf("%s is parked and still drawn:\n%s", gone, out)
		}
	}
	if _, err := Diagram(g, "core.old-client"); err == nil || !strings.Contains(err.Error(), "parked") {
		t.Errorf("opening a parked node: %v", err)
	}
	atlas, err := Diagram(g, "")
	if err != nil || !strings.Contains(atlas, "core") || strings.Contains(atlas, "old-client") {
		t.Errorf("the atlas: %v\n%s", err, atlas)
	}
}

// The product view opens with the product's name and the background that the
// product node's prose file holds, a paragraph to a line and escaped like any
// other text of the graph.
func TestRenderProductOpensWithTheNameAndTheBackground(t *testing.T) {
	dir := t.TempDir()
	g := testutil.WriteGraph(t, dir,
		testutil.Node{Name: "shop", Kind: "product", Props: map[string]any{
			"files": []any{map[string]any{"path": "background.md", "type": "prose"}}}},
		testutil.System("orders"),
		feature("place-order", "orders", nil),
	)
	background := "A shop that sells\nbooks *online*.\n\n\n# Not a heading\n\nSecond paragraph.\n"
	if err := os.WriteFile(filepath.Join(dir, g.ID("shop"), "background.md"), []byte(background), 0o644); err != nil {
		t.Fatal(err)
	}
	graph, problems, err := arch.Load(dir)
	if err != nil || len(problems) != 0 {
		t.Fatalf("load: %v %v", err, problems)
	}
	page := renderProduct(graph)
	want := "# shop\n\n<!-- Generated by forma render product from the graph. Change the graph, not this file. -->\n" +
		"\nA shop that sells books \\*online\\*.\n" +
		"\n\\# Not a heading\n" +
		"\nSecond paragraph.\n" +
		"\n## orders\n"
	if !strings.HasPrefix(page.Text, want) {
		t.Errorf("the view does not open as expected\n--- got\n%s\n--- want it to start with\n%s", page.Text, want)
	}
}

func TestRenderProductWithNoBackgroundOpensWithTheName(t *testing.T) {
	g := load(t,
		testutil.Node{Name: "shop", Kind: "product"},
		testutil.System("orders"),
		feature("place-order", "orders", nil),
	)
	page := renderProduct(g)
	want := "# shop\n\n<!-- Generated by forma render product from the graph. Change the graph, not this file. -->\n\n## orders\n"
	if !strings.HasPrefix(page.Text, want) {
		t.Errorf("got\n%s", page.Text)
	}
}
