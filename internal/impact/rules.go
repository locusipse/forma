package impact

import (
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/arch"
)

// The kinds of rule. The first four are the kinds of eval of the same
// names; the others are an entry of an exposure's fails, a term a node
// exposes and a decision that is accepted.
const (
	RuleInvariant = "invariant"
	RuleAccept    = "accept"
	RulePromise   = "promise"
	RuleBudget    = "budget"
	RuleFails     = "fails"
	RuleTerm      = "term"
	RuleDecision  = "decision"
)

// A LostRule is a rule of the base graph that no node of the current graph
// states: the same kind with the same text, spacing aside. Node is the node
// that stated it in the base graph, named as that graph names it. Text has
// its runs of spacing collapsed to one space.
type LostRule struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	Node Node   `json:"node"`
}

// A rule is a kind and a text.
type rule struct{ kind, text string }

// collapse puts the text on one line with single spaces, so that two texts
// differing in spacing alone are one rule.
func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

// rulesOf lists the rules each node of a graph states, by node ID, in the
// order the nodes come: a node's own duplicates are listed once. A node that
// is parked still states its rules: the comparison reads what the files say.
func rulesOf(in Graph) (map[string][]rule, []string) {
	by := map[string][]rule{}
	var order []string
	seen := map[string]map[rule]bool{}
	add := func(id, kind, text string) {
		text = collapse(text)
		if text == "" {
			return
		}
		r := rule{kind, text}
		if seen[id] == nil {
			seen[id] = map[rule]bool{}
			order = append(order, id)
		}
		if seen[id][r] {
			return
		}
		seen[id][r] = true
		by[id] = append(by[id], r)
	}
	for _, e := range in.Snap.Evals {
		switch e.Kind {
		case RuleInvariant, RuleAccept, RulePromise, RuleBudget:
			add(e.Node, e.Kind, e.Text)
		}
	}
	for _, n := range in.G.Nodes {
		for _, ex := range n.Manifest.Exposes {
			for _, name := range ex.Names {
				add(n.ID, RuleTerm, name)
			}
			for _, f := range ex.Fails {
				add(n.ID, RuleFails, f)
			}
		}
	}
	for _, row := range in.Snap.Nodes {
		if row.Kind == "decision" && row.Status == arch.StatusAccepted {
			add(row.ID, RuleDecision, row.Text)
		}
	}
	return by, order
}

// lostRules lists the rules of base that cur does not state anywhere, sorted
// by the name of the node that stated each, then its ID, kind and text.
func lostRules(base, cur Graph) []LostRule {
	kept := map[rule]bool{}
	now, _ := rulesOf(cur)
	for _, list := range now {
		for _, r := range list {
			kept[r] = true
		}
	}
	was, order := rulesOf(base)
	out := []LostRule{}
	for _, id := range order {
		n := base.G.ByID(id)
		if n == nil {
			continue
		}
		for _, r := range was[id] {
			if !kept[r] {
				out = append(out, LostRule{Kind: r.kind, Text: r.text, Node: nodeOf(n)})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.Node.Name != b.Node.Name:
			return a.Node.Name < b.Node.Name
		case a.Node.ID != b.Node.ID:
			return a.Node.ID < b.Node.ID
		case a.Kind != b.Kind:
			return a.Kind < b.Kind
		}
		return a.Text < b.Text
	})
	return out
}
