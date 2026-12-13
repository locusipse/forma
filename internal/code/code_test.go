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
