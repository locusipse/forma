package arch

import (
	"fmt"
	"strings"

	"github.com/locusipse/forma/internal/diag"
)

// semantics checks what only the whole graph can say about the nodes: what a
// requires names and reaches, the types of the contracts, and the mechanical
// gaps, which are warnings and fail nothing.
func (g *FolderGraph) semantics() []diag.Problem {
	var problems []diag.Problem
	terms := g.terms()
	for _, n := range g.Nodes {
		m := n.Manifest
		for i, req := range m.Requires {
			problems = append(problems, g.requires(n, i, req, terms)...)
		}
		for i, ex := range m.Exposes {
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

// requires checks one requires entry of a node: it names an architecture or
// outside node, that node is not parked while this one is active, it is not a
// part of a node this one is outside of, and what it uses is exposed.
func (g *FolderGraph) requires(n *FolderNode, i int, req Requirement, terms map[string]bool) []diag.Problem {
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

func nameOrID(n *FolderNode, id string) string {
	if n != nil {
		return n.Path
	}
	return id
}

// within reports whether n is outer or nested at any depth inside it.
func (n *FolderNode) within(outer *FolderNode) bool {
	seen := map[*FolderNode]bool{}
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
func (g *FolderGraph) terms() map[string]bool {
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
func typeProblem(n *FolderNode, field, text string, terms map[string]bool) []diag.Problem {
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
func (g *FolderGraph) gaps(n *FolderNode) []diag.Problem {
	if n.IsRecord() || n.Kind == "outside" || n.Kind == ProductKind || n.Parked() {
		return nil
	}
	var problems []diag.Problem
	m := n.Manifest
	evals := len(m.Accept) > 0 || len(m.Invariants) > 0
	for _, ex := range m.Exposes {
		if ex.Budget != nil || ex.Promise != "" {
			evals = true
		}
	}
	if !evals {
		problems = append(problems, g.warn(n, "no-evals", "%q has no accept, invariant, budget or promise", n.Path))
	}
	if fam, _ := FamilyOf(n.Kind); fam == FamilyArchitecture && n.Kind != "system" && m.Pattern == nil {
		problems = append(problems, g.warn(n, "no-pattern", "%q follows no pattern", n.Path))
	}
	return problems
}

// warn is a warning at the start of a node's manifest. It carries the text
// of the message alone: where it is, the gap row says by the node's file.
func (g *FolderGraph) warn(n *FolderNode, code, format string, args ...any) diag.Problem {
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
