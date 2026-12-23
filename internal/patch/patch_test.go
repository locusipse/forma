package patch

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func apply(t *testing.T, diff []byte, before map[string][]byte) map[string][]byte {
	t.Helper()
	files, err := Parse(diff)
	if err != nil {
		t.Fatalf("parse: %v\n%s", err, diff)
	}
	after := map[string][]byte{}
	for p, b := range before {
		after[p] = b
	}
	for _, f := range files {
		now, has := before[f.Path]
		b, keep, err := f.Apply(now, has)
		if err != nil {
			t.Fatalf("apply: %v\n%s", err, diff)
		}
		if delete(after, f.Path); keep {
			after[f.Path] = b
		}
	}
	return after
}

func same(a, b map[string][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for p := range a {
		if other, ok := b[p]; !ok || !bytes.Equal(a[p], other) {
			return false
		}
	}
	return true
}

// texts makes a file and a changed copy of it, with few distinct lines so that
// they repeat.
func texts(r *rand.Rand) (a, b []byte) {
	words := []string{"{\n", "}\n", "  \"a\": 1,\n", "\n", "\r\n", "caf\u00e9\n", "-\n", "+\n", "\\ no\n", "@@ -1 +1 @@\n", "--- a/x\n"}
	var old, now []string
	for i := r.Intn(40); i > 0; i-- {
		old = append(old, words[r.Intn(len(words))])
	}
	for _, l := range old {
		switch r.Intn(8) {
		case 0:
		case 1:
			now = append(now, l, words[r.Intn(len(words))])
		default:
			now = append(now, l)
		}
	}
	a, b = []byte(strings.Join(old, "")), []byte(strings.Join(now, ""))
	if r.Intn(3) == 0 {
		a = append(a, "end"...)
	}
	if r.Intn(3) == 0 {
		b = append(b, "end"...)
	}
	return a, b
}

func TestAChangeAppliesToWhatItWasMadeFrom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 3000; i++ {
		before, after := map[string][]byte{}, map[string][]byte{}
		for n := 0; n < 3; n++ {
			p := fmt.Sprintf("N-%d/a file.md", n)
			a, b := texts(r)
			if r.Intn(5) > 0 {
				before[p] = a
			}
			if r.Intn(5) > 0 {
				after[p] = b
			}
		}
		diff, err := Diff(before, after)
		if err != nil {
			t.Fatal(err)
		}
		got := apply(t, diff, before)
		if !same(got, after) {
			t.Fatalf("case %d: got %q, want %q\n%s", i, got, after, diff)
		}
		// what is already changed stays as it is
		if again := apply(t, diff, after); !same(again, after) {
			t.Fatalf("case %d: applied twice it gives %q", i, again)
		}
	}
}

// Git reads the change as the program does, so a person can use it with git.
func TestGitAppliesTheChange(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	r := rand.New(rand.NewSource(2))
	before, after := map[string][]byte{}, map[string][]byte{}
	for n := 0; n < 60; n++ {
		p := fmt.Sprintf("N-%02d/a file.md", n)
		a, b := texts(r)
		if n%6 != 0 {
			before[p] = a
		}
		if n%7 != 0 {
			after[p] = b
		}
	}
	before["empty/gone.md"], after["empty/new.md"] = nil, nil
	diff, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for p, b := range before {
		file := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(git, "-c", "core.autocrlf=false", "apply", "--whitespace=nowarn", "-")
	cmd.Dir, cmd.Stdin = dir, bytes.NewReader(diff)
	cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git apply: %v\n%s", err, out)
	}
	got := map[string][]byte{}
	if err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		got[filepath.ToSlash(rel)], err = os.ReadFile(p)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !same(got, after) {
		t.Error("git gives other files")
	}
}

func TestAFileThatMovedOnIsRefused(t *testing.T) {
	diff, err := Diff(map[string][]byte{"a": []byte("1\n2\n"), "gone": []byte("x\n")}, map[string][]byte{"a": []byte("1\n3\n"), "new": []byte("y\n")})
	if err != nil {
		t.Fatal(err)
	}
	files, err := Parse(diff)
	if err != nil || len(files) != 3 {
		t.Fatalf("%v %v", files, err)
	}
	for _, c := range []struct {
		file int
		now  string
		has  bool
	}{{0, "1\n2\n\n", true}, {0, "", false}, {1, "z\n", true}, {2, "z\n", true}} {
		if _, _, err := files[c.file].Apply([]byte(c.now), c.has); !errors.Is(err, ErrMoved) {
			t.Errorf("%s with %q: %v", files[c.file].Path, c.now, err)
		}
	}
}

func TestDiffRefusals(t *testing.T) {
	for p, text := range map[string]string{"../a": "x", "/a": "x", "a/../b": "x", "a\nb": "x", `a"b`: "x", "a": "\xff", "b": "\x00"} {
		if _, err := Diff(nil, map[string][]byte{p: []byte(text)}); err == nil {
			t.Errorf("%q with %q is taken", p, text)
		}
	}
	if diff, err := Diff(map[string][]byte{"a": []byte("x")}, map[string][]byte{"a": []byte("x")}); err != nil || len(diff) != 0 {
		t.Errorf("no change gives %q, %v", diff, err)
	}
}

// Whatever is altered in a change, it is refused or does the same.
func TestAnAlteredChangeIsNotAppliedOtherwise(t *testing.T) {
	before := map[string][]byte{"N-1/node.json": []byte("a\nb\nc\nd\ne\nf\n"), "N-2/text.md": []byte("x\n")}
	after := map[string][]byte{"N-1/node.json": []byte("a\nb\nC\nd\ne\nf\ng\n"), "N-3/text.md": []byte("y")}
	diff, err := Diff(before, after)
	if err != nil {
		t.Fatal(err)
	}
	whole, _ := Parse(diff)
	for i := range diff {
		for _, change := range [][]byte{append(append([]byte{}, diff[:i]...), diff[i+1:]...), append(append(append([]byte{}, diff[:i]...), 'q'), diff[i:]...)} {
			files, err := Parse(change)
			if err != nil {
				continue
			}
			for _, f := range files {
				for _, w := range whole {
					if f.Path != w.Path || f.Before != w.Before || f.After != w.After {
						continue // it names other files, which Apply looks for
					}
					now, has := before[f.Path]
					if b, keep, err := f.Apply(now, has); err == nil && keep && !reflect.DeepEqual(b, after[f.Path]) {
						t.Fatalf("byte %d: %s became %q", i, f.Path, b)
					}
				}
			}
		}
	}
}
