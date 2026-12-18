// Package units reads the build units of an architecture graph: one unit per
// component, the features that land on each, the order the units are built
// in, and the level four spec of each. It works on the rows that
// store.Derive reads from a graph without lint errors, and on the graph's
// manifests for what the rows do not hold.
package units

import (
	"fmt"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
)

// Where the program writes, relative to the project folder.
const (
	SpecDir  = "generated/specs"
	PlanFile = "generated/plan.json"
)

// IsUnitKind reports whether nodes of a kind are units: the components. A
// system and an outside node are not, and neither are the features and the
// records, which are not built.
func IsUnitKind(kind string) bool {
	switch kind {
	case "service", "library", "data-model", "command-line":
		return true
	}
	return false
}

// SpecPath is the path of a unit's spec, relative to the project folder.
func SpecPath(name string) string { return SpecDir + "/" + name + ".md" }

// A Unit is one component. Its spec covers the component's own lines and not
// the code of the nodes nested in it, which are units of their own.
type Unit struct {
	Name     string // the dotted name
	Node     *arch.Node
	Row      store.NodeRow
	Waits    []*Unit   // the units it requires, by name
	Features []Feature // the features that land on it, by name
}

// A Feature is a feature as it lands on one unit: the feature's change to
// that unit.
type Feature struct {
	Name string // the dotted name
	Node *arch.Node
	Row  store.NodeRow
	Uses []store.Use // what the feature's requires line says it uses of the unit
}

// A Set is the units of a graph and the rows the specs are written from.
type Set struct {
	Units []*Unit // by name

	byID    map[string]*Unit
	rows    map[string]store.NodeRow
	edges   map[string][]store.EdgeRow // by source ID, in file order
	about   map[string][]string        // by node ID: the IDs of the records about it, in file order
	exposes map[string][]store.ExposeRow
	evals   map[string][]store.EvalRow

	g *arch.Graph
}

// A CaseError is two units whose names are equal ignoring case. A
// case-insensitive file system would keep one spec file for both.
type CaseError struct{ A, B string }

func (e *CaseError) Error() string {
	return fmt.Sprintf("the units %q and %q have names equal ignoring case, so their specs would be one file on a case-insensitive file system", e.A, e.B)
}

// New reads the units of a graph from its snapshot (store.Derive). The graph
// must have no lint errors. A parked node is left out: a parked component is
// no unit and so is not in the plan, a parked feature lands on no unit, and no
// unit waits on a parked component. The parked node stays among the graph and
// the rows, so it is still named and still answers a query. The spec of a unit
// carries the prose of the decisions that bind it, which the snapshot holds as
// the text of each record.
//
// It fails for a unit whose name cannot be a file name and for two units
// whose names are equal ignoring case, which would be one spec file on a
// case-insensitive file system.
func New(g *arch.Graph, snap store.Snapshot) (*Set, error) {
	s := &Set{
		g: g, byID: map[string]*Unit{}, rows: map[string]store.NodeRow{},
		edges: map[string][]store.EdgeRow{}, about: map[string][]string{},
		exposes: map[string][]store.ExposeRow{}, evals: map[string][]store.EvalRow{},
	}
	return s.read(snap)
}

// read fills the set from the rows of a snapshot. A node whose status is
// parked is no unit and lands no change: it is left out of the units, the
// waits and the features, and stays among the rows so a spec can still name
// it.
func (s *Set) read(snap store.Snapshot) (*Set, error) {
	for _, r := range snap.Nodes {
		s.rows[r.ID] = r
	}
	for _, e := range snap.Edges {
		s.edges[e.Src] = append(s.edges[e.Src], e)
		if e.Rel == "about" {
			s.about[e.Dst] = append(s.about[e.Dst], e.Src)
		}
	}
	for _, x := range snap.Exposes {
		s.exposes[x.Node] = append(s.exposes[x.Node], x)
	}
	for _, e := range snap.Evals {
		s.evals[e.Node] = append(s.evals[e.Node], e)
	}
	folded := map[string]string{}
	for _, r := range snap.Nodes {
		if !IsUnitKind(r.Kind) || r.Status == arch.StatusParked {
			continue
		}
		if strings.ContainsAny(r.Name, `/\`) {
			return nil, fmt.Errorf("%s: the name %q cannot be a file name of a spec", r.File, r.Name)
		}
		key := strings.ToLower(r.Name)
		if other, dup := folded[key]; dup {
			a, b := other, r.Name
			if b < a {
				a, b = b, a
			}
			return nil, &CaseError{A: a, B: b}
		}
		folded[key] = r.Name
		u := &Unit{Name: r.Name, Node: s.g.ByID(r.ID), Row: r}
		s.Units = append(s.Units, u)
		s.byID[r.ID] = u
	}
	sort.Slice(s.Units, func(i, j int) bool { return s.Units[i].Name < s.Units[j].Name })
	for _, u := range s.Units {
		seen := map[string]bool{}
		for _, e := range s.edges[u.Row.ID] {
			if w := s.byID[e.Dst]; e.Rel == "requires" && w != nil && !seen[w.Name] {
				seen[w.Name] = true
				u.Waits = append(u.Waits, w)
			}
		}
		sort.Slice(u.Waits, func(i, j int) bool { return u.Waits[i].Name < u.Waits[j].Name })
	}
	for _, r := range snap.Nodes {
		if r.Kind != "feature" || r.Status == arch.StatusParked {
			continue
		}
		for _, e := range s.edges[r.ID] {
			if u := s.byID[e.Dst]; e.Rel == "requires" && u != nil {
				u.Features = append(u.Features, Feature{Name: r.Name, Node: s.g.ByID(r.ID), Row: r, Uses: e.Uses})
			}
		}
	}
	for _, u := range s.Units {
		sort.SliceStable(u.Features, func(i, j int) bool { return u.Features[i].Name < u.Features[j].Name })
		// a feature that requires a unit twice is one change to it
		out := u.Features[:0]
		for _, f := range u.Features {
			if len(out) > 0 && out[len(out)-1].Name == f.Name {
				out[len(out)-1].Uses = append(out[len(out)-1].Uses, f.Uses...)
				continue
			}
			out = append(out, f)
		}
		u.Features = out
	}
	return s, nil
}

// Unit finds a unit by its dotted name.
func (s *Set) Unit(name string) *Unit {
	for _, u := range s.Units {
		if u.Name == name {
			return u
		}
	}
	return nil
}
