package project

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGitThatCannotBeRunIsNotCalledAFolderThatIsNoRepository(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	_, uncommitted := Uncommitted(dir, "graph")
	_, head := (&Provider{Project: Project{Dir: dir}}).Head()
	for name, err := range map[string]error{
		"uncommitted": uncommitted,
		"head":        head,
		"ready":       readyToCommit(dir, "project.json"),
	} {
		if err == nil || !strings.Contains(err.Error(), "git cannot be run") ||
			strings.Contains(err.Error(), "not a git repository") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGitThatStartsAndFailsIsQuoted(t *testing.T) {
	for name, c := range map[string]struct{ script, words string }{
		"no developer tools": {`echo "xcrun: error: invalid active developer path" >&2; exit 1`, "xcrun: error: invalid active developer path"},
		"dubious ownership":  {`echo "fatal: detected dubious ownership in repository" >&2; exit 128`, "detected dubious ownership"},
		"not found":          {`exit 127`, "exit status 127"},
		"killed":             {`kill -9 $$`, "signal: killed"},
	} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\n"+c.script+"\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			saysGitFailed(t, t.TempDir(), c.words)
		})
	}
	t.Run("broken config", func(t *testing.T) {
		dir := t.TempDir()
		runGit(t, dir, "init", "-q")
		if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[core\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		saysGitFailed(t, dir, "bad config")
	})
}

func saysGitFailed(t *testing.T, dir, words string) {
	t.Helper()
	_, err := Uncommitted(dir, "graph")
	if err == nil || !strings.Contains(err.Error(), "git failed") || !strings.Contains(err.Error(), words) ||
		strings.Contains(err.Error(), "of its own") {
		t.Errorf("%v", err)
	}
}

func TestAFolderThatIsNoRepositoryOfItsOwnIsStillCalledThat(t *testing.T) {
	around := t.TempDir()
	runGit(t, around, "init", "-q")
	inside := filepath.Join(around, "inside")
	if err := os.Mkdir(inside, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, dir := range map[string]string{"plain": t.TempDir(), "inside another": inside} {
		if _, err := Uncommitted(dir, "graph"); err == nil || !strings.Contains(err.Error(), "not a git repository of its own") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := GitCommand(dir, args...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
