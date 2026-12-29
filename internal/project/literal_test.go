package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A file's name is not a pattern: committing it takes no other file.
func TestCommitTakesANameAsItIs(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	run := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=P", "-c", "user.email=p@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatal(args, err, string(out))
		}
		return string(out)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	run("config", "user.name", "P")
	run("config", "user.email", "p@example.com")
	for _, name := range []string{"a*.md", "ab.md", "[q].md", "q.md"} {
		write(name, "one\n")
	}
	run("add", ".")
	run("commit", "-qm", "start")
	for _, name := range []string{"a*.md", "ab.md", "[q].md", "q.md"} {
		write(name, "two\n")
	}
	if err := CommitFiles(dir, "mine", "a*.md", "[q].md"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Fields(run("show", "--format=", "--name-only", "HEAD")); strings.Join(got, " ") != "[q].md a*.md" {
		t.Errorf("committed %v", got)
	}
}
