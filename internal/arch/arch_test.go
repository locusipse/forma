package arch

import (
	"path/filepath"
	"sort"
	"testing"

	"github.com/locusipse/forma/internal/diag"
)

func codes(problems []diag.Problem, sev diag.Severity) []string {
	var out []string
	for _, p := range problems {
		if p.Severity == sev {
			out = append(out, p.Code)
		}
	}
	sort.Strings(out)
	return out
}

func has(problems []diag.Problem, code string) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
}

// The examples are graphs of node folders that lint with no error and no
// warning.
func TestExampleGraphsLint(t *testing.T) {
	for _, name := range []string{"lending-desk", "game-engine"} {
		t.Run(name, func(t *testing.T) {
			dir, err := Dir(filepath.Join("..", "..", "examples", "graph", name))
			if err != nil {
				t.Fatal(err)
			}
			g, problems, err := Load(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(problems) != 0 {
				t.Errorf("problems:\n%s", messages(problems))
			}
			if len(g.Nodes) == 0 {
				t.Error("no node")
			}
			if _, more, err := LoadPlacement(g, nil); err != nil || len(more) != 0 {
				t.Errorf("placement: %v %v", messages(more), err)
			}
		})
	}
}

// The example pattern is a folder with a manifest, its prose and its two
// examples.
func TestExamplePatternLints(t *testing.T) {
	m, problems, err := ReadPatternFolder(filepath.Join("..", "..", "examples", "patterns", "bounded-lookup"))
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) != 0 || m == nil || m.Name != "bounded-lookup" {
		t.Errorf("%+v\n%s", m, messages(problems))
	}
}
