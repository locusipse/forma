package archview

import (
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/diagram"
)

// label makes text safe inside a quoted Mermaid label. Mermaid has no
// backslash escape: it reads #name; and #number; as characters, so each
// character it could take for syntax is written that way. Line breaks
// become spaces.
func label(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString("#quot;")
		case '#':
			b.WriteString("#35;")
		case '[':
			b.WriteString("#91;")
		case ']':
			b.WriteString("#93;")
		case '(':
			b.WriteString("#40;")
		case ')':
			b.WriteString("#41;")
		case '{':
			b.WriteString("#123;")
		case '}':
			b.WriteString("#125;")
		case '|':
			b.WriteString("#124;")
		case '<':
			b.WriteString("#lt;")
		case '>':
			b.WriteString("#gt;")
		case '&':
			b.WriteString("#amp;")
		case '%':
			b.WriteString("#37;")
		case '`':
			b.WriteString("#96;")
		case '\n', '\r', '\t':
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// idSet gives each key a Mermaid identifier, the same one every time it is
// asked, and never one that another key has: names that differ only in a
// character the identifier cannot hold get a number.
type idSet struct {
	byKey map[string]string
	used  map[string]bool
}

func newIDSet() *idSet {
	return &idSet{byKey: map[string]string{}, used: map[string]bool{}}
}

func (s *idSet) of(key string) string {
	if id, ok := s.byKey[key]; ok {
		return id
	}
	base := diagram.NodeID(key)
	id := base
	for n := 2; s.used[id]; n++ {
		id = base + "_" + strconv.Itoa(n)
	}
	s.used[id] = true
	s.byKey[key] = id
	return id
}
