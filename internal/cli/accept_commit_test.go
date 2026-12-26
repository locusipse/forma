package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// proposedProject is a project folder with one open proposal, zero, and a file
// of the person's that no commit holds.
func proposedProject(t *testing.T) (folder string) {
	t.Helper()
	h, _ := projectSetup(t)
	codeRepo(t, "engine")
	mustRun(t, "project", "new", "--name", "shop")
	folder = listed(t, h)[0].Dir
	changed := testutil.Copy(t, folder)
	product := nodeByPath(t, folder, "shop")
	addNode(t, changed, pooledID, "decision", "pooled", "shop",
		map[string]any{"status": "accepted", "about": []any{product.ID}}, "Pooled.")
	propose(t, "--name", "zero", folder, changed)
	testutil.Write(t, folder, map[string]string{"notes.txt": "mine\n"})
	return folder
}

func TestAcceptInAProjectIsACommit(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	gitIn(t, folder, "add", "notes.txt")
	was := strings.TrimSpace(gitIn(t, folder, "rev-parse", "HEAD"))
	t.Chdir(filepath.Join(folder, "graph")) // the graph's own folder names it too
	out := mustRun(t, "record", "zero", "accepted")
	if !strings.Contains(string(out), "committed in "+folder+": Accept: zero") {
		t.Errorf("%s", out)
	}
	if got := strings.TrimSpace(gitIn(t, folder, "log", "--format=%an %s", was+"..HEAD")); got != "Person Accept: zero" {
		t.Errorf("commits: %q", got)
	}
	for _, file := range strings.Fields(gitIn(t, folder, "show", "--format=", "--name-only", "HEAD")) {
		if !strings.HasPrefix(file, "graph/"+proposal+"/") && !strings.HasPrefix(file, "graph/"+pooledID+"/") {
			t.Errorf("the commit holds %s", file)
		}
	}
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain")); got != "A  notes.txt" {
		t.Errorf("left: %q", got)
	}
}

func TestAcceptThatCannotBeCommittedChangesNothing(t *testing.T) {
	folder := proposedProject(t)
	before := graphBytes(t, folder)
	if err := os.Remove(filepath.Join(os.Getenv("HOME"), ".gitconfig")); err != nil {
		t.Fatal(err)
	}
	code, _, errw := run("record", folder, "zero", "accepted")
	if code == ExitOK || !strings.Contains(errw, "git has no identity to commit with") {
		t.Errorf("exit %d %s", code, errw)
	}
	for p, b := range graphBytes(t, folder) {
		if before[p] != b {
			t.Errorf("%s changed", p)
		}
	}
}

// A graph beside its code is the person's to commit.
func TestAcceptBesideCodeMakesNoCommit(t *testing.T) {
	projectSetup(t)
	dir, changed := changedEngine(t)
	gitIn(t, dir, "init", "--quiet")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "--quiet", "-m", "start")
	propose(t, "--name", "zero", dir, changed)
	mustRun(t, "record", dir, "zero", "accepted")
	if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Errorf("%s commits", got)
	}
}
