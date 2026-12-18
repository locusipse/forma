package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

const folderGraph = "../arch/testdata/manifest/valid"

func TestLintFolderGraph(t *testing.T) {
	code, out, errw := run("lint", folderGraph)
	if code != ExitOK || !strings.Contains(out, "0 errors, 0 warnings") {
		t.Fatalf("lint: exit %d\n%s%s", code, out, errw)
	}
	dir := testutil.Copy(t, folderGraph)
	if err := os.RemoveAll(filepath.Join(dir, "graph", "PROD-01a27f54-e1b5-7701-8000-000000000001")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = run("lint", dir)
	if code != ExitProblems || !strings.Contains(out, "[no-product]") {
		t.Errorf("a graph with no product: exit %d\n%s", code, out)
	}
}

func TestIDCommandOnFolders(t *testing.T) {
	id := "SVC-01a27f54-e1b5-7703-8000-000000000003"
	for _, ending := range []string{id, "SVC-00000003", "000000000003", "svc-000000000003"} {
		code, out, errw := run("id", folderGraph, ending)
		want := id + "\tservice\tcatalog.store\t" + filepath.Join(folderGraph, "graph", id, "node.json")
		if code != ExitOK || strings.TrimSpace(out) != want {
			t.Errorf("%q: exit %d %q %q", ending, code, out, errw)
		}
	}
	if code, _, errw := run("id", folderGraph, "zzzz"); code != ExitProblems || !strings.Contains(errw, "no node") {
		t.Errorf("none: exit %d %q", code, errw)
	}
}

func TestFmtFolderGraph(t *testing.T) {
	dir := testutil.Copy(t, folderGraph)
	manifest := `{
  "forma": "node",
  "version": 1,
  "kind": "library",
  "name": "money",
  "parent": "SYS-01a27f54-e1b5-7702-8000-000000000002",
  "files": []
}
`
	testutil.Write(t, dir, map[string]string{"graph/draft/node.json": manifest})
	if code, out, _ := run("lint", dir); code != ExitProblems || !strings.Contains(out, "id") {
		t.Fatalf("a manifest with no ID lints: exit %d\n%s", code, out)
	}
	code, out, errw := run("fmt", "--check", dir)
	if code != ExitProblems || !strings.Contains(out, filepath.Join("graph", "draft", "node.json")) {
		t.Fatalf("--check: exit %d %q %q", code, out, errw)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "graph", "draft", "node.json")); string(b) != manifest {
		t.Error("--check wrote a file")
	}
	code, out, errw = run("fmt", dir)
	if code != ExitOK || strings.Count(out, "assigned id LIB-") != 1 {
		t.Fatalf("fmt: exit %d %q %q", code, out, errw)
	}
	if _, err := os.Stat(filepath.Join(dir, "graph", "draft")); err == nil {
		t.Error("the folder keeps its old name")
	}
	if code, out, _ := run("lint", dir); code != ExitOK {
		t.Errorf("after fmt: exit %d\n%s", code, out)
	}
	if code, out, _ := run("fmt", "--check", dir); code != ExitOK || out != "" {
		t.Errorf("--check after fmt: exit %d %q", code, out)
	}
	if code, out, _ := run("fmt", dir); code != ExitOK || out != "" {
		t.Errorf("a second fmt: exit %d %q", code, out)
	}
}

// A graph with problems does not stop fmt: the graphs after it are still
// formatted, and the exit says there were problems.
func TestFmtGoesOnAfterAGraphWithProblems(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"a/graph/draft/node.json": `{"forma":"node","version":1,"name":"nameless","files":[]}`,
		"b/graph/draft/node.json": `{"forma":"node","version":1,"kind":"library","name":"money","parent":"SYS-01a27f54-e1b5-7702-8000-000000000002","files":[]}`,
	})
	code, out, errw := run("fmt", dir)
	if code != ExitProblems {
		t.Errorf("exit %d, want the problems' exit\n%s%s", code, out, errw)
	}
	if !strings.Contains(errw, filepath.Join("a", "graph", "draft", "node.json")) {
		t.Errorf("the problem of the first graph is not reported:\n%s", errw)
	}
	if strings.Count(out, "assigned id LIB-") != 1 {
		t.Errorf("the second graph is not formatted:\n%s", out)
	}
}
