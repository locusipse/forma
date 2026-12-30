package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/project"
)

// designState is all that a change could write in a project folder.
func designState(t *testing.T, p project.Project) string {
	t.Helper()
	return gitOut(t, p.Dir, "rev-parse", "HEAD") + "\n" + gitOut(t, p.Dir, "status", "--porcelain", "--untracked-files=all")
}

func requestFile(t *testing.T, v any) string {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "change.json")
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

type answered struct {
	changeAnswer
	Refused string `json:"refused"`
	Why     string `json:"why"`
}

func change(t *testing.T, code int, args ...string) answered {
	t.Helper()
	got, out, errw := run(args...)
	var a answered
	if err := json.Unmarshal([]byte(out), &a); err != nil || got != code {
		t.Fatalf("%v: exit %d, want %d: %v\n%s%s", args, got, code, err, out, errw)
	}
	return a
}

func graphNow(t *testing.T) string {
	t.Helper()
	var a readAnswer
	if err := json.Unmarshal([]byte(mustRun(t, "change", "read")), &a); err != nil {
		t.Fatal(err)
	}
	return a.Graph
}

// intent is a change that sets the intent of the consumer's node second.
func (p *linkPair) intent(words string) map[string]any {
	return map[string]any{"graph": graphNow(p.t), "name": "say", "text": "Says what it is for.", "undo": "cheap",
		"edits": []any{map[string]any{"op": "change", "node": p.graph.ID("second"), "manifest": map[string]any{"intent": words}}}}
}

func (p *linkPair) links() []project.LinkStatus {
	p.t.Helper()
	r, err := p.h.Links(p.site.ID)
	if err != nil {
		p.t.Fatal(err)
	}
	return r.Links
}

func TestChangeReadGivesTheNodesAndTheHash(t *testing.T) {
	p := newLinkPair(t)
	var a readAnswer
	out := mustRun(t, "change", "read", "--node", "app.second")
	if err := json.Unmarshal([]byte(out), &a); err != nil {
		t.Fatal(err)
	}
	if a.Project != p.site.ID || a.Graph == "" || a.Uncommitted || len(a.Nodes) != 1 || a.Nodes[0].ID != p.graph.ID("second") ||
		!strings.Contains(string(a.Nodes[0].Manifest), `"second"`) {
		t.Fatalf("read: %s", out)
	}
}

func TestChangeTryWritesNothing(t *testing.T) {
	p := newLinkPair(t)
	before := designState(t, p.site)
	a := change(t, ExitOK, "change", "try", requestFile(t, p.intent("Keeps the loans.")))
	if a.Applied || a.Commit != "" || len(a.Files) == 0 || a.Impact == nil || len(a.Impact.Nodes.Changed) == 0 {
		t.Fatalf("try: %+v", a)
	}
	if after := designState(t, p.site); after != before {
		t.Fatalf("try wrote:\n%s\nwas\n%s", after, before)
	}
}

func TestChangeApplyIsOneCommitAndAskedAgainIsDone(t *testing.T) {
	p := newLinkPair(t)
	start := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	req := requestFile(t, p.intent("Keeps the loans."))
	a := change(t, ExitOK, "change", "apply", req)
	if !a.Applied || a.Before || a.Commit == "" || a.Proposal == "" {
		t.Fatalf("apply: %+v", a)
	}
	if got := gitOut(t, p.site.Dir, "rev-list", "--count", start+"..HEAD"); got != "1" {
		t.Fatalf("%s commits", got)
	}
	if s := gitOut(t, p.site.Dir, "status", "--porcelain", "--untracked-files=all"); s != "" {
		t.Fatalf("left: %s", s)
	}
	if !strings.Contains(readFile(t, p.second), "Keeps the loans.") {
		t.Fatal("the node is not changed")
	}
	record := readFile(t, filepath.Join(p.graph.Dir, a.Proposal, "node.json"))
	if !strings.Contains(record, `"accepted"`) {
		t.Fatalf("record: %s", record)
	}
	mustRun(t, "lint", p.site.Dir)
	again := change(t, ExitOK, "change", "apply", req)
	if !again.Before || again.Commit != a.Commit || gitOut(t, p.site.Dir, "rev-parse", "HEAD") != a.Commit {
		t.Fatalf("again: %+v", again)
	}
	// Once a person changed what it wrote, it is answered as done before and
	// not made again.
	replaceIn(t, p.second, "Keeps the loans.", "Keeps the books.")
	commitAll(t, p.site)
	head := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	done := change(t, ExitOK, "change", "apply", req)
	if !done.Before || !done.ChangedSince || done.Commit != a.Commit || gitOut(t, p.site.Dir, "rev-parse", "HEAD") != head ||
		!strings.Contains(readFile(t, p.second), "Keeps the books.") {
		t.Fatalf("done: %+v", done)
	}
}

func TestChangeRefusalsWriteNothing(t *testing.T) {
	p := newLinkPair(t)
	good := p.intent("Keeps the loans.")
	with := func(key string, value any) map[string]any {
		out := map[string]any{}
		for k, v := range good {
			out[k] = v
		}
		if value == nil {
			delete(out, key)
		} else {
			out[key] = value
		}
		return out
	}
	bad := []any{map[string]any{"op": "change", "node": p.graph.ID("second"), "manifest": map[string]any{"requires": []string{"nothing"}}}}
	before := designState(t, p.site)
	for _, c := range []struct {
		want string
		req  map[string]any
	}{
		{refusedGraph, with("graph", nil)},
		{refusedGraph, with("graph", "0000")},
		{refusedEdits, with("edits", bad)},
		{refusedEdits, with("undo", "free")},
		{refusedEdits, with("unknown", 1)},
		{refusedLinks, with("links", []any{map[string]any{"do": "remove", "node": "app.second", "item": "run"}})},
	} {
		a := change(t, ExitProblems, "change", "apply", requestFile(t, c.req))
		if a.Refused != c.want || a.Why == "" {
			t.Errorf("want %s: %+v", c.want, a)
		}
		if after := designState(t, p.site); after != before {
			t.Fatalf("%s wrote:\n%s", c.want, after)
		}
	}
	replaceIn(t, p.linked, "{", "{ ")
	dirty := designState(t, p.site)
	a := change(t, ExitProblems, "change", "apply", requestFile(t, good))
	if a.Refused != refusedUncommitted || designState(t, p.site) != dirty {
		t.Fatalf("uncommitted: %+v", a)
	}
}

func TestLinkReplaceIsOneChange(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "--pin", "app.linked", "shop", "run")
	replaceIn(t, p.api, `"run"`, `"go"`)
	replaceIn(t, p.api, runItem, "EXP-01a2a585-0d90-7689-9a19-bf85a08178b3")
	commitAll(t, p.shop)
	if l := p.links(); len(l) != 1 || l[0].State != project.LinkBroken {
		t.Fatalf("links: %+v", l)
	}
	before := designState(t, p.site)
	try := change(t, ExitOK, "link", "replace", "--try", "app.linked", "shop", "run", "go")
	if try.Applied || len(try.Links) != 2 || designState(t, p.site) != before {
		t.Fatalf("try: %+v", try)
	}
	moved := change(t, ExitProblems, "link", "replace", "--at", strings.Repeat("0", 40), "app.linked", "shop", "run", "go")
	if moved.Refused != refusedOther || designState(t, p.site) != before {
		t.Fatalf("other: %+v", moved)
	}
	unknown := change(t, ExitProblems, "link", "replace", "app.linked", "shop", "run", "gone")
	if unknown.Refused != refusedLinks || designState(t, p.site) != before {
		t.Fatalf("unknown item: %+v", unknown)
	}
	// A link that is replaced by the item it has would be removed.
	mustRun(t, "link", "add", "app.second", "shop", "stop")
	before = designState(t, p.site)
	same := change(t, ExitProblems, "link", "replace", "app.second", "shop", "stop", "stop")
	if same.Refused != refusedLinks || designState(t, p.site) != before {
		t.Fatalf("by itself: %+v", same)
	}
	mustRun(t, "link", "replace", "app.second", "shop", "stop")
	start := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	head := gitOut(t, p.shop.Dir, "rev-parse", "HEAD")
	a := change(t, ExitOK, "link", "replace", "--at", head, "app.linked", "shop", "run", "go")
	if !a.Applied || gitOut(t, p.site.Dir, "rev-list", "--count", start+"..HEAD") != "1" {
		t.Fatalf("replace: %+v", a)
	}
	l := p.links()
	if len(l) != 1 || l[0].State != project.LinkCurrent || l[0].Follow != "pinned" || !slices.Equal(l[0].ItemNames, []string{"go"}) {
		t.Fatalf("links: %+v", l)
	}
	again := change(t, ExitOK, "link", "replace", "--at", head, "app.linked", "shop", "run", "go")
	if !again.Before || again.Commit != a.Commit {
		t.Fatalf("again: %+v", again)
	}
	none := change(t, ExitOK, "link", "replace", "app.linked", "shop", "go")
	if !none.Applied || len(p.links()) != 0 || strings.Contains(readFile(t, p.linked), "requires") {
		t.Fatalf("remove: %+v\n%s", none, readFile(t, p.linked))
	}
}

func TestChangeMovesLinksAndEditsInOneCommit(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "link", "add", "--pin", "app.linked", "shop", "run")
	p.promise(runItem, "one", "two")
	head := p.release("0.2.0")
	start := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	req := p.intent("Keeps the loans.")
	req["links"] = []any{map[string]any{"do": "move", "node": "app.linked", "item": "run", "at": head}}
	a := change(t, ExitOK, "change", "apply", requestFile(t, req))
	if !a.Applied || gitOut(t, p.site.Dir, "rev-list", "--count", start+"..HEAD") != "1" {
		t.Fatalf("apply: %+v", a)
	}
	if l := p.links(); l[0].Checked.Commit != head || l[0].State != project.LinkCurrent {
		t.Fatalf("links: %+v", l)
	}
}

// killAt runs forma as a process of its own, which is killed as it starts the
// commit, or with after once the commit is made.
func killAt(t *testing.T, after bool, args ...string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	then := ""
	if after {
		then = fmt.Sprintf("%q \"$@\"; ", real)
	}
	killWith(t, then+"kill -9 $PPID; exit 1", args...)
}

// killWith runs forma as a process of its own, with a git that does at its
// commit what the shell line says.
func killWith(t *testing.T, atCommit string, args ...string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do if [ \"$a\" = commit ]; then %s; fi; done\nexec %q \"$@\"\n", atCommit, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), asForma+"=1", "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != -1 {
		t.Fatalf("it was not killed: %v\n%s", err, out)
	}
}

func TestChangeCutShortIsPutBack(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	before := designState(t, p.site)
	was := readFile(t, p.second)
	for _, half := range []bool{false, true} {
		killAt(t, false, "change", "apply", req)
		if designState(t, p.site) == before {
			t.Fatal("nothing was half made")
		}
		if half { // as when it was killed between two files
			if err := os.WriteFile(p.second, []byte(was), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		code, _, errw := run("project", "list")
		if code != ExitOK || !strings.Contains(errw, "cut short") {
			t.Fatalf("recover: %d %s", code, errw)
		}
		if after := designState(t, p.site); after != before || readFile(t, p.second) != was {
			t.Fatalf("not put back:\n%s\nwas\n%s", after, before)
		}
	}
	if a := change(t, ExitOK, "change", "apply", req); !a.Applied || a.Before {
		t.Fatalf("apply after: %+v", a)
	}
}

func TestChangeCutShortAfterItsCommitStands(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	killAt(t, true, "change", "apply", req)
	a := change(t, ExitOK, "change", "apply", req)
	if !a.Before || a.Commit != gitOut(t, p.site.Dir, "rev-parse", "HEAD") || project.CutShort(p.site.Dir) {
		t.Fatalf("apply after: %+v", a)
	}
}

func TestChangeCutShortKeepsWhatAPersonWrote(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	killAt(t, false, "change", "apply", req)
	replaceIn(t, p.second, "Keeps the loans.", "Mine.")
	before := designState(t, p.site)
	a := change(t, ExitProblems, "change", "apply", req)
	if !strings.Contains(a.Why, "change.json") || !strings.Contains(a.Why, "delete") {
		t.Fatalf("no way out in %q", a.Why)
	}
	if a.Refused != refusedCutShort || designState(t, p.site) != before || !strings.Contains(readFile(t, p.second), "Mine.") {
		t.Fatalf("%+v\n%s", a, designState(t, p.site))
	}
}

func TestChangeWritesTheSpecsInTheSameCommit(t *testing.T) {
	p := newLinkPair(t)
	mustRun(t, "spec", p.site.Dir)
	commitAll(t, p.site)
	spec := filepath.Join(p.site.Dir, "generated", "specs", "app.second.md")
	other := filepath.Join(p.site.Dir, "generated", "specs", "app.linked.md")
	readFile(t, spec)
	replaceIn(t, other, "linked", "linked by me") // not committed, and not this change's
	req := p.intent("Keeps the loans.")
	req["specs"], req["green"] = true, "app.second"
	file := requestFile(t, req)
	a := change(t, ExitOK, "change", "apply", file)
	if !a.Applied || !slices.Equal(a.Specs, []string{"generated/specs/app.second.md"}) || len(a.Green) == 0 {
		t.Fatalf("apply: %+v", a)
	}
	if !strings.Contains(readFile(t, spec), "Keeps the loans.") || !strings.Contains(readFile(t, other), "by me") {
		t.Fatal("specs")
	}
	if s := gitOut(t, p.site.Dir, "status", "--porcelain"); s != "M generated/specs/app.linked.md" {
		t.Fatalf("status: %q", s)
	}
	// One that the change writes and the person changed is theirs.
	replaceIn(t, spec, "Keeps the loans.", "My words.")
	before := designState(t, p.site)
	req = p.intent("Keeps the books.")
	req["specs"] = true
	no := change(t, ExitProblems, "change", "apply", requestFile(t, req))
	if no.Refused != refusedFiles || designState(t, p.site) != before || !strings.Contains(readFile(t, spec), "My words.") {
		t.Fatalf("theirs: %+v", no)
	}
}

func TestChangeProposeKeepsAnOpenProposal(t *testing.T) {
	p := newLinkPair(t)
	req := p.intent("Keeps the loans.")
	replaceIn(t, p.linked, "{", "{ ") // the person's, and stays
	was := readFile(t, p.second)
	a := change(t, ExitOK, "change", "propose", requestFile(t, req))
	if a.Applied || a.Proposal == "" || a.Commit == "" || a.Existed || a.Name != "say" {
		t.Fatalf("propose: %+v", a)
	}
	if readFile(t, p.second) != was {
		t.Fatal("the design changed")
	}
	if s := gitOut(t, p.site.Dir, "status", "--porcelain"); !strings.HasPrefix(s, "M graph/") || strings.Contains(s, "\n") {
		t.Fatalf("status: %q", s)
	}
	again := change(t, ExitOK, "change", "propose", requestFile(t, req))
	if !again.Existed || again.Proposal != a.Proposal || again.Commit != "" {
		t.Fatalf("again: %+v", again)
	}
	gitOut(t, p.site.Dir, "checkout", "--", "graph")
	mustRun(t, "record", p.site.Dir, a.Proposal, "accepted")
	if !strings.Contains(readFile(t, p.second), "Keeps the loans.") {
		t.Fatal("accepting it did not apply it")
	}
}

func TestChangeKeepsTheDropThatStatesADecision(t *testing.T) {
	p := newLinkPair(t)
	decided := "The loans are kept for a year."
	req := map[string]any{"graph": graphNow(t), "name": "year", "text": "Follows the answer.", "undo": "cheap",
		"from": map[string]any{"text": decided, "statements": []any{map[string]any{"node": "@d", "part": "node", "first": 1, "last": 1, "words": decided}}},
		"edits": []any{map[string]any{"op": "add", "node": "@d", "text": decided + "\n",
			"manifest": map[string]any{"kind": "decision", "name": "kept-a-year", "parent": p.graph.ID("app"), "about": []string{p.graph.ID("second")}}}}}
	a := change(t, ExitOK, "change", "apply", requestFile(t, req))
	if !a.Applied {
		t.Fatalf("apply: %+v", a)
	}
	mustRun(t, "lint", p.site.Dir)
	var drops []string
	found, err := filepath.Glob(filepath.Join(p.graph.Dir, "DROP-*", "node.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range found {
		drops = append(drops, readFile(t, f))
	}
	if len(drops) != 1 || !strings.Contains(drops[0], `"processed"`) {
		t.Fatalf("drops: %v", drops)
	}
}

func TestAskAndDropCommitTheirNodeAlone(t *testing.T) {
	p := newLinkPair(t)
	replaceIn(t, p.linked, "{", "{ ") // the person's, and stays
	question := requestFile(t, map[string]any{"name": "how-long", "text": "How long are they kept?", "about": []string{p.graph.ID("second")},
		"options": []string{"a year", "for good"}, "undo": "cheap"})
	mustRun(t, "ask", p.site.Dir, question) // written and not committed, as when cut short
	var a askAnswer
	if err := json.Unmarshal([]byte(mustRun(t, "ask", "--commit", "--json", p.site.Dir, question)), &a); err != nil {
		t.Fatal(err)
	}
	if !a.Existed || a.Commit == "" || a.Commit != gitOut(t, p.site.Dir, "rev-parse", "HEAD") {
		t.Fatalf("ask: %+v", a)
	}
	if s := gitOut(t, p.site.Dir, "status", "--porcelain", "--untracked-files=all"); !strings.HasPrefix(s, "M graph/") || strings.Contains(s, "\n") {
		t.Fatalf("status: %q", s)
	}
	note := filepath.Join(t.TempDir(), "note.md")
	if err := os.WriteFile(note, []byte("It requires shop.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "drop", "--commit", "--name", "requires-shop", p.site.Dir, note)
	head := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	if head == a.Commit || gitOut(t, p.site.Dir, "log", "-1", "--format=%s") != "Drop: requires-shop" {
		t.Fatal("the drop is not committed")
	}
	mustRun(t, "drop", "--commit", "--name", "requires-shop", p.site.Dir, note)
	if gitOut(t, p.site.Dir, "rev-parse", "HEAD") != head {
		t.Fatal("asked again it committed again")
	}
	if code, _, errw := run("drop", "--commit", t.TempDir(), note); code != ExitUsage {
		t.Fatalf("outside a project folder: %d %s", code, errw)
	}
}
