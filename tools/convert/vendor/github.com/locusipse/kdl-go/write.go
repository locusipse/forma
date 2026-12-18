package kdl

import (
	"bytes"
	"fmt"
	"sort"
	"strings"
)

const indentUnit = "    "

// Bytes writes the document. Every element that was parsed and has not
// been changed is written exactly as it was in the source, with its
// comments and spacing, so an unchanged document comes back byte for byte.
// New and changed elements are written in the document's version, with
// four-space indents.
func (d *Document) Bytes() []byte {
	w := &writer{v: d.version(), quote: d.QuoteStrings}
	w.nodes(d.Nodes, 0)
	w.buf.WriteString(d.tail)
	return w.buf.Bytes()
}

func (d *Document) String() string { return string(d.Bytes()) }

func (d *Document) version() Version {
	if d.Version == V1 {
		return V1
	}
	return V2
}

type writer struct {
	buf   bytes.Buffer
	v     Version
	quote bool
}

func (w *writer) startLine() {
	if b := w.buf.Bytes(); len(b) > 0 && b[len(b)-1] != '\n' {
		w.buf.WriteByte('\n')
	}
}

func (w *writer) nodes(nodes []*Node, depth int) {
	for _, n := range nodes {
		w.node(n, depth)
	}
}

func (w *writer) node(n *Node, depth int) {
	if n.parsed {
		w.buf.WriteString(n.lead)
	} else {
		w.startLine()
		w.buf.WriteString(strings.Repeat(indentUnit, depth))
	}
	if n.CommentedOut {
		w.buf.WriteString(orDefault(n.slashdash, "/- "))
	}
	if n.parsed && n.Name == n.origName && n.Type == n.origType && n.Typed == n.origTyped {
		w.buf.WriteString(n.head)
	} else {
		if n.Typed {
			fmt.Fprintf(&w.buf, "(%s)", formatString(n.Type, w.v, true))
		}
		w.buf.WriteString(formatString(n.Name, w.v, true))
	}
	for _, e := range n.Entries {
		if e.parsed {
			w.buf.WriteString(e.lead)
		} else {
			w.buf.WriteByte(' ')
		}
		if e.CommentedOut {
			w.buf.WriteString(orDefault(e.slashdash, "/-"))
		}
		if e.parsed && e.state() == e.orig {
			w.buf.WriteString(e.raw)
		} else {
			w.buf.WriteString(formatEntry(e, w.v, w.quote))
		}
	}
	blocks := make([]*Block, 0, len(n.blocks)+1)
	placed := n.Children == nil
	for _, b := range n.blocks {
		if b.CommentedOut || b == n.Children {
			blocks = append(blocks, b)
			placed = placed || b == n.Children
		}
	}
	if !placed {
		blocks = append(blocks, n.Children)
	}
	for _, b := range blocks {
		if b.parsed {
			w.buf.WriteString(b.lead)
		} else {
			w.buf.WriteByte(' ')
		}
		if b.CommentedOut {
			w.buf.WriteString(orDefault(b.slashdash, "/-"))
		}
		w.buf.WriteByte('{')
		w.nodes(b.Nodes, depth+1)
		if last := len(b.Nodes) - 1; b.parsed && (last < 0 || b.Nodes[last].parsed) {
			w.buf.WriteString(b.tail)
		} else {
			w.startLine()
			w.buf.WriteString(strings.Repeat(indentUnit, depth))
		}
		w.buf.WriteByte('}')
	}
	if n.parsed {
		w.buf.WriteString(n.tail)
	} else {
		w.buf.WriteByte('\n')
	}
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func formatEntry(e *Entry, v Version, quote bool) string {
	if e.IsProp {
		return formatString(e.Key, v, true) + "=" + formatValue(e.Value, v, quote)
	}
	return formatValue(e.Value, v, quote)
}

// formatValue writes a value. A string is written bare where version 2
// allows it, unless quote is set.
func formatValue(val Value, v Version, quote bool) string {
	s := ""
	if val.Typed {
		s = "(" + formatString(val.Type, v, true) + ")"
	}
	switch val.Kind {
	case Null:
		return s + keyword("null", v)
	case Bool:
		if val.b {
			return s + keyword("true", v)
		}
		return s + keyword("false", v)
	case String:
		return s + formatString(val.text, v, v == V2 && !quote)
	}
	switch val.text {
	case "inf", "-inf", "nan":
		if v == V1 {
			// Version 1 has no such numbers; a string is the nearest thing.
			return s + formatString(val.text, v, false)
		}
		return s + "#" + val.text
	}
	return s + val.text
}

func keyword(word string, v Version) string {
	if v == V1 {
		return word
	}
	return "#" + word
}

// formatString writes s bare if it can be and bare is allowed, and quoted
// otherwise.
func formatString(s string, v Version, bare bool) string {
	if bare && IsBareIdentifier(s, v) {
		return s
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if v == V2 && (disallowed(r) || isNewlineRune(r, V2)) {
				fmt.Fprintf(&b, `\u{%x}`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Format writes the document in a canonical form, the one the official KDL
// test suite expects: no comments and nothing that is commented out, one
// node to a line, four-space indents, arguments before properties,
// properties sorted by key with the rightmost of a repeated key kept,
// strings unquoted where they can be, and numbers in decimal.
func (d *Document) Format() []byte {
	var b bytes.Buffer
	formatNodes(&b, d.Nodes, 0, d.version())
	if b.Len() == 0 {
		b.WriteByte('\n')
	}
	return b.Bytes()
}

func formatNodes(b *bytes.Buffer, nodes []*Node, depth int, v Version) {
	for _, n := range Active(nodes) {
		b.WriteString(strings.Repeat(indentUnit, depth))
		if n.Typed {
			fmt.Fprintf(b, "(%s)", formatString(n.Type, v, true))
		}
		b.WriteString(formatString(n.Name, v, true))
		props := map[string]Value{}
		var keys []string
		for _, e := range n.Entries {
			switch {
			case e.CommentedOut:
			case e.IsProp:
				if _, seen := props[e.Key]; !seen {
					keys = append(keys, e.Key)
				}
				props[e.Key] = e.Value
			default:
				b.WriteByte(' ')
				b.WriteString(formatValue(e.Value, v, false))
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(b, " %s=%s", formatString(k, v, true), formatValue(props[k], v, false))
		}
		if kids := Active(n.ChildNodes()); len(kids) > 0 {
			b.WriteString(" {\n")
			formatNodes(b, kids, depth+1, v)
			b.WriteString(strings.Repeat(indentUnit, depth))
			b.WriteByte('}')
		}
		b.WriteByte('\n')
	}
}
