package impact

import (
	"fmt"
	"sort"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/units"
)

// A FolderReport is what changed between two graphs of node folders: the
// nodes that differ and the units that go stale. It has no evals yet, which
// need the rows of the view.
type FolderReport struct {
	Forma   string `json:"forma"`
	Version int    `json:"version"`
	Nodes   Nodes  `json:"nodes"`
	Units   []Unit `json:"units"`
}

// Empty reports whether the two graphs have nothing between them.
func (r FolderReport) Empty() bool {
	return len(r.Nodes.Added) == 0 && len(r.Nodes.Removed) == 0 && len(r.Nodes.Changed) == 0 && len(r.Units) == 0
}

// A folderSide is one graph of node folders read for comparison.
type folderSide struct {
	g     *arch.FolderGraph
	sums  map[string]string   // by node ID: the hash of its folder and its full name
	unit  map[string]bool     // the IDs of the units: components that are not parked
	lands map[string][]string // by feature ID: the IDs of the units it lands on
	deps  map[string][]string // by unit ID: the IDs of the units that require it
}

func readFolders(g *arch.FolderGraph) (*folderSide, error) {
	s := &folderSide{g: g, sums: map[string]string{}, unit: map[string]bool{}, lands: map[string][]string{}, deps: map[string][]string{}}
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
	return s, nil
}

// unitsOf names the units a change to a node touches: itself when it is a
// unit, the units a feature lands on, and the nearest unit that holds the
// node. A node that is parked is built nowhere. A record touches none here:
// what a decision touches is told by decided.
func (s *folderSide) unitsOf(id string) []string {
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
// binds what is built inside it.
func (s *folderSide) decided(id string) []string {
	n := s.g.ByID(id)
	if n == nil || n.Kind != "decision" {
		return nil
	}
	var out []string
	for _, about := range n.Manifest.About {
		a := s.g.ByID(about)
		if a == nil {
			continue
		}
		out = append(out, s.unitsOf(about)...)
		var walk func(*arch.FolderNode)
		walk = func(c *arch.FolderNode) {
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
func (s *folderSide) requiredBy(id string) []string {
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

// CompareFolders reports what changed from base to cur, two graphs of node
// folders that have no lint errors.
//
// A node is changed when anything in its folder differs, or its full name
// does. A unit goes stale when it is added, removed or changed, when a
// feature that lands on it is, when a node that is neither a unit nor a
// record and sits inside it is, or when a decision about it, or about a node
// it is under, is added, changed, superseded or removed. A proposal or a
// question is not built, so a change to one makes no unit stale. A node that
// is parked or unparked changes, and the units that require it go stale,
// because what they wait on changed. Then every unit that requires a stale
// unit goes stale, through however many requires. A parked node is no unit:
// a change to it makes none stale.
func CompareFolders(base, cur *arch.FolderGraph) (FolderReport, error) {
	b, err := readFolders(base)
	if err != nil {
		return FolderReport{}, fmt.Errorf("the base graph: %w", err)
	}
	c, err := readFolders(cur)
	if err != nil {
		return FolderReport{}, err
	}
	rep := FolderReport{Forma: "impact", Version: ReportVersion,
		Nodes: Nodes{Added: []Node{}, Removed: []Node{}, Changed: []Node{}}, Units: []Unit{}}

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
	touch := func(s *folderSide, id string) {
		mark(s.unitsOf(id), s.decided(id))
	}
	for _, n := range cur.Nodes {
		old := base.ByID(n.ID)
		switch {
		case old == nil:
			rep.Nodes.Added = append(rep.Nodes.Added, folderNodeOf(n))
			touch(c, n.ID)
		case b.sums[n.ID] != c.sums[n.ID]:
			rep.Nodes.Changed = append(rep.Nodes.Changed, folderNodeOf(n))
			touch(b, n.ID)
			touch(c, n.ID)
			if old.Parked() != n.Parked() {
				mark(b.requiredBy(n.ID), c.requiredBy(n.ID))
			}
		}
	}
	for _, n := range base.Nodes {
		if cur.ByID(n.ID) == nil {
			rep.Nodes.Removed = append(rep.Nodes.Removed, folderNodeOf(n))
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
	return rep, nil
}

func folderNodeOf(n *arch.FolderNode) Node { return Node{ID: n.ID, Kind: n.Kind, Name: n.Path} }

// closeOver returns the IDs in roots and those that depend on one of them,
// directly or through others.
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
