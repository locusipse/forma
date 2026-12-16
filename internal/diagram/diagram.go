// Package diagram writes the domain graph and the feature graph of an
// intent map as Mermaid or Graphviz, with an overlay of the imports found
// in code.
package diagram

import (
	"fmt"
	"strings"

	"github.com/locusipse/forma/internal/boundary"
	"github.com/locusipse/forma/internal/intent"
)

// Format is mermaid or dot.
type Format string

const (
	Mermaid Format = "mermaid"
	Dot     Format = "dot"
)

// NodeID is the Mermaid and Graphviz identifier of a name: letters and
// digits kept, every other character an underscore, behind a prefix that
// keeps a name such as end from being read as a keyword.
func NodeID(s string) string { return id(s) }

func id(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return "n_" + b.String()
}

// Domains writes the layered domain graph: domains as boxes grouped by
// level, highest first, and uses lines as arrows. With an overlay, every
// import edge found in code is drawn too: an undeclared one in red.
func Domains(m *intent.Map, f Format, overlay []boundary.Edge) string {
	s := m.System
	levels := append([]string{}, s.Levels...)
	byLevel := map[string][]*intent.Domain{}
	for _, d := range s.Domains {
		byLevel[d.Level] = append(byLevel[d.Level], d)
	}
	if len(levels) == 0 {
		levels = []string{""}
	}
	var b strings.Builder
	declared := map[[2]string]bool{}
	for _, d := range s.Domains {
		for _, u := range d.Uses {
			declared[[2]string{d.Name, u.Name}] = true
		}
	}
	switch f {
	case Dot:
		fmt.Fprintf(&b, "digraph %q {\n  rankdir=TB;\n  node [shape=box];\n", s.Name)
		for i := len(levels) - 1; i >= 0; i-- {
			lv := levels[i]
			fmt.Fprintf(&b, "  subgraph cluster_%d {\n    label=%q;\n", i, orLabel(lv))
			for _, d := range byLevel[lv] {
				fmt.Fprintf(&b, "    %s [label=%q];\n", id(d.Name), d.Name)
			}
			b.WriteString("  }\n")
		}
		for _, d := range s.Domains {
			for _, u := range d.Uses {
				fmt.Fprintf(&b, "  %s -> %s;\n", id(d.Name), id(u.Name))
			}
		}
		for _, e := range overlay {
			if e.From == boundary.TermsDomain || e.To == boundary.TermsDomain {
				continue
			}
			if e.Declared {
				fmt.Fprintf(&b, "  %s -> %s [style=dashed, label=\"%s\"];\n", id(e.From), id(e.To), count(e.Count, "import"))
			} else {
				fmt.Fprintf(&b, "  %s -> %s [color=red, fontcolor=red, label=\"%d undeclared\"];\n", id(e.From), id(e.To), e.Count)
			}
		}
		b.WriteString("}\n")
	default:
		b.WriteString("flowchart TB\n")
		for i := len(levels) - 1; i >= 0; i-- {
			lv := levels[i]
			fmt.Fprintf(&b, "    subgraph level_%d[%q]\n", i, orLabel(lv))
			for _, d := range byLevel[lv] {
				fmt.Fprintf(&b, "        %s[%q]\n", id(d.Name), d.Name)
			}
			b.WriteString("    end\n")
		}
		n := 0
		var red []int
		for _, d := range s.Domains {
			for _, u := range d.Uses {
				fmt.Fprintf(&b, "    %s --> %s\n", id(d.Name), id(u.Name))
				n++
			}
		}
		for _, e := range overlay {
			if e.From == boundary.TermsDomain || e.To == boundary.TermsDomain {
				continue
			}
			if e.Declared {
				fmt.Fprintf(&b, "    %s -. %s .-> %s\n", id(e.From), count(e.Count, "import"), id(e.To))
			} else {
				fmt.Fprintf(&b, "    %s -- %d undeclared --> %s\n", id(e.From), e.Count, id(e.To))
				red = append(red, n)
			}
			n++
		}
		for _, i := range red {
			fmt.Fprintf(&b, "    linkStyle %d stroke:red,color:red\n", i)
		}
	}
	return b.String()
}

func count(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func orLabel(level string) string {
	if level == "" {
		return "domains"
	}
	return "level " + level
}

// Features writes the feature graph: an arrow from each feature to each
// feature it needs. Parked features are drawn dashed and grey, and the
// features of a target, when one is given, are included.
func Features(m *intent.Map, t *intent.Target, f Format) string {
	all := append([]*intent.Feature{}, m.Features...)
	if t != nil {
		all = append(all, t.Features...)
	}
	var b strings.Builder
	switch f {
	case Dot:
		fmt.Fprintf(&b, "digraph features {\n  rankdir=LR;\n  node [shape=box];\n")
		for _, x := range all {
			attrs := fmt.Sprintf("label=\"%s\\n(%s)\"", x.Name, x.In.Name)
			if x.Parked {
				attrs += ", style=dashed, color=grey, fontcolor=grey"
			}
			fmt.Fprintf(&b, "  %s [%s];\n", id(x.Name), attrs)
		}
		for _, x := range all {
			for _, n := range x.Needs {
				fmt.Fprintf(&b, "  %s -> %s;\n", id(x.Name), id(n.Name))
			}
		}
		b.WriteString("}\n")
	default:
		b.WriteString("flowchart LR\n")
		var parked []string
		for _, x := range all {
			fmt.Fprintf(&b, "    %s[%q]\n", id(x.Name), x.Name+" ("+x.In.Name+")")
			if x.Parked {
				parked = append(parked, id(x.Name))
			}
		}
		for _, x := range all {
			for _, n := range x.Needs {
				fmt.Fprintf(&b, "    %s --> %s\n", id(x.Name), id(n.Name))
			}
		}
		if len(parked) > 0 {
			b.WriteString("    classDef parked stroke-dasharray: 5 5,color:#888,stroke:#888\n")
			fmt.Fprintf(&b, "    class %s parked\n", strings.Join(parked, ","))
		}
	}
	return b.String()
}
