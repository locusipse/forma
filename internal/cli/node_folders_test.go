package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

func queryNode(t *testing.T, dir, ref string) map[string]any {
	t.Helper()
	return queryJSON(t, dir, "node", ref)
}

// A node moves to another parent by one field of its manifest: forma query
// reports the new parent and the new full name, and nothing else of the graph
// has to change.
func TestReparentByOneField(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	before := queryNode(t, dir, "lending.loans")
	if p := before["parent"].(map[string]any); p["name"] != "lending" {
		t.Fatalf("parent before: %v", p)
	}
	catalog := idOf(t, dir, "catalog")
	editNode(t, dir, "lending.loans", func(m map[string]any) { m["parent"] = catalog })

	// the view is stale as the manifest changed, and the query rebuilds it
	after := queryNode(t, dir, "catalog.loans")
	if p := after["parent"].(map[string]any); p["name"] != "catalog" || p["id"] != catalog {
		t.Errorf("parent after: %v", p)
	}
	if after["id"] != before["id"] || after["system"] != "catalog" {
		t.Errorf("the node: id %v system %v", after["id"], after["system"])
	}
	if code, _, errw := run("query", dir, "node", "lending.loans"); code != ExitProblems || !strings.Contains(errw, "no node") {
		t.Errorf("the old name still answers: exit %d %q", code, errw)
	}
	// each parent lists its children from the parent fields
	kids := func(ref string) []string {
		var out []string
		for _, c := range queryNode(t, dir, ref)["children"].([]any) {
			out = append(out, c.(map[string]any)["name"].(string))
		}
		return out
	}
	if got := strings.Join(kids("catalog"), " "); !strings.Contains(got, "catalog.loans") {
		t.Errorf("children of catalog: %s", got)
	}
	if got := strings.Join(kids("lending"), " "); strings.Contains(got, "loans") {
		t.Errorf("children of lending: %s", got)
	}
}

// The hash of the graph covers each manifest and each listed file, and
// leaves out a name that starts with a dot.
func TestViewHashCoversNodeFilesAndSkipsDotNames(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	hashOf := func() string {
		t.Helper()
		queryNode(t, dir, "lending")
		return viewHash(t, dir)
	}
	base := hashOf()

	// a dot-name in a node folder, and one in the graph folder, change nothing
	loans := nodeByPath(t, dir, "lending.loans")
	testutil.Write(t, dir, map[string]string{
		"graph/.editor/state.json":         "{}",
		"graph/" + loans.ID + "/.DS_Store": "x",
	})
	if got := hashOf(); got != base {
		t.Errorf("a dot-name changed the hash")
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("a dot-name is linted: exit %d\n%s", code, out)
	}

	// a listed file is covered: the prose of a record
	use := nodeByPath(t, dir, "use-sqlite")
	prose := filepath.Join(filepath.Dir(use.File()), "text.md")
	if _, err := os.Stat(prose); err != nil {
		t.Fatalf("the decision has no prose file: %v", err)
	}
	b, _ := os.ReadFile(prose)
	if err := os.WriteFile(prose, append(b, "More.\n"...), 0o644); err != nil {
		t.Fatal(err)
	}
	changed := hashOf()
	if changed == base {
		t.Error("the prose of a record is not in the hash")
	}
	// and so is the manifest
	editNode(t, dir, "lending.loans", func(m map[string]any) { m["intent"] = "Another intent." })
	if got := hashOf(); got == changed || got == base {
		t.Error("a manifest is not in the hash")
	}
}

// The text of a record is its prose file, in the answer of node.
func TestRecordTextIsItsProseFile(t *testing.T) {
	dir := testutil.Copy(t, graphExample)
	var m struct{ Text string }
	if err := json.Unmarshal([]byte(mustQuery(t, dir, "node", "use-sqlite")), &m); err != nil || !strings.Contains(m.Text, "SQLite") || strings.HasSuffix(m.Text, "\n") {
		t.Errorf("text %q %v", m.Text, err)
	}
}

func mustQuery(t *testing.T, dir string, args ...string) string {
	t.Helper()
	code, out, errw := run(append([]string{"query", dir}, args...)...)
	if code != ExitOK {
		t.Fatalf("query %v: exit %d %s", args, code, errw)
	}
	return out
}
