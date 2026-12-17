// Package impact compares two architecture graphs and reports what a change
// from one to the other touches: the nodes added, removed and changed, the
// units that go stale, and the evals to run again. It reads the rows of two
// graphs without lint errors and nothing else: no program is run and no model
// is called, so the same two graphs give the same report.
package impact

import (
	"fmt"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// ReportVersion is the version of the report's JSON form.
const ReportVersion = 1

// A Graph is one side of a comparison: a graph with no lint errors and the
// rows derived from it.
type Graph struct {
	G    *arch.Graph
	Snap store.Snapshot
}

// A Report is what changed between a base graph and the current one.
type Report struct {
	Forma   string      `json:"forma"`
	Version int         `json:"version"`
	Nodes   Nodes       `json:"nodes"`
	Units   []Unit      `json:"units"`
	Evals   []EvalToRun `json:"evals"`
}

// Nodes lists the nodes that differ, each list sorted by name and ID. A
// removed node is named as the base graph names it.
type Nodes struct {
	Added   []Node `json:"added"`
	Removed []Node `json:"removed"`
	Changed []Node `json:"changed"`
}

// A Node is one node of the report.
type Node struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Name string `json:"name"` // the dotted name
}

// A Unit is a unit that goes stale.
type Unit struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// The reasons an eval is to be run again.
const (
	WhyUnit    = "unit"    // it belongs to a stale unit
	WhyAdded   = "added"   // the base graph has no such eval
	WhyRemoved = "removed" // the current graph no longer has it
	WhyChanged = "changed" // it is in both graphs and its content differs
)

// An EvalToRun is an eval, by the ID the eval data file gives it, with the
// reason it is listed.
type EvalToRun struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// Empty reports whether the two graphs have nothing between them.
func (r Report) Empty() bool {
	return len(r.Nodes.Added) == 0 && len(r.Nodes.Removed) == 0 && len(r.Nodes.Changed) == 0 &&
		len(r.Units) == 0 && len(r.Evals) == 0
}

// A side is one graph read for comparison.
type side struct {
	nodes map[string]*arch.Node
	sums  map[string]string // by node ID: the content of the node itself
	set   *units.Set
	unit  map[string]bool // the IDs of the units
	evals map[string]store.EvalRow
	lands map[string][]string // by feature ID: the IDs of the units it lands on
}

func read(g Graph) (*side, error) {
	set, err := units.New(g.G, g.Snap)
	if err != nil {
		return nil, err
	}
	s := &side{
		nodes: map[string]*arch.Node{}, sums: map[string]string{}, set: set, unit: map[string]bool{},
		evals: map[string]store.EvalRow{}, lands: map[string][]string{},
	}
	for _, n := range g.G.Nodes {
		if n.ID != "" {
			s.nodes[n.ID] = n
			s.sums[n.ID] = content(n)
		}
	}
	for _, e := range g.Snap.Evals {
		s.evals[e.ID] = e
	}
	for _, u := range set.Units {
		s.unit[u.Row.ID] = true
		for _, f := range u.Features {
			s.lands[f.Row.ID] = append(s.lands[f.Row.ID], u.Row.ID)
		}
	}
	return s, nil
}

// Compare reports what changed from base to cur.
//
// A node is changed when its own content differs: its name, its kind, its
// properties and every line inside it but the nodes nested in it, which are
// nodes of their own. Order of properties, comments and spacing do not count.
//
// A unit goes stale when a node of it is added, removed or changed: the unit
// itself, a feature that lands on it, or a node that is neither a unit nor a
// record and sits inside it. Then every unit that requires a stale unit goes
// stale, transitively, along the requires lines that order the build plan.
// Records are not built, so a change to one makes no unit stale.
//
// The evals to run again are those of the stale units (a feature's evals
// belong to the units it lands on) and those added, removed or changed.
func Compare(base, cur Graph) (Report, error) {
	b, err := read(base)
	if err != nil {
		return Report{}, fmt.Errorf("the base graph: %w", err)
	}
	c, err := read(cur)
	if err != nil {
		return Report{}, err
	}
	rep := Report{Forma: "impact", Version: ReportVersion,
		Nodes: Nodes{Added: []Node{}, Removed: []Node{}, Changed: []Node{}}, Units: []Unit{}, Evals: []EvalToRun{}}

	roots := map[string]bool{} // IDs of units of the current graph
	mark := func(s *side, id string) {
		for _, u := range s.unitsOf(id) {
			if c.unit[u] {
				roots[u] = true
			}
		}
	}
	for id, n := range c.nodes {
		_, had := b.nodes[id]
		switch {
		case !had:
			rep.Nodes.Added = append(rep.Nodes.Added, nodeOf(n))
			mark(c, id)
		case b.sums[id] != c.sums[id]:
			rep.Nodes.Changed = append(rep.Nodes.Changed, nodeOf(n))
			mark(b, id)
			mark(c, id)
		}
	}
	for id, n := range b.nodes {
		if _, has := c.nodes[id]; !has {
			rep.Nodes.Removed = append(rep.Nodes.Removed, nodeOf(n))
			mark(b, id)
		}
	}
	for _, list := range [][]Node{rep.Nodes.Added, rep.Nodes.Removed, rep.Nodes.Changed} {
		sort.Slice(list, func(i, j int) bool {
			if list[i].Name != list[j].Name {
				return list[i].Name < list[j].Name
			}
			return list[i].ID < list[j].ID
		})
	}

	stale := c.closure(roots)
	for _, u := range c.set.Units {
		if stale[u.Row.ID] {
			rep.Units = append(rep.Units, Unit{ID: u.Row.ID, Name: u.Name})
		}
	}

	why := map[string]string{}
	for id, e := range c.evals {
		old, had := b.evals[id]
		switch {
		case !had:
			why[id] = WhyAdded
		case !sameEval(old, e):
			why[id] = WhyChanged
		default:
			for _, u := range c.ownersOf(e) {
				if stale[u] {
					why[id] = WhyUnit
					break
				}
			}
		}
	}
	for id := range b.evals {
		if _, has := c.evals[id]; !has {
			why[id] = WhyRemoved
		}
	}
	for id, w := range why {
		rep.Evals = append(rep.Evals, EvalToRun{ID: id, Why: w})
	}
	sort.Slice(rep.Evals, func(i, j int) bool { return rep.Evals[i].ID < rep.Evals[j].ID })
	return rep, nil
}

func nodeOf(n *arch.Node) Node { return Node{ID: n.ID, Kind: n.Kind, Name: n.Path} }

func sameEval(a, b store.EvalRow) bool {
	return a.Kind == b.Kind && a.Node == b.Node && a.Text == b.Text && a.Subject == b.Subject &&
		a.Under == b.Under && a.Detail == b.Detail
}

// unitsOf names the units a node touches: itself when it is a unit, the units
// a feature lands on and the unit that holds the feature, or the nearest unit
// that holds the node. A record touches none.
func (s *side) unitsOf(id string) []string {
	n := s.nodes[id]
	if n == nil {
		return nil
	}
	var out []string
	switch {
	case units.IsUnitKind(n.Kind):
		return []string{id}
	case n.Kind == "decision" || n.Kind == "proposal" || n.Kind == "question":
		return nil
	case n.Kind == "feature":
		out = append(out, s.lands[id]...)
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if units.IsUnitKind(p.Kind) {
			out = append(out, p.ID)
			break
		}
	}
	return out
}

// ownersOf names the units an eval belongs to: the evals of the node itself,
// and for an accept line of a feature the units it lands on. The other evals of
// a feature, its invariants and its contracts, are no unit's: the unit's spec
// does not list them.
func (s *side) ownersOf(e store.EvalRow) []string {
	n := s.nodes[e.Node]
	switch {
	case n == nil:
		return nil
	case units.IsUnitKind(n.Kind):
		return []string{e.Node}
	case n.Kind == "feature" && e.Kind == "accept":
		return s.lands[e.Node]
	}
	return nil
}

// closure returns the IDs of the units that are in roots or require one of
// them, directly or through other units.
func (s *side) closure(roots map[string]bool) map[string]bool {
	dependents := map[string][]string{}
	for _, u := range s.set.Units {
		for _, w := range u.Waits {
			dependents[w.Row.ID] = append(dependents[w.Row.ID], u.Row.ID)
		}
	}
	stale := map[string]bool{}
	var queue []string
	for id := range roots {
		stale[id] = true
		queue = append(queue, id)
	}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, d := range dependents[id] {
			if !stale[d] {
				stale[d] = true
				queue = append(queue, d)
			}
		}
	}
	return stale
}

// content is a canonical form of the node's own lines, the nodes nested in it
// left out.
func content(n *arch.Node) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q ", n.Path)
	writeNode(&b, n.KDL, true)
	return b.String()
}

func writeNode(b *strings.Builder, k *kdl.Node, top bool) {
	fmt.Fprintf(b, "%q", k.Name)
	props := map[string]kdl.Value{}
	for _, e := range k.Entries {
		if e.CommentedOut {
			continue
		}
		if e.IsProp {
			props[e.Key] = e.Value // the rightmost wins
			continue
		}
		b.WriteByte(' ')
		writeValue(b, e.Value)
	}
	keys := make([]string, 0, len(props))
	for key := range props {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		fmt.Fprintf(b, " %q=", key)
		writeValue(b, props[key])
	}
	b.WriteString(" {")
	for _, ch := range kdl.Active(k.ChildNodes()) {
		if top && ch.Name == "node" {
			continue
		}
		b.WriteByte(' ')
		writeNode(b, ch, false)
	}
	b.WriteString(" }")
}

func writeValue(b *strings.Builder, v kdl.Value) {
	if v.Typed {
		fmt.Fprintf(b, "(%q)", v.Type)
	}
	switch v.Kind {
	case kdl.String:
		fmt.Fprintf(b, "s%q", v.Str())
	case kdl.Bool:
		fmt.Fprintf(b, "b%v", v.Bool())
	case kdl.Integer, kdl.Float:
		fmt.Fprintf(b, "n%s", v.NumberText())
	default:
		b.WriteString("null")
	}
}
