// Package format rewrites Forma's source files in one canonical layout and
// gives every rule that lacks one an id.
package format

import (
	"regexp"
	"strconv"
	"strings"

	kdl "github.com/locusipse/kdl-go"
)

// Result is what formatting one file did.
type Result struct {
	Out      []byte
	Assigned []string // the ids written, in order
}

// ruleNodes are the nodes that carry an id, and the suffix their ids take
// after the owner's name: accept and policy lines number plainly,
// invariants and quality requirements with inv and q.
var ruleNodes = map[string]string{
	"accept":    "",
	"must":      "",
	"never":     "",
	"invariant": "inv",
	"quality":   "q",
}

// owners are the nodes whose name prefixes the ids of the rules inside.
var owners = map[string]bool{"feature": true, "domain": true, "policy": true}

// Source formats one parsed source document. Each rule with no id gets
// one made of its owner's name, a dot, its kind's suffix and the next
// number after the highest the owner already uses, parked rules counted,
// so that an id in the file is never reused.
func Source(doc *kdl.Document) Result {
	var res Result
	used := map[string]bool{}
	walk(doc.Nodes, func(n *kdl.Node) {
		if v, ok := n.Prop("id"); ok {
			used[v.Str()] = true
		}
	})
	var visit func(nodes []*kdl.Node, owner string)
	visit = func(nodes []*kdl.Node, owner string) {
		for _, n := range nodes {
			if n.CommentedOut {
				continue
			}
			name := owner
			if owners[n.Name] {
				if args := n.Args(); len(args) > 0 {
					name = args[0].Str()
				}
			}
			if suffix, ok := ruleNodes[n.Name]; ok && owner != "" {
				if _, has := n.Prop("id"); !has {
					id := next(owner, suffix, used)
					used[id] = true
					n.SetProp("id", kdl.NewString(id))
					res.Assigned = append(res.Assigned, id)
				}
			}
			visit(n.ChildNodes(), name)
		}
	}
	visit(doc.Nodes, "")
	doc.QuoteStrings = true
	res.Out = doc.Tidy()
	return res
}

func next(owner, suffix string, used map[string]bool) string {
	prefix := owner + "." + suffix
	re := regexp.MustCompile("^" + regexp.QuoteMeta(prefix) + `(\d+)$`)
	max := 0
	for id := range used {
		if m := re.FindStringSubmatch(id); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > max {
				max = n
			}
		}
	}
	return prefix + strconv.Itoa(max+1)
}

// walk calls f on every node, commented out or not.
func walk(nodes []*kdl.Node, f func(*kdl.Node)) {
	for _, n := range nodes {
		f(n)
		walk(n.ChildNodes(), f)
		for _, b := range n.CommentedBlocks() {
			walk(b.Nodes, f)
		}
	}
}

// IsSource reports whether a file name is one fmt rewrites.
func IsSource(name string) bool { return strings.HasSuffix(name, ".kdl") }
