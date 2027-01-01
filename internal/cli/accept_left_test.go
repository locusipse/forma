package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/testutil"
)

// relist adds prose files to a node's folder and takes others out of it.
func relist(t *testing.T, dir string, add, remove []string) {
	t.Helper()
	manifest := map[string]any{}
	src, err := os.ReadFile(filepath.Join(dir, "node.json"))
	if err == nil {
		err = json.Unmarshal(src, &manifest)
	}
	if err != nil {
		t.Fatal(err)
	}
	files := slices.DeleteFunc(manifest["files"].([]any), func(f any) bool {
		return slices.Contains(remove, f.(map[string]any)["path"].(string))
	})
	for _, name := range add {
		testutil.Write(t, dir, map[string]string{name: "text of " + name + "\n"})
		files = append(files, map[string]any{"path": name, "type": "prose"})
	}
	for _, name := range remove {
		os.Remove(filepath.Join(dir, name))
	}
	manifest["files"] = files
	if src, err = json.MarshalIndent(manifest, "", "  "); err != nil {
		t.Fatal(err)
	}
	testutil.Write(t, dir, map[string]string{"node.json": string(src) + "\n"})
}

// changed is a project folder with an open change that edits keep.md, adds
// new.md and removes gone.md, all in its product.
type changed struct{ folder, product, proposal string }

func newChanged(t *testing.T) changed {
	t.Helper()
	folder := proposedProject(t)
	mustRun(t, "record", folder, "zero", "accepted")
	product := filepath.Join("graph", nodeByPath(t, folder, "shop").ID)
	relist(t, filepath.Join(folder, product), []string{"keep.md", "gone.md"}, nil)
	mustRun(t, "fmt", filepath.Join(folder, "graph"))
	gitIn(t, folder, "add", "graph")
	gitIn(t, folder, "commit", "-qm", "start")
	work := testutil.Copy(t, folder)
	relist(t, filepath.Join(work, product), []string{"new.md"}, []string{"gone.md"})
	testutil.Write(t, work, map[string]string{filepath.Join(product, "keep.md"): "changed\n"})
	mustRun(t, "fmt", filepath.Join(work, "graph"))
	propose(t, "--name", "one", folder, work)
	return changed{folder, filepath.ToSlash(product), nodeByPath(t, folder, "one").ID}
}

func (c changed) accept() (int, string, string) {
	return run("record", c.folder, c.proposal, "accepted")
}

// fails accepts while git's index is locked.
func (c changed) fails(t *testing.T) {
	t.Helper()
	testutil.Write(t, c.folder, map[string]string{".git/index.lock": ""})
	if code, _, errw := c.accept(); code == ExitOK {
		t.Fatal(errw)
	}
	if err := os.Remove(filepath.Join(c.folder, ".git", "index.lock")); err != nil {
		t.Fatal(err)
	}
}

func (c changed) write(t *testing.T, file, text string) {
	t.Helper()
	testutil.Write(t, c.folder, map[string]string{c.product + "/" + file: text})
}

func (c changed) remove(t *testing.T, file string) {
	t.Helper()
	if err := os.Remove(filepath.Join(c.folder, c.product, file)); err != nil {
		t.Fatal(err)
	}
}

// refuses accepts again and expects no commit and each of the files named.
func (c changed) refuses(t *testing.T, files ...string) {
	t.Helper()
	was := gitIn(t, c.folder, "rev-parse", "HEAD")
	code, out, errw := c.accept()
	if code == ExitOK || strings.Contains(out, "committed") || !strings.Contains(errw, "nothing is committed") {
		t.Errorf("exit %d %s%s", code, out, errw)
	}
	for _, file := range files {
		if !strings.Contains(errw, c.product+"/"+file) {
			t.Errorf("%s is not named: %s", file, errw)
		}
	}
	if gitIn(t, c.folder, "rev-parse", "HEAD") != was {
		t.Error("committed")
	}
}

// commits accepts again and expects HEAD to hold the whole change.
func (c changed) commits(t *testing.T) {
	t.Helper()
	if code, out, errw := c.accept(); code != ExitOK || !strings.Contains(out, "committed in") {
		t.Fatalf("exit %d %s%s", code, out, errw)
	}
	if got := gitIn(t, c.folder, "show", "HEAD:"+c.product+"/keep.md"); got != "changed\n" {
		t.Errorf("keep.md: %q", got)
	}
	held := inHead(t, c.folder)
	if !strings.Contains(held, c.product+"/new.md\n") || strings.Contains(held, "gone.md") {
		t.Errorf("held:\n%s", held)
	}
}

// What is left of a change is told by what the change recorded, not by what
// happens to lie on disk.
func TestAcceptingAgainCommitsNothingThatIsNotTheChange(t *testing.T) {
	for name, c := range map[string]struct {
		do    func(t *testing.T, c changed)
		named []string
	}{
		"a file edited since":              {func(t *testing.T, c changed) { c.write(t, "keep.md", "changed\nmine\n") }, []string{"keep.md"}},
		"a new file deleted since":         {func(t *testing.T, c changed) { c.remove(t, "new.md") }, []string{"new.md"}},
		"a changed file deleted since":     {func(t *testing.T, c changed) { c.remove(t, "keep.md") }, []string{"keep.md"}},
		"a removed file made again":        {func(t *testing.T, c changed) { c.write(t, "gone.md", "mine\n") }, []string{"gone.md"}},
		"two of them, and the rest stands": {func(t *testing.T, c changed) { c.write(t, "keep.md", "mine\n"); c.remove(t, "new.md") }, []string{"keep.md", "new.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			at := newChanged(t)
			at.fails(t)
			c.do(t, at)
			at.refuses(t, c.named...)
		})
	}
}

func TestAcceptingAgainCommitsWhatAHandCommitLeft(t *testing.T) {
	c := newChanged(t)
	c.fails(t)
	gitIn(t, c.folder, "add", "graph/"+c.proposal, c.product+"/new.md")
	gitIn(t, c.folder, "commit", "-qm", "by hand")
	c.commits(t)
}

func TestAcceptingAgainAfterAResetCommitsNoLaterEdit(t *testing.T) {
	c := newChanged(t)
	mustRun(t, "record", c.folder, c.proposal, "accepted")
	gitIn(t, c.folder, "reset", "-q", "HEAD~1")
	c.write(t, "keep.md", "mine\n")
	c.refuses(t, "keep.md")
}

// A commit made later that changes what an old change made is never undone.
func TestAcceptingAgainNeverCommitsOverALaterCommit(t *testing.T) {
	c := newChanged(t)
	mustRun(t, "record", c.folder, c.proposal, "accepted")
	c.write(t, "keep.md", "later\n")
	c.remove(t, "new.md")
	c.write(t, "gone.md", "back\n")
	gitIn(t, c.folder, "add", "-A", c.product)
	gitIn(t, c.folder, "commit", "-qm", "later")
	c.refuses(t, "keep.md", "new.md", "gone.md")
	// even with the change's content back on disk, uncommitted
	c.write(t, "keep.md", "changed\n")
	c.write(t, "new.md", "text of new.md\n")
	c.remove(t, "gone.md")
	c.refuses(t, "keep.md", "new.md", "gone.md")
}

func TestAcceptInAFolderWithNoCommitYetCommits(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	if err := os.RemoveAll(filepath.Join(folder, ".git")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, folder, "init", "-q")
	mustRun(t, "record", folder, "zero", "accepted")
	held := inHead(t, folder)
	for _, file := range changeFiles(proposal) {
		if !strings.Contains(held, file+"\n") {
			t.Errorf("%s is not committed", file)
		}
	}
	if out := mustRun(t, "record", folder, proposal, "accepted"); !strings.Contains(string(out), "nothing to commit") {
		t.Errorf("%s", out)
	}
}

func TestAcceptDuringARevertSaysToFinishIt(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	testutil.Write(t, folder, map[string]string{"x": "1"})
	gitIn(t, folder, "add", "x")
	gitIn(t, folder, "commit", "-qm", "x")
	gitIn(t, folder, "revert", "--no-commit", "HEAD")
	acceptRefused(t, folder, proposal, "a revert is in progress")
}
