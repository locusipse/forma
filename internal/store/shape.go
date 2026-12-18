package store

import (
	"fmt"
	"sort"

	"github.com/locusipse/forma/internal/arch"
)

// HubThreshold is how many architecture nodes may require one node before
// the node is a hub: a node required by more than this many others is one.
const HubThreshold = 5

// A ShapeRow is one mechanical finding about the shape of the whole graph:
// an orphan, an unlanded feature, a cross-system requirement or a hub. Its
// fields are those of a GapRow, so both queries answer in one format.
type ShapeRow struct {
	File      string
	Line, Col int
	Code, Msg string
	Ord       int
}

// The codes of the shape rows.
const (
	ShapeOrphan      = "orphan"
	ShapeUnlanded    = "unlanded"
	ShapeCrossSystem = "cross-system"
	ShapeHub         = "hub"
)

// shapeRows finds the shape rows of the nodes and edges of a snapshot.
//
//   - orphan: an architecture node that no node requires, so no feature lands
//     on it. A system, an outside node, a command-line (an entry point that
//     people run, so nothing is meant to require it) and a node nested in
//     another node (reached through its parent) are not reported.
//   - unlanded: a feature that requires nothing.
//   - cross-system: a node that requires a node of another system, and not
//     that system itself, so it reaches past the system's exposed edge. A
//     feature may land on a component in any system and is not reported.
//   - hub: an architecture node, other than an outside node, that more than
//     HubThreshold other architecture nodes require. Features do not count: a
//     feature says what a node is for, a requiring component is what couples
//     to it.
func shapeRows(s Snapshot) []ShapeRow {
	byID := map[string]NodeRow{}
	for _, n := range s.Nodes {
		byID[n.ID] = n
	}
	// A parked node is left out, and so is every edge that has one at an end.
	parked := func(id string) bool { return byID[id].Status == arch.StatusParked }
	required := map[string]map[string]bool{} // target -> the nodes that require it
	lands := map[string]int{}                // feature -> nodes it requires
	var rows []ShapeRow
	add := func(n NodeRow, code, format string, args ...any) {
		rows = append(rows, ShapeRow{File: n.File, Line: n.Line, Col: n.Col, Code: code, Msg: fmt.Sprintf(format, args...), Ord: len(rows)})
	}
	for _, e := range s.Edges {
		if e.Rel != "requires" || parked(e.Src) || parked(e.Dst) {
			continue
		}
		if required[e.Dst] == nil {
			required[e.Dst] = map[string]bool{}
		}
		required[e.Dst][e.Src] = true
		from, to := byID[e.Src], byID[e.Dst]
		if from.Kind == "feature" {
			lands[e.Src]++
			continue
		}
		if to.System != "" && to.System != from.System && to.Name != to.System {
			add(from, ShapeCrossSystem, "%q requires %q, a part of system %q: require %q and use what it exposes",
				from.Name, to.Name, to.System, to.System)
		}
	}
	for _, n := range s.Nodes {
		if parked(n.ID) {
			continue
		}
		if n.Kind == "feature" && lands[n.ID] == 0 {
			add(n, ShapeUnlanded, "feature %q lands on nothing: it requires no node", n.Name)
		}
		if fam, _ := arch.FamilyOf(n.Kind); fam != arch.FamilyArchitecture {
			continue
		}
		if len(required[n.ID]) == 0 && !orphanExempt(n, byID) {
			add(n, ShapeOrphan, "%q is required by no node, so no feature lands on it", n.Name)
		}
		if n.Kind == "outside" {
			continue
		}
		var by []string
		for src := range required[n.ID] {
			if f, _ := arch.FamilyOf(byID[src].Kind); f == arch.FamilyArchitecture {
				by = append(by, byID[src].Name)
			}
		}
		if len(by) > HubThreshold {
			add(n, ShapeHub, "%q is required by %d nodes, more than %d", n.Name, len(by), HubThreshold)
		}
	}
	sortShape(rows)
	return rows
}

// orphanExempt reports whether a node with no requirer is still where it
// should be: a system, an outside node, a command-line, or a node nested
// inside a component.
func orphanExempt(n NodeRow, byID map[string]NodeRow) bool {
	switch n.Kind {
	case "system", "outside", "command-line":
		return true
	}
	parent, ok := byID[n.Parent]
	return ok && parent.Kind != "system"
}

func sortShape(rows []ShapeRow) {
	less := func(a, b ShapeRow) bool {
		switch {
		case a.File != b.File:
			return a.File < b.File
		case a.Line != b.Line:
			return a.Line < b.Line
		case a.Col != b.Col:
			return a.Col < b.Col
		case a.Code != b.Code:
			return a.Code < b.Code
		}
		return a.Msg < b.Msg
	}
	sort.Slice(rows, func(i, j int) bool { return less(rows[i], rows[j]) })
	for i := range rows {
		rows[i].Ord = i
	}
}
