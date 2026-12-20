package impact

import (
	"encoding/json"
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

// An accept line is stated whole, so that changing what it checks loses it
// as it was: its name, then its given, when and then, each as the lines
// joined with commas. A budget is its measure and its limit.
func acceptText(name, detail string) string {
	var d struct{ Given, When, Then []string }
	if json.Unmarshal([]byte(detail), &d) != nil {
		return name
	}
	// A name that ends a sentence needs no colon after it.
	text := name
	if !strings.HasSuffix(strings.TrimSpace(name), ".") {
		text += ":"
	}
	sep := " "
	for _, part := range []struct {
		word  string
		lines []string
	}{{"given", d.Given}, {"when", d.When}, {"then", d.Then}} {
		if len(part.lines) > 0 {
			text += sep + part.word + " " + strings.Join(part.lines, ", ")
			sep = "; "
		}
	}
	return text
}

func budgetText(measure, under string) string {
	if collapse(under) == "" {
		return measure
	}
	return measure + " under " + under
}

// nodeRules is the rules one node states.
type nodeRules struct {
	id    string
	rules []rule
}

// rulesOf lists the rules each node of a graph states, in the order the
// nodes first state one: a node's own duplicates are listed once. A node that
// is parked still states its rules: the comparison reads what the files say.
func rulesOf(in Graph) []nodeRules {
	var out []nodeRules
	at := map[string]int{}
	seen := map[string]map[rule]bool{}
	add := func(id, kind, text string) {
		text = collapse(text)
		if text == "" {
			return
		}
		r := rule{kind, text}
		if seen[id] == nil {
			seen[id] = map[rule]bool{}
			at[id] = len(out)
			out = append(out, nodeRules{id: id})
		}
		if seen[id][r] {
			return
		}
		seen[id][r] = true
		out[at[id]].rules = append(out[at[id]].rules, r)
	}
	for _, e := range in.Snap.Evals {
		switch e.Kind {
		case RuleInvariant, RulePromise:
			add(e.Node, e.Kind, e.Text)
		case RuleAccept:
			add(e.Node, e.Kind, acceptText(e.Text, e.Detail))
		case RuleBudget:
			add(e.Node, e.Kind, budgetText(e.Text, e.Under))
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
	return out
}

// lostRules lists the rules of base that cur does not state anywhere, sorted
// by the name of the node that stated each, then its ID, kind and text.
func lostRules(base, cur Graph) []LostRule {
	kept := map[rule]bool{}
	for _, nr := range rulesOf(cur) {
		for _, r := range nr.rules {
			kept[r] = true
		}
	}
	out := []LostRule{}
	for _, nr := range rulesOf(base) {
		n := base.G.ByID(nr.id)
		if n == nil {
			continue
		}
		for _, r := range nr.rules {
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
