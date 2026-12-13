// Package shape reads a spec shape: a folder holding a manifest,
// shape.kdl, the templates it names and prose.md, which describes the
// prose a model writes for each model slot.
package shape

import (
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/digest"
	"github.com/locusipse/forma/internal/intent"
)

// Required are the slots every shape must have: what every spec carries,
// whatever its layout.
var Required = []string{"scope", "interfaces", "rules", "approach", "checks"}

// Sources a binary slot may draw from.
var Sources = []string{
	"unit.path", "unit.needs", "unit.implements", "unit.calls", "unit.covers",
	"unit.cases", "unit.requirements", "unit.invariants", "unit.quality", "target",
	"system.terms", "system.policies",
}

// Slot is one place in a file.
type Slot struct {
	Name string
	From []string
	Fill string // binary or model
	Loc  intent.Loc
}

// File is one output file of a shape.
type File struct {
	Path     string // may hold {unit} when Each is set
	Template string
	Each     bool // one file per unit, for a shape with change grain
	Slots    []Slot
	Loc      intent.Loc
}

// Shape is a parsed shape folder.
type Shape struct {
	Name     string
	Version  string
	Grain    string // unit or change
	Files    []File
	Overflow string
	// Prose describes each model slot, by slot name, from prose.md.
	Prose map[string]string
	// Digest is the hash of every file of the folder.
	Digest string
	FS     fs.FS
}

// Slot returns the named slot, or nil.
func (s *Shape) Slot(name string) *Slot {
	for i := range s.Files {
		for j := range s.Files[i].Slots {
			if s.Files[i].Slots[j].Name == name {
				return &s.Files[i].Slots[j]
			}
		}
	}
	return nil
}

// Load reads the shape in fsys, whose root is the shape's folder. name
// is used in problem locations.
func Load(fsys fs.FS, name string) (*Shape, []intent.Problem, error) {
	src, err := fs.ReadFile(fsys, "shape.kdl")
	if err != nil {
		return nil, nil, fmt.Errorf("read shape %s: %w", name, err)
	}
	file := path.Join(name, "shape.kdl")
	var problems []intent.Problem
	add := func(p kdl.Position, code, format string, args ...any) {
		problems = append(problems, intent.Problem{Loc: intent.Loc{File: file, Line: p.Line, Col: p.Column},
			Severity: intent.Error, Code: code, Msg: fmt.Sprintf(format, args...)})
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		var perr *kdl.Error
		if e, ok := err.(*kdl.Error); ok {
			perr = e
			add(perr.Pos, "syntax", "%s", perr.Msg)
			return nil, problems, nil
		}
		return nil, nil, err
	}
	str := func(n *kdl.Node, key string) string { v, _ := n.Prop(key); return v.Str() }
	first := func(n *kdl.Node) string {
		if a := n.Args(); len(a) > 0 {
			return a[0].Str()
		}
		return ""
	}
	s := &Shape{FS: fsys, Prose: map[string]string{}}
	var root *kdl.Node
	for _, n := range kdl.Active(doc.Nodes) {
		switch n.Name {
		case "shape":
			root = n
		case "forma":
		default:
			add(n.Pos, "unknown-node", "unknown node %q in a shape manifest", n.Name)
		}
	}
	if root == nil {
		add(kdl.Position{Line: 1, Column: 1}, "missing-shape", "the manifest has no shape node")
		return nil, problems, nil
	}
	s.Name, s.Version = first(root), str(root, "version")
	if s.Name == "" || s.Version == "" {
		add(root.Pos, "missing-name", "a shape needs a name and version=")
	}
	for _, n := range kdl.Active(root.ChildNodes()) {
		switch n.Name {
		case "grain":
			s.Grain = first(n)
		case "overflow":
			s.Overflow = first(n)
		case "file":
			f := File{Path: first(n), Template: str(n, "template"), Loc: intent.Loc{File: file, Line: n.Pos.Line, Col: n.Pos.Column}}
			if v, ok := n.Prop("each"); ok {
				if v.Str() != "unit" {
					add(n.Pos, "each", "each= is \"unit\" or absent")
				}
				f.Each = true
			}
			for _, c := range kdl.Active(n.ChildNodes()) {
				if c.Name != "slot" {
					add(c.Pos, "unknown-node", "unknown node %q in a file; only slot", c.Name)
					continue
				}
				sl := Slot{Name: first(c), Fill: str(c, "fill"), Loc: intent.Loc{File: file, Line: c.Pos.Line, Col: c.Pos.Column}}
				if from := str(c, "from"); from != "" {
					sl.From = strings.Fields(from)
				}
				f.Slots = append(f.Slots, sl)
			}
			s.Files = append(s.Files, f)
		default:
			add(n.Pos, "unknown-node", "unknown node %q in a shape; allowed: grain, file, overflow", n.Name)
		}
	}
	problems = append(problems, s.check(fsys, add)...)
	if prose, err := fs.ReadFile(fsys, "prose.md"); err == nil {
		s.Prose = sections(string(prose))
	}
	for _, f := range s.Files {
		for _, sl := range f.Slots {
			if sl.Fill == "model" && s.Prose[sl.Name] == "" {
				add(kdl.Position{Line: sl.Loc.Line, Column: sl.Loc.Col}, "missing-prose", "model slot %q has no section in prose.md saying what to write", sl.Name)
			}
		}
	}
	h := digest.New()
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		h.Add(p, b)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	s.Digest = h.Sum()
	return s, problems, nil
}

func (s *Shape) check(fsys fs.FS, add func(kdl.Position, string, string, ...any)) []intent.Problem {
	pos := func(l intent.Loc) kdl.Position { return kdl.Position{Line: l.Line, Column: l.Col} }
	switch s.Grain {
	case "unit", "change":
	default:
		add(kdl.Position{Line: 1, Column: 1}, "grain", "grain is \"unit\" or \"change\", not %q", s.Grain)
	}
	seen := map[string]bool{}
	for _, f := range s.Files {
		if f.Path == "" || f.Template == "" {
			add(pos(f.Loc), "file", "a file needs its path and template=")
		}
		if f.Template != "" {
			tmpl, err := fs.ReadFile(fsys, f.Template)
			if err != nil {
				add(pos(f.Loc), "missing-template", "template %q is not in the shape's folder", f.Template)
			} else {
				for _, sl := range f.Slots {
					if !strings.Contains(string(tmpl), fmt.Sprintf("slot %q", sl.Name)) {
						add(pos(sl.Loc), "unplaced-slot", "template %s never places slot %q: write {{slot %q}} in it", f.Template, sl.Name, sl.Name)
					}
				}
			}
		}
		if f.Each && s.Grain != "change" {
			add(pos(f.Loc), "each", "each=\"unit\" is for a shape with change grain; a unit shape writes every file per unit")
		}
		if f.Each && !strings.Contains(f.Path, "{unit}") {
			add(pos(f.Loc), "each", "a file written for each unit needs {unit} in its path")
		}
		for _, sl := range f.Slots {
			if seen[sl.Name] {
				add(pos(sl.Loc), "duplicate-name", "slot %q appears twice in the shape", sl.Name)
			}
			seen[sl.Name] = true
			switch sl.Fill {
			case "binary":
				if len(sl.From) == 0 {
					add(pos(sl.Loc), "slot-from", "binary slot %q needs from=", sl.Name)
				}
			case "model":
			default:
				add(pos(sl.Loc), "slot-fill", "slot %q has fill=%q; it is binary or model", sl.Name, sl.Fill)
			}
			for _, from := range sl.From {
				if !contains(Sources, from) {
					add(pos(sl.Loc), "slot-from", "slot %q draws from %q, which is none of: %s", sl.Name, from, strings.Join(Sources, ", "))
				}
			}
		}
	}
	var missing []string
	for _, r := range Required {
		if !seen[r] {
			missing = append(missing, r)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		add(kdl.Position{Line: 1, Column: 1}, "missing-slot", "the shape lacks the required %s %s: every spec carries scope, interfaces, rules, approach and checks",
			plural(len(missing), "slot", "slots"), strings.Join(missing, ", "))
	}
	if s.Slot("rules") != nil && s.Slot("rules").Fill != "binary" {
		add(pos(s.Slot("rules").Loc), "slot-fill", "the rules slot is filled by the program: rule ids, cases and invariants are never retyped by a model")
	}
	if s.Slot("checks") != nil && s.Slot("checks").Fill != "binary" {
		add(pos(s.Slot("checks").Loc), "slot-fill", "the checks slot is filled by the program, from the cases and invariants")
	}
	return nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// sections splits Markdown into its level-two sections, by heading text.
func sections(md string) map[string]string {
	out := map[string]string{}
	var name string
	var body strings.Builder
	flush := func() {
		if name != "" {
			out[name] = strings.TrimSpace(body.String())
		}
		body.Reset()
	}
	for _, line := range strings.Split(md, "\n") {
		if strings.HasPrefix(line, "## ") {
			flush()
			name = strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "## ")), "`")
			continue
		}
		body.WriteString(line + "\n")
	}
	flush()
	return out
}
