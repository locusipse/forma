// Package code reads a source tree for what the boundary check, the
// diagram's overlay and extract need: the files of each language, the
// imports or includes in each, and each file's public surface.
//
// One reader per language: C and C++ (quoted includes), TypeScript and
// JavaScript (relative imports), and Go (import paths under the module).
package code

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Lang is a source language the readers know.
type Lang string

const (
	C  Lang = "c"
	TS Lang = "ts"
	Go Lang = "go"
)

// ForLanguage maps a target's language to a reader. ok is false for a
// language with no reader yet.
func ForLanguage(language string) (Lang, bool) {
	switch strings.ToLower(language) {
	case "c", "c++", "cpp", "c17", "c11", "c99":
		return C, true
	case "typescript", "javascript", "ts", "js":
		return TS, true
	case "go", "golang":
		return Go, true
	}
	return "", false
}

func (l Lang) owns(path string) bool {
	switch l {
	case C:
		return hasExt(path, ".c", ".h", ".cc", ".cpp", ".cxx", ".hpp", ".hh")
	case TS:
		return hasExt(path, ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs") && !strings.HasSuffix(path, ".d.ts")
	case Go:
		return hasExt(path, ".go")
	}
	return false
}

func hasExt(path string, exts ...string) bool {
	for _, e := range exts {
		if strings.HasSuffix(path, e) {
			return true
		}
	}
	return false
}

// Import is one import or include, resolved to a file or folder in the
// tree when it points into it.
type Import struct {
	File   string // the importing file, relative to the root
	Line   int
	Col    int
	Spec   string // as written
	Target string // relative to the root; "" when outside the tree
}

// Tree is a scanned source tree.
type Tree struct {
	Root    string
	Lang    Lang
	Files   []string // relative to Root, sorted
	Imports []Import
	module  string
}

// Scan reads every file of the language under root.
func Scan(root string, lang Lang) (*Tree, error) {
	t := &Tree{Root: root, Lang: lang}
	if lang == Go {
		if b, err := os.ReadFile(filepath.Join(root, "go.mod")); err == nil {
			if m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(b); m != nil {
				t.module = string(m[1])
			}
		}
	}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "build" || name == "dist") {
				return filepath.SkipDir
			}
			return nil
		}
		if lang.owns(path) {
			rel, _ := filepath.Rel(root, path)
			t.Files = append(t.Files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan %s: %w", root, err)
	}
	sort.Strings(t.Files)
	files := map[string]bool{}
	for _, f := range t.Files {
		files[f] = true
	}
	for _, f := range t.Files {
		imps, err := t.imports(f, files)
		if err != nil {
			return nil, err
		}
		t.Imports = append(t.Imports, imps...)
	}
	return t, nil
}

var (
	cInclude  = regexp.MustCompile(`^\s*#\s*include\s*"([^"]+)"`)
	tsImport  = regexp.MustCompile(`(?:\bfrom\s*|\bimport\s*\(?\s*|\brequire\s*\(\s*)["']([^"']+)["']`)
	tsExports = regexp.MustCompile(`^\s*export\s`)
)

func (t *Tree) imports(rel string, files map[string]bool) ([]Import, error) {
	path := filepath.Join(t.Root, rel)
	if t.Lang == Go {
		return t.goImports(rel)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Import
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for line := 1; sc.Scan(); line++ {
		text := sc.Text()
		switch t.Lang {
		case C:
			if m := cInclude.FindStringSubmatchIndex(text); m != nil {
				spec := text[m[2]:m[3]]
				out = append(out, Import{File: rel, Line: line, Col: m[2] + 1, Spec: spec, Target: t.resolveC(rel, spec, files)})
			}
		case TS:
			for _, m := range tsImport.FindAllStringSubmatchIndex(text, -1) {
				spec := text[m[2]:m[3]]
				if !strings.HasPrefix(spec, ".") {
					continue // a package, outside the tree
				}
				out = append(out, Import{File: rel, Line: line, Col: m[2] + 1, Spec: spec, Target: t.resolveTS(rel, spec, files)})
			}
		}
	}
	return out, sc.Err()
}

// resolveC finds a quoted include beside the including file, then from
// the root.
func (t *Tree) resolveC(from, spec string, files map[string]bool) string {
	for _, base := range []string{filepath.Dir(from), "."} {
		p := filepath.ToSlash(filepath.Clean(filepath.Join(base, spec)))
		if files[p] {
			return p
		}
	}
	return ""
}

func (t *Tree) resolveTS(from, spec string, files map[string]bool) string {
	p := filepath.ToSlash(filepath.Clean(filepath.Join(filepath.Dir(from), spec)))
	for _, cand := range []string{p, p + ".ts", p + ".tsx", p + ".js", p + "/index.ts", p + "/index.js"} {
		if files[cand] {
			return cand
		}
	}
	if strings.HasSuffix(p, ".js") {
		if q := strings.TrimSuffix(p, ".js") + ".ts"; files[q] {
			return q
		}
	}
	return ""
}

func (t *Tree) goImports(rel string) ([]Import, error) {
	if strings.HasSuffix(rel, "_test.go") {
		return nil, nil // a test may import what its package may not
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, filepath.Join(t.Root, rel), nil, parser.ImportsOnly)
	if err != nil {
		return nil, nil // not Go the reader can parse: no imports
	}
	var out []Import
	for _, imp := range f.Imports {
		spec := strings.Trim(imp.Path.Value, `"`)
		pos := fset.Position(imp.Path.Pos())
		target := ""
		if t.module != "" && (spec == t.module || strings.HasPrefix(spec, t.module+"/")) {
			target = strings.TrimPrefix(strings.TrimPrefix(spec, t.module), "/")
			if target == "" {
				target = "."
			}
			target += "/"
		}
		out = append(out, Import{File: rel, Line: pos.Line, Col: pos.Column, Spec: spec, Target: target})
	}
	return out, nil
}

// Surface returns the public surface of the files under dir, normalized:
// headers for C, exported declarations for TypeScript and Go. Comments and
// spacing are dropped, so only a change to the surface changes it.
func (t *Tree) Surface(dir string) string {
	dir = strings.TrimSuffix(filepath.ToSlash(dir), "/") + "/"
	var b strings.Builder
	for _, f := range t.Files {
		if !strings.HasPrefix(f, dir) {
			continue
		}
		path := filepath.Join(t.Root, f)
		switch t.Lang {
		case C:
			if hasExt(f, ".h", ".hpp", ".hh") {
				src, _ := os.ReadFile(path)
				fmt.Fprintf(&b, "%s\n%s\n", f, normalizeC(string(src)))
			}
		case TS:
			src, _ := os.ReadFile(path)
			for _, line := range strings.Split(string(src), "\n") {
				if tsExports.MatchString(line) {
					fmt.Fprintf(&b, "%s: %s\n", f, strings.Join(strings.Fields(line), " "))
				}
			}
		case Go:
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			fmt.Fprintf(&b, "%s", goSurface(path))
		}
	}
	return b.String()
}

var (
	cBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cLineComment  = regexp.MustCompile(`//[^\n]*`)
)

func normalizeC(src string) string {
	src = cBlockComment.ReplaceAllString(src, " ")
	src = cLineComment.ReplaceAllString(src, " ")
	return strings.Join(strings.Fields(src), " ")
}

func goSurface(path string) string {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, 0)
	if err != nil {
		return ""
	}
	var out []string
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			if d.Name.IsExported() {
				recv := ""
				if d.Recv != nil && len(d.Recv.List) > 0 {
					recv = exprString(d.Recv.List[0].Type) + "."
				}
				out = append(out, "func "+recv+d.Name.Name+typeString(d.Type))
			}
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					if s.Name.IsExported() {
						out = append(out, "type "+s.Name.Name+" "+exprString(s.Type))
					}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						if n.IsExported() {
							out = append(out, d.Tok.String()+" "+n.Name)
						}
					}
				}
			}
		}
	}
	sort.Strings(out)
	return f.Name.Name + ": " + strings.Join(out, "; ") + "\n"
}

func exprString(e ast.Expr) string {
	var b strings.Builder
	ast.Inspect(e, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Ident:
			b.WriteString(n.Name + " ")
		case *ast.StarExpr:
			b.WriteString("*")
		}
		return true
	})
	return strings.TrimSpace(b.String())
}

func typeString(f *ast.FuncType) string {
	return "(" + exprString(f) + ")"
}
