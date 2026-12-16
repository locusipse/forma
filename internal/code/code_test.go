package code_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/testutil"
)

func imports(tr *code.Tree) string {
	var out []string
	for _, i := range tr.Imports {
		out = append(out, fmt.Sprintf("%s:%d %s=%s", i.File, i.Line, i.Spec, i.Target))
	}
	return strings.Join(out, "\n")
}

func TestTypeScript(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"src/ui/view.tsx":      "import React from 'react';\nimport { place } from \"../rules/index.js\";\nconst x = await import('../board/board');\n",
		"src/rules/index.ts":   "export function place(cell: number): boolean { return true }\nexport type Cell = number;\nconst hidden = 1;\n",
		"src/board/board.ts":   "export const size = 9;\n",
		"src/board/board.d.ts": "export declare const size: number;\n",
	})
	tr, err := code.Scan(dir, code.TS)
	if err != nil {
		t.Fatal(err)
	}
	want := "src/ui/view.tsx:2 ../rules/index.js=src/rules/index.ts\nsrc/ui/view.tsx:3 ../board/board=src/board/board.ts"
	if got := imports(tr); got != want {
		t.Errorf("imports:\n%s\nwant:\n%s", got, want)
	}
	if s := tr.Surface("src/rules"); !strings.Contains(s, "export function place") || strings.Contains(s, "hidden") {
		t.Errorf("surface: %q", s)
	}
}

func TestGo(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"go.mod":          "module example.com/game\n\ngo 1.22\n",
		"rules/rules.go":  "package rules\n\nimport (\n\t\"fmt\"\n\t\"example.com/game/board\"\n)\n\n// Place places.\nfunc Place(b *board.Board, cell int) error { return fmt.Errorf(\"x\") }\n\nfunc hidden() {}\n",
		"rules/x_test.go": "package rules\n\nimport \"example.com/game/ui\"\n",
		"board/board.go":  "package board\n\ntype Board struct{ cells [9]int }\n",
	})
	tr, err := code.Scan(dir, code.Go)
	if err != nil {
		t.Fatal(err)
	}
	want := "rules/rules.go:4 fmt=\nrules/rules.go:5 example.com/game/board=board/"
	if got := imports(tr); got != want {
		t.Errorf("imports:\n%s\nwant:\n%s", got, want)
	}
	s := tr.Surface("rules")
	if !strings.Contains(s, "func Place") || strings.Contains(s, "hidden") {
		t.Errorf("surface: %q", s)
	}
	testutil.Write(t, dir, map[string]string{"rules/rules.go": "package rules\n\nimport \"example.com/game/board\"\n\n// Place places a mark; a new comment and body.\nfunc Place(b *board.Board, cell int) error { return nil }\n"})
	if s2 := tr.Surface("rules"); s2 != s {
		t.Errorf("a comment and body change moved the surface:\n%s\n%s", s, s2)
	}
}

func TestForLanguage(t *testing.T) {
	for lang, want := range map[string]code.Lang{"C": code.C, "C++": code.C, "TypeScript": code.TS, "Go": code.Go} {
		if got, ok := code.ForLanguage(lang); !ok || got != want {
			t.Errorf("%s: %v %v", lang, got, ok)
		}
	}
	if _, ok := code.ForLanguage("Rust"); ok {
		t.Errorf("Rust has no reader")
	}
}

func TestCppModules(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"src/store/store.cppm": "module;\n#include <string>\nexport module app.store;\nimport std;\n// export int hidden();\nexport int put(int k);\nexport namespace s {\n  int get(int k);\n}\nint local();\n",
		"src/store/store.cpp":  "module app.store;\nint put(int k) { return k; }\n",
		"src/store/part.cppm":  "export module app.store:part;\nexport int part();\n",
		"src/store/inner.cppm": "module app.store;\nimport :part;\n",
		"src/ui/ui.cpp":        "import app.store;\nimport \"../store/legacy.h\";\nimport other.lib;\n",
		"src/store/legacy.h":   "int legacy();\n",
	})
	tr, err := code.Scan(dir, code.C)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, im := range tr.Imports {
		got[im.File+" "+im.Spec] = im.Target
	}
	want := map[string]string{
		"src/store/store.cpp app.store":       "src/store/store.cppm",
		"src/store/inner.cppm :part":          "src/store/part.cppm",
		"src/ui/ui.cpp app.store":             "src/store/store.cppm",
		"src/ui/ui.cpp \"../store/legacy.h\"": "src/store/legacy.h",
		"src/ui/ui.cpp other.lib":             "",
	}
	for k, v := range want {
		if g, ok := got[k]; !ok || g != v {
			t.Errorf("%s: got %q (present %v), want %q", k, g, ok, v)
		}
	}
	surface := tr.Surface("src/store")
	for _, s := range []string{"export int put(int k);", "export namespace s { int get(int k); }", "export int part();"} {
		if !strings.Contains(surface, s) {
			t.Errorf("surface lacks %q:\n%s", s, surface)
		}
	}
	if strings.Contains(surface, "hidden") || strings.Contains(surface, "local") {
		t.Errorf("surface holds non-exported lines:\n%s", surface)
	}
}

// A go.mod above the root, no higher than the limit, resolves Go imports to
// paths relative to the root.
func TestGoModuleAboveRoot(t *testing.T) {
	dir := t.TempDir()
	testutil.Write(t, dir, map[string]string{
		"go.mod":         "module example.test/m\n",
		"src/a/a.go":     "package a\n\nimport (\n\t\"example.test/m/src/b\"\n\t\"example.test/m/other\"\n\t\"fmt\"\n)\n",
		"src/b/b.go":     "package b\n",
		"other/other.go": "package other\n",
	})
	tr, err := code.ScanWithin(dir+"/src", dir, code.Go)
	if err != nil {
		t.Fatal(err)
	}
	want := "a/a.go:4 example.test/m/src/b=b/\na/a.go:5 example.test/m/other=../other/\na/a.go:6 fmt="
	if tr.Module() != "example.test/m" || imports(tr) != want {
		t.Errorf("module %q, imports:\n%s", tr.Module(), imports(tr))
	}
	// the go.mod is out of reach when the limit is the root
	tr, err = code.ScanWithin(dir+"/src", dir+"/src", code.Go)
	if err != nil || tr.Module() != "" {
		t.Errorf("limit at the root: %q %v", tr.Module(), err)
	}
}
