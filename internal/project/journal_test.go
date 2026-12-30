package project

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// planted writes a record that this home holds as its own for the folder, with
// the one file that recovering it would delete.
func planted(t *testing.T, h Home, dir, file, content string) {
	t.Helper()
	files := []map[string]any{{"path": file, "before": nil, "after": base64.StdEncoding.EncodeToString([]byte(content))}}
	for at, v := range map[string]map[string]any{
		h.changeFile(dir): {"id": "own", "folder": h.folderKey(dir), "files": files},
		filepath.Join(dir, filepath.FromSlash(journalPath)): {"change": "own", "files": files},
	} {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// Whatever a record says, nothing outside the graph and the specs is written or
// removed.
func TestRecoveryStaysInTheDesign(t *testing.T) {
	const content = "kept\n"
	root := t.TempDir()
	write := func(at string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return at
	}
	for name, c := range map[string]struct {
		path string
		// file makes what is at the path and returns what must stay.
		file func(dir, outside string) string
	}{
		"absolute": {"/graph/x", func(dir, _ string) string { return write(filepath.Join(dir, "graph", "x")) }},
		"dot dot":  {"graph/../../outside/x", func(_, outside string) string { return write(filepath.Join(outside, "x")) }},
		"a link in the middle": {"graph/out/x", func(dir, outside string) string {
			os.Symlink(outside, filepath.Join(dir, "graph", "out"))
			return write(filepath.Join(outside, "x"))
		}},
		"a link as the last part": {"graph/x", func(dir, outside string) string {
			os.Symlink(write(filepath.Join(outside, "x")), filepath.Join(dir, "graph", "x"))
			return filepath.Join(dir, "graph", "x")
		}},
		"inside .git":           {".git/description", func(dir, _ string) string { return write(filepath.Join(dir, ".git", "description")) }},
		"inside .git, by a way": {"graph/../.git/description", func(dir, _ string) string { return write(filepath.Join(dir, ".git", "description")) }},
		"beside the design":     {"notes.txt", func(dir, _ string) string { return write(filepath.Join(dir, "notes.txt")) }},
	} {
		t.Run(name, func(t *testing.T) {
			h := Home{Dir: filepath.Join(root, t.Name(), "home")}
			dir, outside := filepath.Join(root, t.Name(), "folder"), filepath.Join(root, t.Name(), "outside")
			for _, d := range []string{filepath.Join(dir, "graph"), outside} {
				if err := os.MkdirAll(d, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
				t.Fatal(err, string(out))
			}
			stays := c.file(dir, outside)
			planted(t, h, dir, c.path, content)
			_, err := h.Recover(dir)
			if _, gone := os.Lstat(stays); gone != nil {
				t.Fatal("removed: ", stays)
			}
			if !errors.Is(err, ErrCutShort) || !CutShort(dir) {
				t.Fatalf("not refused and left: %v", err)
			}
		})
	}
}
