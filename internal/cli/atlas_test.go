package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The atlas fixture: two systems, a game that requires an engine. It
// validates as a project, each system partitions and projects with the
// atlas, and a call into the engine carries the engine's signature.
func TestAtlas(t *testing.T) {
	dir := t.TempDir()
	copyTree(t, "../../examples/intent-maps/desktop", dir)
	if code, out, _ := run("validate", dir); code != ExitOK || !strings.Contains(out, "0 errors, 5 warnings, 0 parked features in 7 files") || hasOtherWarning(out) {
		t.Fatalf("validate: exit %d\n%s", code, out)
	}
	if code, out, _ := run("fmt", "--check", dir); code != ExitOK {
		t.Errorf("not in fmt's layout:\n%s", out)
	}
	game, atlas := filepath.Join(dir, "game"), filepath.Join(dir, "atlas.kdl")
	// alone, the game's calls into the engine cannot be checked
	if code, out, _ := run("validate", game); code != ExitOK || strings.Count(out, "[unchecked-call]") != 3 || !strings.Contains(out, "[unchecked-requires]") {
		t.Errorf("validate without the atlas: exit %d\n%s", code, out)
	}
	if code, out, errw := run("partition", dir); code != ExitUsage && code != ExitProblems || !strings.Contains(errw, "one system") {
		t.Errorf("partition of the whole project: exit %d\n%s%s", code, out, errw)
	}
	if code, out, errw := run("partition", game, "--atlas", atlas); code != ExitOK || !strings.Contains(out, "4 units for target desktop") {
		t.Fatalf("partition: exit %d\n%s%s", code, out, errw)
	}
	if code, out, errw := run("project", game, "--atlas", atlas, "--shape", "spec-kit"); code != ExitOK {
		t.Fatalf("project: exit %d\n%s%s", code, out, errw)
	}
	spec, err := os.ReadFile(filepath.Join(game, "specs", "desktop", "spec-kit", "draw-board", "spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"`engine.draw`, system engine's renderer.draw: takes shape", "`engine.present`, system engine's renderer.present: gives frame"} {
		if !strings.Contains(string(spec), want) {
			t.Errorf("draw-board's spec lacks %q", want)
		}
	}
	if code, out, errw := run("partition", filepath.Join(dir, "engine"), "--atlas", atlas); code != ExitOK || !strings.Contains(out, "2 units") {
		t.Errorf("partition engine: exit %d\n%s%s", code, out, errw)
	}
}

// Each rule the atlas adds, broken once.
func TestAtlasViolations(t *testing.T) {
	cases := []struct {
		name, file, old, new, want string
	}{
		{"undeclared requires", "atlas.kdl", "        requires \"engine\"\n", "", "[undeclared-requires]"},
		{"not exported", "game/targets/desktop.kdl", `"engine.present"`, `"engine.swap"`, "[not-exported]"},
		{"unknown system", "atlas.kdl", `requires "engine"`, `requires "audio"`, "[unknown-system]"},
		{"missing system", "atlas.kdl", `system "engine" at="engine/"`, "system \"engine\" at=\"engine/\"\n    system \"audio\" at=\"audio/\"", "[missing-system]"},
		{"call without requires", "game/targets/desktop.kdl", `    requires "engine" target="vulkan-sdl3"` + "\n", "", "[unknown-operation]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			copyTree(t, "../../examples/intent-maps/desktop", dir)
			path := filepath.Join(dir, c.file)
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(b), c.old) {
				t.Fatalf("%s lacks %q", c.file, c.old)
			}
			if err := os.WriteFile(path, []byte(strings.Replace(string(b), c.old, c.new, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
			if code, out, _ := run("validate", dir); code != ExitProblems || !strings.Contains(out, c.want) {
				t.Errorf("validate: exit %d, want %s\n%s", code, c.want, out)
			}
		})
	}
}
