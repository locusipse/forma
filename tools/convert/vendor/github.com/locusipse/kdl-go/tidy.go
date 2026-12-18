package kdl

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

// Tidy writes the document in one canonical layout that keeps everything a
// reader wrote: comments, commented-out elements, the order of entries and
// the way each value was written. Each node starts on its own line,
// indented four spaces for each level; entries are separated by one space;
// a semicolon between nodes becomes a line break; a run of blank lines
// becomes one, and blank lines at the start and end of the document and of
// a block are dropped; the lines of a multi-line string move with its node.
// A line comment stays on its line, and a block comment between entries
// stays where it was.
//
// Tidy is stable: tidying the result again changes nothing. The tidied
// document parses to the same nodes, entries and values as the original.
func (d *Document) Tidy() []byte {
	t := &tidier{v: d.version(), quote: d.QuoteStrings}
	t.nodes(d.Nodes, 0)
	t.trailing(d.tail, "")
	out := t.buf.Bytes()
	if len(out) == 0 {
		return []byte{}
	}
	return out
}

type tidier struct {
	buf   bytes.Buffer
	v     Version
	quote bool
}

func (t *tidier) nodes(nodes []*Node, depth int) {
	for i, n := range nodes {
		t.node(n, depth, i == 0)
	}
}

func (t *tidier) node(n *Node, depth int, first bool) {
	indent := strings.Repeat(indentUnit, depth)
	oldIndent := ""
	if n.parsed {
		t.lead(n.lead, indent, first)
		oldIndent = lastLineIndent(n.lead)
	} else {
		t.buf.WriteString(indent)
	}
	if n.CommentedOut {
		t.buf.WriteString("/-")
	}
	if n.parsed && n.Name == n.origName && n.Type == n.origType && n.Typed == n.origTyped {
		t.buf.WriteString(n.head)
	} else {
		if n.Typed {
			t.buf.WriteString("(" + formatString(n.Type, t.v, true) + ")")
		}
		t.buf.WriteString(formatString(n.Name, t.v, true))
	}
	for _, e := range n.Entries {
		if e.parsed {
			t.inline(e.lead)
		} else {
			t.buf.WriteByte(' ')
		}
		if e.CommentedOut {
			t.buf.WriteString("/-")
		}
		if e.parsed && e.state() == e.orig {
			t.buf.WriteString(t.reindent(e.raw, oldIndent, indent))
		} else {
			t.buf.WriteString(formatEntry(e, t.v, t.quote))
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
			t.inline(b.lead)
		} else {
			t.buf.WriteByte(' ')
		}
		if b.CommentedOut {
			t.buf.WriteString("/-")
		}
		t.buf.WriteString("{\n")
		t.nodes(b.Nodes, depth+1)
		if b.parsed {
			t.trailing(b.tail, indentUnit+indent)
		}
		t.buf.WriteString(indent + "}")
	}
	if n.parsed {
		for i, line := range t.lines(n.tail) {
			if len(line) == 0 {
				continue
			}
			if i == 0 {
				t.buf.WriteString(" " + strings.Join(line, " "))
			} else {
				t.buf.WriteString("\n" + indent + strings.Join(line, " "))
			}
		}
	}
	t.buf.WriteByte('\n')
}

// lead writes what precedes a node: its comments, each on its own line, and
// at most one blank line between groups, then the node's indent.
func (t *tidier) lead(lead, indent string, first bool) {
	t.comments(lead, indent, first)
	t.buf.WriteString(indent)
}

// trailing writes the comments after the last node of a block or document.
func (t *tidier) trailing(s, indent string) {
	t.comments(s, indent, false)
	// Drop a blank line written last: nothing follows it.
	b := t.buf.Bytes()
	for len(b) >= 2 && b[len(b)-1] == '\n' && b[len(b)-2] == '\n' {
		b = b[:len(b)-1]
	}
	t.buf.Truncate(len(b))
}

// comments writes the comments in s, the space between nodes, one line of
// them to a line, re-indented, keeping a single blank line where s had one
// or more. A block comment that spans lines is written as it was.
func (t *tidier) comments(s, indent string, first bool) {
	lines := t.lines(s)
	blank := false
	for i, line := range lines {
		last := i == len(lines)-1
		if len(line) == 0 {
			// The last line is the one the next element starts on.
			if !last && !first {
				blank = true
			}
			continue
		}
		if blank && t.endsBlankable() {
			t.buf.WriteByte('\n')
		}
		blank, first = false, false
		t.buf.WriteString(indent + strings.Join(line, " ") + "\n")
	}
	if blank && t.endsBlankable() {
		t.buf.WriteByte('\n')
	}
}

// lines splits space and comments into lines of comments. A line
// continuation joins two lines, and a semicolon, the only other thing such
// text holds, is dropped.
func (t *tidier) lines(s string) [][]string {
	lines := [][]string{nil}
	add := func(c string) { lines[len(lines)-1] = append(lines[len(lines)-1], c) }
	for i := 0; i < len(s); {
		if n := newlineLen(s[i:], t.v); n > 0 {
			lines = append(lines, nil)
			i += n
			continue
		}
		switch {
		case strings.HasPrefix(s[i:], "//"):
			end := i
			for end < len(s) && newlineLen(s[end:], t.v) == 0 {
				end++
			}
			add(strings.TrimRight(s[i:end], " \t"))
			i = end
		case strings.HasPrefix(s[i:], "/*"):
			end := blockCommentEnd(s, i)
			add(s[i:end])
			i = end
		case s[i] == '\\':
			// A line continuation: skip its newline, keep its comment.
			i++
			for i < len(s) && newlineLen(s[i:], t.v) == 0 && !strings.HasPrefix(s[i:], "//") {
				i++
			}
			if strings.HasPrefix(s[i:], "//") {
				end := i
				for end < len(s) && newlineLen(s[end:], t.v) == 0 {
					end++
				}
				add(strings.TrimRight(s[i:end], " \t"))
				i = end
			}
			i += newlineLen(s[i:], t.v)
		case s[i] == ';':
			i++
		default:
			_, n := utf8.DecodeRuneInString(s[i:])
			i += n // space, or the byte order mark
		}
	}
	return lines
}

func blockCommentEnd(s string, i int) int {
	depth := 0
	for i < len(s) {
		switch {
		case strings.HasPrefix(s[i:], "/*"):
			depth++
			i += 2
		case strings.HasPrefix(s[i:], "*/"):
			depth--
			i += 2
			if depth == 0 {
				return i
			}
		default:
			i++
		}
	}
	return i
}

// inline writes the comments in the space before an entry or a block. Block
// comments stay on the node's line. A line comment needs the line
// continuation that carries it, so that space is written as it was.
func (t *tidier) inline(lead string) {
	lines := t.lines(lead)
	var all []string
	for _, line := range lines {
		for _, c := range line {
			if strings.HasPrefix(c, "//") {
				t.buf.WriteString(lead)
				return
			}
			all = append(all, c)
		}
	}
	t.buf.WriteByte(' ')
	if len(all) > 0 {
		t.buf.WriteString(strings.Join(all, " ") + " ")
	}
}

// endsBlankable reports whether a blank line may be written here: not at
// the start of the document, and not straight after an opening brace or
// another blank line.
func (t *tidier) endsBlankable() bool {
	b := t.buf.Bytes()
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return false
	}
	if len(b) >= 2 && (b[len(b)-2] == '\n' || b[len(b)-2] == '{') {
		return false
	}
	return true
}

// reindent moves the continuation lines of a multi-line string from the
// node's old indent to its new one. Version 1 strings keep their newlines
// as content, so they are left alone, and so is a string whose lines break
// at anything but a line feed.
func (t *tidier) reindent(raw, from, to string) string {
	if t.v == V1 || from == to || !strings.Contains(raw, "\n") || !isMultiLine(raw) ||
		strings.ContainsAny(raw, "\r\v\f\u0085\u2028\u2029") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	for i := 1; i < len(lines); i++ {
		switch {
		case strings.TrimSpace(lines[i]) == "" && i < len(lines)-1:
			lines[i] = ""
		case strings.HasPrefix(lines[i], from):
			lines[i] = to + lines[i][len(from):]
		default:
			return raw // indented in a way we did not expect: keep it
		}
	}
	return strings.Join(lines, "\n")
}

func isMultiLine(raw string) bool {
	if i := strings.IndexByte(raw, '='); i >= 0 && !strings.HasPrefix(raw, `"`) && !strings.HasPrefix(raw, "#") {
		raw = raw[i+1:]
	}
	raw = strings.TrimLeft(raw, "#")
	return strings.HasPrefix(raw, `"""`)
}

func lastLineIndent(lead string) string {
	if i := strings.LastIndexByte(lead, '\n'); i >= 0 {
		lead = lead[i+1:]
	}
	if strings.TrimSpace(lead) != "" {
		return lead[:len(lead)-len(strings.TrimLeft(lead, " \t"))]
	}
	return lead
}
