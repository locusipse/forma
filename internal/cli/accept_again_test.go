package cli

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// inHead are the files of the last commit of a folder.
func inHead(t *testing.T, folder string) string {
	t.Helper()
	return gitIn(t, folder, "ls-tree", "-r", "--name-only", "HEAD")
}

// changeFiles are what accepting the proposal of proposedProject writes.
func changeFiles(proposal string) []string {
	return []string{"graph/" + proposal + "/node.json", "graph/" + proposal + "/change.diff", "graph/" + proposal + "/report.json",
		"graph/" + pooledID + "/node.json", "graph/" + pooledID + "/text.md"}
}

func mustHold(t *testing.T, folder, proposal string) {
	t.Helper()
	held := inHead(t, folder)
	for _, file := range changeFiles(proposal) {
		if !strings.Contains(held, file+"\n") {
			t.Errorf("%s is not committed", file)
		}
	}
	if left := gitIn(t, folder, "status", "--porcelain", "--", "graph"); left != "" {
		t.Errorf("left: %s", left)
	}
}

func TestAcceptCommitsItsFilesWhateverIgnoreFilesSay(t *testing.T) {
	const patterns = "*.diff\n*.md\n*.json\n"
	for name, hide := range map[string]func(folder string){
		"the person's ignore file": func(string) {
			testutil.Write(t, os.Getenv("XDG_CONFIG_HOME"), map[string]string{"git/ignore": patterns})
		},
		".gitignore":   func(folder string) { testutil.Write(t, folder, map[string]string{".gitignore": patterns}) },
		"info/exclude": func(folder string) { testutil.Write(t, folder, map[string]string{".git/info/exclude": patterns}) },
	} {
		t.Run(name, func(t *testing.T) {
			folder := proposedProject(t)
			proposal := nodeByPath(t, folder, "zero").ID
			hide(folder)
			testutil.Write(t, folder, map[string]string{"graph/.stray.md": "x"})
			mustRun(t, "record", folder, "zero", "accepted")
			held := inHead(t, folder)
			for _, file := range changeFiles(proposal) {
				if !strings.Contains(held, file+"\n") {
					t.Errorf("%s is not committed", file)
				}
			}
			if strings.Contains(held, "stray") {
				t.Errorf("a stray file is committed:\n%s", held)
			}
		})
	}
}

// notCommitted accepts and expects the change applied and the commit refused.
func notCommitted(t *testing.T, folder, proposal, why string) {
	t.Helper()
	code, out, errw := run("record", folder, "zero", "accepted")
	for _, words := range []string{"is applied and not committed", why, "forma record " + proposal + " accepted"} {
		if code == ExitOK || strings.Contains(out, "committed in") || !strings.Contains(errw, words) {
			t.Errorf("want %q: exit %d %s%s", words, code, out, errw)
		}
	}
}

func TestAcceptingAgainCommitsWhatIsLeft(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	lock := filepath.Join(folder, ".git", "index.lock")
	testutil.Write(t, folder, map[string]string{".git/index.lock": ""})
	notCommitted(t, folder, proposal, "index.lock")
	notCommitted(t, folder, proposal, "index.lock") // and says so again
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	was := gitIn(t, folder, "rev-parse", "HEAD")
	if out := mustRun(t, "record", folder, proposal, "accepted"); !strings.Contains(string(out), "committed in "+folder+": Accept: zero") {
		t.Errorf("%s", out)
	}
	mustHold(t, folder, proposal)
	now := gitIn(t, folder, "rev-parse", "HEAD")
	if now == was {
		t.Fatal("no commit")
	}

	// What the person edits after that is not Forma's to commit.
	testutil.Write(t, folder, map[string]string{"graph/" + pooledID + "/text.md": "Mine.\n"})
	if out := mustRun(t, "record", folder, proposal, "accepted"); !strings.Contains(string(out), "nothing to commit") {
		t.Errorf("%s", out)
	}
	if got := gitIn(t, folder, "rev-parse", "HEAD"); got != now {
		t.Error("committed again")
	}
}

// A person who commits by hand what git knows leaves out the new files.
func TestAcceptingAgainCommitsTheFilesAHandCommitLeftOut(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	testutil.Write(t, folder, map[string]string{".git/index.lock": ""})
	notCommitted(t, folder, proposal, "index.lock")
	os.Remove(filepath.Join(folder, ".git", "index.lock"))
	gitIn(t, folder, "add", "graph/"+proposal)
	gitIn(t, folder, "commit", "-qm", "by hand")
	mustRun(t, "record", folder, proposal, "accepted")
	mustHold(t, folder, proposal)
}

// acceptRefused accepts the proposal where git could not commit it: it says why, and
// nothing is applied.
func acceptRefused(t *testing.T, folder, proposal, why string) {
	t.Helper()
	before := graphBytes(t, folder)
	code, out, errw := run("record", folder, proposal, "accepted")
	if code == ExitOK || !strings.Contains(errw, why) {
		t.Errorf("exit %d %s%s", code, out, errw)
	}
	if !maps.Equal(before, graphBytes(t, folder)) {
		t.Error("the graph changed")
	}
}

func TestAcceptDuringAMergeSaysToFinishItAndStagesNothing(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	gitIn(t, folder, "checkout", "-qb", "other")
	testutil.Write(t, folder, map[string]string{"theirs.txt": "x\n"})
	gitIn(t, folder, "add", "theirs.txt")
	gitIn(t, folder, "commit", "-qm", "theirs")
	gitIn(t, folder, "checkout", "-q", "-")
	gitIn(t, folder, "merge", "-q", "--no-ff", "--no-commit", "other")
	acceptRefused(t, folder, proposal, "a merge is in progress")
	if staged := gitIn(t, folder, "diff", "--cached", "--name-only"); strings.TrimSpace(staged) != "theirs.txt" {
		t.Errorf("staged: %s", staged)
	}
	gitIn(t, folder, "commit", "-qm", "merged")
	mustRun(t, "record", folder, proposal, "accepted")
	mustHold(t, folder, proposal)
}

func TestAFileTheCommitDoesNotHoldIsAnError(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	// git takes no change of a file marked so.
	gitIn(t, folder, "add", "graph/"+proposal)
	gitIn(t, folder, "commit", "-qm", "proposed")
	gitIn(t, folder, "update-index", "--skip-worktree", "graph/"+proposal+"/node.json")
	code, out, errw := run("record", folder, "zero", "accepted")
	if code == ExitOK || strings.Contains(out, "committed in") || !strings.Contains(errw, "is applied and not committed") {
		t.Errorf("exit %d %s%s", code, out, errw)
	}
}
