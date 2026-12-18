package kdl

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// quoted parses a version 2 quoted string, single-line or multi-line, the
// cursor being on its opening quote.
func (p *parser) quoted() string {
	start := p.pos
	if p.has(`"""`) {
		p.pos += 3
		if !p.newline() {
			p.fail(start, `a multi-line string must have a newline after its opening """`)
		}
		bodyStart := p.pos
		for !p.has(`"""`) {
			if p.atEOF() {
				p.fail(start, "unterminated string")
			}
			if p.src[p.pos] == '\\' && p.pos+1 < len(p.src) {
				p.pos++
			}
			p.advance()
		}
		body := p.src[bodyStart:p.pos]
		p.pos += 3
		return p.unescape(p.dedent(p.dropEscapedSpace(body), start), bodyStart)
	}
	p.pos++
	bodyStart := p.pos
	for {
		switch {
		case p.atEOF():
			p.fail(start, "unterminated string")
		case p.src[p.pos] == '"':
			body := p.src[bodyStart:p.pos]
			p.pos++
			return p.unescape(p.dropEscapedSpace(body), bodyStart)
		case p.src[p.pos] == '\\':
			p.pos++
			if p.atEOF() {
				p.fail(start, "unterminated string")
			}
			// Escaped whitespace may hold newlines; nothing else may.
			if r := p.peek(); isSpace(r, V2) || isNewlineRune(r, V2) {
				for r := p.peek(); r != eof && (isSpace(r, V2) || isNewlineRune(r, V2)); r = p.peek() {
					p.advance()
				}
			} else {
				p.advance()
			}
		case newlineLen(p.src[p.pos:], V2) > 0:
			p.fail(p.pos, `a newline in a string must be escaped, or the string written with """`)
		default:
			p.advance()
		}
	}
}

func (p *parser) advance() {
	_, n := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += n
}

// dropEscapedSpace removes each backslash that is followed by literal
// whitespace, and that whitespace. Other escapes are left as written.
func (p *parser) dropEscapedSpace(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i+1:])
		if !isSpace(r, V2) && !isNewlineRune(r, V2) {
			b.WriteString(s[i : i+1+n])
			i += 1 + n
			continue
		}
		i++
		for i < len(s) {
			r, n := utf8.DecodeRuneInString(s[i:])
			if !isSpace(r, V2) && !isNewlineRune(r, V2) {
				break
			}
			i += n
		}
	}
	return b.String()
}

// dedent applies the multi-line string rule: the last line is the prefix
// removed from every other line, and newlines become line feeds.
func (p *parser) dedent(body string, at int) string {
	var lines []string
	for start, i := 0, 0; ; {
		if i >= len(body) {
			lines = append(lines, body[start:])
			break
		}
		if n := newlineLen(body[i:], V2); n > 0 {
			lines = append(lines, body[start:i])
			i += n
			start = i
			continue
		}
		i++
	}
	prefix := lines[len(lines)-1]
	if !allSpace(prefix) {
		p.fail(at, `the closing """ of a multi-line string must be on a line of its own`)
	}
	lines = lines[:len(lines)-1]
	for i, line := range lines {
		switch {
		case allSpace(line):
			lines[i] = ""
		case strings.HasPrefix(line, prefix):
			lines[i] = line[len(prefix):]
		default:
			p.fail(at, "a line of this multi-line string does not start with the whitespace before its closing quotes")
		}
	}
	return strings.Join(lines, "\n")
}

func allSpace(s string) bool {
	for _, r := range s {
		if !isSpace(r, V2) {
			return false
		}
	}
	return true
}

// unescape resolves the escapes of a version 2 string. Escaped whitespace
// has already been removed.
func (p *parser) unescape(s string, at int) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' {
			b.WriteByte(s[i])
			continue
		}
		i++
		if i >= len(s) {
			p.fail(at, "a string cannot end with a backslash")
		}
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '\\':
			b.WriteByte('\\')
		case '"':
			b.WriteByte('"')
		case 'b':
			b.WriteByte('\b')
		case 'f':
			b.WriteByte('\f')
		case 's':
			b.WriteByte(' ')
		case 'u':
			r, n := p.unicodeEscape(s[i+1:], at)
			b.WriteRune(r)
			i += n
		default:
			r, _ := utf8.DecodeRuneInString(s[i:])
			p.fail(at, `\%c is not a valid escape`, r)
		}
	}
	return b.String()
}

// unicodeEscape parses "{hex}" and returns the code point and the number
// of bytes read.
func (p *parser) unicodeEscape(s string, at int) (rune, int) {
	end := strings.IndexByte(s, '}')
	if !strings.HasPrefix(s, "{") || end < 2 || end > 7 {
		p.fail(at, `a unicode escape is \u{ }, with one to six hex digits`)
	}
	for _, c := range []byte(s[1:end]) {
		if !isHex(c) {
			p.fail(at, `a unicode escape is \u{ }, with one to six hex digits`)
		}
	}
	n, _ := strconv.ParseUint(s[1:end], 16, 32)
	if n > 0x10FFFF || (n >= 0xD800 && n <= 0xDFFF) {
		p.fail(at, `\u{%s} is not a Unicode scalar value`, s[1:end])
	}
	return rune(n), end + 1
}

// raw parses a version 2 raw string, the cursor being on its first hash.
func (p *parser) raw() string {
	start := p.pos
	hashes := 0
	for p.src[p.pos] == '#' {
		hashes++
		p.pos++
	}
	closeHashes := strings.Repeat("#", hashes)
	if p.has(`"""`) {
		p.pos += 3
		if !p.newline() {
			p.fail(start, `a multi-line string must have a newline after its opening """`)
		}
		end := strings.Index(p.src[p.pos:], `"""`+closeHashes)
		if end < 0 {
			p.fail(start, "unterminated string")
		}
		body := p.src[p.pos : p.pos+end]
		p.pos += end + 3 + hashes
		return p.dedent(body, start)
	}
	p.pos++
	end := strings.Index(p.src[p.pos:], `"`+closeHashes)
	if end < 0 {
		p.fail(start, "unterminated string")
	}
	body := p.src[p.pos : p.pos+end]
	for i := 0; i < len(body); i++ {
		if newlineLen(body[i:], V2) > 0 {
			p.fail(p.pos+i, `a newline in a string must be escaped, or the string written with """`)
		}
	}
	p.pos += end + 1 + hashes
	return body
}

// v1RawAt reports whether a version 1 raw string starts at off.
func (p *parser) v1RawAt(off int) bool {
	if off >= len(p.src) || p.src[off] != 'r' {
		return false
	}
	i := off + 1
	for i < len(p.src) && p.src[i] == '#' {
		i++
	}
	return i < len(p.src) && p.src[i] == '"'
}

func (p *parser) v1Raw() string {
	start := p.pos
	p.pos++
	hashes := 0
	for p.src[p.pos] == '#' {
		hashes++
		p.pos++
	}
	p.pos++
	end := strings.Index(p.src[p.pos:], `"`+strings.Repeat("#", hashes))
	if end < 0 {
		p.fail(start, "unterminated string")
	}
	body := p.src[p.pos : p.pos+end]
	p.pos += end + 1 + hashes
	return body
}

func (p *parser) v1Quoted() string {
	start := p.pos
	p.pos++
	var b strings.Builder
	for {
		if p.atEOF() {
			p.fail(start, "unterminated string")
		}
		c := p.src[p.pos]
		p.pos++
		switch c {
		case '"':
			return b.String()
		case '\\':
			if p.atEOF() {
				p.fail(start, "unterminated string")
			}
			e := p.src[p.pos]
			p.pos++
			switch e {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '\\', '/', '"':
				b.WriteByte(e)
			case 'b':
				b.WriteByte('\b')
			case 'f':
				b.WriteByte('\f')
			case 'u':
				r, n := p.unicodeEscape(p.src[p.pos:], p.pos-2)
				b.WriteRune(r)
				p.pos += n
			default:
				p.fail(p.pos-2, `\%c is not a valid escape`, e)
			}
		default:
			b.WriteByte(c)
		}
	}
}
