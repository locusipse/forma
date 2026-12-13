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
	"github.com/locusipse/forma/internal/intent"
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

func TestLayoutFiles(t *testing.T) {
	tgt := &intent.Target{TermsPath: "src/types.ts"}
	for d, p := range map[string]string{"app": "src/app.tsx", "data": "src/data.ts", "lib": "src/lib/", "deep": "src/lib/deep"} {
		tgt.Placements = append(tgt.Placements, intent.Placement{Domain: intent.Ref{Name: d}, Path: p})
	}
	l := boundary.NewLayout(tgt)
	for file, want := range map[string]string{
		"src/app.tsx":       "app",
		"src/app.tsx.bak":   "",
		"src/data.ts":       "data",
		"src/types.ts":      boundary.TermsDomain,
		"src/lib/x.ts":      "lib",
		"src/lib/deep/y.ts": "deep",
		"src/library/z.ts":  "",
		"src/other.ts":      "",
	} {
		if got := l.Domain(file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

func TestUnits(t *testing.T) {
	dir := testutil.Copy(t, testutil.Example)
	testutil.Write(t, dir, map[string]string{"targets/split.kdl": `target "split" {
    unit "browser" language="TypeScript" {
        runtime "a single page in the browser"
        domain "ui" path="web/src/ui/"
    }
    unit "server" language="Go" {
        runtime "one HTTP service"
        domain "rules" path="internal/rules/"
        domain "board" path="internal/board/"
    }
    crossing from="ui" to="rules" transport="HTTP with JSON"
}
`})
	s := testutil.System(t, dir)
	src := t.TempDir()
	testutil.Write(t, src, map[string]string{
		"go.mod":                   "module example.com/ttt\n",
		"internal/board/board.go":  "package board\n\nfunc New() {}\n",
		"internal/rules/rules.go":  "package rules\n\nimport _ \"example.com/ttt/internal/board\"\n",
		"web/src/ui/ui.ts":         "import { view } from './view';\nimport { place } from '../../../internal/rules/client';\n",
		"web/src/ui/view.ts":       "export const view = 1;\n",
		"internal/rules/client.ts": "export const place = 1;\n",
	})
	tr, err := code.Scan(src, code.TS, code.Go)
	if err != nil {
		t.Fatal(err)
	}
	res := boundary.Check(s.Map, s.Target("split"), tr, nil)
	var got []string
	for _, f := range res.Findings {
		got = append(got, fmt.Sprintf("%s:%d [%s] %s", filepath.Base(f.Loc.File), f.Loc.Line, f.Code, f.Msg))
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "ui.ts:2 [cross-unit-import]") || !strings.Contains(got[0], "HTTP with JSON") {
		t.Errorf("findings:\n%s", strings.Join(got, "\n"))
	}
	edges := map[string]bool{}
	for _, e := range res.Edges {
		edges[fmt.Sprintf("%s->%s %v", e.From, e.To, e.Declared)] = true
	}
	if !edges["rules->board true"] || !edges["ui->rules false"] {
		t.Errorf("edges: %v", res.Edges)
	}
}

// A frozen interface whose domain has no code yet is not recorded, so the
// first build into it is not reported as a change; once recorded, emptying
// the domain is a change.
func TestFrozenSurfaceNotYetBuilt(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	target := s.Target("terminal-c")
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{"src/board/board.h": "void board_clear(void);\n"})
	tr, err := code.Scan(dir, code.C)
	if err != nil {
		t.Fatal(err)
	}
	if res := boundary.Check(s.Map, target, tr, nil); len(res.Frozen) != 0 {
		t.Errorf("an empty domain's surface was recorded: %v", res.Frozen)
	}
	testutil.Write(t, dir, map[string]string{"src/rules/rules.h": "int rules_place(int cell);\n"})
	tr, _ = code.Scan(dir, code.C)
	res := boundary.Check(s.Map, target, tr, nil)
	if res.Frozen["rules.api"] == "" || len(res.Findings) != 0 {
		t.Fatalf("first build: frozen %v, findings %v", res.Frozen, res.Findings)
	}
	os.Remove(filepath.Join(dir, "src/rules/rules.h"))
	tr, _ = code.Scan(dir, code.C)
	if res := boundary.Check(s.Map, target, tr, res.Frozen); len(res.Findings) != 1 || res.Findings[0].Code != "frozen-changed" {
		t.Errorf("emptying a recorded frozen domain: %v", res.Findings)
	}
}
