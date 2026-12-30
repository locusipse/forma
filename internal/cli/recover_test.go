package cli

// A change that was cut short, or that fails part way, and who puts it back.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/locusipse/forma/internal/project"
)

// recovered runs a command and fails unless the folder is then as before.
func recovered(t *testing.T, p project.Project, before string) {
	t.Helper()
	code, _, errw := run("project", "list")
	if code != ExitOK || project.CutShort(p.Dir) || designState(t, p) != before {
		t.Fatalf("not put back: %d %s\n%s", code, errw, designState(t, p))
	}
}

func TestRecoveryFindsAHomeWithPatternCharacters(t *testing.T) {
	p := newLinkPair(t)
	home := filepath.Join(filepath.Dir(p.h.Dir), "home [work]")
	if err := os.Rename(p.h.Dir, home); err != nil {
		t.Fatal(err)
	}
	t.Setenv(project.HomeVariable, home)
	p.site.Dir = strings.Replace(p.site.Dir, p.h.Dir, home, 1)
	p.second = strings.Replace(p.second, p.h.Dir, home, 1)
	before := designState(t, p.site)
	req := p.intent("Keeps the loans.")
	killAt(t, false, "change", "apply", "--project", p.site.ID, requestFile(t, req))
	recovered(t, p.site, before)
}

// The project's folder is not in the home: Planar holds it elsewhere.
func TestRecoveryFindsAFolderThatPlanarHoldsElsewhere(t *testing.T) {
	program := standInPlanar(t)
	p := newLinkPair(t)
	t.Setenv("PLANAR_HOME", realDir(t))
	t.Setenv("PLANAR_LEDGER", "")
	t.Setenv(project.PlanarVariable, program)
	mustRun(t, "project", "list") // Planar learns the folders
	home := filepath.Join(realDir(t), "copy")
	if err := os.CopyFS(home, os.DirFS(p.h.Dir)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(project.HomeVariable, home)
	before := designState(t, p.site)
	req := p.intent("Keeps the loans.")
	killAt(t, false, "change", "apply", "--project", p.site.ID, requestFile(t, req))
	if designState(t, p.site) == before {
		t.Fatal("the folder Planar holds was not the one changed")
	}
	// Another home did not begin it: it names the mark and leaves it.
	half := designState(t, p.site)
	t.Setenv(project.HomeVariable, p.h.Dir)
	if _, _, errw := run("project", "list"); !strings.Contains(errw, "change.json") || designState(t, p.site) != half || !project.CutShort(p.site.Dir) {
		t.Fatalf("the other home: %s", errw)
	}
	t.Setenv(project.HomeVariable, home)
	recovered(t, p.site, before)
}

// git goes on in its own process group when only forma is killed, and holds the
// index while it commits.
func TestRecoveryWaitsForAGitThatOutlivesTheCommand(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	start := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// $2 is the folder of "git -C <folder> ... commit".
	killWith(t, "exec >/dev/null 2>&1; : > \"$2/.git/index.lock\"; kill -9 $PPID; sleep 3; rm \"$2/.git/index.lock\"; exec "+real+" \"$@\"",
		"change", "apply", req)
	_, _, errw := run("project", "list") // while git is at work
	if !strings.Contains(readFile(t, p.second), "Keeps the loans.") || !project.CutShort(p.site.Dir) {
		t.Fatalf("files were put back under a git at work: %s", errw)
	}
	for end := time.Now().Add(20 * time.Second); gitOut(t, p.site.Dir, "rev-parse", "HEAD") == start; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("git never committed")
		}
	}
	mustRun(t, "project", "list")
	if s := gitOut(t, p.site.Dir, "status", "--porcelain"); s != "" || project.CutShort(p.site.Dir) || !strings.Contains(readFile(t, p.second), "Keeps the loans.") {
		t.Fatalf("after git ended: %q", s)
	}
}

func TestChangeCutShortStandsWhenGitChangesLineEnds(t *testing.T) {
	p := newLinkPair(t)
	gitOut(t, p.site.Dir, "config", "core.autocrlf", "input")
	req := requestFile(t, map[string]any{"graph": graphNow(t), "name": "say", "text": "Why.", "undo": "cheap",
		"edits": []any{map[string]any{"op": "add", "node": "@d", "text": "One line.\r\nTwo.\r\n",
			"manifest": map[string]any{"kind": "decision", "name": "kept", "parent": p.graph.ID("app"), "about": []string{p.graph.ID("app")}}}}})
	killAt(t, true, "change", "apply", req)
	code, _, errw := run("project", "list")
	if code != ExitOK || project.CutShort(p.site.Dir) || strings.Contains(errw, "earlier change") {
		t.Fatalf("%d %s", code, errw)
	}
}

func TestChangeRecordsBeforeItWrites(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	was := readFile(t, p.second)
	forma := filepath.Join(p.site.Dir, ".forma")
	if err := os.MkdirAll(forma, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(forma, 0o500); err != nil { // no record can be written
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(forma, 0o755) })
	before := designState(t, p.site)
	if code, _, _ := run("change", "apply", req); code == ExitOK {
		t.Skip("this user writes in a read-only folder")
	}
	if readFile(t, p.second) != was || designState(t, p.site) != before {
		t.Fatal(designState(t, p.site))
	}
}

func TestChangeThatFailsPartWayIsPutBack(t *testing.T) {
	p := newLinkPair(t)
	req := p.intent("Keeps the loans.")
	req["edits"] = append(req["edits"].([]any), map[string]any{"op": "change", "node": p.graph.ID("linked"), "manifest": map[string]any{"intent": "Linked."}})
	file := requestFile(t, req)
	before, was := designState(t, p.site), readFile(t, p.linked)
	// linked is written, and then second cannot be.
	if err := os.Chmod(filepath.Dir(p.second), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(filepath.Dir(p.second), 0o755) })
	if code, _, _ := run("change", "apply", file); code == ExitOK {
		t.Skip("this user writes in a read-only folder")
	}
	if readFile(t, p.linked) != was || designState(t, p.site) != before || project.CutShort(p.site.Dir) {
		t.Fatalf("not put back:\n%s", designState(t, p.site))
	}
}

func TestChangeApplyAndRecoveryWaitForTheLock(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	before := designState(t, p.site)
	unlock, err := p.h.Lock()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "change", "apply", req)
	cmd.Env = append(os.Environ(), asForma+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		t.Fatal("apply did not wait for the lock")
	case <-time.After(2 * time.Second):
	}
	if designState(t, p.site) != before {
		t.Fatal("written under another's lock")
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// A reader puts back what was cut short before it reads, and leaves alone what
// another command is at work on.
func TestServeAndTheScreenShowNoHalfChange(t *testing.T) {
	p := newLinkPair(t)
	req := requestFile(t, p.intent("Keeps the loans."))
	before := designState(t, p.site)
	s := serveOf(t, p.site.Dir)
	for name, read := range map[string]func() int{
		"graph": func() int { return ask(s, "GET", "/api/graph", "").Code },
		"query": func() int { return ask(s, "GET", "/api/query/status", "").Code },
		"notes": func() int { return ask(s, "GET", "/api/notes", "").Code },
		"screen": func() int {
			if f := newFacts(p.h, p.site.ID); f.err != nil {
				return http.StatusServiceUnavailable
			} else if _, err := f.load(); err != nil {
				return http.StatusServiceUnavailable
			}
			return http.StatusOK
		},
	} {
		killAt(t, false, "change", "apply", req)
		unlock, err := p.h.Lock() // as while the change is being made
		if err != nil {
			t.Fatal(err)
		}
		half := designState(t, p.site)
		busy := make(chan int, 1)
		go func() { busy <- read() }()
		select {
		case code := <-busy:
			if code != http.StatusServiceUnavailable || designState(t, p.site) != half || !project.CutShort(p.site.Dir) {
				t.Fatalf("%s under another's lock: %d", name, code)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s waits for the lock", name)
		}
		unlock()
		if code := read(); code != http.StatusOK || project.CutShort(p.site.Dir) || designState(t, p.site) != before {
			t.Fatalf("%s: %d\n%s", name, code, designState(t, p.site))
		}
	}
}

func TestProposeAskedAgainCommitsNothingOfAPersons(t *testing.T) {
	p := newLinkPair(t)
	req := p.intent("Keeps the loans.")
	file := requestFile(t, req)
	a := change(t, ExitOK, "change", "propose", file)
	text := filepath.Join(p.site.Dir, "graph", a.Proposal, "text.md")
	replaceIn(t, text, "Says", "Half written")
	head := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	change(t, ExitOK, "change", "propose", file)
	if gitOut(t, p.site.Dir, "rev-parse", "HEAD") != head {
		t.Fatal("a person's edit was committed")
	}
}

func TestProposeTakesTheHashThatReadGave(t *testing.T) {
	p := newLinkPair(t)
	replaceIn(t, p.linked, `"name"`, `"intent": "Mine.", "name"`)
	if a := change(t, ExitOK, "change", "propose", requestFile(t, p.intent("Keeps the loans."))); a.Proposal == "" {
		t.Fatalf("%+v", a)
	}
}

func TestAnAddedDecisionSettlesItsQuestion(t *testing.T) {
	p := newLinkPair(t)
	var q askAnswer
	out := mustRun(t, "ask", "--commit", "--json", p.site.Dir, requestFile(t, map[string]any{"name": "how-long", "text": "How long are they kept?",
		"about": []string{p.graph.ID("second")}, "undo": "cheap", "options": []string{"a year", "for good"}}))
	if err := json.Unmarshal([]byte(out), &q); err != nil {
		t.Fatal(err)
	}
	a := change(t, ExitOK, "change", "apply", requestFile(t, map[string]any{"graph": graphNow(t), "name": "year", "text": "Answers it.", "undo": "cheap",
		"edits": []any{map[string]any{"op": "add", "node": "@d", "text": "For a year.\n", "manifest": map[string]any{"kind": "decision",
			"name": "kept-a-year", "parent": p.graph.ID("app"), "about": []string{p.graph.ID("second")}, "cites": []any{map[string]any{"ref": q.ID}}}}}}))
	if !a.Applied || !strings.Contains(readFile(t, filepath.Join(p.site.Dir, "graph", q.ID, "node.json")), `"answered"`) {
		t.Fatalf("%+v", a)
	}
}

func TestChangeAskedAgainAfterALaterChangeSaysItWasDone(t *testing.T) {
	p := newLinkPair(t)
	was := readFile(t, p.second)
	first := requestFile(t, p.intent("Keeps the loans."))
	a := change(t, ExitOK, "change", "apply", first)
	// The design is back where it was: the same request applies again.
	gitOut(t, p.site.Dir, "revert", "--no-edit", "HEAD")
	if readFile(t, p.second) != was {
		t.Fatal("not reverted")
	}
	again := change(t, ExitOK, "change", "apply", first)
	if !again.Applied || again.Before || again.Commit == a.Commit {
		t.Fatalf("after a revert: %+v", again)
	}
	change(t, ExitOK, "change", "apply", requestFile(t, p.intent("Keeps the books.")))
	head := gitOut(t, p.site.Dir, "rev-parse", "HEAD")
	done := change(t, ExitOK, "change", "apply", first)
	if !done.Applied || !done.Before || !done.ChangedSince || done.Commit != again.Commit || gitOut(t, p.site.Dir, "rev-parse", "HEAD") != head {
		t.Fatalf("after a later change: %+v", done)
	}
}

func TestChangeRefusesALinkedSpecsFolder(t *testing.T) {
	p := newLinkPair(t)
	outside := realDir(t)
	if err := os.Mkdir(filepath.Join(outside, "specs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(p.site.Dir, "generated")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, p.site)
	before := designState(t, p.site)
	req := p.intent("Keeps the loans.")
	req["specs"] = true
	no := change(t, ExitProblems, "change", "apply", requestFile(t, req))
	if no.Refused != refusedFiles || !strings.Contains(no.Why, "link") || designState(t, p.site) != before {
		t.Fatalf("%+v", no)
	}
	if left, err := os.ReadDir(filepath.Join(outside, "specs")); err != nil || len(left) != 0 {
		t.Fatal("written through the link", left, err)
	}
}

// A home that moved after a change was cut short still puts it back.
func TestRecoveryAfterTheHomeMoved(t *testing.T) {
	p := newLinkPair(t)
	before := designState(t, p.site)
	killAt(t, false, "change", "apply", requestFile(t, p.intent("Keeps the loans.")))
	home := filepath.Join(filepath.Dir(p.h.Dir), "moved")
	if err := os.Rename(p.h.Dir, home); err != nil {
		t.Fatal(err)
	}
	t.Setenv(project.HomeVariable, home)
	p.site.Dir = strings.Replace(p.site.Dir, p.h.Dir, home, 1)
	recovered(t, p.site, before)
}

// git commits after recovery looked at the last commit and before it took the
// files out of the index.
func TestRecoveryLeavesTheIndexAsACommitThatCameLate(t *testing.T) {
	p := newLinkPair(t)
	killAt(t, false, "change", "apply", requestFile(t, p.intent("Keeps the loans.")))
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	runWith(t, "rm", real+" -C \"$2\" commit -q -m late", "project", "list")
	if s := gitOut(t, p.site.Dir, "status", "--porcelain", "--untracked-files=all"); s != "" || project.CutShort(p.site.Dir) {
		t.Fatalf("left: %q", s)
	}
}

func TestRecoveryIsNotStoppedByASignal(t *testing.T) {
	p := newLinkPair(t)
	before := designState(t, p.site)
	killAt(t, false, "change", "apply", requestFile(t, p.intent("Keeps the loans.")))
	runWith(t, "rm", "kill -TERM $PPID; sleep 1", "project", "list")
	if project.CutShort(p.site.Dir) || designState(t, p.site) != before {
		t.Fatalf("stopped half way:\n%s", designState(t, p.site))
	}
}

func TestRecoveryOfEveryFolderWaitsForTheLock(t *testing.T) {
	p := newLinkPair(t)
	before := designState(t, p.site)
	killAt(t, false, "change", "apply", requestFile(t, p.intent("Keeps the loans.")))
	half := designState(t, p.site)
	unlock, err := p.h.Lock()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "project", "list")
	cmd.Env = append(os.Environ(), asForma+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
		t.Fatal("recovery did not wait for the lock")
	case <-time.After(2 * time.Second):
	}
	if designState(t, p.site) != half || !project.CutShort(p.site.Dir) {
		t.Fatal("put back under another's lock")
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	recovered(t, p.site, before)
}

// runWith runs forma as a process of its own, with a git that runs the shell
// line first where its arguments hold word.
func runWith(t *testing.T, word, first string, args ...string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	script := fmt.Sprintf("#!/bin/sh\nfor a in \"$@\"; do if [ \"$a\" = %s ]; then %s; fi; done\nexec %q \"$@\"\n", word, first, real)
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), asForma+"=1", "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// How it ends is not asked: a test looks at what it left.
	_, _ = cmd.CombinedOutput()
}

// Once a person deleted the mark, the home's record goes too.
func TestARecordWhoseMarkIsGoneIsDropped(t *testing.T) {
	p := newLinkPair(t)
	killAt(t, false, "change", "apply", requestFile(t, p.intent("Keeps the loans.")))
	if err := os.Remove(filepath.Join(p.site.Dir, ".forma", "change.json")); err != nil {
		t.Fatal(err)
	}
	half := designState(t, p.site)
	_, _, errw := run("project", "list")
	left, err := os.ReadDir(filepath.Join(p.h.Dir, "changes"))
	if errw != "" || err != nil || len(left) != 0 || designState(t, p.site) != half {
		t.Fatal(errw, err, left)
	}
}

// A change that starts while a page is being answered is not a failure of the
// server.
func TestServeAnswersBusyForAChangeThatStartsMidway(t *testing.T) {
	p := newLinkPair(t)
	s := serveOf(t, p.site.Dir)
	var unlock func()
	s.betweenReads = func() {
		if unlock != nil {
			return
		}
		var err error
		if unlock, err = p.h.Lock(); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(p.site.Dir, ".forma"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.site.Dir, ".forma", "change.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w := ask(s, "GET", "/api/graph", "")
	unlock()
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
