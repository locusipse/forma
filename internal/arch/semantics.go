package arch

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/diag"
)

// semantics checks what only the whole graph can say about the nodes: what a
// requires names and reaches, the types of the contracts, and the mechanical
// gaps, which are warnings and fail nothing.
func (g *Graph) semantics() []diag.Problem {
	var problems []diag.Problem
	terms := g.terms()
	own := projectOf(g.Dir)
	items := map[string]*Node{}
	for _, n := range g.Nodes {
		m := n.Manifest
		problems = append(problems, g.checkDiagrams(n)...)
		for i, req := range m.Requires {
			if !req.IsLink() {
				problems = append(problems, g.requires(n, i, req, terms)...)
			} else if p := checkLink(n, i, own); p != nil {
				problems = append(problems, *p)
			}
		}
		for i, ex := range m.Exposes {
			if ex.ID != "" {
				if first := items[ex.ID]; first != nil {
					problems = append(problems, fileErr(n.File(), fmt.Sprintf("exposes[%d].id", i), "duplicate-id",
						"%s is the ID of an item %q exposes too: an exposed item has its own ID", ex.ID, first.Path))
				} else {
					items[ex.ID] = n
				}
			}
			for _, list := range []struct {
				field string
				types []string
			}{{"takes", ex.Takes}, {"fails", ex.Fails}, {"gives", []string{ex.Gives}}} {
				for j, t := range list.types {
					if t == "" {
						continue
					}
					field := fmt.Sprintf("exposes[%d].%s", i, list.field)
					if list.field != "gives" {
						field = fmt.Sprintf("%s[%d]", field, j)
					}
					problems = append(problems, typeProblem(n, field, t, terms)...)
				}
			}
		}
		for i, ent := range m.Entities {
			for j, f := range ent.Fields {
				problems = append(problems, typeProblem(n, fmt.Sprintf("entities[%d].fields[%d].type", i, j), f.Type, terms)...)
			}
		}
		problems = append(problems, g.gaps(n)...)
	}
	return problems
}

// checkLink checks a link as far as one graph can: it reaches another project, and
// the node names each item once. The other side is not read.
func checkLink(n *Node, i int, own string) *diag.Problem {
	req := n.Manifest.Requires[i]
	field := fmt.Sprintf("requires[%d]", i)
	if req.Project == own {
		p := fileErr(n.File(), field+".project", "own-project", "a link reaches another project: require the node of this graph by its ID")
		return &p
	}
	for _, before := range n.Manifest.Requires[:i] {
		if before.Project == req.Project && before.Item == req.Item {
			p := fileErr(n.File(), field, "duplicate-link", "%q links to %s of %s twice", n.Path, req.Item, req.Project)
			return &p
		}
	}
	return nil
}

// projectOf is the ID of the project whose folder holds the graph folder, or
// "" when the graph is in no project folder.
func projectOf(graphDir string) string {
	abs, err := filepath.Abs(graphDir)
	if err != nil {
		return ""
	}
	src, err := os.ReadFile(filepath.Join(filepath.Dir(abs), "project.json"))
	if err != nil {
		return ""
	}
	var m struct {
		Forma string `json:"forma"`
		ID    string `json:"id"`
	}
	if json.Unmarshal(src, &m) != nil || m.Forma != "project" {
		return ""
	}
	return m.ID
}

// VisibleOutside reports whether what the node exposes can be required from
// outside the graph: the node is built, and is not a part of a node other than
// a system, as a requires within the graph may not reach into one.
func (n *Node) VisibleOutside() bool {
	p := n.Parent
	return !n.Parked() && (p == nil || p.Kind == "system" || p.Kind == ProductKind)
}

// requires checks one requires entry of a node: it names an architecture or
// outside node, that node is not parked while this one is active, it is not a
// part of a node this one is outside of, and what it uses is exposed.
func (g *Graph) requires(n *Node, i int, req Requirement, terms map[string]bool) []diag.Problem {
	var problems []diag.Problem
	field := fmt.Sprintf("requires[%d]", i)
	t := g.byID[req.Node]
	if len(req.Uses) == 0 && !n.Parked() {
		problems = append(problems, g.warn(n, "no-contract", "requires %q names nothing it uses", nameOrID(t, req.Node)))
	}
	if t == nil {
		return problems // reported as an unknown reference
	}
	if fam, ok := FamilyOf(t.Kind); ok && fam != FamilyArchitecture {
		return append(problems, fileErr(n.File(), field+".node", "wrong-kind", "requires names an architecture or outside node; %q is a %s", t.Path, t.Kind))
	}
	if t.Parked() && !n.Parked() {
		problems = append(problems, fileErr(n.File(), field+".node", "parked-reference",
			"%q is parked and %q is not: a parked node is left out of the build, so an active node cannot require it; park %q too or unpark %q", t.Path, n.Path, n.Path, t.Path))
	}
	if outer := t.Parent; outer != nil && outer.Kind != "system" && outer.Kind != ProductKind && !n.within(outer) {
		problems = append(problems, fileErr(n.File(), field+".node", "nested-reach",
			"%q is a part of %q, and %q is not inside it: require %q and use what it exposes", t.Path, outer.Path, n.Path, outer.Path))
	}
	exposed := map[string]bool{}
	for _, ex := range t.Manifest.Exposes {
		for _, name := range ex.Names {
			exposed[name] = true
		}
	}
	for _, u := range req.Uses {
		if !exposed[u.Name] && !n.Parked() {
			problems = append(problems, g.warn(n, "unexposed", "%q does not expose %q", t.Path, u.Name))
		}
	}
	return problems
}

func nameOrID(n *Node, id string) string {
	if n != nil {
		return n.Path
	}
	return id
}

// within reports whether n is outer or nested at any depth inside it.
func (n *Node) within(outer *Node) bool {
	seen := map[*Node]bool{}
	for c := n; c != nil && !seen[c]; c = c.Parent {
		if c == outer {
			return true
		}
		seen[c] = true
	}
	return false
}

// neutral are the types no node has to expose.
var neutral = []string{"text", "whole", "number", "truth", "bytes"}

// wrappers make a type of a type: list-of T and optional T.
var wrappers = []string{"list-of", "optional"}

// terms is every name a node of the graph exposes: the types of the graph
// besides the neutral ones. An entity is a term only when its data model
// exposes it.
func (g *Graph) terms() map[string]bool {
	terms := map[string]bool{}
	for _, n := range g.Nodes {
		for _, ex := range n.Manifest.Exposes {
			for _, name := range ex.Names {
				terms[name] = true
			}
		}
	}
	return terms
}

// typeProblem checks that the text is a type: a neutral type or an exposed
// term, alone or after list-of or optional.
func typeProblem(n *Node, field, text string, terms map[string]bool) []diag.Problem {
	words := strings.Fields(text)
	for len(words) > 0 && contains(wrappers, words[0]) {
		words = words[1:]
	}
	if len(words) == 1 && (contains(neutral, words[0]) || terms[words[0]]) {
		return nil
	}
	if len(words) == 1 {
		return []diag.Problem{fileErr(n.File(), field, "unknown-type", "%q is no type: it is neither one of %s nor a term some node exposes",
			words[0], strings.Join(neutral, ", "))}
	}
	return []diag.Problem{fileErr(n.File(), field, "unknown-type", "%q is no type: write one type, alone or after list-of or optional", text)}
}

// gaps reports the mechanical gaps of a node. A record, an outside node, the
// product and a parked node have none: they are not built.
func (g *Graph) gaps(n *Node) []diag.Problem {
	if n.IsRecord() || n.Kind == "outside" || n.Kind == ProductKind || n.Parked() {
		return nil
	}
	var problems []diag.Problem
	m := n.Manifest
	if !hasCheck(n) {
		problems = append(problems, g.warn(n, "no-evals", "%q has no accept, invariant, budget or promise", n.Path))
	}
	if fam, _ := FamilyOf(n.Kind); fam == FamilyArchitecture && n.Kind != "system" && m.Pattern == nil {
		problems = append(problems, g.warn(n, "no-pattern", "%q follows no pattern", n.Path))
	}
	return problems
}

// hasCheck reports whether a node has an accept line, an invariant, or a budget
// or promise on what it exposes.
func hasCheck(n *Node) bool {
	m := n.Manifest
	for _, ex := range m.Exposes {
		if ex.Budget != nil || ex.Promise != "" {
			return true
		}
	}
	return len(m.Accept) > 0 || len(m.Invariants) > 0
}

// Unchecked are the dotted names of the nodes among these IDs that are built and
// have nothing to hold the build to.
func (g *Graph) Unchecked(ids []string) []string {
	var names []string
	for _, id := range ids {
		if n := g.byID[id]; n != nil {
			for _, p := range g.gaps(n) {
				if p.Code == "no-evals" {
					names = append(names, n.Path)
				}
			}
		}
	}
	return names
}

// warn is a warning at the start of a node's manifest. It carries the text
// of the message alone: where it is, the gap row says by the node's file.
func (g *Graph) warn(n *Node, code, format string, args ...any) diag.Problem {
	return diag.Problem{Loc: diag.Loc{File: n.File(), Line: 1, Col: 1}, Severity: diag.Warning, Code: code, Msg: fmt.Sprintf(format, args...)}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
