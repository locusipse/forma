package arch

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/diag"
)

// AtlasFile is the file of level one: the systems, the outside nodes, what
// requires what between them and the records about the whole product.
const AtlasFile = "atlas.kdl"

// A Node is one `node` line of the graph.
type Node struct {
	Name     string // as written
	Kind     string
	ID       string // as written; "" if the node has none
	Path     string // the dotted name that refs use, such as engine.ecs
	Loc      diag.Loc
	Parent   *Node
	Children []*Node // the nested nodes
	KDL      *kdl.Node
}

// A Graph is every node of the graph/ folder. The files are one graph:
// names and IDs resolve across them.
type Graph struct {
	Dir   string
	Nodes []*Node // in file order, a node before the nodes inside it

	byPath map[string]*Node
	byID   map[string]*Node
}

// Dir finds the graph folder of a project: path/graph, or path itself when
// it holds atlas.kdl.
func Dir(path string) (string, error) {
	g := filepath.Join(path, "graph")
	if info, err := os.Stat(g); err == nil && info.IsDir() {
		return g, nil
	}
	if _, err := os.Stat(filepath.Join(path, AtlasFile)); err == nil {
		return path, nil
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	return "", fmt.Errorf("no graph in %s: expected a graph/ folder or %s", path, AtlasFile)
}

// IsGraphDoc reports whether a parsed file is written in the graph's form:
// it has at least one line and every line outside comments is a `node`.
func IsGraphDoc(doc *kdl.Document) bool {
	nodes := kdl.Active(doc.Nodes)
	if len(nodes) == 0 {
		return false
	}
	for _, n := range nodes {
		if n.Name != "node" {
			return false
		}
	}
	return true
}

// InGraphFolder reports whether a .kdl file sits in a graph folder: a folder
// that holds atlas.kdl written for the graph. An atlas.kdl that opens
// with an `atlas` line is an older form and does not make its folder a
// graph's.
func InGraphFolder(path string) bool {
	src, err := os.ReadFile(filepath.Join(filepath.Dir(path), AtlasFile))
	if err != nil {
		return false
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return true // the atlas is reported when the folder is linted
	}
	for _, n := range kdl.Active(doc.Nodes) {
		if n.Name == "atlas" {
			return false
		}
	}
	return true
}

// Load reads every .kdl file of dir, builds the graph from the files that
// parse and lints it. The problems are sorted by file, line and column. The
// error is for a file that cannot be read.
func Load(dir string) (*Graph, []diag.Problem, error) {
	files, err := diag.KDLFiles(dir)
	if err != nil {
		return nil, nil, err
	}
	l := &loader{g: &Graph{Dir: dir, byPath: map[string]*Node{}, byID: map[string]*Node{}}, systems: map[string]bool{}}
	hasAtlas := false
	for _, path := range files {
		if filepath.Base(path) == AtlasFile {
			hasAtlas = true
		}
		if filepath.Base(path) == PlacementFile {
			continue // no nodes: LoadPlacement reads it
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return nil, nil, fmt.Errorf("read %s: %w", path, err)
		}
		doc, err := kdl.ParseVersion(src, kdl.V2)
		if err != nil {
			var perr *kdl.Error
			if !errors.As(err, &perr) {
				return nil, nil, fmt.Errorf("parse %s: %w", path, err)
			}
			l.problems = append(l.problems, diag.Problem{
				Loc: diag.Loc{File: path, Line: perr.Pos.Line, Col: perr.Pos.Column}, Severity: diag.Error,
				Code: "syntax", Msg: perr.Msg + " (the graph is KDL version 2)"})
			continue
		}
		l.files = append(l.files, parsedFile{path, doc})
	}
	if !hasAtlas {
		l.add(diag.Loc{File: filepath.Join(dir, AtlasFile), Line: 1, Col: 1}, diag.Error, "missing-atlas",
			"the graph has no %s", AtlasFile)
	}
	l.build()
	l.semantics()
	SortProblems(l.problems)
	return l.g, l.problems, nil
}

// SortProblems orders problems by file, line and column, keeping the order
// of those at one place.
func SortProblems(problems []diag.Problem) {
	sort.SliceStable(problems, func(i, j int) bool {
		a, b := problems[i].Loc, problems[j].Loc
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
}

// ByEnding returns the nodes whose ID ends with the text, in any case and
// with or without the prefix, sorted by ID.
func (g *Graph) ByEnding(ending string) []*Node {
	var out []*Node
	for id, n := range g.byID {
		if endingMatches(id, ending) {
			out = append(out, n)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Resolve finds the node a reference names: a name, dotted for a nested
// node, or any unique ending of an ID. The error says why it found none.
func (g *Graph) Resolve(ref string) (*Node, error) {
	if n, ok := g.byPath[ref]; ok {
		return n, nil
	}
	found := g.ByEnding(ref)
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("no node is named or has an ID ending %q", ref)
	case 1:
		return found[0], nil
	}
	var ids []string
	for _, n := range found {
		ids = append(ids, n.ID)
	}
	return nil, fmt.Errorf("%q ends %d IDs: %s", ref, len(found), strings.Join(ids, ", "))
}

type parsedFile struct {
	path string
	doc  *kdl.Document
}

type loader struct {
	g        *Graph
	files    []parsedFile
	systems  map[string]bool // names of the nodes of kind system at the top of a file
	problems []diag.Problem
}

func (l *loader) add(loc diag.Loc, sev diag.Severity, code, format string, args ...any) {
	l.problems = append(l.problems, diag.Problem{Loc: loc, Severity: sev, Code: code, Msg: fmt.Sprintf(format, args...)})
}

func (l *loader) err(loc diag.Loc, code, format string, args ...any) {
	l.add(loc, diag.Error, code, format, args...)
}

func at(file string, p kdl.Position) diag.Loc {
	return diag.Loc{File: file, Line: p.Line, Col: p.Column}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func argCount(n *kdl.Node) int {
	c := 0
	for _, e := range n.Entries {
		if !e.IsProp && !e.CommentedOut {
			c++
		}
	}
	return c
}

// entry returns the rightmost active property key of n.
func entry(n *kdl.Node, key string) *kdl.Entry {
	for i := len(n.Entries) - 1; i >= 0; i-- {
		e := n.Entries[i]
		if e.IsProp && !e.CommentedOut && e.Key == key {
			return e
		}
	}
	return nil
}

func prop(n *kdl.Node, key string) string {
	if e := entry(n, key); e != nil {
		return e.Value.Str()
	}
	return ""
}

// build creates the nodes of every file and checks the form of each line.
func (l *loader) build() {
	for _, f := range l.files {
		for _, n := range kdl.Active(f.doc.Nodes) {
			if n.Name == "node" && prop(n, "kind") == "system" && argCount(n) > 0 {
				l.systems[firstArg(n)] = true
				if firstArg(n) == strings.TrimSuffix(PlacementFile, ".kdl") {
					l.err(at(f.path, n.Pos), "reserved-name", "a system cannot be named %q: its file would be %s, which holds the placement",
						firstArg(n), PlacementFile)
				}
			}
		}
	}
	for _, f := range l.files {
		stem := strings.TrimSuffix(filepath.Base(f.path), ".kdl")
		prefix := ""
		if filepath.Base(f.path) != AtlasFile {
			if l.systems[stem] {
				prefix = stem
			} else if len(kdl.Active(f.doc.Nodes)) > 0 {
				l.err(diag.Loc{File: f.path, Line: 1, Col: 1}, "unknown-system-file",
					"the file is named for %q, which is no system of the graph", stem)
			}
		}
		for _, n := range kdl.Active(f.doc.Nodes) {
			if n.Name != "node" {
				l.err(at(f.path, n.Pos), "unknown-child", "a graph file holds only node lines, not %q", n.Name)
				continue
			}
			p := prefix
			if prefix != "" && prop(n, "kind") == "system" && firstArg(n) == prefix {
				p = "" // the system's own node, in the system's file
			}
			l.node(f.path, n, nil, p)
		}
	}
}

func firstArg(n *kdl.Node) string {
	for _, e := range n.Entries {
		if !e.IsProp && !e.CommentedOut {
			return e.Value.Str()
		}
	}
	return ""
}

func (l *loader) node(file string, kn *kdl.Node, parent *Node, prefix string) *Node {
	loc := at(file, kn.Pos)
	n := &Node{Parent: parent, Loc: loc, KDL: kn}
	var kindEntry *kdl.Entry
	args := 0
	for _, e := range kn.Entries {
		if e.CommentedOut {
			continue
		}
		if !e.IsProp {
			args++
			if args == 1 {
				if e.Value.Kind != kdl.String || e.Value.Str() == "" {
					l.err(at(file, e.Pos), "bad-value", "a node's name is one non-empty string")
				} else if strings.Contains(e.Value.Str(), ".") {
					l.err(at(file, e.Pos), "bad-value", "a node's name has no dot, which separates the names of nested nodes")
				} else {
					n.Name = e.Value.Str()
				}
			} else {
				l.err(at(file, e.Pos), "bad-value", "a node has one argument, its name")
			}
		} else if e.Key == "kind" {
			kindEntry = e
		}
	}
	if args == 0 {
		l.err(loc, "bad-value", "a node needs its name as a string")
	}

	kind, kindKnown := "", false
	switch {
	case kindEntry == nil:
		l.err(loc, "bad-value", "a node needs kind=")
	case kindEntry.Value.Kind != kdl.String:
		l.err(at(file, kindEntry.Pos), "bad-value", "kind is a string")
	default:
		kind = kindEntry.Value.Str()
		if _, kindKnown = kindOf(kind); !kindKnown {
			l.err(at(file, kindEntry.Pos), "unknown-kind", "%q is not a kind (the kinds are %s)", kind, strings.Join(Kinds(), ", "))
		} else if kind == ProductKind {
			kindKnown = false
			l.err(at(file, kindEntry.Pos), "unknown-kind", "the product node is a node folder with a manifest, not a line of a KDL file")
		}
	}
	n.Kind = kind

	if n.Name != "" {
		n.Path = n.Name
		switch {
		case parent != nil:
			n.Path = parent.Path + "." + n.Name
		case prefix != "":
			n.Path = prefix + "." + n.Name
		}
		if other, dup := l.g.byPath[n.Path]; dup {
			l.err(loc, "duplicate-name", "the name %q is already used at %s", n.Path, other.Loc)
		} else {
			l.g.byPath[n.Path] = n
		}
	}
	l.g.Nodes = append(l.g.Nodes, n)
	if parent != nil {
		parent.Children = append(parent.Children, n)
	}

	l.id(file, n, kn, kind, kindKnown)

	if !kindKnown {
		// Check only the nested nodes: what else a node of an unknown kind
		// may hold is not known.
		for _, ch := range kdl.Active(kn.ChildNodes()) {
			if ch.Name == "node" {
				l.node(file, ch, n, prefix)
			}
		}
		return n
	}

	allowed := propsOf(kind)
	for _, e := range kn.Entries {
		if !e.IsProp || e.CommentedOut || e.Key == "kind" || e.Key == "id" {
			continue
		}
		spec, ok := allowed[e.Key]
		if !ok {
			l.err(at(file, e.Pos), "unknown-property", "a node of kind %s has no property %q", kind, e.Key)
			continue
		}
		l.value(file, e, spec)
	}
	if kind == "feature" && entry(kn, "audience") == nil {
		l.err(loc, "no-audience", "a feature needs audience=\"product\" or audience=\"internal\"")
	}

	kids := kidsOf(kind)
	for _, ch := range kdl.Active(kn.ChildNodes()) {
		switch {
		case !contains(kids, ch.Name):
			l.err(at(file, ch.Pos), "unknown-child", "a node of kind %s has no line %q", kind, ch.Name)
		case ch.Name == "node":
			l.node(file, ch, n, prefix)
		default:
			l.shape(file, ch, shapes[ch.Name])
		}
	}
	l.template(file, n)
	return n
}

// id checks the id property of a node and registers it.
func (l *loader) id(file string, n *Node, kn *kdl.Node, kind string, kindKnown bool) {
	e := entry(kn, "id")
	if e == nil {
		l.err(n.Loc, "no-id", "the node has no id; forma fmt gives it one")
		return
	}
	loc := at(file, e.Pos)
	if e.Value.Kind != kdl.String {
		l.err(loc, "bad-value", "id is a string")
		return
	}
	id := e.Value.Str()
	n.ID = id
	prefix, _, ok := ParseID(id)
	if !ok {
		l.err(loc, "bad-id", "%q is not a prefix and a lowercase version 7 UUID", id)
		return
	}
	if kindKnown {
		if want, _ := Prefix(kind); want != prefix {
			l.err(loc, "id-kind-mismatch", "a %s has an id with prefix %s, not %s", kind, want, prefix)
			return
		}
	}
	if other, dup := l.g.byID[id]; dup {
		l.err(loc, "duplicate-id", "the id is already the id of %q at %s", other.Path, other.Loc)
		return
	}
	l.g.byID[id] = n
}

// value checks the value of a property against its spec.
func (l *loader) value(file string, e *kdl.Entry, spec propSpec) {
	loc := at(file, e.Pos)
	switch {
	case spec.boolean:
		if e.Value.Kind != kdl.Bool {
			l.err(loc, "bad-value", "%s is #true or #false", e.Key)
		}
	case e.Value.Kind != kdl.String:
		l.err(loc, "bad-value", "%s is a string", e.Key)
	case spec.enum != nil && !contains(spec.enum, e.Value.Str()):
		l.err(loc, "bad-value", "%s is one of %s, not %q", e.Key, strings.Join(spec.enum, ", "), e.Value.Str())
	}
}

// shape checks one line inside a node against its shape, and the lines
// inside it.
func (l *loader) shape(file string, kn *kdl.Node, s shape) {
	loc := at(file, kn.Pos)
	args := 0
	for _, e := range kn.Entries {
		if e.CommentedOut {
			continue
		}
		if !e.IsProp {
			args++
			if e.Value.Kind != kdl.String {
				l.err(at(file, e.Pos), "bad-value", "%s takes strings", kn.Name)
			}
			continue
		}
		spec, ok := s.props[e.Key]
		if !ok {
			l.err(at(file, e.Pos), "unknown-property", "%s has no property %q", kn.Name, e.Key)
			continue
		}
		l.value(file, e, spec)
	}
	if args < s.minArgs || (s.maxArgs >= 0 && args > s.maxArgs) {
		if s.maxArgs == s.minArgs {
			l.err(loc, "bad-value", "%s takes %d argument(s), not %d", kn.Name, s.minArgs, args)
		} else {
			l.err(loc, "bad-value", "%s takes at least %d argument(s), not %d", kn.Name, s.minArgs, args)
		}
	}
	for _, key := range s.required {
		if entry(kn, key) == nil {
			l.err(loc, "bad-value", "%s needs %s=", kn.Name, key)
		}
	}
	for _, ch := range kdl.Active(kn.ChildNodes()) {
		if !contains(s.kids, ch.Name) {
			l.err(at(file, ch.Pos), "unknown-child", "%s has no line %q", kn.Name, ch.Name)
			continue
		}
		l.shape(file, ch, shapes[ch.Name])
	}
}

func children(kn *kdl.Node, name string) []*kdl.Node {
	var out []*kdl.Node
	for _, ch := range kdl.Active(kn.ChildNodes()) {
		if ch.Name == name {
			out = append(out, ch)
		}
	}
	return out
}

// template checks a record against what its kind requires.
func (l *loader) template(file string, n *Node) {
	k, _ := kindOf(n.Kind)
	if k.Family != FamilyRecord {
		return
	}
	kn := n.KDL
	status := entry(kn, "status")
	if status == nil {
		l.err(n.Loc, "record-template", "a %s needs status=", n.Kind)
	}
	switch n.Kind {
	case "decision":
		if len(children(kn, "about")) == 0 {
			l.err(n.Loc, "record-template", "a decision needs at least one about line")
		}
		by := len(children(kn, "superseded-by")) > 0
		switch {
		case status != nil && status.Value.Str() == "superseded" && !by:
			l.err(n.Loc, "record-template", "a superseded decision needs a superseded-by line")
		case status != nil && status.Value.Str() == "accepted" && by:
			l.err(n.Loc, "record-template", "an accepted decision has no superseded-by line")
		}
	case "question":
		if len(children(kn, "recommend")) > 1 {
			l.err(n.Loc, "record-template", "a question has at most one recommend line")
		}
		if len(children(kn, "option")) == 0 {
			l.err(n.Loc, "record-template", "a question needs at least one option line")
		}
		if entry(kn, "undo") == nil {
			l.err(n.Loc, "record-template", "a question needs undo=\"cheap\", \"costly\" or \"one-way\"")
		}
	}
}
