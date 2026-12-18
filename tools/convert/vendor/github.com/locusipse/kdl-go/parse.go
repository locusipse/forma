package kdl

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Parse parses a KDL document of either version.
//
// A version marker at the top of the source, "/- kdl-version 1" or
// "/- kdl-version 2", decides the version. Without one the source is parsed
// as version 2, and as version 1 if that fails, as the specification
// recommends. The error returned when both fail is the version 2 error.
func Parse(src []byte) (*Document, error) {
	if v, ok := versionMarker(string(src)); ok {
		return ParseVersion(src, v)
	}
	doc, err := ParseVersion(src, V2)
	if err == nil {
		return doc, nil
	}
	if doc1, err1 := ParseVersion(src, V1); err1 == nil {
		return doc1, nil
	}
	return nil, err
}

// ParseVersion parses a KDL document as the given version.
func ParseVersion(src []byte, v Version) (doc *Document, err error) {
	if v != V1 && v != V2 {
		return nil, fmt.Errorf("kdl: unknown version %d", v)
	}
	p := &parser{src: string(src), v: v}
	p.indexLines()
	defer func() {
		if r := recover(); r != nil {
			e, ok := r.(*Error)
			if !ok {
				panic(r)
			}
			doc, err = nil, e
		}
	}()
	p.checkCodePoints()
	doc = &Document{Version: v}
	doc.Nodes, doc.tail = p.nodes(false)
	return doc, nil
}

// versionMarker reports the version named by a marker at the top of src.
func versionMarker(src string) (Version, bool) {
	s := strings.TrimPrefix(src, bom)
	if !strings.HasPrefix(s, "/-") {
		return 0, false
	}
	s = trimSpaces(s[2:])
	if !strings.HasPrefix(s, "kdl-version") {
		return 0, false
	}
	s = s[len("kdl-version"):]
	t := trimSpaces(s)
	if len(t) == len(s) || t == "" || (t[0] != '1' && t[0] != '2') {
		return 0, false
	}
	v := Version(t[0] - '0')
	t = trimSpaces(t[1:])
	if newlineLen(t, V2) == 0 {
		return 0, false
	}
	return v, true
}

func trimSpaces(s string) string {
	for s != "" {
		r, n := utf8.DecodeRuneInString(s)
		if !isSpace(r, V2) {
			break
		}
		s = s[n:]
	}
	return s
}

type parser struct {
	src   string
	pos   int
	v     Version
	lines []int // byte offset of the start of each line
}

func (p *parser) indexLines() {
	p.lines = []int{0}
	for i := 0; i < len(p.src); {
		if n := newlineLen(p.src[i:], V2); n > 0 {
			i += n
			p.lines = append(p.lines, i)
			continue
		}
		i++
	}
}

func (p *parser) position(off int) Position {
	line := sort.Search(len(p.lines), func(i int) bool { return p.lines[i] > off }) - 1
	return Position{
		Offset: off,
		Line:   line + 1,
		Column: utf8.RuneCountInString(p.src[p.lines[line]:off]) + 1,
	}
}

func (p *parser) fail(off int, format string, args ...any) {
	panic(&Error{Pos: p.position(off), Msg: fmt.Sprintf(format, args...)})
}

// checkCodePoints rejects invalid UTF-8 and, in version 2, the code points
// that may not appear literally anywhere in a document.
func (p *parser) checkCodePoints() {
	for i := 0; i < len(p.src); {
		r, n := utf8.DecodeRuneInString(p.src[i:])
		if r == utf8.RuneError && n == 1 {
			p.fail(i, "invalid UTF-8")
		}
		if p.v == V2 && disallowed(r) && !(r == 0xFEFF && i == 0) {
			p.fail(i, "code point U+%04X is not allowed in a document", r)
		}
		i += n
	}
}

func (p *parser) peek() rune {
	if p.pos >= len(p.src) {
		return eof
	}
	if c := p.src[p.pos]; c < utf8.RuneSelf {
		return rune(c)
	}
	r, _ := utf8.DecodeRuneInString(p.src[p.pos:])
	return r
}

func (p *parser) has(s string) bool { return strings.HasPrefix(p.src[p.pos:], s) }

func (p *parser) atEOF() bool { return p.pos >= len(p.src) }

func (p *parser) newline() bool {
	n := newlineLen(p.src[p.pos:], p.v)
	p.pos += n
	return n > 0
}

// spaces consumes whitespace and multi-line comments.
func (p *parser) spaces() bool {
	start := p.pos
	for {
		if p.pos == 0 && p.has(bom) {
			p.pos += 3
			continue
		}
		if r := p.peek(); r != eof && isSpace(r, p.v) {
			p.pos += utf8.RuneLen(r)
			continue
		}
		if p.has("/*") {
			p.blockComment()
			continue
		}
		return p.pos > start
	}
}

func (p *parser) blockComment() {
	start := p.pos
	p.pos += 2
	for depth := 1; depth > 0; {
		switch {
		case p.atEOF():
			p.fail(start, "unterminated comment")
		case p.has("/*"):
			depth++
			p.pos += 2
		case p.has("*/"):
			depth--
			p.pos += 2
		default:
			p.pos++
		}
	}
}

// lineComment consumes a single-line comment and its newline.
func (p *parser) lineComment() {
	p.pos += 2
	for !p.atEOF() && !p.newline() {
		p.pos++
	}
}

// escline consumes a line continuation, the cursor being on its backslash.
func (p *parser) escline() {
	start := p.pos
	p.pos++
	p.spaces()
	switch {
	case p.has("//"):
		p.lineComment()
	case p.newline():
	case p.atEOF() && p.v == V2:
	default:
		p.fail(start, "a line continuation must be followed by a newline")
	}
}

// nodeSpace consumes the whitespace allowed inside a node.
func (p *parser) nodeSpace() bool {
	start := p.pos
	for {
		if p.spaces() {
			continue
		}
		if p.peek() == '\\' {
			p.escline()
			continue
		}
		return p.pos > start
	}
}

// lineSpace consumes the whitespace allowed between nodes.
func (p *parser) lineSpace() {
	for {
		switch {
		case p.spaces():
		case p.newline():
		case p.has("//"):
			p.lineComment()
		case p.peek() == '\\' && p.v == V2:
			p.escline()
		default:
			return
		}
	}
}

// slashdash consumes a slashdash and the space after it.
func (p *parser) slashdash() string {
	start := p.pos
	p.pos += 2
	if p.v == V2 {
		p.lineSpace()
	} else {
		p.nodeSpace()
	}
	if p.has("/-") {
		p.fail(p.pos, "a slashdash cannot follow a slashdash")
	}
	return p.src[start:p.pos]
}

func (p *parser) nodes(inBlock bool) ([]*Node, string) {
	var out []*Node
	for {
		start := p.pos
		p.lineSpace()
		lead := p.src[start:p.pos]
		if p.atEOF() || (inBlock && p.peek() == '}') {
			return out, lead
		}
		out = append(out, p.node(lead, inBlock))
	}
}

func (p *parser) node(lead string, inBlock bool) *Node {
	n := &Node{parsed: true, lead: lead, Pos: p.position(p.pos)}
	if p.has("/-") {
		n.CommentedOut = true
		n.slashdash = p.slashdash()
	}
	headStart := p.pos
	if p.peek() == '(' {
		n.Type, n.Typed = p.typeAnnotation(), true
		if p.v == V2 {
			p.nodeSpace()
		}
	}
	nameAt := p.pos
	name, ok := p.stringLike()
	if !ok {
		p.fail(nameAt, "expected a node name")
	}
	n.Name = name
	n.head = p.src[headStart:p.pos]
	n.origName, n.origType, n.origTyped = n.Name, n.Type, n.Typed

	sawBlock := false // any block, after which no entry may follow
	for {
		start := p.pos
		spaced := p.nodeSpace()
		lead := p.src[start:p.pos]
		at := p.pos
		switch {
		case p.atEOF():
			n.tail = lead
			return n
		case p.newline():
			n.tail = p.src[start:p.pos]
			return n
		case p.peek() == ';':
			p.pos++
			n.tail = p.src[start:p.pos]
			return n
		case p.has("//"):
			p.lineComment()
			n.tail = p.src[start:p.pos]
			return n
		case p.peek() == '}' && inBlock:
			n.tail = lead
			return n
		}
		if n.Children != nil && p.v == V1 {
			p.fail(at, "expected the end of the node after its children")
		}
		sd := ""
		if p.has("/-") {
			sd = p.slashdash()
		} else if p.peek() != '{' && !spaced {
			p.fail(at, "expected a space before this")
		}
		if p.peek() == '{' {
			if sd == "" && n.Children != nil {
				p.fail(at, "a node can have only one children block")
			}
			if sd != "" && p.v == V1 && sawBlock {
				p.fail(at, "a node can have only one children block")
			}
			b := p.block()
			b.Pos, b.lead, b.slashdash, b.CommentedOut = p.position(at), lead, sd, sd != ""
			n.blocks = append(n.blocks, b)
			if sd == "" {
				n.Children = b
			}
			sawBlock = true
			continue
		}
		if sawBlock {
			p.fail(at, "an argument or property cannot follow a children block")
		}
		e := p.entry()
		e.Pos, e.lead, e.slashdash, e.CommentedOut = p.position(at), lead, sd, sd != ""
		e.raw = p.src[at+len(sd) : p.pos]
		e.orig = e.state()
		n.Entries = append(n.Entries, e)
	}
}

func (p *parser) block() *Block {
	b := &Block{parsed: true}
	open := p.pos
	p.pos++
	b.Nodes, b.tail = p.nodes(true)
	if p.peek() != '}' {
		p.fail(open, "this children block is never closed")
	}
	p.pos++
	return b
}

func (p *parser) typeAnnotation() string {
	open := p.pos
	p.pos++
	if p.v == V2 {
		p.nodeSpace()
	}
	at := p.pos
	s, ok := p.stringLike()
	if !ok {
		p.fail(at, "expected a type name")
	}
	if p.v == V2 {
		p.nodeSpace()
	}
	if p.peek() != ')' {
		p.fail(open, "this type annotation is never closed")
	}
	p.pos++
	return s
}

func (p *parser) entry() *Entry {
	e := &Entry{parsed: true}
	at := p.pos
	if p.peek() == '(' {
		e.Value = p.value()
		return e
	}
	// A string here is an argument, or the key of a property.
	if s, ok := p.stringLike(); ok {
		after := p.pos
		if p.v == V2 {
			p.nodeSpace()
		}
		if p.peek() == '=' {
			p.pos++
			if p.v == V2 {
				p.nodeSpace()
			}
			e.Key, e.IsProp = s, true
			e.Value = p.value()
			return e
		}
		p.pos = after
		if p.v == V1 && p.src[at] != '"' && !p.v1RawAt(at) {
			p.fail(at, "a bare word is not a value in KDL version 1; quote it")
		}
		e.Value = NewString(s)
		return e
	}
	p.pos = at
	e.Value = p.value()
	return e
}

func (p *parser) value() Value {
	var v Value
	typed, typ := false, ""
	if p.peek() == '(' {
		typ, typed = p.typeAnnotation(), true
		if p.v == V2 {
			p.nodeSpace()
		}
	}
	at := p.pos
	if s, ok := p.stringLike(); ok {
		if p.v == V1 && p.src[at] != '"' && !p.v1RawAt(at) {
			p.fail(at, "a bare word is not a value in KDL version 1; quote it")
		}
		v = NewString(s)
	} else {
		p.pos = at
		v = p.scalar()
	}
	v.Type, v.Typed = typ, typed
	return v
}

// scalar parses a number or a keyword.
func (p *parser) scalar() Value {
	at := p.pos
	if p.v == V2 && p.peek() == '#' {
		p.pos++
		word := p.word()
		switch word {
		case "true":
			return NewBool(true)
		case "false":
			return NewBool(false)
		case "null":
			return Value{}
		case "inf", "-inf", "nan":
			return Value{Kind: Float, text: word}
		}
		p.fail(at, "unknown keyword #%s", word)
	}
	word := p.word()
	if word == "" {
		p.fail(at, "expected a value")
	}
	if p.v == V1 {
		switch word {
		case "true":
			return NewBool(true)
		case "false":
			return NewBool(false)
		case "null":
			return Value{}
		}
	}
	text, kind, ok := parseNumber(word)
	if !ok {
		p.fail(at, "%q is not a valid value", word)
	}
	return Value{Kind: kind, text: text}
}

// word consumes a run of identifier characters.
func (p *parser) word() string {
	start := p.pos
	for {
		r := p.peek()
		if !isIdentChar(r, p.v) {
			return p.src[start:p.pos]
		}
		p.pos += utf8.RuneLen(r)
	}
}

// stringLike parses a string of any form: quoted, raw, or a bare
// identifier. It reports false, without moving, if what follows is not a
// string, and fails if it is a malformed one.
func (p *parser) stringLike() (string, bool) {
	at := p.pos
	switch {
	case p.peek() == '"':
		if p.v == V1 {
			return p.v1Quoted(), true
		}
		return p.quoted(), true
	case p.v == V2 && p.peek() == '#':
		i := p.pos
		for i < len(p.src) && p.src[i] == '#' {
			i++
		}
		if i < len(p.src) && p.src[i] == '"' {
			return p.raw(), true
		}
		return "", false
	case p.v == V1 && p.v1RawAt(at):
		return p.v1Raw(), true
	}
	word := p.word()
	if word == "" {
		return "", false
	}
	switch classify(word, p.v) {
	case wordIdent:
		return word, true
	case wordBad:
		p.fail(at, "%q is neither a valid identifier nor a valid number", word)
	}
	p.pos = at
	return "", false
}

const (
	wordIdent = iota
	wordOther // a number or, in version 1, a keyword
	wordBad
)

// classify sorts a run of identifier characters.
func classify(w string, v Version) int {
	i := 0
	if w[0] == '+' || w[0] == '-' {
		i = 1
	}
	if i < len(w) && isDigit(w[i]) {
		return wordOther
	}
	if v == V1 {
		if w == "true" || w == "false" || w == "null" {
			return wordOther
		}
		return wordIdent
	}
	if i+1 < len(w) && w[i] == '.' && isDigit(w[i+1]) {
		return wordBad
	}
	switch w {
	case "true", "false", "null", "inf", "-inf", "nan":
		return wordBad
	}
	return wordIdent
}

// IsBareIdentifier reports whether s can be written without quotes as a
// node name, a property key or, in version 2, a string value.
func IsBareIdentifier(s string, v Version) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isIdentChar(r, v) || r == utf8.RuneError {
			return false
		}
	}
	return classify(s, v) == wordIdent
}
