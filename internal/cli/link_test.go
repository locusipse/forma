package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// Every command that reads requires takes a graph with a link, and a link
// whose record moves makes its node and what requires it stale.
func TestGraphWithALink(t *testing.T) {
	const (
		other = "PRJ-01a2a585-0d90-7689-9a19-bf85a08178b6"
		item  = "EXP-01a2a585-0d90-7689-9a19-bf85a08178b8"
	)
	linked := testutil.Lib("linked", "app")
	linked.Props["requires"] = []any{map[string]any{"project": other, "item": item, "follow": "latest",
		"checked": map[string]any{"version": "0.2.0", "commit": strings.Repeat("a", 40)}}}
	root := t.TempDir()
	graph := filepath.Join(root, "graph")
	ids := testutil.WriteGraph(t, graph, testutil.System("app"), linked, testutil.Lib("user", "app", "linked"))
	base := t.TempDir()
	if err := os.CopyFS(filepath.Join(base, "graph"), os.DirFS(graph)); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"lint", root}, {"fmt", root}, {"view", root}, {"spec", root}, {"plan", root}, {"evals", root},
		{"query", root, "node", "app.linked"}, {"query", root, "closure", "app.user"}, {"query", root, "shape"},
		{"diagram", root, "app"}, {"render", root, "product"},
	} {
		if code, out, errw := run(args...); code != ExitOK {
			t.Errorf("%v: %d\n%s%s", args, code, out, errw)
		}
	}
	spec, err := os.ReadFile(filepath.Join(root, "generated", "specs", "app.linked.md"))
	if err != nil || !strings.Contains(string(spec), "- `"+item+"` of `"+other+"`, checked at version 0.2.0") {
		t.Errorf("%v\n%s", err, spec)
	}
	file := filepath.Join(graph, ids.ID("linked"), "node.json")
	src, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(strings.Replace(string(src), "0.2.0", "0.3.0", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw := run("impact", base, root)
	if code != ExitOK || !strings.Contains(out, "app.linked") || !strings.Contains(out, "app.user") {
		t.Errorf("%d\n%s%s", code, out, errw)
	}
}
