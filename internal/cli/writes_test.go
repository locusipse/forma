package cli

import (
	"github.com/locusipse/forma/internal/testutil"

	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const freshQuestion = "Q-01a27f60-0000-7000-8000-0000000000e1"

// askedProject is a project folder with one open question about its product,
// asked and not committed.
func askedProject(t *testing.T) string {
	t.Helper()
	folder := proposedProject(t)
	mustRun(t, "record", folder, "zero", "accepted")
	product := nodeByPath(t, folder, "shop")
	addNode(t, folder, freshQuestion, "question", "how-long", "shop",
		map[string]any{"status": "open", "about": []any{product.ID}, "options": []any{"a year", "for good"}, "undo": "cheap"},
		"How long?")
	return folder
}

func TestRecordCommitsTheMoveWhenAskedTo(t *testing.T) {
	folder := askedProject(t)
	was := strings.TrimSpace(gitIn(t, folder, "rev-parse", "HEAD"))
	mustRun(t, "record", "--commit", "--answer", "a year", folder, "how-long", "answered")
	if got := strings.TrimSpace(gitIn(t, folder, "log", "--format=%an %s", was+"..HEAD")); got != "Person Answered: how-long" {
		t.Errorf("commits: %q", got)
	}
	// The record's own files and no other: its text too, which no commit held.
	for _, file := range strings.Fields(gitIn(t, folder, "show", "--format=", "--name-only", "HEAD")) {
		if !strings.HasPrefix(file, "graph/"+freshQuestion+"/") {
			t.Errorf("the commit holds %s", file)
		}
	}
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain", "--", "graph")); got != "" {
		t.Errorf("left: %q", got)
	}
}

func TestRecordWithoutCommitMakesNone(t *testing.T) {
	folder := askedProject(t)
	was := gitIn(t, folder, "rev-parse", "HEAD")
	mustRun(t, "record", "--answer", "a year", folder, "how-long", "answered")
	if gitIn(t, folder, "rev-parse", "HEAD") != was {
		t.Error("it committed")
	}
}

type specsSaid struct {
	Written []string `json:"written"`
	Left    []string `json:"left"`
	Commit  string   `json:"commit"`
}

func commitSpecsOf(t *testing.T, folder string) specsSaid {
	t.Helper()
	var said specsSaid
	if err := json.Unmarshal([]byte(mustRun(t, "spec", "--commit", "--json", folder)), &said); err != nil {
		t.Fatal(err)
	}
	return said
}

func TestSpecCommitWritesWhatIsMissingAndLeavesWhatAPersonWrote(t *testing.T) {
	p := newLinkPair(t)
	folder := p.site.Dir
	commitAll(t, p.site)
	first := commitSpecsOf(t, folder)
	if len(first.Written) == 0 || first.Commit == "" || len(first.Left) != 0 {
		t.Fatalf("first: %+v", first)
	}
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain")); got != "" {
		t.Errorf("left: %q", got)
	}
	if again := commitSpecsOf(t, folder); len(again.Written) != 0 || again.Commit != "" {
		t.Errorf("again: %+v", again)
	}
	spec := filepath.Join(folder, filepath.FromSlash(first.Written[0]))
	mine := "my own words\n"
	for _, committed := range []bool{false, true} {
		if err := os.WriteFile(spec, []byte(mine), 0o644); err != nil {
			t.Fatal(err)
		}
		if committed {
			commitAll(t, p.site)
		}
		said := commitSpecsOf(t, folder)
		if len(said.Left) != 1 || said.Left[0] != first.Written[0] || len(said.Written) != 0 {
			t.Fatalf("committed %v: %+v", committed, said)
		}
		if got, _ := os.ReadFile(spec); string(got) != mine {
			t.Fatalf("committed %v: written over: %s", committed, got)
		}
	}
}

// A spec that Forma wrote and the graph has since left behind is written again,
// whoever committed it.
func TestSpecCommitRewritesItsOwnStaleSpecs(t *testing.T) {
	p := newLinkPair(t)
	folder := p.site.Dir
	commitAll(t, p.site)
	mustRun(t, "spec", folder)
	commitAll(t, p.site) // by the person, as after forma spec
	id := p.graph.ID("second")
	manifest := filepath.Join(folder, "graph", id, "node.json")
	src, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var node map[string]any
	if err := json.Unmarshal(src, &node); err != nil {
		t.Fatal(err)
	}
	node["intent"] = "Anew."
	if src, err = json.Marshal(node); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, src, 0o644); err != nil {
		t.Fatal(err)
	}
	commitAll(t, p.site)
	said := commitSpecsOf(t, folder)
	if len(said.Written) == 0 || len(said.Left) != 0 {
		t.Fatalf("%+v", said)
	}
}

// A proposal with no change to apply is committed too when asked to be.
func TestRecordCommitsAnAcceptedProposalWithNoChange(t *testing.T) {
	folder := askedProject(t)
	product := nodeByPath(t, folder, "shop")
	addNode(t, folder, "PROP-01a27f60-0000-7000-8000-0000000000e2", "proposal", "by-hand", "shop",
		map[string]any{"status": "open", "about": []any{product.ID}, "undo": "cheap"}, "Do it.")
	mustRun(t, "record", "--commit", folder, "by-hand", "accepted")
	if got := strings.TrimSpace(gitIn(t, folder, "log", "-1", "--format=%s")); got != "Accepted: by-hand" {
		t.Errorf("%q", got)
	}
}

// A command that is cut and asked again: the record is where it should be, and
// what of it no commit holds is committed.
func TestRecordCommitAskedAgainCommitsWhatIsLeft(t *testing.T) {
	folder := askedProject(t)
	// Cut between the move and the commit.
	mustRun(t, "record", "--answer", "a year", folder, "how-long", "answered")
	again := []string{"record", "--commit", "--answer", "a year", "--if-hash", "as-it-was-before", folder, "how-long", "answered"}
	mustRun(t, again...)
	if got := strings.TrimSpace(gitIn(t, folder, "status", "--porcelain", "--", "graph")); got != "" {
		t.Errorf("left: %q", got)
	}
	// Cut after the commit: there is nothing to do, and no commit is made.
	was := gitIn(t, folder, "rev-parse", "HEAD")
	mustRun(t, again...)
	if gitIn(t, folder, "rev-parse", "HEAD") != was {
		t.Error("a second commit")
	}
	// Answered otherwise is not where it should be.
	if code, _, _ := run("record", "--commit", "--answer", "for good", folder, "how-long", "answered"); code != ExitProblems {
		t.Errorf("another answer: %d", code)
	}
}

// merging leaves a merge of the project folder in progress.
func merging(t *testing.T, folder string) {
	t.Helper()
	head := gitIn(t, folder, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(folder, ".git", "MERGE_HEAD"), []byte(head), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestNothingMovesWhileAMergeIsInProgress(t *testing.T) {
	folder := askedProject(t)
	merging(t, folder)
	before := graphBytes(t, folder)
	for _, args := range [][]string{
		{"record", "--commit", "--answer", "a year", folder, "how-long", "answered"},
		{"spec", "--commit", folder},
	} {
		if code, _, errw := run(args...); code == ExitOK || !strings.Contains(errw, "a merge is in progress") {
			t.Errorf("%v: %d %s", args, code, errw)
		}
	}
	if !maps.Equal(before, graphBytes(t, folder)) {
		t.Error("the graph changed")
	}
	if _, err := os.Stat(filepath.Join(folder, "generated", "specs")); err == nil {
		t.Error("specs were written")
	}
}

// specedProject is a project folder with a committed graph of one system and
// its committed specs, and the manifest of a unit of it.
func specedProject(t *testing.T) (folder, manifest, spec string) {
	t.Helper()
	p := newLinkPair(t)
	commitAll(t, p.site)
	said := commitSpecsOf(t, p.site.Dir)
	return p.site.Dir, filepath.Join(p.site.Dir, "graph", p.graph.ID("second"), "node.json"),
		filepath.Join(p.site.Dir, filepath.FromSlash(said.Written[0]))
}

func setIntent(t *testing.T, manifest, intent string) {
	t.Helper()
	src, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	var node map[string]any
	if err := json.Unmarshal(src, &node); err != nil {
		t.Fatal(err)
	}
	node["intent"] = intent
	if src, err = json.Marshal(node); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, src, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSpecCommitMakesNoSpecOfAnEditThatNoCommitHolds(t *testing.T) {
	folder, manifest, spec := specedProject(t)
	setIntent(t, manifest, "Half written.")
	was, _ := os.ReadFile(spec)
	head := gitIn(t, folder, "rev-parse", "HEAD")
	code, _, errw := run("spec", "--commit", folder)
	rel, _ := filepath.Rel(folder, manifest)
	if code != ExitProblems || !strings.Contains(errw, filepath.ToSlash(rel)) {
		t.Fatalf("%d %s", code, errw)
	}
	if now, _ := os.ReadFile(spec); string(now) != string(was) || gitIn(t, folder, "rev-parse", "HEAD") != head {
		t.Error("a spec was written")
	}
}

// An edit that changes no spec, as the mark that intake leaves on a drop, does
// not hold the specs back.
func TestSpecCommitGoesOnBesideAnEditThatChangesNoSpec(t *testing.T) {
	folder, manifest, spec := specedProject(t)
	src, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, append(src, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(spec); err != nil {
		t.Fatal(err)
	}
	if said := commitSpecsOf(t, folder); len(said.Written) != 1 {
		t.Fatalf("%+v", said)
	}
}

// A spec that forma spec wrote and no commit held, of a graph that has since
// moved on, is still Forma's.
func TestSpecCommitTakesASpecOfAnEarlierCommitsGraphAsItsOwn(t *testing.T) {
	folder, manifest, spec := specedProject(t)
	setIntent(t, manifest, "The second.")
	gitIn(t, folder, "commit", "-qam", "second")
	mustRun(t, "spec", folder) // and not committed
	setIntent(t, manifest, "The third.")
	gitIn(t, folder, "add", "graph")
	gitIn(t, folder, "commit", "-qm", "third")
	if said := commitSpecsOf(t, folder); len(said.Left) != 0 || len(said.Written) == 0 {
		t.Fatalf("%+v", said)
	}
	var all strings.Builder
	specs, _ := filepath.Glob(filepath.Join(filepath.Dir(spec), "*.md"))
	for _, file := range specs {
		got, _ := os.ReadFile(file)
		all.Write(got)
	}
	if !strings.Contains(all.String(), "The third.") {
		t.Errorf("%s", all.String())
	}
}

func TestSpecCommitWritesThroughNoLink(t *testing.T) {
	p := newLinkPair(t)
	commitAll(t, p.site)
	elsewhere := t.TempDir()
	if err := os.MkdirAll(filepath.Join(p.site.Dir, "generated"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(p.site.Dir, "generated", "specs")); err != nil {
		t.Fatal(err)
	}
	if code, _, errw := run("spec", "--commit", p.site.Dir); code == ExitOK || !strings.Contains(errw, "is a link") {
		t.Errorf("%d %s", code, errw)
	}
	if entries, _ := os.ReadDir(elsewhere); len(entries) != 0 {
		t.Errorf("written outside the project: %v", entries)
	}
}

// The same for an accepted change that was applied and not committed: the queue
// asks again with the hash it read, which the accepted proposal no longer has.
func TestRecordCommitAskedAgainCommitsAnAppliedChange(t *testing.T) {
	folder := proposedProject(t)
	proposal := nodeByPath(t, folder, "zero").ID
	// The change is applied and git takes no commit.
	if err := os.WriteFile(filepath.Join(folder, ".git", "index.lock"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	notCommitted(t, folder, proposal, "index.lock")
	if err := os.Remove(filepath.Join(folder, ".git", "index.lock")); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "record", "--commit", "--if-hash", "as-it-was-before", folder, proposal, "accepted")
	mustHold(t, folder, proposal)
}

// A version of a spec that a person only staged is theirs, whatever the file on
// disk holds: the spec is left and named, as an edited one is.
func TestSpecCommitLeavesASpecWithAStagedVersion(t *testing.T) {
	for _, disk := range []string{"current", "stale", "removed"} {
		t.Run(disk, func(t *testing.T) {
			folder, manifest, spec := specedProject(t)
			formas, err := os.ReadFile(spec)
			if err != nil {
				t.Fatal(err)
			}
			rel, _ := filepath.Rel(folder, spec)
			rel = filepath.ToSlash(rel)
			if err := os.WriteFile(spec, []byte("mine\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, folder, "add", rel)
			switch disk {
			case "removed":
				err = os.Remove(spec)
			default:
				err = os.WriteFile(spec, formas, 0o644)
			}
			if err != nil {
				t.Fatal(err)
			}
			if disk == "stale" {
				setIntent(t, manifest, "Another.")
				gitIn(t, folder, "commit", "-qm", "another", "--", "graph")
			}
			said := commitSpecsOf(t, folder)
			if !slices.Contains(said.Left, rel) {
				t.Errorf("%+v", said)
			}
			if got := gitIn(t, folder, "show", ":"+rel); got != "mine\n" {
				t.Errorf("staged now: %q", got)
			}
			_, _, errw := run("spec", "--commit", folder)
			out := string(mustRun(t, "spec", "--commit", folder))
			if !strings.Contains(out, "staged") || !strings.Contains(out, rel) {
				t.Errorf("%s%s", out, errw)
			}
			// Moving the file out would not do: the words say what would.
			if said := strings.Join(whatNext(folder, []string{rel}), "\n"); !strings.Contains(said, "git restore --staged") ||
				strings.Contains(said, "Move it out") {
				t.Error(said)
			}
		})
	}
}

func TestSpecCommitSeesANodeThatAnIgnoreFileHides(t *testing.T) {
	folder, manifest, _ := specedProject(t)
	testutil.Write(t, folder, map[string]string{".git/info/exclude": "graph/\n"})
	node := filepath.Dir(manifest)
	gitIn(t, folder, "rm", "-rq", "--cached", node[len(folder)+1:])
	gitIn(t, folder, "commit", "-qm", "not held")
	if code, _, errw := run("spec", "--commit", folder); code != ExitProblems || !strings.Contains(errw, "Not committed") {
		t.Errorf("%d %s", code, errw)
	}
}

// The git processes of spec --commit do not grow with the number of specs: a
// step of a loop has a minute.
func TestSpecCommitRunsGitNoMoreOftenForMoreSpecs(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	shim, log := t.TempDir(), filepath.Join(t.TempDir(), "log")
	script := "#!/bin/sh\necho x >>'" + log + "'\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	counts := func(units int) (got []int) {
		p := newLinkPair(t)
		folder := p.site.Dir
		nodes := []testutil.Node{testutil.System("app")}
		for i := range units {
			nodes = append(nodes, testutil.Lib(fmt.Sprintf("l%d", i), "app"))
		}
		if err := os.RemoveAll(filepath.Join(folder, "graph")); err != nil {
			t.Fatal(err)
		}
		graph := testutil.WriteGraph(t, filepath.Join(folder, "graph"), nodes...)
		commitAll(t, p.site)
		t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
		count := func() {
			os.Remove(log)
			commitSpecsOf(t, folder)
			said, _ := os.ReadFile(log)
			got = append(got, len(said)/2)
		}
		count() // the first
		count() // nothing to do
		setIntent(t, filepath.Join(folder, "graph", graph.ID("l0"), "node.json"), "Another.")
		gitIn(t, folder, "commit", "-qam", "another")
		count() // one stale
		spec := filepath.Join(folder, "generated", "specs", "app.l1.md")
		if err := os.WriteFile(spec, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		count() // one of a person's
		return got
	}
	path := os.Getenv("PATH")
	few := counts(3)
	t.Setenv("PATH", path)
	many := counts(30)
	for i := range few {
		if many[i] > few[i]+3 {
			t.Errorf("run %d: %d processes for 3 specs, %d for 30", i+1, few[i], many[i])
		}
	}
}
