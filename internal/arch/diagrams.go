package arch

import (
	"fmt"
	"slices"
	"strings"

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

// FanOut contains concurrent call/reply pairs owned by the enclosing callee.
type FanOut struct {
	Messages []Message `json:"messages"`
}
type BranchSequence struct {
	Messages []Message `json:"messages"`
}
type Alternative struct {
	ID       string    `json:"id"`
	Guard    string    `json:"guard"`
	Messages []Message `json:"messages"`
}
type Choice struct {
	Cases []Alternative `json:"cases"`
}
type Loop struct {
	Guard    string    `json:"guard"`
	Min      int       `json:"min"`
	Max      int       `json:"max"`
	Messages []Message `json:"messages"`
}

// Retry describes one logical call. The first attempt counts toward the limit.
type Retry struct {
	MaxAttempts int    `json:"maxAttempts"`
	Recovery    string `json:"recovery,omitempty"`
}

// CompensationPolicy bounds automatic cleanup before an optional human decision.
type CompensationPolicy struct {
	MaxAttempts int  `json:"maxAttempts"`
	ManualRetry bool `json:"manualRetry,omitempty"`
}

type Message struct {
	CompensationPolicy *CompensationPolicy `json:"compensationPolicy,omitempty"`
	Compensate         string              `json:"compensate,omitempty"`
	Retry              *Retry              `json:"retry,omitempty"`
	Choice             *Choice             `json:"choice,omitempty"`
	Loop               *Loop               `json:"loop,omitempty"`
	Sequence           *BranchSequence     `json:"sequence,omitempty"`
	FanOut             *FanOut             `json:"fanOut,omitempty"`
	ID                 string              `json:"id"`
	Kind               string              `json:"kind"`
	From               string              `json:"from,omitempty"`
	To                 string              `json:"to,omitempty"`
	Operation          string              `json:"operation,omitempty"`
	ReplyTo            string              `json:"replyTo,omitempty"`
	Label              string              `json:"label,omitempty"`
}
type Behavior struct {
	Initial string `json:"initial"`
	Steps   []Step `json:"steps"`
}
type Step struct {
	Kind  string       `json:"kind,omitempty"`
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
		var validate func(string, string, []Message, bool, int)
		validate = func(prefix, owner string, messages []Message, parallel bool, depth int) {
			if depth > 32 {
				fail(prefix, "parallel groups exceed depth 32")
				return
			}
			reached := map[string]bool{owner: true}
			if parallel && (len(messages) < 4 || len(messages)%2 != 0) {
				fail(prefix+".messages", "parallel scenarios need at least two call/reply pairs")
			}
			mixed := !parallel && (depth > 0 || slices.ContainsFunc(messages, func(m Message) bool { return m.Kind == "parallel" || m.Kind == "alt" || m.Kind == "loop" }))
			if mixed && len(messages) == 0 {
				fail(prefix+".messages", "a branch sequence cannot be empty")
			}
			var stack []Message
			for j, m := range messages {
				field := fmt.Sprintf("%s.messages[%d]", prefix, j)
				if p := m.CompensationPolicy; p != nil && (m.Compensate == "" || p.MaxAttempts < 1) {
					fail(field+".compensationPolicy", "expected a compensation operation and a positive attempt limit")
				}
				if m.Compensate != "" && (m.Kind != "call" || m.Sequence != nil || m.FanOut != nil) {
					fail(field+".compensate", "only a leaf call can declare compensation")
				}
				if m.Retry != nil && (m.Kind != "call" || m.Sequence != nil || m.FanOut != nil || m.Retry.MaxAttempts < 2) {
					fail(field+".retry", "expected a leaf call with at least two allowed attempts")
				}
				if (m.Choice != nil) != (m.Kind == "alt") || (m.Loop != nil) != (m.Kind == "loop") {
					fail(field, "alt requires choice and loop requires loop")
					continue
				}
				if m.Choice != nil || m.Loop != nil {
					if parallel || len(stack) > 0 || m.From != "" || m.To != "" || m.Operation != "" || m.ReplyTo != "" || m.Sequence != nil || m.FanOut != nil {
						fail(field, "conditional and loop steps belong between complete exchanges")
						continue
					}
					if seen[m.ID] {
						fail(field+".id", "duplicate message ID")
					}
					seen[m.ID] = true
					if m.Choice != nil {
						if len(m.Choice.Cases) < 2 {
							fail(field+".choice", "expected at least two alternatives")
						}
						cases, guards := map[string]bool{}, map[string]bool{}
						for k, c := range m.Choice.Cases {
							path := fmt.Sprintf("%s.choice.cases[%d]", field, k)
							guard := strings.TrimSpace(c.Guard)
							if cases[c.ID] || guards[guard] || guard == "" || c.ID == "" {
								fail(path, "expected unique case IDs and distinct nonempty guards")
							}
							cases[c.ID], guards[guard] = true, true
							validate(path, owner, c.Messages, false, depth+1)
						}
					} else {
						l := m.Loop
						if strings.TrimSpace(l.Guard) == "" || l.Min < 0 || l.Max < 1 || l.Min > l.Max {
							fail(field+".loop", "expected a guard and bounds with 0 <= min <= max and max >= 1")
						}
						validate(field+".loop", owner, l.Messages, false, depth+1)
					}
					continue
				}
				if mixed && m.Kind != "parallel" && ((len(stack) == 0 && (m.Kind != "call" || m.From != owner)) || (len(stack) > 0 && m.Kind != "reply")) {
					fail(field, "ordered steps need an owner call and reply or a parallel group")
				}
				if parallel && ((j%2 == 0 && (m.Kind != "call" || m.From != owner)) || (j%2 == 1 && m.Kind != "reply")) {
					fail(field, "each parallel branch must be a call from the group owner followed by its reply")
				}
				if m.Sequence != nil && (!parallel || m.Kind != "call" || m.FanOut != nil) {
					fail(field+".sequence", "only a parallel branch call without fanOut can own a sequence")
				}
				if m.Kind == "parallel" {
					if parallel || len(stack) > 0 || m.FanOut == nil || m.From != "" || m.To != "" || m.Operation != "" || m.ReplyTo != "" {
						fail(field, "a parallel step needs a fanOut between complete exchanges")
						continue
					}
					if seen[m.ID] {
						fail(field+".id", "duplicate message ID")
					}
					seen[m.ID] = true
					validate(field+".fanOut", owner, m.FanOut.Messages, true, depth+1)
					continue
				}
				if m.FanOut != nil && (!parallel || m.Kind != "call") {
					fail(field+".fanOut", "only a parallel call can own a nested group")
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
				if op := m.Compensate; op != "" && (op == m.Operation || (m.Retry != nil && op == m.Retry.Recovery) || !declared(from, to, op)) {
					fail(field+".compensate", "expected a distinct required undo operation exposed by the receiver")
				}
				if r := m.Retry; r != nil && r.Recovery != "" && (r.Recovery == m.Operation || !declared(from, to, r.Recovery)) {
					fail(field+".retry.recovery", "expected a distinct required operation exposed by the receiver")
				}
				if !declared(from, to, m.Operation) {
					fail(field+".operation", "expected a required operation exposed by the receiver")
				}
				reached[m.To] = true
				if m.Kind == "call" {
					if parallel && m.FanOut != nil {
						validate(field+".fanOut", m.To, m.FanOut.Messages, true, depth+1)
					}
					if parallel && m.Sequence != nil {
						validate(field+".sequence", m.To, m.Sequence.Messages, false, depth+1)
					}
					stack = append(stack, m)
				}
			}
			if len(stack) > 0 {
				fail(prefix+".messages", "missing reply to "+stack[len(stack)-1].ID)
			}
		}
		validate(prefix, n.ID, s.Messages, s.Parallel, 0)
	}
	check := func(field string, b *Behavior) {
		if b == nil {
			return
		}
		incoming := map[string]int{}
		for _, v := range b.Steps {
			for _, edge := range v.Next {
				incoming[edge.To]++
			}
		}
		steps := map[string]bool{}
		for i, v := range b.Steps {
			if steps[v.ID] {
				fail(fmt.Sprintf("%s.steps[%d].id", field, i), "duplicate step ID")
			}
			steps[v.ID] = true
			at := fmt.Sprintf("%s.steps[%d]", field, i)
			switch v.Kind {
			case "":
			case "final":
				if len(v.Next) != 0 {
					fail(at+".next", "a final node cannot have outgoing transitions")
				}
			case "state":
				if field != "stateMachine" {
					fail(at+".kind", "states belong to a state machine")
				}
			case "action", "fork", "join", "decision", "merge":
				if field != "activity" {
					fail(at+".kind", "activity nodes belong to an activity")
				}
				if v.Kind == "fork" || v.Kind == "decision" {
					if len(v.Next) < 2 {
						fail(at+".next", "expected at least two outgoing flows")
					}
					targets := map[string]bool{}
					guards := map[string]bool{}
					for _, edge := range v.Next {
						if v.Kind == "fork" && targets[edge.To] {
							fail(at+".next", "expected distinct parallel targets")
						}
						targets[edge.To] = true
						guard := strings.TrimSpace(edge.Guard)
						if v.Kind == "decision" && (guard == "" || guards[guard]) {
							fail(at+".next", "expected distinct nonempty decision guards")
						}
						guards[guard] = true
					}
				}
				if (v.Kind == "join" || v.Kind == "merge") && (incoming[v.ID] < 2 || len(v.Next) != 1) {
					fail(at, "expected multiple incoming flows and one outgoing flow")
				}
			default:
				fail(at+".kind", "unknown behavior node kind")
			}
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
