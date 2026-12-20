// Package impact compares two architecture graphs and reports what a change
// from one to the other touches: the nodes added, removed and changed, the
// units that go stale, the evals to run again and the rules the change loses.
// It reads two graphs without lint errors and their rows and nothing else: no
// program is run and no model is called, so the same two graphs give the same
// report.
package impact

import (
	"fmt"
	"sort"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// ReportVersion is the version of the report's JSON form. Version 2 added the
// lost rules.
const ReportVersion = 2

// A Graph is one side of a comparison: a graph of node folders with no lint
// errors and the rows derived from it.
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
	// LostRules are the rules of the base graph that no node of the current
	// graph states, sorted by the name of the node that stated them.
	LostRules []LostRule `json:"lostRules"`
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
		len(r.Units) == 0 && len(r.Evals) == 0 && len(r.LostRules) == 0
}

// A side is one graph of node folders read for comparison.
type side struct {
	g     *arch.Graph
	sums  map[string]string // by node ID: the hash of its folder and its full name
	unit  map[string]bool   // the IDs of the units: components that are not parked
	evals map[string]store.EvalRow
	lands map[string][]string // by feature ID: the IDs of the units it lands on
	deps  map[string][]string // by unit ID: the IDs of the units that require it
}

// read prepares one graph. The evals are those of the eval data file: the
// evals of a parked node are not in it, so they are not run.
func read(in Graph) (*side, error) {
	g := in.G
	// two units whose names are equal ignoring case have one spec file on a
	// case-insensitive file system: the comparison is refused
	if _, err := units.New(g, in.Snap); err != nil {
		return nil, err
	}
	s := &side{g: g, sums: map[string]string{}, unit: map[string]bool{}, evals: map[string]store.EvalRow{},
		lands: map[string][]string{}, deps: map[string][]string{}}
	for _, n := range g.Nodes {
		h, err := n.Hash()
		if err != nil {
			return nil, err
		}
		// the full name is not in the folder, but a spec is named by it
		s.sums[n.ID] = h + "\x00" + n.Path
		if units.IsUnitKind(n.Kind) && !n.Parked() {
			s.unit[n.ID] = true
		}
	}
	for _, n := range g.Nodes {
		if n.Parked() {
			continue
		}
		for _, r := range n.Manifest.Requires {
			if !s.unit[r.Node] {
				continue
			}
			switch {
			case s.unit[n.ID]:
				s.deps[r.Node] = append(s.deps[r.Node], n.ID)
			case n.Kind == "feature":
				s.lands[n.ID] = append(s.lands[n.ID], r.Node)
			}
		}
	}
	for _, e := range in.Snap.Evals {
		if n := g.ByID(e.Node); n != nil && !n.Parked() {
			s.evals[e.ID] = e
		}
	}
	return s, nil
}

// unitsOf names the units a change to a node touches: itself when it is a
// unit, the units a feature lands on, and the nearest unit that holds the
// node. A node that is parked is built nowhere. A record touches none here:
// what a decision touches is told by decided.
func (s *side) unitsOf(id string) []string {
	n := s.g.ByID(id)
	switch {
	case n == nil || n.IsRecord():
		return nil
	case s.unit[id]:
		return []string{id}
	case n.Parked():
		return nil
	}
	var out []string
	if n.Kind == "feature" {
		out = append(out, s.lands[id]...)
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if s.unit[p.ID] {
			out = append(out, p.ID)
			break
		}
	}
	return out
}

// decided names the units a decision touches: the units of each node it is
// about, and every unit under those nodes, because a decision about a node
// binds what is built inside it. Only a decision that is accepted binds, so
// a decision that is superseded, or parked with the scope it was written in,
// touches none.
func (s *side) decided(id string) []string {
	n := s.g.ByID(id)
	if n == nil || n.Kind != "decision" || n.Manifest.Status != arch.StatusAccepted || n.Parked() {
		return nil
	}
	var out []string
	for _, about := range n.Manifest.About {
		a := s.g.ByID(about)
		if a == nil {
			continue
		}
		out = append(out, s.unitsOf(about)...)
		var walk func(*arch.Node)
		walk = func(c *arch.Node) {
			for _, k := range c.Children {
				if s.unit[k.ID] {
					out = append(out, k.ID)
				}
				walk(k)
			}
		}
		walk(a)
	}
	return out
}

// requiredBy names the units that require a node, whether the node is a unit
// or a parked one: they wait on it, and a parked node is not waited on.
func (s *side) requiredBy(id string) []string {
	var out []string
	for _, n := range s.g.Nodes {
		if !s.unit[n.ID] {
			continue
		}
		for _, r := range n.Manifest.Requires {
			if r.Node == id {
				out = append(out, n.ID)
			}
		}
	}
	return out
}

// ownersOf names the units an eval belongs to: the evals of the node itself,
// and for an accept line of a feature the units it lands on. The other evals
// of a feature, its invariants and its contracts, are no unit's: the unit's
// spec does not list them.
func (s *side) ownersOf(e store.EvalRow) []string {
	n := s.g.ByID(e.Node)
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

// Compare reports what changed from base to cur, two graphs of node folders
// that have no lint errors.
//
// A node is changed when anything in its folder differs, or its full name
// does. A unit goes stale when it is added, removed or changed, when a
// feature that lands on it is, when a node that is neither a unit nor a
// record and sits inside it is, or when a decision about it, or about a node
// it is under, is added, changed, superseded or removed. A decision that is
// not accepted in either graph binds nothing in both, so a change to one
// makes no unit stale; neither does a proposal or a question, which are not
// built. A node that is parked or unparked, by its own status or by a node
// it is under, changes what is built, and the units that require it go
// stale because what they wait on changed. Then every unit that requires a
// stale unit goes stale, through however many requires. A parked node is no
// unit: a change to it makes none stale.
//
// The evals to run again are those of the stale units (a feature's accept
// lines belong to the units it lands on) and those added, removed or changed.
// The evals of a parked node are in neither graph's eval data file, so
// parking one removes them and unparking one adds them.
//
// A rule is lost when the base graph states it and the current graph states
// it nowhere: see LostRule. Reporting a lost rule fails nothing.
func Compare(baseIn, curIn Graph) (Report, error) {
	b, err := read(baseIn)
	if err != nil {
		return Report{}, fmt.Errorf("the base graph: %w", err)
	}
	c, err := read(curIn)
	if err != nil {
		return Report{}, err
	}
	base, cur := baseIn.G, curIn.G
	rep := Report{Forma: "impact", Version: ReportVersion,
		Nodes: Nodes{Added: []Node{}, Removed: []Node{}, Changed: []Node{}}, Units: []Unit{}, Evals: []EvalToRun{}, LostRules: []LostRule{}}

	roots := map[string]bool{}
	mark := func(ids ...[]string) {
		for _, list := range ids {
			for _, u := range list {
				if c.unit[u] {
					roots[u] = true
				}
			}
		}
	}
	touch := func(s *side, id string) {
		mark(s.unitsOf(id), s.decided(id))
	}
	for _, n := range cur.Nodes {
		old := base.ByID(n.ID)
		if old == nil {
			rep.Nodes.Added = append(rep.Nodes.Added, nodeOf(n))
			touch(c, n.ID)
			continue
		}
		changed := b.sums[n.ID] != c.sums[n.ID]
		if changed {
			rep.Nodes.Changed = append(rep.Nodes.Changed, nodeOf(n))
		}
		if flipped := old.Parked() != n.Parked(); changed || flipped {
			touch(b, n.ID)
			touch(c, n.ID)
			if flipped {
				mark(b.requiredBy(n.ID), c.requiredBy(n.ID))
			}
		}
	}
	for _, n := range base.Nodes {
		if cur.ByID(n.ID) == nil {
			rep.Nodes.Removed = append(rep.Nodes.Removed, nodeOf(n))
			touch(b, n.ID)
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
	stale := closeOver(c.deps, roots)
	for id := range stale {
		rep.Units = append(rep.Units, Unit{ID: id, Name: cur.ByID(id).Path})
	}
	sort.Slice(rep.Units, func(i, j int) bool {
		if rep.Units[i].Name != rep.Units[j].Name {
			return rep.Units[i].Name < rep.Units[j].Name
		}
		return rep.Units[i].ID < rep.Units[j].ID
	})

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
	rep.LostRules = lostRules(baseIn, curIn)
	return rep, nil
}

func nodeOf(n *arch.Node) Node { return Node{ID: n.ID, Kind: n.Kind, Name: n.Path} }

func sameEval(a, b store.EvalRow) bool {
	return a.Kind == b.Kind && a.Node == b.Node && a.Text == b.Text && a.Subject == b.Subject &&
		a.Under == b.Under && a.Detail == b.Detail
}

// closeOver returns the IDs in roots and those that depend on one of them,
// directly or through other units.
func closeOver(dependents map[string][]string, roots map[string]bool) map[string]bool {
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
