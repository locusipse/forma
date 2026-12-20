package arch

import (
	"fmt"
	"slices"

	"github.com/locusipse/forma/internal/diag"
)

// Diagrams contains optional authored facts. Array order defines the order
// of messages. Entity declarations already live on data models.
type Diagrams struct {
	Sequences    []Scenario   `json:"sequences,omitempty"`
	Activity     *Behavior    `json:"activity,omitempty"`
	StateMachine *Behavior    `json:"stateMachine,omitempty"`
	Deployments  []Deployment `json:"deployments,omitempty"`
}
type Scenario struct {
	Parallel bool      `json:"parallel,omitempty"`
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Messages []Message `json:"messages"`
}
type Message struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	From      string `json:"from"`
	To        string `json:"to"`
	Operation string `json:"operation,omitempty"`
	ReplyTo   string `json:"replyTo,omitempty"`
	Label     string `json:"label,omitempty"`
}
type Behavior struct {
	Initial string `json:"initial"`
	Steps   []Step `json:"steps"`
}
type Step struct {
	ID    string       `json:"id"`
	Title string       `json:"title"`
	Next  []Transition `json:"next,omitempty"`
}
type Transition struct {
	To    string `json:"to"`
	Event string `json:"event"`
	Guard string `json:"guard,omitempty"`
}
type Deployment struct {
	Environment string `json:"environment"`
	Host        string `json:"host"`
	Artifact    string `json:"artifact"`
}

func (g *Graph) checkDiagrams(n *Node) []diag.Problem {
	var out []diag.Problem
	fail := func(field, why string) { out = append(out, fileErr(n.File(), field, "diagram", "%s", why)) }
	d := n.Manifest.Diagrams
	if len(d.Sequences) > 0 && n.Kind != "feature" {
		fail("sequences", "only a feature owns scenarios")
	}
	if d.Activity != nil && n.Kind != "feature" {
		fail("activity", "only a feature owns an activity")
	}
	family, _ := FamilyOf(n.Kind)
	if d.StateMachine != nil && family != FamilyArchitecture {
		fail("stateMachine", "expected an architecture node")
	}
	if len(d.Deployments) > 0 && n.Kind != "system" && n.Kind != "service" && n.Kind != "command-line" {
		fail("deployments", "expected a system, service or command-line node")
	}
	ids := map[string]bool{}
	for i, s := range d.Sequences {
		prefix := fmt.Sprintf("sequences[%d]", i)
		if ids[s.ID] {
			fail(prefix+".id", "duplicate scenario ID")
		}
		ids[s.ID] = true
		seen := map[string]bool{}
		reached := map[string]bool{n.ID: true}
		if s.Parallel && (len(s.Messages) < 4 || len(s.Messages)%2 != 0) {
			fail(prefix+".messages", "parallel scenarios need at least two call/reply pairs")
		}
		var stack []Message
		for j, m := range s.Messages {
			field := fmt.Sprintf("%s.messages[%d]", prefix, j)
			if s.Parallel && ((j%2 == 0 && (m.Kind != "call" || m.From != n.ID)) || (j%2 == 1 && m.Kind != "reply")) {
				fail(field, "each parallel branch must be a feature call followed by its reply")
			}
			if seen[m.ID] {
				fail(field+".id", "duplicate message ID")
			}
			seen[m.ID] = true
			if m.Kind == "reply" {
				if m.Operation != "" {
					fail(field+".operation", "a reply refers to a call by replyTo")
				}
				if len(stack) == 0 {
					fail(field+".replyTo", "no open call")
					continue
				}
				call := stack[len(stack)-1]
				if m.ReplyTo != call.ID || m.From != call.To || m.To != call.From {
					fail(field, "reply must reverse the innermost open call and name its ID")
					continue
				}
				stack = stack[:len(stack)-1]
				continue
			}
			if m.ReplyTo != "" {
				fail(field+".replyTo", "only replies may name a call")
			}
			if !reached[m.From] {
				fail(field+".from", "sender must be the feature or a previous recipient")
			}
			if len(stack) > 0 && stack[len(stack)-1].To != m.From {
				fail(field+".from", "only the current callee may send before replying")
			}
			from, to := g.byID[m.From], g.byID[m.To]
			if from == nil || to == nil || from == to {
				fail(field, "expected two distinct graph participants")
				continue
			}
			if !declared(from, to, m.Operation) {
				fail(field+".operation", "expected a required operation exposed by the receiver")
			}
			reached[m.To] = true
			if m.Kind == "call" {
				stack = append(stack, m)
			}
		}
		if len(stack) > 0 {
			fail(prefix+".messages", "missing reply to "+stack[len(stack)-1].ID)
		}
	}
	check := func(field string, b *Behavior) {
		if b == nil {
			return
		}
		steps := map[string]bool{}
		for i, v := range b.Steps {
			if steps[v.ID] {
				fail(fmt.Sprintf("%s.steps[%d].id", field, i), "duplicate step ID")
			}
			steps[v.ID] = true
		}
		if !steps[b.Initial] {
			fail(field+".initial", "unknown initial step")
		}
		for i, v := range b.Steps {
			for j, t := range v.Next {
				if !steps[t.To] {
					fail(fmt.Sprintf("%s.steps[%d].next[%d].to", field, i, j), "unknown transition target")
				}
			}
		}
	}
	check("activity", d.Activity)
	check("stateMachine", d.StateMachine)
	return out
}

func declared(from, to *Node, operation string) bool {
	for _, r := range from.Manifest.Requires {
		if r.Node != to.ID {
			continue
		}
		for _, use := range r.Uses {
			if use.Name != operation {
				continue
			}
			for _, ex := range to.Manifest.Exposes {
				if slices.Contains(ex.Names, operation) {
					return true
				}
			}
		}
	}
	return false
}
