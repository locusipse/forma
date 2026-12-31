package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// otherCase is the folder by its other spelling, on a disk that ignores letter
// case; elsewhere there is none and the test is skipped.
func otherCase(t *testing.T, dir string) string {
	t.Helper()
	other := filepath.Join(filepath.Dir(dir), strings.ToUpper(filepath.Base(dir)))
	if a, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	} else if b, err := os.Stat(other); err != nil || !os.SameFile(a, b) {
		t.Skip("this disk tells letter case apart")
	}
	return other
}

// A change that was cut short is ended however its folder is spelled: the
// record that says how is found by the folder, not by the text of its path.
func TestAChangeIsEndedUnderAnotherSpellingOfItsFolder(t *testing.T) {
	root := t.TempDir()
	h := Home{Dir: filepath.Join(root, "home")}
	dir := filepath.Join(root, "work")
	if err := os.MkdirAll(filepath.Join(dir, "graph"), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	other := otherCase(t, dir)
	planted(t, h, dir, "graph/x", "new\n")
	if _, err := h.Recover(other); err != nil {
		t.Fatal(err)
	}
	if CutShort(dir) {
		t.Fatal("the change has not ended")
	}
}

// Canonical takes each name as its folder lists it, also where the file system
// takes another form of the same letters.
func TestCanonicalIsTheNameTheFolderLists(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for listed, given := range map[string]string{"Work": "WORK", "caf\u00e9": "cafe\u0301"} {
		dir := filepath.Join(root, listed, "In")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(root, given, "In")
		if _, err := os.Stat(other); err != nil {
			continue // this file system tells the two apart
		}
		if got := Canonical(other); got != dir {
			t.Errorf("%q: got %q, want %q", other, got, dir)
		}
	}
}
