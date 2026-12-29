package project

import (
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
