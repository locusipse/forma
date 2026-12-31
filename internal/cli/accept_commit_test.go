package cli

import (
	"encoding/json"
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

// draftedInProject is a project folder with a committed drop and an open change
// set made from it, as intake leaves them at its gate.
func draftedInProject(t *testing.T) (folder, drop string) {
	t.Helper()
	h, _ := projectSetup(t)
	codeRepo(t, "engine")
	mustRun(t, "project", "new", "--name", "shop")
	folder = listed(t, h)[0].Dir
	dropped(t, "--commit", "--name", "talk", folder, writeText(t, "talk.md", "A shop takes money.\nIt has a till.\nAnd a door.\n"))
	product := nodeByPath(t, folder, "shop")
	code, out, errw := run("intake", folder, "talk")
	var read map[string]any
	if err := json.Unmarshal([]byte(out), &read); code != ExitOK || err != nil {
		t.Fatalf("intake: exit %d %v %s", code, err, errw)
	}
	file := editsFile(t, map[string]any{"graph": read["graph"], "name": "zero", "text": "A till.", "undo": "cheap",
		"edits": []any{edit{"op": "add", "node": "@pooled", "text": "Is it so?",
			"manifest": edit{"kind": "question", "name": "one-till", "parent": product.ID, "about": []any{product.ID},
				"options": []any{"Yes.", "No."}, "undo": "cheap"}}},
		"statements": []any{}})
	mustRun(t, "propose", "--edits", file, "--from", "talk", folder)
	return folder, "graph/" + nodeByPath(t, folder, "talk").ID + "/node.json"
}

// The drop a change set was made from is marked processed when it is proposed,
// and accepting the set commits that with it.
func TestAcceptCommitsTheDropAsProcessed(t *testing.T) {
	folder, drop := draftedInProject(t)
	mustRun(t, "record", folder, "zero", "accepted")
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain")); got != "" {
		t.Errorf("left: %q", got)
	}
	if got := gitIn(t, folder, "show", "--format=", "--name-only", "HEAD"); !strings.Contains(got, drop) {
		t.Errorf("the commit does not hold the drop: %s", got)
	}
}

// What a person changed in the drop is theirs to commit.
func TestAcceptLeavesADropThatAPersonChanged(t *testing.T) {
	folder, drop := draftedInProject(t)
	file := filepath.Join(folder, filepath.FromSlash(drop))
	held, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	mine := strings.Replace(string(held), "\n", "\n\n", 1)
	testutil.Write(t, folder, map[string]string{drop: mine})
	mustRun(t, "record", folder, "zero", "accepted")
	if got := gitIn(t, folder, "show", "--format=", "--name-only", "HEAD"); strings.Contains(got, drop) {
		t.Errorf("the commit holds a drop that was changed by hand: %s", got)
	}
	if now, err := os.ReadFile(file); err != nil || string(now) != mine {
		t.Errorf("the drop was rewritten: %v", err)
	}
}

// The lines nothing was made from are what the proposal says they are, never
// what the drop's manifest says by the time it is accepted.
func TestAcceptLeavesADropWhoseUnusedLinesWereEdited(t *testing.T) {
	folder, drop := draftedInProject(t)
	file := filepath.Join(folder, filepath.FromSlash(drop))
	held, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	mine := strings.Replace(string(held), `"last": 3`, `"last": 2`, 1)
	if mine == string(held) {
		t.Fatalf("the drop has no unused lines to edit: %s", held)
	}
	testutil.Write(t, folder, map[string]string{drop: mine})
	mustRun(t, "record", folder, "zero", "accepted")
	if got := gitIn(t, folder, "show", "--format=", "--name-only", "HEAD"); strings.Contains(got, drop) {
		t.Errorf("the commit holds a hand edit of the drop: %s", got)
	}
	if now, err := os.ReadFile(file); err != nil || string(now) != mine {
		t.Errorf("the drop was rewritten: %v", err)
	}
}

// An accept that was cut short before its commit is finished with the drop.
func TestAcceptingAgainCommitsTheDropToo(t *testing.T) {
	folder, drop := draftedInProject(t)
	was := strings.TrimSpace(gitIn(t, folder, "rev-parse", "HEAD"))
	mustRun(t, "record", folder, "zero", "accepted")
	gitIn(t, folder, "reset", "--quiet", was)
	mustRun(t, "record", folder, "zero", "accepted")
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain")); got != "" {
		t.Errorf("left: %q", got)
	}
	if got := gitIn(t, folder, "show", "--format=", "--name-only", "HEAD"); !strings.Contains(got, drop) {
		t.Errorf("the commit does not hold the drop: %s", got)
	}
}
