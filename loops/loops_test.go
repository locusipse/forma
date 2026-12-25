package loops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Centurion refuses a file that changes under an installed version, so what
// changes what a folder holds changes its versions.
func TestAVersionFollowsWhatItsWorkflowHolds(t *testing.T) {
	home := t.TempDir()
	first, err := Write(home, "/opt/one/forma")
	if err != nil {
		t.Fatal(err)
	}
	same, err := Write(home, "/opt/one/forma")
	if err != nil || same.Workflows[0] != first.Workflows[0] || same.Workflows[1] != first.Workflows[1] {
		t.Fatal(same, err)
	}
	moved, err := Write(home, `/opt/two "quoted"/forma`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range moved.Workflows {
		// The draft names no path, so its version stays.
		if changed := moved.Workflows[i].Version != first.Workflows[i].Version; changed != (i == 0) {
			t.Errorf("%s: %v then %v", moved.Workflows[i].Name, first.Workflows[i], moved.Workflows[i])
		}
	}
	script, err := os.ReadFile(filepath.Join(home, FolderName, "extract", "extract.lua"))
	if err != nil || !strings.Contains(string(script), `local FORMA = "/opt/two \"quoted\"/forma"`) {
		t.Fatal(err, "the program's path is not written as a string of Lua")
	}
	if _, err := Write(home, "forma"); err == nil {
		t.Error("a path that is not absolute was granted")
	}
}
