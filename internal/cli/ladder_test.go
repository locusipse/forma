package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/partition"
	"github.com/locusipse/forma/internal/project"
)

// The test ladder: each rung validates with nothing to report, is in fmt's
// layout, partitions into units whose needs come first, and projects into
// both shipped shapes.
func TestLadder(t *testing.T) {
	rungs := []struct {
		name, target string
		units        int
		want         []string // units that must be in the partition
	}{
		{"tic-tac-toe", "terminal-c", 6, []string{"board", "place-mark", "keyboard-pick"}},
		{"boggle", "terminal-c", 7, []string{"dictionary", "check-word", "type-word"}},
		{"minesweeper", "web", 11, []string{"minefield", "lay-mines/minefield", "cascade/minefield", "right-click-flag"}},
		{"chess", "go", 16, []string{"board", "piece-moves", "castling/board", "legal-moves", "resign"}},
	}
	for _, r := range rungs {
		t.Run(r.name, func(t *testing.T) {
			src := filepath.Join("../../examples/intent-maps", r.name)
			dir := t.TempDir()
			copyTree(t, src, dir)
			if code, out, _ := run("validate", dir); code != ExitOK || !strings.Contains(out, "0 errors, ") || hasOtherWarning(out) {
				t.Fatalf("validate: exit %d\n%s", code, out)
			}
			if r.name != "tic-tac-toe" { // the design's example is kept as written
				if code, out, _ := run("fmt", "--check", dir); code != ExitOK {
					t.Errorf("not in fmt's layout:\n%s", out)
				}
			}
			if code, out, errw := run("partition", dir, "--for", r.target); code != ExitOK {
				t.Fatalf("partition: exit %d\n%s%s", code, out, errw)
			}
			p, _, err := partition.Read(filepath.Join(dir, "partition", r.target+".kdl"))
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Units) != r.units {
				t.Errorf("%d units, want %d", len(p.Units), r.units)
			}
			seen := map[string]bool{}
			for _, u := range p.Units {
				for _, n := range u.Needs {
					if !seen[n] {
						t.Errorf("unit %s needs %s, which comes after it", u.Name, n)
					}
				}
				seen[u.Name] = true
			}
			for _, w := range r.want {
				if !seen[w] {
					t.Errorf("no unit %s", w)
				}
			}
			// every operation a feature calls is implemented by a unit
			ps, err := project.Find(project.Args{Dir: dir})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ps.Load(); err != nil {
				t.Fatal(err)
			}
			s := ps.Systems[0]
			implemented := map[string]bool{}
			for _, u := range p.Units {
				for _, op := range u.Implements {
					implemented[op] = true
				}
			}
			for _, f := range append(append(s.Map.Features[:0:0], s.Map.Features...), s.Target(r.target).Features...) {
				if f.Parked {
					continue
				}
				for _, c := range f.Calls {
					dom := strings.SplitN(c.Name, ".", 2)[0]
					hasFeature := false
					for _, g := range s.Map.Features {
						if !g.Parked && g.In.Name == dom {
							hasFeature = true
						}
					}
					if !hasFeature && !implemented[c.Name] {
						t.Errorf("%s calls %s, which no unit implements", f.Name, c.Name)
					}
				}
			}
			for _, shape := range []string{"spec-kit", "openspec"} {
				if code, out, errw := run("project", dir, "--for", r.target, "--shape", shape); code != ExitOK {
					t.Errorf("project %s: exit %d\n%s%s", shape, code, out, errw)
				}
			}
			specs, _ := filepath.Glob(filepath.Join(dir, "specs", r.target, "spec-kit", "*", "spec.md"))
			if len(specs) != r.units {
				t.Errorf("%d Spec Kit specs, want %d", len(specs), r.units)
			}
		})
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// hasOtherWarning reports whether validate's output holds a warning other
// than unimplemented-operation (P-188): the rungs that no feature of a
// domain implements an operation for still warn about it, and nothing else.
func hasOtherWarning(out string) bool {
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, ": warning: ") && !strings.Contains(line, "[unimplemented-operation]") {
			return true
		}
	}
	return false
}
