package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

func run(args ...string) (int, string, string) {
	var out, errw bytes.Buffer
	code := Run(args, &out, &errw)
	return code, out.String(), errw.String()
}

func TestUnknownCommand(t *testing.T) {
	if code, _, _ := run("nope"); code != ExitUsage {
		t.Errorf("unknown command: exit %d", code)
	}
	for _, c := range []string{"validate", "status", "graph", "diff", "trace", "score", "partition"} {
		if code, _, errw := run(c); code != ExitUsage || !strings.Contains(errw, "unknown command") {
			t.Errorf("%s: exit %d %q", c, code, errw)
		}
	}
}

func TestHelpListsTheGraphCommands(t *testing.T) {
	code, out, _ := run("help")
	if code != ExitOK {
		t.Fatalf("help: exit %d", code)
	}
	var got []string
	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(line, "  ") {
			got = append(got, strings.Fields(line)[0])
		}
	}
	sort.Strings(got)
	want := ". ask catch-up change check config diagram drop evals explorer extract extract-step fmt green id impact intake link lint note plan project propose query queue record render repair results serve skill spec units view work-step workflows"
	if strings.Join(got, " ") != want {
		t.Errorf("commands:\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

// A manifest that is no JSON is a problem of the graph it is in, with its
// place; fmt names it and exits 1.
func TestFmtSyntaxError(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"graph/draft/node.json": "{\n"})
	code, out, errw := run("fmt", "--check", dir)
	if code != ExitProblems || !strings.Contains(errw, filepath.Join("draft", "node.json")+":") {
		t.Errorf("exit %d %q %q", code, out, errw)
	}
	if code, _, _ := run("fmt", "no/such/dir"); code != ExitUsage {
		t.Errorf("missing folder: exit %d", code)
	}
}

// A file outside a graph folder is not the graph's: fmt leaves it alone and
// the run goes on.
func TestFmtLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "other.json")
	src := "{ \"a\":   1 }\n"
	os.WriteFile(path, []byte(src), 0o644)
	if code, out, errw := run("fmt", dir); code != ExitOK || out != "" || errw != "" {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	if got, _ := os.ReadFile(path); string(got) != src {
		t.Errorf("fmt rewrote %q", got)
	}
}
