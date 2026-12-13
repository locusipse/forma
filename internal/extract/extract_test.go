package extract_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/extract"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/testutil"
)

func TestDraft(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"src/a/a.h": "#include \"../b/b.h\"\n",
		"src/b/b.h": "#include \"../c/c.h\"\n",
		"src/c/c.h": "#include \"../d/d.h\"\n",
		"src/d/d.h": "#include \"../c/c.h\"\n",
		"src/e/e.c": "#include \"../c/c.h\"\n",
		"main.c":    "#include \"src/a/a.h\"\n",
	})
	tr, err := code.Scan(dir, code.C)
	if err != nil {
		t.Fatal(err)
	}
	d := extract.Run("demo", tr, nil, "src", extract.ByFolder)
	levels := map[string]int{}
	for _, dm := range d.Domains {
		levels[dm.Name] = dm.Level
	}
	want := map[string]int{"c": 0, "d": 0, "b": 1, "e": 1, "a": 2}
	for n, l := range want {
		if levels[n] != l {
			t.Errorf("level of %s: %d, want %d (%v)", n, levels[n], l, levels)
		}
	}
	if len(d.Cycles) != 1 || strings.Join(d.Cycles[0], " ") != "c d" {
		t.Errorf("cycles: %v", d.Cycles)
	}
	if d.Unplaced != 0 { // main.c is outside src/
		t.Errorf("unplaced: %d", d.Unplaced)
	}
	// the draft parses as a map, carries the draft marker, and validation
	// sees the cycle
	p := filepath.Join(t.TempDir(), "map.kdl")
	os.WriteFile(p, d.Encode("src"), 0o644)
	m, problems, err := intent.LoadMap([]string{p})
	if err != nil {
		t.Fatal(err)
	}
	if len(problems) > 0 {
		t.Errorf("the draft does not load cleanly: %v", problems)
	}
	if m.Draft == nil || m.System.Domain("a") == nil || !m.System.Domain("a").UsesDomain("b") {
		t.Errorf("draft: %+v", m.System)
	}
	if !strings.Contains(string(d.Encode("src")), "Finding: c, d import each other") {
		t.Errorf("the cycle is not written as a finding")
	}
}

func TestByLayout(t *testing.T) {
	tr, err := code.Scan("../boundary/testdata/ttt-c", code.C)
	if err != nil {
		t.Fatal(err)
	}
	d := extract.Run("ttt", tr, map[string]string{"board": "src/board/", "rules": "src/rules/", "ui": "src/ui/"}, "", extract.ByFolder)
	var got []string
	for _, dm := range d.Domains {
		got = append(got, dm.Name+":"+strings.Join(dm.Uses, ","))
	}
	if strings.Join(got, " ") != "board: rules:board ui:board,rules" {
		t.Errorf("domains: %v", got)
	}
	if d.Unplaced != 1 { // src/terms/terms.h
		t.Errorf("unplaced: %d", d.Unplaced)
	}
}

func TestByFile(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"src/app.tsx":     "import { load } from './data';\nimport { fmt } from './fmt';\n",
		"src/data.ts":     "import { fmt } from './fmt';\n",
		"src/fmt.ts":      "export const fmt = 1;\n",
		"src/lib/deep.ts": "export const d = 1;\n",
		"tools/build.ts":  "export {};\n",
	})
	tr, err := code.Scan(dir, code.TS)
	if err != nil {
		t.Fatal(err)
	}
	d := extract.Run("flat", tr, nil, "src", extract.ByFile)
	levels := map[string]int{}
	for _, dm := range d.Domains {
		levels[dm.Name] = dm.Level
	}
	want := map[string]int{"fmt": 0, "data": 1, "app": 2}
	if len(levels) != len(want) {
		t.Errorf("domains: %v", levels)
	}
	for n, l := range want {
		if got, ok := levels[n]; !ok || got != l {
			t.Errorf("level of %s: %d, want %d", n, got, l)
		}
	}
	if d.Unplaced != 1 { // src/lib/deep.ts; tools/ is outside src
		t.Errorf("unplaced: %d", d.Unplaced)
	}
	if out := d.Layout(); !strings.Contains(out, `domain "app" path="src/app.tsx"`) {
		t.Errorf("layout:\n%s", out)
	}
}
