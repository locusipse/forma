package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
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
