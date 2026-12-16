package arch

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/code"
	"github.com/locusipse/forma/internal/intent"
)

// A Finding is one import the graph does not allow.
type Finding struct {
	Loc  intent.Loc
	Code string
	Msg  string
}

func (f Finding) String() string { return fmt.Sprintf("%s: error: %s [%s]", f.Loc, f.Msg, f.Code) }

// containers returns the node and every node it is part of: the nodes it is
// nested in, and the system its dotted name begins with.
func (g *Graph) containers(n *Node) []*Node {
	out := []*Node{n}
	top := n
	for top.Parent != nil {
		top = top.Parent
		out = append(out, top)
	}
	if i := strings.Index(top.Path, "."); i > 0 {
		if sys := g.byPath[top.Path[:i]]; sys != nil && sys.Kind == "system" && sys != top {
			out = append(out, sys)
		}
	}
	return out
}

// requireEdges returns, for each node, the nodes its requires lines name.
// A line that names no node is left to the lint.
func (g *Graph) requireEdges() map[*Node][]*Node {
	edges := map[*Node][]*Node{}
	for _, n := range g.Nodes {
		if k, ok := kindOf(n.Kind); !ok || k.Family != FamilyArchitecture {
			continue
		}
		for _, req := range children(n.KDL, "requires") {
			e := firstArgEntry(req)
			if e == nil {
				continue
			}
			if t, err := g.Resolve(e.Value.Str()); err == nil {
				edges[n] = append(edges[n], t)
			}
		}
	}
	return edges
}

// A reach answers whether a chain of requires lines of one or more edges
// leads from one node to another.
type reach struct {
	edges map[*Node][]*Node
	memo  map[*Node]map[*Node]bool
}

func (r *reach) from(n *Node) map[*Node]bool {
	if m, ok := r.memo[n]; ok {
		return m
	}
	seen := map[*Node]bool{}
	queue := append([]*Node(nil), r.edges[n]...)
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		if seen[x] {
			continue
		}
		seen[x] = true
		queue = append(queue, r.edges[x]...)
	}
	r.memo[n] = seen
	return seen
}

// mayImport reports whether code in node from may import code in node to:
// they are the same node, to is nested in from, or a chain of requires
// lines of one or more edges leads from from, or a node from is part of,
// to to or a node to is part of.
func (g *Graph) mayImport(r *reach, from, to *Node) bool {
	if from == to {
		return true
	}
	toSide := g.containers(to)
	for _, c := range toSide[1:] {
		if c == from {
			return true // to is part of from
		}
	}
	for _, a := range g.containers(from) {
		got := r.from(a)
		for _, b := range toSide {
			if got[b] {
				return true
			}
		}
	}
	return false
}

// CheckStructure compares the imports of a scanned tree with the graph: code
// in one node may import code in another only where the graph allows it. An
// import from or into a file no node holds is not checked, and neither is
// one that leaves the tree. base is the folder of the tree relative to the
// project folder, the folder the placed paths are written from; it is "" or
// "." when the tree is the project folder. Findings come in the order of the
// files and lines.
func CheckStructure(g *Graph, pl *Placement, tree *code.Tree, base string) []Finding {
	r := &reach{edges: g.requireEdges(), memo: map[*Node]map[*Node]bool{}}
	var out []Finding
	for _, imp := range tree.Imports {
		if imp.Target == "" {
			continue
		}
		from, to := pl.Owner(JoinBase(base, imp.File)), pl.Owner(JoinBase(base, imp.Target))
		if from == nil || to == nil || g.mayImport(r, from, to) {
			continue
		}
		loc := intent.Loc{File: filepath.ToSlash(filepath.Join(tree.Root, imp.File)), Line: imp.Line, Col: imp.Col}
		out = append(out, Finding{loc, "undeclared-import",
			fmt.Sprintf("%s imports %s without a requires path", from.Path, to.Path)})
	}
	return out
}

// JoinBase returns a path relative to a scanned folder as a path relative to
// the project folder, given the scanned folder's own path there. A trailing
// slash, which marks a folder, is kept.
func JoinBase(base, rel string) string {
	base = filepath.ToSlash(base)
	if base == "" || base == "." {
		return rel
	}
	joined := path.Join(base, filepath.ToSlash(rel))
	if strings.HasSuffix(rel, "/") && !strings.HasSuffix(joined, "/") {
		joined += "/"
	}
	return joined
}
