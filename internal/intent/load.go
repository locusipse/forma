package intent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"
)

// Kind is the kind of a source file, from its top-level nodes.
type Kind string

const (
	KindMap       Kind = "map"
	KindTarget    Kind = "target"
	KindAtlas     Kind = "atlas"
	KindShape     Kind = "shape"
	KindPartition Kind = "partition"
	KindUnknown   Kind = "unknown"
)

// File is one parsed source file.
type File struct {
	Path string
	Doc  *kdl.Document
	Kind Kind
}

// ParseFile reads and parses one KDL version 2 file. A syntax error is
// returned as a problem with its position.
func ParseFile(path string) (*File, []Problem, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, fmt.Errorf("read %s: %w", path, err)
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		var perr *kdl.Error
		if errors.As(err, &perr) {
			return nil, []Problem{{
				Loc:      Loc{path, perr.Pos.Line, perr.Pos.Column},
				Severity: Error, Code: "syntax",
				Msg: perr.Msg + " (the sources are KDL version 2)",
			}}, nil
		}
		return nil, nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return &File{Path: path, Doc: doc, Kind: classify(doc)}, nil, nil
}

func classify(doc *kdl.Document) Kind {
	for _, n := range kdl.Active(doc.Nodes) {
		switch n.Name {
		case "system", "feature", "draft":
			return KindMap
		case "target":
			return KindTarget
		case "atlas":
			return KindAtlas
		case "shape":
			return KindShape
		case "partition":
			return KindPartition
		}
	}
	return KindUnknown
}

// KDLFiles lists the .kdl files in dir, sorted, not descending into
// subdirectories.
func KDLFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".kdl") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(out)
	return out, nil
}

type loader struct {
	file     string
	problems []Problem
}

func (l *loader) at(p kdl.Position) Loc { return Loc{l.file, p.Line, p.Column} }

func (l *loader) add(p kdl.Position, sev Severity, code, format string, args ...any) {
	l.problems = append(l.problems, Problem{l.at(p), sev, code, fmt.Sprintf(format, args...)})
}

// check reports unknown nodes and properties in nodes, in context ctx,
// and recurses into active children.
func (l *loader) check(nodes []*kdl.Node, ctx string) {
	allowed := vocab[ctx]
	for _, n := range kdl.Active(nodes) {
		sp, ok := allowed[n.Name]
		if !ok {
			l.add(n.Pos, Error, "unknown-node", "unknown node %q in %s; allowed here: %s", n.Name, where(ctx), names(allowed))
			continue
		}
		for _, e := range n.Entries {
			if e.CommentedOut || !e.IsProp {
				continue
			}
			if !contains(sp.props, e.Key) {
				l.add(e.Pos, Error, "unknown-property", "unknown property %q on %s", e.Key, n.Name)
			}
		}
		if n.Children != nil {
			if sp.children == "" {
				l.add(n.Children.Pos, Error, "unknown-node", "%s takes no children", n.Name)
				continue
			}
			l.check(n.Children.Nodes, sp.children)
		}
	}
}

func where(ctx string) string {
	switch ctx {
	case "map":
		return "an intent map file"
	case "target-file":
		return "a target file"
	case "atlas-file":
		return "an atlas file"
	}
	return "a " + strings.TrimSuffix(strings.TrimSuffix(ctx, "-unit"), "-system") + " node"
}

func names(m map[string]spec) string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// name returns the node's first argument as a string.
func (l *loader) name(n *kdl.Node) string {
	args := n.Args()
	if len(args) == 0 || args[0].Kind != kdl.String || args[0].Str() == "" {
		l.add(n.Pos, Error, "missing-name", "%s needs a name as its first argument", n.Name)
		return ""
	}
	return args[0].Str()
}

// refs returns the node's string arguments from index from, each with its
// position.
func (l *loader) refs(n *kdl.Node, from int) []Ref {
	var out []Ref
	i := 0
	for _, e := range n.Entries {
		if e.CommentedOut || e.IsProp {
			continue
		}
		if i >= from {
			if e.Value.Kind != kdl.String {
				l.add(e.Pos, Error, "not-a-string", "%s takes names, and %s is not a string", n.Name, e.Value.Kind)
			} else {
				out = append(out, Ref{e.Value.Str(), l.at(e.Pos)})
			}
		}
		i++
	}
	return out
}

func strs(refs []Ref) []string {
	out := make([]string, len(refs))
	for i, r := range refs {
		out[i] = r.Name
	}
	return out
}

func (l *loader) prop(n *kdl.Node, key string) string {
	v, ok := n.Prop(key)
	if !ok {
		return ""
	}
	if v.Kind != kdl.String {
		l.add(n.Pos, Error, "not-a-string", "property %s on %s must be a string", key, n.Name)
		return ""
	}
	return v.Str()
}

func propPos(n *kdl.Node, key string) kdl.Position {
	for i := len(n.Entries) - 1; i >= 0; i-- {
		e := n.Entries[i]
		if e.IsProp && !e.CommentedOut && e.Key == key {
			return e.Pos
		}
	}
	return n.Pos
}

// vocabulary checks a forma "1" line.
func (l *loader) vocabulary(n *kdl.Node) {
	args := n.Args()
	if len(args) != 1 || args[0].Str() != VocabularyVersion {
		l.add(n.Pos, Error, "vocabulary-version", "this program reads vocabulary version %q; write forma %q", VocabularyVersion, VocabularyVersion)
	}
}

// LoadMap reads the intent map in the given files: one system node and any
// number of features, spread over the files.
func LoadMap(paths []string) (*Map, []Problem, error) {
	m := &Map{}
	var problems []Problem
	if len(paths) > 0 {
		m.Dir = filepath.Dir(paths[0])
	}
	for _, path := range paths {
		f, ps, err := ParseFile(path)
		if err != nil {
			return nil, nil, err
		}
		problems = append(problems, ps...)
		if f == nil {
			continue
		}
		m.Files = append(m.Files, path)
		l := &loader{file: path}
		l.check(f.Doc.Nodes, "map")
		for _, n := range f.Doc.Nodes {
			switch n.Name {
			case "forma":
				if !n.CommentedOut {
					l.vocabulary(n)
				}
			case "draft":
				if !n.CommentedOut {
					loc := l.at(n.Pos)
					m.Draft = &loc
				}
			case "system":
				if n.CommentedOut {
					continue
				}
				if m.System != nil {
					l.add(n.Pos, Error, "duplicate-system", "a map has one system, and %q is declared at %s", m.System.Name, m.System.Loc)
					continue
				}
				m.System = l.system(n)
			case "feature":
				f := l.feature(n)
				f.Parked = n.CommentedOut
				m.Features = append(m.Features, f)
			}
		}
		problems = append(problems, l.problems...)
	}
	if m.System == nil && len(m.Files) > 0 {
		problems = append(problems, Problem{Loc{m.Files[0], 1, 1}, Error, "missing-system", "the map has no system node"})
	}
	return m, problems, nil
}

func (l *loader) system(n *kdl.Node) *System {
	s := &System{Name: l.name(n), Version: l.prop(n, "version"), Loc: l.at(n.Pos)}
	for _, c := range kdl.Active(n.ChildNodes()) {
		switch c.Name {
		case "levels":
			s.Levels = strs(l.refs(c, 0))
			s.LevelsLoc = l.at(c.Pos)
		case "actor":
			a := Actor{Name: l.name(c), Kind: l.prop(c, "kind"), Loc: l.at(c.Pos)}
			a.Enters = Ref{l.prop(c, "enters"), l.at(propPos(c, "enters"))}
			s.Actors = append(s.Actors, a)
		case "term":
			s.Terms = append(s.Terms, Term{l.name(c), l.prop(c, "means"), l.at(c.Pos)})
		case "resource":
			s.Resources = append(s.Resources, Resource{l.name(c), l.prop(c, "kind"), l.at(c.Pos)})
		case "policy":
			p := Policy{Name: l.name(c), Loc: l.at(c.Pos)}
			if a := l.prop(c, "applies"); a != "" {
				p.Applies = append(p.Applies, Ref{a, l.at(propPos(c, "applies"))})
			}
			p.Applies = append(p.Applies, l.refs(c, 1)...)
			for _, r := range kdl.Active(c.ChildNodes()) {
				p.Rules = append(p.Rules, l.rule(r, p.Name))
			}
			s.Policies = append(s.Policies, p)
		case "domain":
			l.domain(c, "", s)
		case "exports":
			for _, e := range kdl.Active(c.ChildNodes()) {
				s.Exports = append(s.Exports, Export{Kind: e.Name, Name: l.name(e), As: l.prop(e, "as"), Loc: l.at(e.Pos)})
			}
		}
	}
	return s
}

func (l *loader) domain(n *kdl.Node, parent string, s *System) {
	d := &Domain{Name: l.name(n), Parent: parent, Level: l.prop(n, "level"),
		LevelLoc: l.at(propPos(n, "level")), Entry: l.prop(n, "entry"), Loc: l.at(n.Pos)}
	s.Domains = append(s.Domains, d)
	for _, c := range kdl.Active(n.ChildNodes()) {
		switch c.Name {
		case "owns":
			d.Owns = append(d.Owns, strs(l.refs(c, 0))...)
		case "invariant":
			d.Invariants = append(d.Invariants, l.rule(c, d.Name))
		case "quality":
			d.Quality = append(d.Quality, l.rule(c, d.Name))
		case "uses":
			d.Uses = append(d.Uses, l.refs(c, 0)...)
		case "depends":
			d.Depends = append(d.Depends, l.refs(c, 0)...)
		case "exposes":
			it := Interface{Name: l.name(c), Domain: d.Name, Loc: l.at(c.Pos)}
			for _, o := range kdl.Active(c.ChildNodes()) {
				op := Op{Name: l.name(o), Loc: l.at(o.Pos)}
				for _, t := range kdl.Active(o.ChildNodes()) {
					switch t.Name {
					case "takes":
						op.Takes = append(op.Takes, l.refs(t, 0)...)
					case "gives":
						op.Gives = append(op.Gives, l.refs(t, 0)...)
					}
				}
				it.Ops = append(it.Ops, op)
			}
			d.Interfaces = append(d.Interfaces, it)
		case "domain":
			l.domain(c, d.Name, s)
		}
	}
}

// rule reads a node that carries an id: accept, invariant, quality, must
// or never.
func (l *loader) rule(n *kdl.Node, owner string) Rule {
	r := Rule{Kind: n.Name, Owner: owner, Loc: l.at(n.Pos)}
	args := n.Args()
	if len(args) > 0 {
		r.Text = args[0].Str()
	}
	if r.Text == "" {
		l.add(n.Pos, Error, "missing-text", "%s needs its rule as a sentence", n.Name)
	}
	r.ID = l.prop(n, "id")
	r.IDLoc = l.at(propPos(n, "id"))
	r.Priority = l.prop(n, "priority")
	r.At = l.prop(n, "at")
	r.Measure = l.prop(n, "measure")
	r.Limit = l.prop(n, "limit")
	for _, c := range kdl.Active(n.ChildNodes()) {
		text := strings.Join(strs(l.refs(c, 0)), " ")
		switch c.Name {
		case "given":
			r.Given = append(r.Given, text)
		case "when":
			r.When = append(r.When, text)
		case "then":
			r.Then = append(r.Then, text)
		}
	}
	return r
}

func (l *loader) feature(n *kdl.Node) *Feature {
	f := &Feature{Name: l.name(n), Loc: l.at(n.Pos)}
	for _, c := range kdl.Active(n.ChildNodes()) {
		switch c.Name {
		case "in":
			refs := l.refs(c, 0)
			if len(refs) != 1 {
				l.add(c.Pos, Error, "feature-domain", "a feature is in exactly one domain")
			}
			if len(refs) > 0 {
				if f.In.Name != "" {
					l.add(c.Pos, Error, "feature-domain", "feature %q already has an in line", f.Name)
				}
				f.In = refs[0]
			}
		case "touches":
			f.Touches = append(f.Touches, l.refs(c, 0)...)
		case "needs":
			f.Needs = append(f.Needs, l.refs(c, 0)...)
		case "calls":
			f.Calls = append(f.Calls, l.refs(c, 0)...)
		case "implements":
			f.Implements = append(f.Implements, l.refs(c, 0)...)
		case "intent":
			f.Intent = strings.Join(strs(l.refs(c, 0)), "\n")
		case "accept":
			f.Accepts = append(f.Accepts, l.rule(c, f.Name))
		case "quality":
			f.Quality = append(f.Quality, l.rule(c, f.Name))
		case "frozen":
			f.Frozen = append(f.Frozen, l.refs(c, 0)...)
		}
	}
	if f.In.Name == "" && f.Name != "" {
		l.add(n.Pos, Error, "feature-domain", "feature %q has no in line: a feature is in exactly one domain", f.Name)
	}
	return f
}

// LoadTarget reads a target profile.
func LoadTarget(path string) (*Target, []Problem, error) {
	f, ps, err := ParseFile(path)
	if err != nil || f == nil {
		return nil, ps, err
	}
	l := &loader{file: path, problems: ps}
	l.check(f.Doc.Nodes, "target-file")
	var t *Target
	for _, n := range kdl.Active(f.Doc.Nodes) {
		switch n.Name {
		case "forma":
			l.vocabulary(n)
		case "target":
			if t != nil {
				l.add(n.Pos, Error, "duplicate-target", "a target file holds one target")
				continue
			}
			t = l.target(n)
		}
	}
	if t == nil {
		l.add(kdl.Position{Line: 1, Column: 1}, Error, "missing-target", "the file has no target node")
	} else {
		t.File = path
	}
	return t, l.problems, nil
}

func (l *loader) target(n *kdl.Node) *Target {
	t := &Target{Name: l.name(n), Loc: l.at(n.Pos)}
	for _, c := range n.ChildNodes() {
		if c.CommentedOut {
			if c.Name == "feature" {
				f := l.feature(c)
				f.Parked, f.Target = true, t.Name
				t.Features = append(t.Features, f)
			}
			continue
		}
		switch c.Name {
		case "language":
			t.Language = l.name(c)
			t.Standard = l.prop(c, "standard")
		case "runtime":
			t.Runtime = l.name(c)
		case "constraint":
			t.Constraints = append(t.Constraints, l.name(c))
		case "boundary-check":
			t.BoundaryCheck = l.name(c)
		case "layout":
			for _, d := range kdl.Active(c.ChildNodes()) {
				switch d.Name {
				case "domain":
					t.Placements = append(t.Placements, Placement{Domain: Ref{l.name(d), l.at(d.Pos)}, Path: l.prop(d, "path")})
				case "terms":
					t.TermsPath = l.prop(d, "path")
				}
			}
		case "unit":
			u := TargetUnit{Name: l.name(c), Language: l.prop(c, "language"), Loc: l.at(c.Pos)}
			for _, d := range kdl.Active(c.ChildNodes()) {
				switch d.Name {
				case "runtime":
					u.Runtime = l.name(d)
				case "domain":
					t.Placements = append(t.Placements, Placement{Domain: Ref{l.name(d), l.at(d.Pos)}, Path: l.prop(d, "path"), Unit: u.Name})
				}
			}
			t.Units = append(t.Units, u)
		case "crossing":
			t.Crossings = append(t.Crossings, Crossing{
				From:      Ref{l.prop(c, "from"), l.at(propPos(c, "from"))},
				To:        Ref{l.prop(c, "to"), l.at(propPos(c, "to"))},
				Transport: l.prop(c, "transport"), Loc: l.at(c.Pos)})
		case "requires":
			r := Require{System: Ref{l.name(c), l.at(c.Pos)}, Target: l.prop(c, "target"), Version: l.prop(c, "version")}
			if v, ok := c.Prop("public"); ok {
				r.Public = v.Bool()
			}
			t.Requires = append(t.Requires, r)
		case "bind":
			t.Binds = append(t.Binds, Bind{Ref{l.name(c), l.at(c.Pos)}, l.prop(c, "to")})
		case "feature":
			f := l.feature(c)
			f.Target = t.Name
			t.Features = append(t.Features, f)
		}
	}
	return t
}

// LoadAtlas reads an atlas.
func LoadAtlas(path string) (*Atlas, []Problem, error) {
	f, ps, err := ParseFile(path)
	if err != nil || f == nil {
		return nil, ps, err
	}
	l := &loader{file: path, problems: ps}
	l.check(f.Doc.Nodes, "atlas-file")
	var a *Atlas
	for _, n := range kdl.Active(f.Doc.Nodes) {
		switch n.Name {
		case "forma":
			l.vocabulary(n)
		case "atlas":
			if a != nil {
				l.add(n.Pos, Error, "duplicate-atlas", "a project has one atlas")
				continue
			}
			a = &Atlas{Name: l.name(n), File: path, Loc: l.at(n.Pos)}
			l.atlasSystems(n.ChildNodes(), "", a)
		}
	}
	if a == nil {
		l.add(kdl.Position{Line: 1, Column: 1}, Error, "missing-atlas", "the file has no atlas node")
	}
	return a, l.problems, nil
}

func (l *loader) atlasSystems(nodes []*kdl.Node, parent string, a *Atlas) {
	for _, n := range kdl.Active(nodes) {
		if n.Name != "system" {
			continue
		}
		s := &AtlasSystem{Name: l.name(n), At: l.prop(n, "at"), Parent: parent, Loc: l.at(n.Pos)}
		a.Systems = append(a.Systems, s)
		for _, c := range kdl.Active(n.ChildNodes()) {
			if c.Name == "requires" {
				s.Requires = append(s.Requires, l.refs(c, 0)...)
			}
		}
		l.atlasSystems(n.ChildNodes(), s.Name, a)
	}
}
