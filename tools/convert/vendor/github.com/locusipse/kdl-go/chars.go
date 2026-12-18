package kdl

import "unicode/utf8"

const eof rune = -1

// bom is the UTF-8 encoding of the byte order mark, U+FEFF.
const bom = "\xEF\xBB\xBF"

// isSpace reports whether r is non-newline whitespace in version v.
func isSpace(r rune, v Version) bool {
	switch r {
	case '\t', ' ', 0x00A0, 0x1680, 0x202F, 0x205F, 0x3000:
		return true
	case 0xFEFF:
		return v == V1
	}
	return r >= 0x2000 && r <= 0x200A
}

// newlineLen returns the byte length of the newline sequence at the start
// of s, or 0 if s does not start with a newline. CRLF is one newline.
func newlineLen(s string, v Version) int {
	if s == "" {
		return 0
	}
	switch s[0] {
	case '\r':
		if len(s) > 1 && s[1] == '\n' {
			return 2
		}
		return 1
	case '\n', '\f':
		return 1
	case '\v':
		if v == V2 {
			return 1
		}
		return 0
	}
	if s[0] < utf8.RuneSelf {
		return 0
	}
	r, n := utf8.DecodeRuneInString(s)
	if r == 0x0085 || r == 0x2028 || r == 0x2029 {
		return n
	}
	return 0
}

func isNewlineRune(r rune, v Version) bool {
	switch r {
	case '\r', '\n', '\f', 0x0085, 0x2028, 0x2029:
		return true
	case '\v':
		return v == V2
	}
	return false
}

// disallowed reports whether r may not appear literally in a version 2
// document. The byte order mark is allowed only as the first code point,
// which the caller checks.
func disallowed(r rune) bool {
	switch {
	case r >= 0 && r <= 0x08, r >= 0x0E && r <= 0x1F, r == 0x7F:
		return true
	case r >= 0xD800 && r <= 0xDFFF:
		return true
	case r == 0x200E, r == 0x200F:
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069:
		return true
	case r == 0xFEFF:
		return true
	}
	return false
}

func isIdentChar(r rune, v Version) bool {
	if r == eof || isSpace(r, v) || isNewlineRune(r, v) {
		return false
	}
	if v == V1 {
		if r <= 0x20 || r > 0x10FFFF {
			return false
		}
		switch r {
		case '\\', '/', '(', ')', '{', '}', '<', '>', ';', '[', ']', '=', ',', '"':
			return false
		}
		return true
	}
	switch r {
	case '\\', '/', '(', ')', '{', '}', ';', '[', ']', '"', '#', '=':
		return false
	}
	return !disallowed(r)
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isHex(c byte) bool {
	return isDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
