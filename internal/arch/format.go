package arch

import (
	kdl "github.com/locusipse/kdl-go"
)

// Result is what formatting one graph file did.
type Result struct {
	Out      []byte
	Assigned []string // the IDs minted, in file order
}

// Format gives every node with a known kind and no id a freshly minted one.
// The rest of the file is written as kdl-go round-trips it: comments,
// spacing and commented-out lines stay as they were. Nodes that are
// commented out get no id.
func Format(doc *kdl.Document) Result {
	var res Result
	var visit func(nodes []*kdl.Node)
	visit = func(nodes []*kdl.Node) {
		for _, n := range kdl.Active(nodes) {
			if n.Name == "node" && entry(n, "id") == nil {
				if id, ok := Mint(prop(n, "kind")); ok {
					n.SetProp("id", kdl.NewString(id))
					res.Assigned = append(res.Assigned, id)
				}
			}
			if n.Name == "node" {
				visit(n.ChildNodes())
			}
		}
	}
	visit(doc.Nodes)
	doc.QuoteStrings = true
	res.Out = doc.Bytes()
	return res
}
