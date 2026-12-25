package loops

import (
	"os"
	"path/filepath"
	"slices"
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
	if err != nil || !slices.Equal(same.Workflows, first.Workflows) {
		t.Fatal(same, err)
	}
	moved, err := Write(home, `/opt/two "quoted"/forma`)
	if err != nil {
		t.Fatal(err)
	}
	for i := range moved.Workflows {
		// The draft names no path, so its version stays.
		if changed := moved.Workflows[i].Version != first.Workflows[i].Version; changed != (moved.Workflows[i].Name != draft) {
			t.Errorf("%s: %v then %v", moved.Workflows[i].Name, first.Workflows[i], moved.Workflows[i])
		}
	}
	script, err := os.ReadFile(filepath.Join(home, FolderName, "extract", "extract.lua"))
	if err != nil || !strings.Contains(string(script), `local FORMA = "/opt/two \"quoted\"/forma"`) {
		t.Fatal(err, "the program's path is not written as a string of Lua")
	}
	// Every mark of a script is filled in.
	scripts, err := filepath.Glob(filepath.Join(home, FolderName, "*", "*.lua"))
	if err != nil || len(scripts) != 4 {
		t.Fatal(scripts, err)
	}
	for _, file := range scripts {
		b, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(b), "--[[") || strings.Contains(string(b), "/REPLACE/") {
			t.Error(file, err, "holds a mark")
		}
	}
	if !strings.Contains(turnText(), "local function model_turn(") {
		t.Error("the turn's script has no turn between its marks")
	}
	if _, err := Write(home, "forma"); err == nil {
		t.Error("a path that is not absolute was granted")
	}
}
