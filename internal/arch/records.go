package arch

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"

	"github.com/locusipse/forma/internal/diag"
)

// The statuses of nodes and records. A node other than a record is active
// unless it is parked; the statuses of a record are those of its template.
const (
	StatusActive     = "active"
	StatusParked     = "parked"
	StatusAccepted   = "accepted"
	StatusSuperseded = "superseded"
	StatusOpen       = "open"
	StatusAnswered   = "answered"
	StatusRejected   = "rejected"
	StatusNew        = "new"
	StatusProcessed  = "processed"
	StatusSetAside   = "set-aside"
)

// RecordMoves are the moves of a record's status that the program makes, by
// kind and from the status the record has. Any other move is refused. A drop
// becomes processed when a change set is made from it, not by a move of its own.
var RecordMoves = map[string]map[string][]string{
	"question": {StatusOpen: {StatusAnswered}},
	"proposal": {StatusOpen: {StatusAccepted, StatusRejected}},
	"decision": {StatusAccepted: {StatusSuperseded}},
	DropKind:   {StatusNew: {StatusSetAside}, StatusSetAside: {StatusNew}},
}

// OwnParked reports whether the node's own status is parked. A record is
// never parked by its own status, which is its own to hold.
func (n *Node) OwnParked() bool { return n.Manifest.Status == StatusParked }

// Parked reports whether the node is parked, by its own status or because a
// node it is nested under is: parking a node parks everything nested under
// it, records included, as a parked block took what was nested in it. A
// parked node is left out of the build plan and the projections, and a query
// still answers for it.
func (n *Node) Parked() bool {
	seen := map[*Node]bool{}
	for c := n; c != nil && !seen[c]; c = c.Parent {
		if c.OwnParked() {
			return true
		}
		seen[c] = true
	}
	return false
}

// IsRecord reports whether the node is a decision, a proposal, a question or a
// drop.
func (n *Node) IsRecord() bool { return isRecord(n.Kind) }

// Prose returns the text of the node's prose file, the one file of its
// manifest with the type prose. A node with no prose file has the empty
// text. A record lists at most one (lint reports more); where a node lists
// several, the first is the one read.
func (n *Node) Prose() (string, error) {
	for _, f := range n.Manifest.Files {
		if f.Type != "prose" {
			continue
		}
		b, err := os.ReadFile(filepath.Join(n.Manifest.Dir, filepath.FromSlash(path.Clean(f.Path))))
		if err != nil {
			return "", fmt.Errorf("read the prose of %s: %w", n.ID, err)
		}
		return string(b), nil
	}
	return "", nil
}

// records checks the rules of the record templates that the schema cannot
// state, which need the other nodes: a decision is replaced by a decision, a
// record has at most one prose file, an answer is one of the question's
// options, a record that cites a decision that is superseded says so, a drop
// holds the text it was given, and only a proposal holds a change.
func (g *Graph) records() []diag.Problem {
	var problems []diag.Problem
	decision := func(n *Node, field, self, id string) {
		t := g.byID[id]
		switch {
		case id == "" || t == nil:
			// absent, or reported as an unknown reference
		case t == n:
			problems = append(problems, fileErr(n.File(), field, "record-template", "%s", self))
		case t.Kind != "decision":
			problems = append(problems, fileErr(n.File(), field, "record-template", "%s is a %s: a decision is replaced by another decision", id, t.Kind))
		}
	}
	for _, n := range g.Nodes {
		problems = append(problems, changeProblems(n)...)
		if !n.IsRecord() {
			continue
		}
		m := n.Manifest
		decision(n, "supersedes", "a decision cannot supersede itself", m.Supersedes)
		decision(n, "supersededBy", "a decision cannot be superseded by itself", m.SupersededBy)
		if m.Answer != "" && !slices.Contains(m.Options, m.Answer) {
			problems = append(problems, fileErr(n.File(), "answer", "record-template",
				"%q is not one of the question's options", m.Answer))
		}
		prose := 0
		for i, f := range m.Files {
			if f.Type != "prose" {
				continue
			}
			if prose++; prose > 1 {
				problems = append(problems, fileErr(n.File(), fmt.Sprintf("files[%d]", i), "record-template",
					"a record has at most one prose file, and %q is a second", f.Path))
			}
		}
		if n.Kind == DropKind {
			problems = append(problems, dropProblems(n)...)
		}
		for i, c := range m.Cites {
			t := g.byID[c.Ref]
			if t != nil && t.Kind == "decision" && t.Manifest.Status == StatusSuperseded && !c.Superseded {
				problems = append(problems, fileErr(n.File(), fmt.Sprintf("cites[%d]", i), "uncited-supersede",
					"%q is superseded; write \"superseded\": true on the cite to cite it", t.Path))
			}
		}
	}
	return problems
}

// ScopeOf lists the node and the nodes it is under, the node first and the
// product last.
func (n *Node) ScopeOf() []*Node {
	var out []*Node
	seen := map[*Node]bool{}
	for c := n; c != nil && !seen[c]; c = c.Parent {
		seen[c] = true
		out = append(out, c)
	}
	return out
}

// RecordsAbout finds the records that apply to a node: those about the node
// itself or about a node it is under, up to the product. The decisions that
// bind it are the accepted ones; a superseded decision binds nothing. The
// open ones are the questions and proposals not yet answered, accepted or
// rejected. A record nested under a parked node is parked with it and
// binds nothing. Each list is in the order the records were minted.
func (g *Graph) RecordsAbout(n *Node) (bound, open []*Node) {
	scope := map[string]bool{}
	for _, s := range n.ScopeOf() {
		scope[s.ID] = true
	}
	for _, r := range g.Nodes {
		if !r.IsRecord() || r.Parked() {
			continue
		}
		about := false
		for _, id := range r.Manifest.About {
			if scope[id] {
				about = true
				break
			}
		}
		switch {
		case !about:
		case r.Kind == "decision" && r.Manifest.Status == StatusAccepted:
			bound = append(bound, r)
		case r.Kind != "decision" && r.Manifest.Status == StatusOpen:
			open = append(open, r)
		}
	}
	byMinted(bound)
	byMinted(open)
	return bound, open
}

// DecisionsFor finds the decisions that bind the answer to a question or a
// proposal: those that bind a node it is about (see RecordsAbout), each once,
// in the order they were minted. A decision is not answered, so it has none.
func (g *Graph) DecisionsFor(r *Node) []*Node {
	if r.Kind != "question" && r.Kind != "proposal" {
		return nil
	}
	var out []*Node
	seen := map[*Node]bool{}
	for _, id := range r.Manifest.About {
		n := g.byID[id]
		if n == nil {
			continue
		}
		bound, _ := g.RecordsAbout(n)
		for _, d := range bound {
			if !seen[d] {
				seen[d] = true
				out = append(out, d)
			}
		}
	}
	byMinted(out)
	return out
}

// SortMinted orders nodes as a graph does: by when each was minted, then by ID.
func SortMinted(nodes []*Node) { byMinted(nodes) }

// byMinted orders nodes by the UUID of their IDs, which sorts by the time
// each was minted, then by ID.
func byMinted(nodes []*Node) {
	uuid := func(id string) string {
		if _, u, ok := ParseID(id); ok {
			return u
		}
		return id
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		a, b := uuid(nodes[i].ID), uuid(nodes[j].ID)
		if a != b {
			return a < b
		}
		return nodes[i].ID < nodes[j].ID
	})
}
