package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// sinceGit runs git in dir for a test and returns its output.
func sinceGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir,
		"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, b)
	}
	return strings.TrimSpace(string(b))
}

// sinceRepo is a git repository whose graph, in the subfolder product/, has a
// decision, a question and a proposal under a system, committed once. It
// returns the project folder, the repository root and the first commit.
func sinceRepo(t *testing.T) (project, repo, first string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	repo = t.TempDir()
	sinceGit(t, repo, "init", "-q")
	project = filepath.Join(repo, "product")
	testutil.WriteGraph(t, filepath.Join(project, "graph"),
		testutil.System("core"),
		testutil.Node{Name: "store", Kind: "decision", Parent: "core", Props: map[string]any{"status": "accepted", "about": []any{"@core"}}},
		testutil.Node{Name: "timing", Kind: "question", Parent: "core", Props: map[string]any{"status": "open", "undo": "cheap", "options": []any{"a", "b"}, "about": []any{"@core"}}},
		testutil.Node{Name: "split", Kind: "proposal", Parent: "core", Props: map[string]any{"status": "open", "about": []any{"@core"}}},
	)
	sinceGit(t, repo, "add", "-A")
	sinceGit(t, repo, "commit", "-q", "-m", "first")
	return project, repo, sinceGit(t, repo, "rev-parse", "HEAD")
}

// setStatus rewrites the status of the record in a node folder of the project.
func setStatus(t *testing.T, project, id, from, to string) {
	t.Helper()
	file := filepath.Join(project, "graph", id, "node.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(b), `"status": "`+from+`"`, `"status": "`+to+`"`, 1)
	if next == string(b) {
		t.Fatalf("%s has no status %s", file, from)
	}
	if err := os.WriteFile(file, []byte(next), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	sinceStore  = "ADR-01a27f60-0000-7000-8000-000000000003"
	sinceTiming = "Q-01a27f60-0000-7000-8000-000000000004"
	sinceSplit  = "PROP-01a27f60-0000-7000-8000-000000000005"
)

// The status changes since a commit are listed with the old and new status,
// the ID and the full name, in the order of the graph, while a record that did
// not change is not.
func TestRecordSinceListsChanged(t *testing.T) {
	project, _, first := sinceRepo(t)
	setStatus(t, project, sinceTiming, "open", "answered")
	setStatus(t, project, sinceSplit, "open", "rejected")
	code, out, errw := run("record", "--since", first, project)
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	want := sinceTiming + "  core.timing  open -> answered\n" + sinceSplit + "  core.split  open -> rejected\n"
	if out != want {
		t.Errorf("got\n%swant\n%s", out, want)
	}
	// the project may be named by the folder it is run in
	t.Chdir(project)
	if code, out2, _ := run("record", "--since", first); code != ExitOK || out2 != want {
		t.Errorf("run in the project: exit %d\n%s", code, out2)
	}
	// against the commit just made, only the working tree's own changes count
	if code, out, _ := run("record", "--since", "HEAD", project); code != ExitOK || out != want {
		t.Errorf("exit %d\n%s", code, out)
	}
	sinceGit(t, project, "commit", "-aq", "-m", "answer")
	if code, out, _ := run("record", "--since", "HEAD", project); code != ExitOK || out != "no record changed status since HEAD\n" {
		t.Errorf("exit %d\n%s", code, out)
	}
}

// writeQuestion adds an open question under the system to the project.
func writeQuestion(t *testing.T, project, id, name string) {
	t.Helper()
	testutil.Write(t, project, map[string]string{"graph/" + id + "/node.json": `{
  "forma": "node",
  "version": 1,
  "id": "` + id + `",
  "kind": "question",
  "name": "` + name + `",
  "parent": "SYS-01a27f60-0000-7000-8000-000000000002",
  "status": "open",
  "undo": "cheap",
  "options": ["a", "b"],
  "about": [
    "SYS-01a27f60-0000-7000-8000-000000000002"
  ],
  "files": []
}
`})
}

// A record added since the commit is listed as added, one removed as removed,
// and the commit may be any name git resolves.
func TestRecordSinceAddedAndRemoved(t *testing.T) {
	project, repo, first := sinceRepo(t)
	sinceGit(t, repo, "tag", "base")
	if err := os.RemoveAll(filepath.Join(project, "graph", sinceStore)); err != nil {
		t.Fatal(err)
	}
	const added = "Q-01a27f60-0000-7000-8000-0000000000a1"
	writeQuestion(t, project, added, "extra")
	code, out, errw := run("record", "--since", "base", project)
	if code != ExitOK || errw != "" {
		t.Fatalf("exit %d\n%s%s", code, out, errw)
	}
	want := sinceStore + "  core.store  removed: accepted\n" + added + "  core.extra  added: open\n"
	if out != want {
		t.Errorf("got\n%swant\n%s", out, want)
	}
	if code, again, _ := run("record", "--since", first, project); code != ExitOK || again != out {
		t.Errorf("by hash: exit %d\n%s", code, again)
	}
}

// --json gives the same rows, with the commit it read, and a list that is
// empty when nothing moved.
func TestRecordSinceJSON(t *testing.T) {
	project, _, first := sinceRepo(t)
	type report struct {
		Version int
		Since   string
		Commit  string
		Records []map[string]string
	}
	read := func(args ...string) report {
		t.Helper()
		code, out, errw := run(args...)
		if code != ExitOK || errw != "" {
			t.Fatalf("exit %d\n%s%s", code, out, errw)
		}
		var rep report
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if rep.Records == nil {
			t.Fatalf("records is not a list:\n%s", out)
		}
		return rep
	}
	if rep := read("record", "--since", first, "--json", project); len(rep.Records) != 0 || rep.Commit != first {
		t.Errorf("nothing moved: %+v", rep)
	}
	setStatus(t, project, sinceTiming, "open", "answered")
	writeQuestion(t, project, "Q-01a27f60-0000-7000-8000-0000000000a1", "extra")
	rep := read("record", "--since", "HEAD", project, "--json")
	if rep.Version != 1 || rep.Since != "HEAD" || rep.Commit != first || len(rep.Records) != 2 {
		t.Fatalf("report %+v", rep)
	}
	want := []map[string]string{
		{"id": sinceTiming, "kind": "question", "name": "core.timing", "change": "changed", "old": "open", "new": "answered"},
		{"id": "Q-01a27f60-0000-7000-8000-0000000000a1", "kind": "question", "name": "core.extra", "change": "added", "new": "open"},
	}
	for i, w := range want {
		if len(rep.Records[i]) != len(w) {
			t.Errorf("row %d: %v, want %v", i, rep.Records[i], w)
		}
		for k, v := range w {
			if rep.Records[i][k] != v {
				t.Errorf("row %d %s: %q, want %q", i, k, rep.Records[i][k], v)
			}
		}
	}
}

// Outside a git repository, or for a commit git does not know, it fails with a
// message that names the cause and changes nothing.
func TestRecordSinceFailures(t *testing.T) {
	project, _, first := sinceRepo(t)
	loose := t.TempDir()
	testutil.WriteGraph(t, filepath.Join(loose, "graph"), testutil.System("core"))
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(loose))
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"outside a git repository", []string{"--since", first, loose}, "not inside a git repository"},
		{"a commit git does not know", []string{"--since", "no-such-commit", project}, `does not know the commit "no-such-commit"`},
		{"an option as the commit", []string{"--since=--all", project}, `does not know the commit "--all"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out, errw := run(append([]string{"record"}, tt.args...)...)
			if code == ExitOK || out != "" || !strings.Contains(errw, tt.want) {
				t.Errorf("exit %d, want %q\n%s%s", code, tt.want, out, errw)
			}
		})
	}
}

// A record under a parked parent is listed like any other.
func TestRecordSinceParkedParent(t *testing.T) {
	project, _, first := sinceRepo(t)
	file := filepath.Join(project, "graph", "SYS-01a27f60-0000-7000-8000-000000000002", "node.json")
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	parked := strings.Replace(string(b), "{\n", "{\n  \"status\": \"parked\",\n", 1)
	if err := os.WriteFile(file, []byte(parked), 0o644); err != nil {
		t.Fatal(err)
	}
	setStatus(t, project, sinceTiming, "open", "answered")
	code, out, errw := run("record", "--since", first, project)
	want := sinceTiming + "  core.timing  open -> answered\n"
	if code != ExitOK || out != want {
		t.Errorf("exit %d, want\n%sgot\n%s%s", code, want, out, errw)
	}
}

// --since lists and moves nothing: it takes no reference and status, no
// --by, and --json goes with it only.
func TestRecordSinceUsage(t *testing.T) {
	project, _, first := sinceRepo(t)
	before := graphBytes(t, project)
	for _, args := range [][]string{
		{"--since", first, project, "core.timing", "answered"},
		{"--since", first, "core.timing", "answered"},
		{"--since", first, "--by", "core.store", project},
		{"--json", project, "core.timing", "answered"},
	} {
		code, out, errw := run(append([]string{"record"}, args...)...)
		if code != ExitUsage || out != "" || !strings.Contains(errw, "Usage: forma record") {
			t.Errorf("%v: exit %d\n%s%s", args, code, out, errw)
		}
	}
	for name, was := range graphBytes(t, project) {
		if was != before[name] {
			t.Errorf("%s changed", name)
		}
	}
}

// A graph that did not exist at the commit has every record added.
func TestRecordSinceBeforeTheGraph(t *testing.T) {
	project, repo, _ := sinceRepo(t)
	// the empty tree, as a commit of its own
	empty := sinceGit(t, repo, "commit-tree", "-m", "nothing", "4b825dc642cb6eb9a060e54bf8d69288fbee4904")
	code, out, errw := run("record", "--since", empty, project)
	if code != ExitOK || errw != "" || strings.Count(out, "added:") != 3 {
		t.Errorf("exit %d\n%s%s", code, out, errw)
	}
}

// A graph with lint errors is compared like any other: a dangling reference
// at the commit or in the working tree stops nothing.
func TestRecordSinceWithLintErrors(t *testing.T) {
	project, _, first := sinceRepo(t)
	// the commit's graph gets a library that requires a node that does not exist
	testutil.Write(t, project, map[string]string{"graph/LIB-01a27f60-0000-7000-8000-0000000000b1/node.json": `{
  "forma": "node",
  "version": 1,
  "id": "LIB-01a27f60-0000-7000-8000-0000000000b1",
  "kind": "library",
  "name": "dangling",
  "parent": "SYS-01a27f60-0000-7000-8000-000000000002",
  "requires": [{"node": "LIB-01a27f60-0000-7000-8000-0000000000ff", "uses": [{"name": "api"}]}],
  "files": []
}
`})
	if code, _, _ := run("lint", project); code != ExitProblems {
		t.Fatalf("the graph should have lint errors, lint exits %d", code)
	}
	sinceGit(t, project, "add", "-A")
	sinceGit(t, project, "commit", "-q", "-m", "dangling")
	linted := sinceGit(t, project, "rev-parse", "HEAD")
	setStatus(t, project, sinceTiming, "open", "answered")
	want := sinceTiming + "  core.timing  open -> answered\n"
	for _, since := range []string{first, linted} {
		code, out, errw := run("record", "--since", since, project)
		if code != ExitOK || out != want || errw != "" {
			t.Errorf("since %s: exit %d, want\n%sgot\n%s%s", since, code, want, out, errw)
		}
	}
}

// A graph whose node files cannot be read is not compared, and the message
// says which graph it is.
func TestRecordSinceUnreadableGraph(t *testing.T) {
	project, _, first := sinceRepo(t)
	file := filepath.Join(project, "graph", sinceTiming, "node.json")
	good, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw := run("record", "--since", first, project)
	if code != ExitProblems || out != "" || !strings.Contains(errw, "the graph in ") || !strings.Contains(errw, "cannot be read") {
		t.Errorf("working tree: exit %d\n%s%s", code, out, errw)
	}
	sinceGit(t, project, "commit", "-aq", "-m", "broken")
	if err := os.WriteFile(file, good, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errw = run("record", "--since", "HEAD", project)
	if code != ExitProblems || out != "" || !strings.Contains(errw, "the graph at HEAD cannot be read") {
		t.Errorf("at the commit: exit %d\n%s%s", code, out, errw)
	}
}
