package arch

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/testutil"
)

func lib(name string, requires ...string) string {
	s := "node \"" + name + "\" kind=\"library\" {\n    pattern \"pure-library\" version=\"1\"\n    invariant \"x\"\n    exposes \"api\" { promise \"p\" }\n"
	for _, r := range requires {
		s += "    requires \"" + r + "\" { uses \"api\" }\n"
	}
	return s + "}\n"
}

func TestPlacementOwner(t *testing.T) {
	g, _ := build(t, map[string]string{"atlas.kdl": lib("root") + lib("a") + lib("ab") + lib("file")})
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{PlacementFile: strings.Join([]string{
		`place "root" "." language="go"`,
		`place "a" "x/a" language="go"`,
		`place "ab" "x/a/b/" language="go"`,
		`place "file" "x/a/f.go" language="ts"`,
	}, "\n") + "\n"})
	g.Dir = dir
	pl, problems, err := LoadPlacement(g)
	if err != nil || len(problems) != 0 {
		t.Fatalf("%v %v", problems, err)
	}
	for path, want := range map[string]string{
		"main.go": "root", "./": "root", "x/other.go": "root", "x/ax.go": "root",
		"x/a/g.go": "a", "x/a/": "a", "x/a/b/h.go": "ab", "x/a/b/": "ab", "x/a/f.go": "file", "x/a/f.go/": "a",
	} {
		got := ""
		if n := pl.Owner(path); n != nil {
			got = n.Path
		}
		if got != want {
			t.Errorf("Owner(%q) = %q, want %q", path, got, want)
		}
	}
}

// Each line a marker names is reported at that line, and nothing else is.
var placeMarker = regexp.MustCompile(`// VIOLATION ([a-z -]+)`)

func TestCheck3PlacementViolations(t *testing.T) {
	dir := "testdata/placement/graph"
	var want []string
	for _, name := range []string{"atlas.kdl", PlacementFile} {
		path := filepath.Join(dir, name)
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			if m := placeMarker.FindStringSubmatch(line); m != nil {
				for _, c := range strings.Fields(m[1]) {
					want = append(want, key(path, i+1, c))
				}
			}
		}
	}
	g, problems, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	pl, more, err := LoadPlacement(g)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range append(problems, more...) {
		if p.Loc.Line < 1 || p.Loc.Col < 1 {
			t.Errorf("no position: %v", p)
		}
		got = append(got, key(p.Loc.File, p.Loc.Line, p.Code))
	}
	sort.Strings(want)
	sort.Strings(got)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("problems differ\nwant:\n%s\ngot:\n%s", strings.Join(want, "\n"), strings.Join(got, "\n"))
	}
	for _, c := range []string{"unknown-reference", "wrong-kind", "duplicate-placement", "duplicate-path", "unknown-language",
		"unknown-property", "bad-path", "bad-value", "unknown-child", "no-placement"} {
		if !strings.Contains(strings.Join(want, "\n"), " "+c) {
			t.Errorf("the fixture plants no %s", c)
		}
	}
	// the lines with an error place nothing; the two valid ones and the last place
	var placed []string
	for _, p := range pl.Places {
		placed = append(placed, p.Node.Path)
	}
	if strings.Join(placed, " ") != "ledger report shop" {
		t.Errorf("placed %v", placed)
	}
}

// A warning never fails: no-placement is a warning, and without a placement
// file nothing is asked of the nodes.
func TestCheck3NoPlacementFile(t *testing.T) {
	g, _ := build(t, map[string]string{"atlas.kdl": lib("alpha")})
	if pl, problems, err := LoadPlacement(g); pl != nil || problems != nil || err != nil {
		t.Errorf("no file: %v %v %v", pl, problems, err)
	}
}

// placement.kdl is no system's file, and a system cannot take its name.
func TestPlacementFileIsNotASystemFile(t *testing.T) {
	root := project(t, map[string]string{"atlas.kdl": lib("alpha")}, "place \"alpha\" \"alpha/\" language=\"go\"\n", nil)
	_, problems, err := Load(filepath.Join(root, "graph"))
	if err != nil || has(problems, "unknown-system-file") || has(problems, "unknown-child") || len(codes(problems, intent.Error)) != 0 {
		t.Errorf("%v %v", problems, err)
	}
	_, problems = build(t, map[string]string{"atlas.kdl": "node \"placement\" kind=\"system\" {\n    invariant \"x\"\n    exposes \"r\" { promise \"p\" }\n}\n"})
	if !has(problems, "reserved-name") {
		t.Errorf("a system named placement: %v", problems)
	}
}

// A Go node is placed on a package folder: a Go import names a package, so a
// node placed on one file could never be the target of an import.
func TestPlacementGoFile(t *testing.T) {
	g, _ := build(t, map[string]string{"atlas.kdl": lib("pkg") + lib("one") + lib("two")})
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{PlacementFile: strings.Join([]string{
		`place "pkg" "x/pkg/" language="go"`,
		`place "one" "x/one/main.go" language="go"`,
		`place "two" "x/two.ts" language="ts"`,
	}, "\n") + "\n"})
	g.Dir = dir
	pl, problems, err := LoadPlacement(g)
	if err != nil {
		t.Fatal(err)
	}
	var errs []intent.Problem
	for _, p := range problems {
		if p.Severity == intent.Error {
			errs = append(errs, p)
		}
	}
	if len(errs) != 1 || errs[0].Code != "bad-path" || errs[0].Loc.Line != 2 || !strings.Contains(errs[0].Msg, "package folder") {
		t.Errorf("problems: %v", problems)
	}
	for _, p := range pl.Places {
		if p.Node.Path == "one" {
			t.Errorf("the line with the error is part of the placement")
		}
	}
}
