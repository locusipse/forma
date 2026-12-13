package validate_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/project"
)

func load(t *testing.T, dir string) (*project.Project, []intent.Problem) {
	t.Helper()
	p, err := project.Find(project.Args{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	problems, err := p.Load()
	if err != nil {
		t.Fatal(err)
	}
	return p, problems
}

// TestTicTacToe is acceptance check C1: the worked example of the design,
// its map, its features and both targets, passes with nothing to report.
func TestTicTacToe(t *testing.T) {
	_, problems := load(t, "../../examples/intent-maps/tic-tac-toe")
	for _, p := range problems {
		t.Errorf("unexpected: %s", p)
	}
}

var marker = regexp.MustCompile(`// VIOLATION ([a-z-]+)`)

// TestViolations is acceptance check C2. Each line of the fixture marked
// VIOLATION <code> must be reported with that code, at that file and line,
// and nothing else may be reported.
func TestViolations(t *testing.T) {
	dir := "testdata/violations"
	var want []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for line := 1; sc.Scan(); line++ {
			if m := marker.FindStringSubmatch(sc.Text()); m != nil {
				want = append(want, fmt.Sprintf("%s:%d %s", path, line, m[1]))
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != 9 {
		t.Fatalf("the fixture should plant the nine violations of C2, and plants %d", len(want))
	}
	p, problems := load(t, dir)
	var got []string
	for _, pr := range problems {
		if pr.Severity != intent.Error {
			continue
		}
		if pr.Loc.Line < 1 || pr.Loc.Col < 1 {
			t.Errorf("no position: %s", pr)
		}
		got = append(got, fmt.Sprintf("%s:%d %s", pr.Loc.File, pr.Loc.Line, pr.Code))
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	parked := p.Systems[0].Parked()
	if len(parked) != 1 || parked[0].Name != "share-link" || parked[0].Loc.Line != 22 {
		t.Errorf("the parked feature is not listed with its place: %+v", parked)
	}
}

// TestRules covers the rules C2 does not name, one small map each.
func TestRules(t *testing.T) {
	base := `system "s" {
    levels "low" "high"
    term "t"
    resource "clock"
    domain "a" level="low" {
        depends "clock"
        exposes "a.api" { op "go" { takes "t"; }; }
    }
    domain "b" level="high" { uses "a"; }
}
`
	cases := []struct {
		name, extra, code string
	}{
		{"needs a missing feature", `feature "f" { in "b"; needs "nope"; }`, "missing-feature"},
		{"needs cycle", `feature "f" { in "b"; needs "g"; }` + "\n" + `feature "g" { in "b"; needs "f"; }`, "needs-cycle"},
		{"call written badly", `feature "f" { in "b"; calls "go"; }`, "unknown-operation"},
		{"feature in no domain", `feature "f" { in "zz"; }`, "unknown-domain"},
		{"feature with no in", `feature "f" { intent "x"; }`, "feature-domain"},
		{"quality without limit", `feature "f" { in "b"; quality "fast" id="f.q1" measure="ms"; }`, "quality-incomplete"},
		{"touches unconnected", `feature "f" { in "a"; touches "b"; }`, "undeclared-uses"},
		{"rule at an untouched domain", `feature "f" { in "b"; accept "x" id="f.1" at="a"; }`, "rule-at"},
		{"frozen unknown", `feature "f" { in "b"; frozen "nope.api"; }`, "unknown-interface"},
		{"priority", `feature "f" { in "b"; accept "x" id="f.1" priority="could"; }`, "priority"},
		{"property", `feature "f" { in "b"; accept "x" id="f.1" colour="red"; }`, "unknown-property"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			os.WriteFile(filepath.Join(dir, "map.kdl"), []byte(base), 0o644)
			os.WriteFile(filepath.Join(dir, "features.kdl"), []byte(tc.extra+"\n"), 0o644)
			_, problems := load(t, dir)
			found := false
			for _, p := range problems {
				found = found || p.Code == tc.code
			}
			if !found {
				t.Errorf("no %s problem; got %v", tc.code, problems)
			}
		})
	}
	t.Run("clean base", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "map.kdl"), []byte(base), 0o644)
		if _, problems := load(t, dir); len(problems) != 0 {
			t.Errorf("unexpected: %v", problems)
		}
	})
	t.Run("unused resource and syntax", func(t *testing.T) {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "map.kdl"), []byte(strings.Replace(base, `depends "clock"`, "", 1)), 0o644)
		os.WriteFile(filepath.Join(dir, "bad.kdl"), []byte("feature \"x\" {\n  in \"b\"\n"), 0o644)
		_, problems := load(t, dir)
		codes := map[string]bool{}
		for _, p := range problems {
			codes[p.Code] = true
		}
		if !codes["unused-resource"] || !codes["syntax"] {
			t.Errorf("got %v", problems)
		}
	})
}

func TestDomainCycle(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "map.kdl"), []byte(`system "s" {
    domain "a" { uses "b"; }
    domain "b" { uses "a"; }
}
`), 0o644)
	_, problems := load(t, dir)
	if len(problems) != 1 || problems[0].Code != "uses-cycle" {
		t.Errorf("got %v", problems)
	}
}
