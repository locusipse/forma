package arch

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/diag"
)

// A Node is one node folder of a graph: its manifest and the place it
// has among the others, which the manifests' parent fields give.
type Node struct {
	ID       string
	Kind     string
	Name     string // the plain label of the manifest
	Path     string // the full dotted name, such as accounts.model; the product adds no segment
	Parent   *Node
	Children []*Node // in the order of the graph
	Manifest *Manifest
}

// File is the node's manifest.
func (n *Node) File() string { return filepath.Join(n.Manifest.Dir, NodeManifestFile) }

// A Graph is every node folder of a graph folder, read as one graph.
type Graph struct {
	Dir   string
	Nodes []*Node // in the order they were minted, then by ID

	byID   map[string]*Node
	byPath map[string]*Node
}

// IsGraphFolder reports whether a folder is a graph folder: at least one
// folder in it, other than a dot name, holds a node.json.
func IsGraphFolder(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() || isHidden(e.Name()) {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, e.Name(), NodeManifestFile)); err == nil {
			return true
		}
	}
	return false
}

// Dir finds the graph folder of a project: path/graph, or path itself when
// it is a graph folder.
func Dir(path string) (string, error) {
	g := filepath.Join(path, "graph")
	if info, err := os.Stat(g); err == nil && info.IsDir() {
		return g, nil
	}
	if _, err := os.Stat(path); err != nil {
		return "", err
	}
	if IsGraphFolder(path) {
		return path, nil
	}
	if n := kdlFiles(path); n > 0 {
		return "", fmt.Errorf("no graph in %s: it holds %d .kdl %s, which forma no longer reads; %s", path, n, plural(n, "file", "files"), kdlHint(n))
	}
	return "", fmt.Errorf("no graph in %s: expected a graph/ folder or a folder of node folders", path)
}

// kdlHint is the end of what is said about a graph folder that still holds
// the files forma read before node folders, in the number of the n files.
func kdlHint(n int) string {
	return "convert " + plural(n, "it", "them") + " with tools/convert (docs/guides/graph.md says how)"
}

// kdlFiles counts the .kdl files directly in a folder, not those whose name
// starts with a dot: the program ignores those in a graph folder.
func kdlFiles(dir string) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if !e.IsDir() && !isHidden(e.Name()) && strings.HasSuffix(e.Name(), ".kdl") {
			n++
		}
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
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

// Load reads the node folders of a graph folder and lints them as one
// graph. On top of what ReadNodeFolders reports for each folder it checks
// across nodes: every reference is the ID of a node of the graph, a parent
// is no record and makes no cycle, the graph has exactly one product node
// and it has no parent, every other node has one, the parent of a system or an
// outside node is the product, no two nodes share a full name, and the records follow what their
// templates need of other nodes (a decision is replaced by a decision, a
// citation of a superseded decision says so). A node that breaks its
// own folder's rules is left out of the graph, and what names it is
// reported. The problems are sorted by file, line and column. The error is
// for a folder or file that cannot be read.
func Load(graphDir string) (*Graph, []diag.Problem, error) {
	manifests, problems, err := ReadNodeFolders(graphDir)
	if err != nil {
		return nil, nil, err
	}
	g := &Graph{Dir: graphDir, byID: map[string]*Node{}, byPath: map[string]*Node{}}
	for _, m := range manifests {
		n := &Node{ID: m.ID, Kind: m.Kind, Name: m.Name, Manifest: m}
		g.Nodes = append(g.Nodes, n)
		g.byID[n.ID] = n
	}
	byMinted(g.Nodes)

	problems = append(problems, g.link()...)
	problems = append(problems, g.product(graphDir)...)
	problems = append(problems, g.references()...)
	problems = append(problems, g.records()...)
	problems = append(problems, g.names()...)
	problems = append(problems, g.semantics()...)
	if n := kdlFiles(graphDir); n > 0 {
		problems = append(problems, diag.Problem{Loc: diag.Loc{File: graphDir, Line: 1, Col: 1}, Severity: diag.Warning, Code: "kdl-files",
			Msg: fmt.Sprintf("the folder holds %d .kdl %s, which forma no longer reads; %s", n, plural(n, "file", "files"), kdlHint(n))})
	}
	SortProblems(problems)
	return g, problems, nil
}

// link sets each node's parent and children from the parent fields.
func (g *Graph) link() []diag.Problem {
	var problems []diag.Problem
	for _, n := range g.Nodes {
		m := n.Manifest
		if m.Parent == "" {
			switch n.Kind {
			case ProductKind:
			case "system", "outside":
				problems = append(problems, folderErr(n.File(), "parent", "a %s takes the product as its parent", n.Kind))
			default:
				problems = append(problems, folderErr(n.File(), "parent", "a %s has no parent: every node but the product has one", n.Kind))
			}
			continue
		}
		p, ok := g.byID[m.Parent]
		switch {
		case !ok && g.unknown(m.Parent):
			problems = append(problems, unknownRef(n, "parent", m.Parent))
		case !ok:
			problems = append(problems, folderErr(n.File(), "parent", "the parent %s is left out of the graph for the problems in its own folder, so %q has no parent until they are fixed", m.Parent, n.Name))
		case isRecord(p.Kind):
			problems = append(problems, folderErr(n.File(), "parent", "the parent %s is a %s: a record is about nodes and holds none", p.ID, p.Kind))
		case n.Kind == "system" && p.Kind != ProductKind:
			problems = append(problems, folderErr(n.File(), "parent", "a system takes the product as its parent, not the %s %s", p.Kind, p.ID))
		case n.Kind == "outside" && p.Kind != ProductKind:
			problems = append(problems, folderErr(n.File(), "parent", "an outside node takes the product as its parent, not the %s %s", p.Kind, p.ID))
		default:
			n.Parent = p
		}
	}
	// A parent chain that returns to its start has no top.
	for _, n := range g.Nodes {
		seen := map[*Node]bool{}
		for c := n; c != nil; c = c.Parent {
			if seen[c] {
				if c == n {
					problems = append(problems, folderErr(n.File(), "parent", "the parents of %q lead back to the node itself", n.Name))
				}
				break
			}
			seen[c] = true
		}
	}
	for _, n := range g.Nodes {
		if n.Parent != nil && !onCycle(n) {
			n.Parent.Children = append(n.Parent.Children, n)
		}
	}
	return problems
}

// onCycle reports whether the chain of parents from n returns to n.
func onCycle(n *Node) bool {
	seen := map[*Node]bool{}
	for c := n.Parent; c != nil && !seen[c]; c = c.Parent {
		if c == n {
			return true
		}
		seen[c] = true
	}
	return false
}

func isRecord(kind string) bool {
	fam, _ := FamilyOf(kind)
	return fam == FamilyRecord
}

// product checks that the graph has exactly one product node.
func (g *Graph) product(graphDir string) []diag.Problem {
	var found []*Node
	for _, n := range g.Nodes {
		if n.Kind == ProductKind {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 0:
		entries, _ := os.ReadDir(graphDir)
		for _, e := range entries {
			if e.IsDir() && strings.HasPrefix(e.Name(), "PROD-") {
				return nil // a product folder that breaks its own rules is reported on its own
			}
		}
		return []diag.Problem{{Loc: diag.Loc{File: graphDir, Line: 1, Col: 1}, Severity: diag.Error, Code: "no-product",
			Msg: "the graph has no node of kind product: it needs exactly one, the root of the graph"}}
	case 1:
		return nil
	}
	var problems []diag.Problem
	for _, n := range found[1:] {
		problems = append(problems, fileErr(n.File(), "kind", "many-products",
			"the graph has more than one product node: %s is the first and %s is another", found[0].ID, n.ID))
	}
	return problems
}

// references checks that each reference a manifest holds is the ID of a node
// of the graph. The parent is checked with the links.
func (g *Graph) references() []diag.Problem {
	var problems []diag.Problem
	check := func(n *Node, field, id string) {
		if id != "" && g.unknown(id) {
			problems = append(problems, unknownRef(n, field, id))
		}
	}
	for _, n := range g.Nodes {
		m := n.Manifest
		for i, r := range m.Requires {
			check(n, fmt.Sprintf("requires[%d].node", i), r.Node)
		}
		for i, id := range m.About {
			check(n, fmt.Sprintf("about[%d]", i), id)
		}
		check(n, "supersedes", m.Supersedes)
		check(n, "supersededBy", m.SupersededBy)
		for i, c := range m.Cites {
			check(n, fmt.Sprintf("cites[%d].ref", i), c.Ref)
		}
	}
	return problems
}

// unknown reports whether an ID names no folder of the graph. A folder that
// was left out because it breaks its own rules is known: what is wrong with
// it is reported on its own, and a reference to it is not another problem.
func (g *Graph) unknown(id string) bool {
	if g.byID[id] != nil {
		return false
	}
	_, err := os.Stat(filepath.Join(g.Dir, id))
	return err != nil
}

func unknownRef(n *Node, field, id string) diag.Problem {
	return fileErr(n.File(), field, "unknown-reference", "%q is the ID of no node of the graph: a reference is the ID of a node", id)
}

// names works out each node's full name from its parents and checks that no
// two nodes share one. Two nodes with the same parent and the same name
// share one; so do the product and a child of it that has the product's
// name, because the product adds no segment to the names below it. A node
// whose parent did not link is not checked, and cannot be found by name,
// until the parent is fixed.
func (g *Graph) names() []diag.Problem {
	var problems []diag.Problem
	for _, n := range g.Nodes {
		n.Path = g.pathOf(n)
		if n.Parent == nil && n.Manifest.Parent != "" {
			// The parent did not link, and that is reported with the links:
			// the bare name stands for no place in the graph, so it can
			// neither clash with a name nor be clashed with.
			continue
		}
		if other, dup := g.byPath[n.Path]; dup {
			problems = append(problems, fileErr(n.File(), "name", "duplicate-name",
				"the name %q is already used by %s at %s: names are unique among the nodes that share a parent", n.Path, other.ID, other.File()))
			continue
		}
		g.byPath[n.Path] = n
	}
	return problems
}

// pathOf is the dotted name of n: the names of its parents, outermost first,
// then its own. The product is the root and adds no segment, and a node on a
// cycle of parents has no parent chain to follow.
func (g *Graph) pathOf(n *Node) string {
	var parts []string
	seen := map[*Node]bool{}
	for c := n; c != nil && !seen[c]; c = c.Parent {
		seen[c] = true
		if c.Kind == ProductKind && c != n {
			break
		}
		parts = append([]string{c.Name}, parts...)
	}
	return strings.Join(parts, ".")
}

// ByID returns the node with the ID, or nil.
func (g *Graph) ByID(id string) *Node { return g.byID[id] }

// ByEnding returns the nodes whose ID ends with the text, in any case and
// with or without the prefix, sorted by ID.
func (g *Graph) ByEnding(ending string) []*Node {
	var out []*Node
	for _, n := range g.Nodes {
		if endingMatches(n.ID, ending) {
			out = append(out, n)
		}
	}
	return out
}

// Resolve finds the node a reference names: a full name, dotted for a nested
// node, or any unique ending of an ID. A text that fits a name and an ending
// means the name. The error says why it found none.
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
