package testutil

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A Node is one node folder a test wants: its name, its kind, the name of the
// node that is its parent and the other keys of its manifest. A string value
// of Props that starts with @ names another node of the graph, as written in
// Name, and is replaced by that node's ID wherever it stands in Props.
type Node struct {
	Name   string
	Kind   string
	ID     string // when empty, one is made
	Parent string // "" is the product
	Props  map[string]any
}

// A Graph is a graph of node folders a test has written.
type Graph struct {
	Dir string
	IDs map[string]string // by node name
}

// ID returns the ID of the node with the name.
func (g Graph) ID(name string) string { return g.IDs[name] }

var prefixes = map[string]string{
	"product": "PROD", "feature": "FEAT", "system": "SYS", "service": "SVC", "library": "LIB", "data-model": "DM",
	"command-line": "CLI", "outside": "OUT", "decision": "ADR", "proposal": "PROP", "question": "Q", "drop": "DROP",
}

// WriteGraph writes the nodes as node folders into dir, named by IDs that it
// makes (the same for the same nodes in the same order), with a product node
// called "product" that the nodes with no Parent take as their parent. It
// writes no file but node.json. It returns the IDs by name.
func WriteGraph(t *testing.T, dir string, nodes ...Node) Graph {
	t.Helper()
	g := Graph{Dir: dir, IDs: map[string]string{}}
	hasProduct := false
	for _, n := range nodes {
		hasProduct = hasProduct || n.Kind == "product"
	}
	if !hasProduct {
		nodes = append([]Node{{Name: "product", Kind: "product"}}, nodes...)
	}
	for i, n := range nodes {
		p, ok := prefixes[n.Kind]
		if !ok {
			t.Fatalf("testutil: %q is no kind", n.Kind)
		}
		g.IDs[n.Name] = n.ID
		if n.ID == "" {
			g.IDs[n.Name] = fmt.Sprintf("%s-01a27f60-0000-7000-8000-%012x", p, i+1)
		}
	}
	var product string
	for _, n := range nodes {
		if n.Kind == "product" {
			product = g.IDs[n.Name]
		}
	}
	var replace func(v any) any
	replace = func(v any) any {
		switch x := v.(type) {
		case string:
			if name, ok := strings.CutPrefix(x, "@"); ok {
				id, known := g.IDs[name]
				if !known {
					t.Fatalf("testutil: @%s names no node", name)
				}
				return id
			}
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = replace(e)
			}
			return out
		case map[string]any:
			out := map[string]any{}
			for k, e := range x {
				out[k] = replace(e)
			}
			return out
		}
		return v
	}
	for _, n := range nodes {
		m := map[string]any{"forma": "node", "version": 1, "id": g.IDs[n.Name], "kind": n.Kind, "name": n.Name, "files": []any{}}
		switch {
		case n.Kind == "product":
		case n.Parent == "":
			m["parent"] = product
		default:
			m["parent"] = replace("@" + n.Parent)
		}
		for k, v := range n.Props {
			m[k] = replace(v)
		}
		b, err := json.MarshalIndent(m, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(dir, g.IDs[n.Name])
		if err := os.MkdirAll(folder, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(folder, "node.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

// Lib is a library with a pattern, an invariant and the term api, which
// requires each node in requires and uses api of it: a node that lints with
// no warning.
func Lib(name, parent string, requires ...string) Node {
	var reqs []any
	for _, r := range requires {
		reqs = append(reqs, map[string]any{"node": "@" + r, "uses": []any{map[string]any{"name": "api"}}})
	}
	props := map[string]any{
		"pattern":    map[string]any{"name": "pure-library", "version": "1"},
		"invariants": []any{"x"},
		"exposes":    []any{map[string]any{"names": []any{"api"}, "promise": "p"}},
	}
	if reqs != nil {
		props["requires"] = reqs
	}
	return Node{Name: name, Kind: "library", Parent: parent, Props: props}
}

// System is a system with an invariant and the term run.
func System(name string) Node {
	return Node{Name: name, Kind: "system", Props: map[string]any{
		"intent":     "i",
		"invariants": []any{"x"},
		"exposes":    []any{map[string]any{"names": []any{"run"}, "promise": "p"}},
	}}
}

// Placement is the content of a placement file that places the nodes: each
// place is a node's name, a path and a language.
func Placement(g Graph, places ...[3]string) string {
	var list []any
	for _, p := range places {
		id, ok := g.IDs[p[0]]
		if !ok {
			id = p[0]
		}
		list = append(list, map[string]any{"node": id, "path": p[1], "language": p[2]})
	}
	b, _ := json.MarshalIndent(map[string]any{"forma": "placement", "version": 1, "places": list}, "", "  ")
	return string(b) + "\n"
}
