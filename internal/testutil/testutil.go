// Package testutil loads the fixtures the packages' tests share.
package testutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/project"
)

// Example is the tic-tac-toe fixture, from a package folder under internal/.
const Example = "../../examples/intent-maps/tic-tac-toe"

// System loads a system's folder and fails the test if it does not
// validate; warnings do not fail it.
func System(t *testing.T, dir string) *project.System {
	t.Helper()
	p, err := project.Find(project.Args{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, pr := range problems {
		if pr.Severity == intent.Error {
			t.Fatalf("the fixture does not validate: %v", problems)
		}
	}
	return p.Systems[0]
}

// Copy copies a folder into a new temporary one and returns its path.
func Copy(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		to := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(to, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(to, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// Write writes files, by path relative to dir.
func Write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, data := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
