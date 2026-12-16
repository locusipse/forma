package archview

import (
	"fmt"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
)

// Atlas is the reference that opens the top level: the systems and the
// outside nodes. A node of that name is opened instead if there is one.
const Atlas = "atlas"

// Diagram draws one opened node as a Mermaid flowchart: the node as a box
// that holds its direct components, the requires edges among them, and on
// the rim, outside the box, each node it requires and each node that
// requires it. An edge is labelled only with the names it uses that the
// required node exposes. With the atlas (ref is empty or Atlas) the box
// holds the systems and the outside nodes and the rim is empty.
//
// A diagram is a lens, not the graph: it holds one level, whatever the size
// of the graph, and a component with nothing nested in it is a single box.
// Features are not drawn; they are intent, and the diagram is of structure.
func Diagram(g *arch.Graph, ref string) (string, error) {
	open, err := opened(g, ref)
	if err != nil {
		return "", err
	}
	d := &drawing{g: g, open: open, ids: newIDSet()}
	d.collect()
	return d.mermaid(), nil
}

func opened(g *arch.Graph, ref string) (*arch.Node, error) {
	if ref == "" {
		return nil, nil
	}
	n, err := g.Resolve(ref)
	if err != nil {
		if ref == Atlas {
			return nil, nil
		}
		return nil, err
	}
	if !isArchitecture(n) {
		return nil, fmt.Errorf("%q is a %s; a diagram draws a system, a component or an outside node", ref, n.Kind)
	}
	return n, nil
}

func isArchitecture(n *arch.Node) bool {
	f, _ := arch.FamilyOf(n.Kind)
	return f == arch.FamilyArchitecture
}

// A place says where a node is against the opened one.
type place int

const (
	outside place = iota // not in the opened node
	self                 // the opened node
	inside               // in the opened node, at any depth
)

type edge struct {
	from, to *arch.Node
	uses     []string
}

type drawing struct {
	open     *arch.Node // nil for the atlas
	g        *arch.Graph
	ids      *idSet
	children []*arch.Node
	stubs    []*arch.Node
	edges    []*edge
}

// parentOf is the node that holds n: the node it is nested in, or the
// system whose file it is written in, or none at the top level.
func (d *drawing) parentOf(n *arch.Node) *arch.Node {
	if n.Parent != nil {
		return n.Parent
	}
	return systemOf(d.g, n)
}

// place says where n is and, when it is inside, which direct child of the
// opened node holds it.
func (d *drawing) place(n *arch.Node) (*arch.Node, place) {
	if n == d.open {
		return n, self
	}
	for cur := n; ; {
		p := d.parentOf(cur)
		if p == d.open {
			return cur, inside
		}
		if p == nil {
			return nil, outside
		}
		cur = p
	}
}

func (d *drawing) collect() {
	for _, n := range d.g.Nodes {
		if isArchitecture(n) && d.parentOf(n) == d.open {
			d.children = append(d.children, n)
		}
	}
	stubSeen := map[*arch.Node]bool{}
	edgeAt := map[[2]*arch.Node]*edge{}
	for _, src := range d.g.Nodes {
		if !isArchitecture(src) {
			continue
		}
		for _, req := range arch.Lines(src.KDL, "requires") {
			dst, err := d.g.Resolve(arch.FirstArg(req))
			if err != nil || !isArchitecture(dst) {
				continue
			}
			from, pf := d.place(src)
			to, pt := d.place(dst)
			switch {
			case pf == outside && pt == outside:
				continue
			case pf == self && pt == inside, pf == inside && pt == self:
				continue // the opened node and what it holds
			}
			if pf == outside {
				from = src
			}
			if pt == outside {
				to = dst
			}
			if from == to {
				continue // inside one child
			}
			for _, end := range []struct {
				n *arch.Node
				p place
			}{{from, pf}, {to, pt}} {
				if end.p == outside && !stubSeen[end.n] {
					stubSeen[end.n] = true
					d.stubs = append(d.stubs, end.n)
				}
			}
			e := edgeAt[[2]*arch.Node{from, to}]
			if e == nil {
				e = &edge{from: from, to: to}
				edgeAt[[2]*arch.Node{from, to}] = e
				d.edges = append(d.edges, e)
			}
			e.uses = addExposed(e.uses, req, dst)
		}
	}
}

// addExposed adds to names what a requires line uses of dst that dst
// exposes, once each.
func addExposed(names []string, req *kdl.Node, dst *arch.Node) []string {
	exposed := map[string]bool{}
	for _, ex := range arch.Lines(dst.KDL, "exposes") {
		for _, v := range ex.Args() {
			exposed[v.Str()] = true
		}
	}
	for _, u := range arch.Lines(req, "uses") {
		name := arch.FirstArg(u)
		if !exposed[name] {
			continue
		}
		dup := false
		for _, have := range names {
			dup = dup || have == name
		}
		if !dup {
			names = append(names, name)
		}
	}
	return names
}

func (d *drawing) openID() string {
	if d.open == nil {
		return d.ids.of(Atlas)
	}
	return d.ids.of(d.open.Path)
}

func (d *drawing) mermaid() string {
	var b strings.Builder
	b.WriteString("flowchart LR\n")
	switch {
	case d.open == nil:
		fmt.Fprintf(&b, "    subgraph %s[\"%s\"]\n", d.openID(), label(Atlas))
		d.writeChildren(&b)
		b.WriteString("    end\n")
	case len(d.children) == 0:
		fmt.Fprintf(&b, "    %s[\"%s\"]\n", d.openID(), boxLabel(d.open.Path, d.open.Kind))
	default:
		fmt.Fprintf(&b, "    subgraph %s[\"%s\"]\n", d.openID(), boxLabel(d.open.Path, d.open.Kind))
		d.writeChildren(&b)
		b.WriteString("    end\n")
	}
	var stubIDs []string
	for _, s := range d.stubs {
		id := d.ids.of(s.Path)
		stubIDs = append(stubIDs, id)
		fmt.Fprintf(&b, "    %s([\"%s\"])\n", id, boxLabel(s.Path, s.Kind))
	}
	for _, e := range d.edges {
		from, to := d.idOf(e.from), d.idOf(e.to)
		if len(e.uses) == 0 {
			fmt.Fprintf(&b, "    %s --> %s\n", from, to)
			continue
		}
		fmt.Fprintf(&b, "    %s -->|\"%s\"| %s\n", from, label(strings.Join(e.uses, ", ")), to)
	}
	if len(stubIDs) > 0 {
		b.WriteString("    classDef stub stroke-dasharray: 4 3\n")
		fmt.Fprintf(&b, "    class %s stub\n", strings.Join(stubIDs, ","))
	}
	return b.String()
}

func (d *drawing) writeChildren(b *strings.Builder) {
	for _, c := range d.children {
		fmt.Fprintf(b, "        %s[\"%s\"]\n", d.ids.of(c.Path), boxLabel(c.Name, c.Kind))
	}
}

// idOf is the identifier of an end of an edge: a child, a stub or the
// opened node.
func (d *drawing) idOf(n *arch.Node) string {
	if n == d.open {
		return d.openID()
	}
	return d.ids.of(n.Path)
}

// boxLabel is a name over its kind. The break is the one piece of markup
// the label keeps, and GitHub draws it.
func boxLabel(name, kind string) string {
	return label(name) + "<br/>" + label(kind)
}
