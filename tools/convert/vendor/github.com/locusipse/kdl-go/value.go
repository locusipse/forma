package kdl

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// Kind is the kind of a Value.
type Kind int

const (
	Null Kind = iota
	Bool
	String
	// Integer is a number written without a fraction or an exponent.
	Integer
	// Float is a number written with a fraction or an exponent, or one of
	// the keywords #inf, #-inf and #nan.
	Float
)

func (k Kind) String() string {
	switch k {
	case Null:
		return "null"
	case Bool:
		return "bool"
	case String:
		return "string"
	case Integer:
		return "integer"
	case Float:
		return "float"
	}
	return "invalid"
}

// Value is an argument or a property value. It is comparable. The zero
// Value is null.
//
// A number is kept as its decimal text, so no precision is lost however
// large or small it is. Int64, BigInt and Float64 convert it.
type Value struct {
	Kind Kind
	// Type is the type annotation, and Typed says whether there is one.
	// An annotation can be the empty string.
	Type  string
	Typed bool

	text string // the string, or the canonical decimal text of a number
	b    bool
}

// NewString returns a string value.
func NewString(s string) Value { return Value{Kind: String, text: s} }

// NewBool returns a boolean value.
func NewBool(b bool) Value { return Value{Kind: Bool, b: b} }

// NewInt returns an integer value.
func NewInt(i int64) Value { return Value{Kind: Integer, text: strconv.FormatInt(i, 10)} }

// NewBigInt returns an integer value of any size.
func NewBigInt(i *big.Int) Value { return Value{Kind: Integer, text: i.String()} }

// NewFloat returns a float value.
func NewFloat(f float64) Value {
	switch {
	case math.IsNaN(f):
		return Value{Kind: Float, text: "nan"}
	case math.IsInf(f, 1):
		return Value{Kind: Float, text: "inf"}
	case math.IsInf(f, -1):
		return Value{Kind: Float, text: "-inf"}
	}
	s := strconv.FormatFloat(f, 'G', -1, 64)
	if !strings.ContainsAny(s, ".E") {
		s += ".0"
	}
	text, kind, ok := parseNumber(s)
	if !ok || kind != Float {
		panic("kdl: internal error formatting float " + s)
	}
	return Value{Kind: Float, text: text}
}

// ParseNumber returns the number written as s in KDL syntax, such as
// "0xff", "1_000" or "1.5e3".
func ParseNumber(s string) (Value, bool) {
	text, kind, ok := parseNumber(s)
	if !ok {
		return Value{}, false
	}
	return Value{Kind: kind, text: text}, true
}

// WithType returns v with the type annotation t.
func (v Value) WithType(t string) Value {
	v.Type, v.Typed = t, true
	return v
}

// IsNull reports whether v is null.
func (v Value) IsNull() bool { return v.Kind == Null }

// Str returns the string of a string value, and "" for any other kind.
func (v Value) Str() string {
	if v.Kind == String {
		return v.text
	}
	return ""
}

// Bool returns the boolean of a boolean value, and false for any other kind.
func (v Value) Bool() bool { return v.Kind == Bool && v.b }

// NumberText returns the canonical decimal text of a number: digits with no
// underscores, an upper-case E and a signed exponent. The keyword numbers
// are "inf", "-inf" and "nan". It returns "" for any other kind.
func (v Value) NumberText() string {
	if v.Kind == Integer || v.Kind == Float {
		return v.text
	}
	return ""
}

// Int64 returns an integer value that fits in an int64.
func (v Value) Int64() (int64, bool) {
	if v.Kind != Integer {
		return 0, false
	}
	i, err := strconv.ParseInt(v.text, 10, 64)
	return i, err == nil
}

// BigInt returns an integer value of any size.
func (v Value) BigInt() (*big.Int, bool) {
	if v.Kind != Integer {
		return nil, false
	}
	return new(big.Int).SetString(v.text, 10)
}

// Float64 returns a number as the nearest float64. A number too large for
// a float64 is returned as an infinity.
func (v Value) Float64() (float64, bool) {
	if v.Kind != Integer && v.Kind != Float {
		return 0, false
	}
	switch v.text {
	case "nan":
		return math.NaN(), true
	case "inf":
		return math.Inf(1), true
	case "-inf":
		return math.Inf(-1), true
	}
	f, err := strconv.ParseFloat(v.text, 64)
	if err != nil && !math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// parseNumber checks s against the KDL number grammar, which is the same in
// both versions, and returns its canonical decimal text.
func parseNumber(s string) (text string, kind Kind, ok bool) {
	sign := ""
	rest := s
	if rest != "" && (rest[0] == '+' || rest[0] == '-') {
		if rest[0] == '-' {
			sign = "-"
		}
		rest = rest[1:]
	}
	if len(rest) >= 2 && rest[0] == '0' && (rest[1] == 'x' || rest[1] == 'o' || rest[1] == 'b') {
		base := map[byte]int{'x': 16, 'o': 8, 'b': 2}[rest[1]]
		digits := rest[2:]
		if digits == "" || digits[0] == '_' {
			return "", 0, false
		}
		clean := strings.ReplaceAll(digits, "_", "")
		i, good := new(big.Int).SetString(clean, base)
		if !good || strings.ContainsAny(clean, "+-") {
			return "", 0, false
		}
		if i.Sign() == 0 {
			return "0", Integer, true
		}
		return sign + i.String(), Integer, true
	}
	i := 0
	integer := func() (string, bool) {
		start := i
		if i >= len(rest) || !isDigit(rest[i]) {
			return "", false
		}
		for i < len(rest) && (isDigit(rest[i]) || rest[i] == '_') {
			i++
		}
		return strings.ReplaceAll(rest[start:i], "_", ""), true
	}
	whole, good := integer()
	if !good {
		return "", 0, false
	}
	frac, exp := "", ""
	isFloat := false
	if i < len(rest) && rest[i] == '.' {
		i++
		if frac, good = integer(); !good {
			return "", 0, false
		}
		isFloat = true
	}
	if i < len(rest) && (rest[i] == 'e' || rest[i] == 'E') {
		i++
		esign := "+"
		if i < len(rest) && (rest[i] == '+' || rest[i] == '-') {
			esign = string(rest[i])
			i++
		}
		digits, good := integer()
		if !good {
			return "", 0, false
		}
		exp = "E" + esign + digits
		isFloat = true
	}
	if i != len(rest) {
		return "", 0, false
	}
	if !isFloat {
		whole = strings.TrimLeft(whole, "0")
		if whole == "" {
			return "0", Integer, true
		}
		return sign + whole, Integer, true
	}
	text = sign + whole
	if frac != "" {
		text += "." + frac
	}
	return text + exp, Float, true
}
