package arch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/diag"
)

// LintPattern checks a pattern file: a KDL file with one top-level
// `pattern "<name>" version="<version>"` line, and inside it the purpose,
// the kind the pattern applies to, the skeleton, at least one rule and the
// paths of a good and a bad example, which are files beside it. A pattern
// may also set the starting class and flag of a node that follows it, and say
// where it came from with `from`.
//
//	pattern "retry-client" version="1" {
//	    purpose "..."
//	    kind "library"
//	    skeleton "..."
//	    rule "..."
//	    class "budget"
//	    flagged #true
//	    from "retry.Do @ 4c1e9b2"
//	    good "examples/good.go"
//	    bad "examples/bad.go"
//	}
//
// The paths are relative to the folder of the pattern file and stay inside
// it. The check reads no example and builds none: that belongs to whoever
// holds the library of patterns. The problems are sorted by line and column;
// the error is for a file that cannot be read.
func LintPattern(path string) ([]diag.Problem, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	p := &patternLint{file: path}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		var perr *kdl.Error
		if !errors.As(err, &perr) {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		p.err(diag.Loc{File: path, Line: perr.Pos.Line, Col: perr.Pos.Column}, "syntax", "%s (a pattern file is KDL version 2)", perr.Msg)
		return p.problems, nil
	}
	lines := kdl.Active(doc.Nodes)
	var pat *kdl.Node
	for _, n := range lines {
		if n.Name != "pattern" {
			p.err(at(path, n.Pos), "unknown-line", "a pattern file holds one pattern line, not %q", n.Name)
			continue
		}
		if pat != nil {
			p.err(at(path, n.Pos), "duplicate-pattern", "a pattern file holds one pattern")
			continue
		}
		pat = n
	}
	if pat == nil {
		p.err(diag.Loc{File: path, Line: 1, Col: 1}, "no-pattern-line", "the file has no pattern line: pattern \"<name>\" version=\"<version>\" { ... }")
		return p.problems, nil
	}
	p.pattern(pat)
	SortProblems(p.problems)
	return p.problems, nil
}

type patternLint struct {
	file     string
	problems []diag.Problem
}

func (p *patternLint) err(loc diag.Loc, code, format string, args ...any) {
	p.problems = append(p.problems, diag.Problem{Loc: loc, Severity: diag.Error, Code: code, Msg: fmt.Sprintf(format, args...)})
}

// The lines a pattern holds: how many times each may be written.
var patternLines = map[string]struct{ min, max int }{
	"purpose":  {1, 1},
	"kind":     {1, 1},
	"skeleton": {1, 1},
	"rule":     {1, -1},
	"class":    {0, 1},
	"flagged":  {0, 1},
	"from":     {0, 1},
	"good":     {1, 1},
	"bad":      {1, 1},
}

func (p *patternLint) pattern(pat *kdl.Node) {
	loc := at(p.file, pat.Pos)
	args := 0
	for _, e := range pat.Entries {
		if e.CommentedOut {
			continue
		}
		switch {
		case !e.IsProp:
			args++
			if args > 1 {
				p.err(at(p.file, e.Pos), "bad-value", "a pattern has one argument, its name")
			} else if e.Value.Kind != kdl.String || strings.TrimSpace(e.Value.Str()) == "" {
				p.err(at(p.file, e.Pos), "missing-name", "a pattern's name is one non-empty string")
			}
		case e.Key == "version":
			if e.Value.Kind != kdl.String || strings.TrimSpace(e.Value.Str()) == "" {
				p.err(at(p.file, e.Pos), "missing-version", "version is a non-empty string")
			}
		default:
			p.err(at(p.file, e.Pos), "unknown-property", "a pattern has the property version, not %q", e.Key)
		}
	}
	if args == 0 {
		p.err(loc, "missing-name", "a pattern needs its name as a string")
	}
	if entry(pat, "version") == nil {
		p.err(loc, "missing-version", "a pattern needs version=")
	}
	count := map[string]int{}
	for _, ch := range kdl.Active(pat.ChildNodes()) {
		spec, known := patternLines[ch.Name]
		if !known {
			p.err(at(p.file, ch.Pos), "unknown-line", "a pattern does not hold %q", ch.Name)
			continue
		}
		count[ch.Name]++
		if spec.max > 0 && count[ch.Name] > spec.max {
			p.err(at(p.file, ch.Pos), "duplicate-line", "a pattern has one %s line", ch.Name)
			continue
		}
		p.line(ch)
	}
	for _, name := range []string{"purpose", "kind", "skeleton", "rule", "good", "bad"} {
		if count[name] == 0 {
			p.err(loc, "missing-"+name, "a pattern needs a %s line", name)
		}
	}
}

// line checks the arguments of one line of a pattern.
func (p *patternLint) line(ch *kdl.Node) {
	loc := at(p.file, ch.Pos)
	var args []kdl.Value
	for _, e := range ch.Entries {
		if e.CommentedOut {
			continue
		}
		if e.IsProp {
			p.err(at(p.file, e.Pos), "unknown-property", "%s takes no property, not %q", ch.Name, e.Key)
			continue
		}
		args = append(args, e.Value)
	}
	if len(args) != 1 {
		p.err(loc, "bad-value", "%s takes one value", ch.Name)
		return
	}
	v := args[0]
	if ch.Name == "flagged" {
		if v.Kind != kdl.Bool {
			p.err(loc, "bad-value", "flagged is #true or #false")
		}
		return
	}
	if v.Kind != kdl.String || strings.TrimSpace(v.Str()) == "" {
		p.err(loc, "bad-value", "%s is a non-empty string", ch.Name)
		return
	}
	switch ch.Name {
	case "kind":
		if fam, ok := FamilyOf(v.Str()); !ok || fam == FamilyRecord || fam == FamilyProduct {
			p.err(loc, "unknown-kind", "%q is not a kind a pattern applies to (one of %s)", v.Str(), strings.Join(patternKinds(), ", "))
		}
	case "class":
		if !contains(propsOf("service")["class"].enum, v.Str()) {
			p.err(loc, "bad-value", "class is one of %s", strings.Join(propsOf("service")["class"].enum, ", "))
		}
	case "good", "bad":
		p.example(loc, ch.Name, v.Str())
	}
}

// patternKinds lists the kinds a pattern may apply to: every kind but a
// record and the product.
func patternKinds() []string {
	var out []string
	for _, k := range kinds {
		if k.Family != FamilyRecord && k.Family != FamilyProduct {
			out = append(out, k.Name)
		}
	}
	return out
}

// example checks that the path of an example is inside the pattern's folder
// and names a file there.
func (p *patternLint) example(loc diag.Loc, which, rel string) {
	clean := filepath.Clean(filepath.FromSlash(rel))
	if filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		p.err(loc, "example-outside", "the %s example %q must be a path inside the folder of the pattern file", which, rel)
		return
	}
	info, err := os.Stat(filepath.Join(filepath.Dir(p.file), clean))
	switch {
	case err != nil:
		p.err(loc, "missing-example", "the %s example %q does not exist beside the pattern file", which, rel)
	case !info.Mode().IsRegular():
		p.err(loc, "missing-example", "the %s example %q is not a file", which, rel)
	}
}
