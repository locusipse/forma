package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/locusipse/forma/internal/project"
	"github.com/locusipse/forma/loops"
)

// extractProject is a project of one repository, of the fixture of extract.
func extractProject(t *testing.T) (project.Project, string) {
	t.Helper()
	h, _ := projectSetup(t)
	code := filepath.Join(realDir(t), "orders")
	if err := os.CopyFS(code, os.DirFS("../../loops/extract/testdata/fixture/orders")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, code, "init", "-q")
	gitIn(t, code, "add", "-A")
	gitIn(t, code, "commit", "-qm", "fixture")
	p, err := h.Create(code, "demo", "")
	if err != nil {
		t.Fatal(err)
	}
	return p, code
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return string(out)
}

// extractStep runs one step and reads its answer.
func extractStep(t *testing.T, input string, args ...string) map[string]any {
	t.Helper()
	old := stdin
	stdin = strings.NewReader(input)
	defer func() { stdin = old }()
	code, out, errs := run(append([]string{"extract-step"}, args...)...)
	if code != ExitOK {
		t.Fatalf("extract-step %v: exit %d: %s", args, code, errs)
	}
	var answer map[string]any
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("extract-step %v: %v: %s", args, err, out)
	}
	return answer
}

// atlasInput is what check and apply read: a reply with one system.
func atlasInput(t *testing.T, id, repository, path string) string {
	t.Helper()
	given := extractStep(t, "", "task", id, "--step", "atlas")
	in, err := json.Marshal(map[string]any{"graph": given["graph"], "revisions": given["revisions"], "reply": map[string]any{
		"nodes": []any{map[string]any{"name": "shop", "kind": "system", "intent": "Keeps orders.",
			"code": []any{map[string]any{"repository": repository, "path": path}}}},
		"questions": []any{map[string]any{"about": "shop", "question": "Is it sold?", "options": []any{"Yes.", "No."}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(in)
}

func commits(t *testing.T, dir string) int {
	return len(strings.Fields(gitIn(t, dir, "log", "--format=%h")))
}

func TestExtractStepsAddNothingUntilApplyAndApplyOnce(t *testing.T) {
	p, code := extractProject(t)
	in := atlasInput(t, p.ID, "orders", "store")
	before := gitIn(t, p.Dir, "rev-parse", "HEAD")
	plan := extractStep(t, in, "check", p.ID, "--step", "atlas")
	if !strings.Contains(plan["summary"].(string), "+ shop (system): Keeps orders.") {
		t.Fatalf("summary: %v", plan["summary"])
	}
	if status := gitIn(t, p.Dir, "status", "--porcelain"); status != "" || gitIn(t, p.Dir, "rev-parse", "HEAD") != before {
		t.Fatalf("check wrote the graph: %q", status)
	}
	made := extractStep(t, in, "apply", p.ID, "--step", "atlas")
	if made["applied"] == nil {
		t.Fatalf("apply: %v", made)
	}
	if status := gitIn(t, p.Dir, "status", "--porcelain"); status != "" || commits(t, p.Dir) != 2 {
		t.Fatalf("after apply: %q, %d commits", status, commits(t, p.Dir))
	}
	again := extractStep(t, in, "apply", p.ID, "--step", "atlas")
	// A command that was cut off is run again, and answers as the first one did.
	if !reflect.DeepEqual(again, made) || commits(t, p.Dir) != 2 {
		t.Fatalf("applied twice: %v", again)
	}
	if status := gitIn(t, code, "status", "--porcelain", "--ignored"); status != "" {
		t.Fatalf("written into the repository: %q", status)
	}
	if exit, _, errs := run("lint", p.Dir); exit != ExitOK {
		t.Fatalf("lint: %s", errs)
	}
}

func TestExtractStepRefusals(t *testing.T) {
	p, code := extractProject(t)
	refused := func(answer map[string]any, why, says string) {
		t.Helper()
		if answer["refused"] != why || !strings.Contains(answer["why"].(string), says) {
			t.Fatalf("got %v, want %s: %s", answer, why, says)
		}
	}
	for path, says := range map[string]string{"api": "orders:api is not in the facts", "../till": "is not in the facts"} {
		refused(extractStep(t, atlasInput(t, p.ID, "orders", path), "check", p.ID, "--step", "atlas"), "reply", says)
	}
	refused(extractStep(t, atlasInput(t, p.ID, "bank", ""), "apply", p.ID, "--step", "atlas"), "reply", "no repository")

	in := atlasInput(t, p.ID, "orders", "")
	if err := os.WriteFile(filepath.Join(code, "new"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, code, "add", "new")
	gitIn(t, code, "commit", "-qm", "more")
	refused(extractStep(t, in, "apply", p.ID, "--step", "atlas"), "code-changed", "orders is now at")

	// A person's change to the graph that is not committed is never committed by extract.
	nodes, err := filepath.Glob(filepath.Join(p.Dir, "graph", "PROD-*", "background.md"))
	if err != nil || len(nodes) != 1 {
		t.Fatal(nodes, err)
	}
	in = atlasInput(t, p.ID, "orders", "")
	if err := os.WriteFile(nodes[0], []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refused(extractStep(t, "", "facts", p.ID), "uncommitted", "not committed")
	refused(extractStep(t, in, "apply", p.ID, "--step", "atlas"), "uncommitted", "not committed")
	gitIn(t, p.Dir, "commit", "-qam", "mine")
	refused(extractStep(t, in, "apply", p.ID, "--step", "atlas"), "graph-changed", "changed")
}

func TestExtractTaskIsKeptInItsBudget(t *testing.T) {
	p, _ := extractProject(t)
	given := extractStep(t, "", "task", p.ID, "--step", "atlas", "--max-bytes", "1500")
	if task, _ := given["task"].(string); task == "" || len(task) > 1500 {
		t.Fatalf("a task of %d bytes: %v", len(task), given)
	}
	refused := extractStep(t, "", "task", p.ID, "--step", "atlas", "--max-bytes", "200")
	if refused["refused"] != "too-large" || !strings.Contains(refused["why"].(string), "200") {
		t.Fatalf("a task that cannot fit: %v", refused)
	}
	facts := extractStep(t, "", "facts", p.ID, "--max-bytes", "200")
	if why, _ := facts["too_large"].(string); !strings.Contains(why, "200") {
		t.Fatalf("facts: %v", facts)
	}
}

func TestWorkflowFolderIsTheSameForEveryRun(t *testing.T) {
	projectSetup(t)
	var wg sync.WaitGroup
	answers := make([]string, 4)
	for i := range answers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, answers[i], _ = run("workflows", "--json")
		}()
	}
	wg.Wait()
	var folder loops.Folder
	if err := json.Unmarshal([]byte(answers[0]), &folder); err != nil {
		t.Fatal(err, answers[0])
	}
	for _, a := range answers {
		if a != answers[0] {
			t.Fatalf("two runs differ: %s\n%s", a, answers[0])
		}
	}
	if folder.Workflows[0].Name != "forma/extract" || !strings.HasSuffix(folder.Path, "/workflows") {
		t.Fatalf("folder: %+v", folder)
	}
	for _, file := range []string{"extract/extract.lua", "extract/bundle.json", "extract-draft/bundle.json"} {
		b, err := os.ReadFile(filepath.Join(folder.Path, file))
		if err != nil || strings.Contains(string(b), "/REPLACE/") {
			t.Fatalf("%s: %v: %s", file, err, b)
		}
		if strings.HasSuffix(file, ".json") && !json.Valid(b) {
			t.Fatalf("%s is not JSON", file)
		}
	}
}
