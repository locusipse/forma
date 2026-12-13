package boundary_test

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/boundary"
	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/testutil"
)

const tree = "testdata/ttt-c"

var marker = regexp.MustCompile(`VIOLATION ([a-z-]+)`)

// expected reads the VIOLATION markers of a tree as file:line [code].
func expected(t *testing.T, root string) []string {
	var out []string
	filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if d.IsDir() {
			return nil
		}
		f, _ := os.Open(path)
		defer f.Close()
		sc := bufio.NewScanner(f)
		for line := 1; sc.Scan(); line++ {
			if m := marker.FindStringSubmatch(sc.Text()); m != nil {
				out = append(out, fmt.Sprintf("%s:%d [%s]", filepath.ToSlash(path), line, m[1]))
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestUndeclaredImports(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	target := s.Target("terminal-c")
	tr, err := code.Scan(tree, code.C)
	if err != nil {
		t.Fatal(err)
	}
	res := boundary.Check(s.Map, target, tr, nil)
	var got []string
	for _, f := range res.Findings {
		got = append(got, fmt.Sprintf("%s:%d [%s]", f.Loc.File, f.Loc.Line, f.Code))
	}
	sort.Strings(got)
	want := expected(t, tree)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	edges := map[string]bool{}
	for _, e := range res.Edges {
		edges[fmt.Sprintf("%s->%s %v", e.From, e.To, e.Declared)] = true
	}
	for _, e := range []string{"rules->board true", "ui->rules true", "ui->board false", "board->(terms) true"} {
		if !edges[e] {
			t.Errorf("no edge %s in %v", e, res.Edges)
		}
	}
	if len(res.Frozen) != 1 || res.Frozen["rules.api"] == "" {
		t.Errorf("frozen surfaces: %v", res.Frozen)
	}
}

func TestFrozenSurface(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	target := s.Target("terminal-c")
	dir := testutil.Copy(t, tree)
	scan := func() *boundary.Result {
		tr, err := code.Scan(dir, code.C)
		if err != nil {
			t.Fatal(err)
		}
		return boundary.Check(s.Map, target, tr, nil)
	}
	snap := scan().Frozen
	path := filepath.Join(t.TempDir(), "frozen.kdl")
	os.WriteFile(path, boundary.EncodeSnapshot("terminal-c", snap), 0o644)
	read, err := boundary.ReadSnapshot(path)
	if err != nil || read["rules.api"] != snap["rules.api"] {
		t.Fatalf("snapshot round trip: %v %v", read, err)
	}
	frozen := func(snap map[string]string) int {
		tr, _ := code.Scan(dir, code.C)
		n := 0
		for _, f := range boundary.Check(s.Map, target, tr, snap).Findings {
			if f.Code == "frozen-changed" {
				n++
			}
		}
		return n
	}
	// a comment and a body change keep the surface
	h := filepath.Join(dir, "src/rules/rules.h")
	b, _ := os.ReadFile(h)
	os.WriteFile(h, []byte(strings.Replace(string(b), "int rules_place", "/* place a mark */\nint   rules_place", 1)), 0o644)
	os.WriteFile(filepath.Join(dir, "src/rules/rules.c"), []byte("#include \"rules.h\"\nint rules_place(board *b, int cell) { return cell + 1; }\n"), 0o644)
	if n := frozen(read); n != 0 {
		t.Errorf("a comment and a body change were reported as a frozen change")
	}
	os.WriteFile(h, []byte(strings.Replace(string(b), "int cell);", "int cell, int who);", 1)), 0o644)
	if n := frozen(read); n != 1 {
		t.Errorf("a changed signature in a frozen interface: %d findings, want 1", n)
	}
	// the board's surface is not frozen
	bh := filepath.Join(dir, "src/board/board.h")
	bb, _ := os.ReadFile(bh)
	os.WriteFile(h, b, 0o644)
	os.WriteFile(bh, []byte(strings.Replace(string(bb), "void board_clear(board *b);", "void board_clear(board *b);\nint board_full(const board *b);", 1)), 0o644)
	if n := frozen(read); n != 0 {
		t.Errorf("a change to a domain that is not frozen was reported")
	}
}
