package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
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
	for _, c := range []string{"validate", "project", "status", "graph", "diff", "trace", "extract", "score", "partition"} {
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
	want := "check diagram evals fmt id impact lint note plan query record render results serve spec view"
	if strings.Join(got, " ") != want {
		t.Errorf("commands:\n got %s\nwant %s", strings.Join(got, " "), want)
	}
}

func TestFmtSyntaxError(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "atlas.kdl"), []byte("node \"a\"\n"), 0o644)
	path := filepath.Join(dir, "bad.kdl")
	os.WriteFile(path, []byte("node \"a\" {\n"), 0o644)
	code, _, errw := run("fmt", "--check", dir)
	if code != ExitProblems || !strings.Contains(errw, "bad.kdl:") || !strings.Contains(errw, "[syntax]") || !strings.Contains(errw, "(the sources are KDL version 2)") {
		t.Errorf("exit %d %q", code, errw)
	}
	if code, _, _ := run("fmt", "no/such/dir"); code != ExitUsage {
		t.Errorf("missing folder: exit %d", code)
	}
}

// A file outside a graph folder that does not parse is not the graph's: fmt
// leaves it alone and the run goes on.
func TestFmtLeavesBrokenOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.kdl")
	src := "thing \"x\" {\n"
	os.WriteFile(path, []byte(src), 0o644)
	if code, out, errw := run("fmt", dir); code != ExitOK || out != "" || errw != "" {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	if got, _ := os.ReadFile(path); string(got) != src {
		t.Errorf("fmt rewrote %q", got)
	}
}

// A file outside a graph folder that is not written as graph nodes is not
// the graph's: fmt leaves it alone.
func TestFmtLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "other.kdl")
	src := "thing   \"x\"   {\n  a 1\n}\n"
	os.WriteFile(path, []byte(src), 0o644)
	if code, out, errw := run("fmt", dir); code != ExitOK || out != "" {
		t.Fatalf("exit %d %q %q", code, out, errw)
	}
	if got, _ := os.ReadFile(path); string(got) != src {
		t.Errorf("fmt rewrote %q", got)
	}
}
