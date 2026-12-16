package archview

import "strings"

// Text from the graph is prose of one author, written into a document of
// the program's. It must not open a heading, a list, a quote, a fence, a
// table or a link of its own, so each text is joined into one line, and the
// characters Markdown reads are escaped with a backslash.

// inlineText is s as one line of Markdown prose: its white space is
// collapsed to single spaces and the characters Markdown reads anywhere in
// a line are escaped. Use it where the text follows other text on its line.
func inlineText(s string) string {
	var b strings.Builder
	for _, r := range strings.Join(strings.Fields(s), " ") {
		switch r {
		case '\\', '`', '*', '_', '[', ']', '<', '>', '|', '&', '~':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// paragraphText is s as one line that starts a block: inlineText, and a
// leading character that would start a heading, a list, a quote, a rule or
// a numbered list is escaped as well.
func paragraphText(s string) string {
	t := inlineText(s)
	if t == "" {
		return t
	}
	switch t[0] {
	case '#', '-', '+', '=':
		return `\` + t
	}
	// a number followed by a dot or a parenthesis starts an ordered list
	i := 0
	for i < len(t) && t[i] >= '0' && t[i] <= '9' {
		i++
	}
	if i > 0 && i < len(t) && (t[i] == '.' || t[i] == ')') {
		return t[:i] + `\` + t[i:]
	}
	return t
}
