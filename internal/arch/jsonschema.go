package arch

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// A jsonSchema checks a decoded JSON document against the subset of JSON
// Schema (draft 2020-12) that Forma's manifests use: type, enum, const,
// properties, required, additionalProperties, items, minItems, maxItems,
// uniqueItems, minLength, pattern, allOf, if with then and else, $ref into $defs,
// and the schemas true and false. The standard library has no validator, so
// the schema files that are published are the ones this reads, and a
// keyword outside the subset is an error when the schema is compiled.
type jsonSchema struct {
	root  map[string]any
	defs  map[string]any
	regex map[string]*regexp.Regexp
}

// A schemaError is one place where a document breaks its schema: the path
// of the field, such as requires[0].node, and what is wrong with it.
type schemaError struct {
	Path string
	Msg  string
}

var supportedKeywords = map[string]bool{
	"$schema": true, "$id": true, "$defs": true, "$ref": true, "$comment": true,
	"title": true, "description": true,
	"type": true, "enum": true, "const": true,
	"properties": true, "required": true, "additionalProperties": true,
	"items": true, "minItems": true, "maxItems": true, "uniqueItems": true,
	"minLength": true, "pattern": true,
	"allOf": true, "if": true, "then": true, "else": true,
}

// compileSchema reads a schema document and checks that it uses only the
// supported keywords and that every pattern and reference resolves.
func compileSchema(src []byte) (*jsonSchema, error) {
	var root map[string]any
	if err := decodeJSON(src, &root); err != nil {
		return nil, fmt.Errorf("schema: %w", err)
	}
	s := &jsonSchema{root: root, regex: map[string]*regexp.Regexp{}}
	s.defs, _ = root["$defs"].(map[string]any)
	if err := s.compile(root, "#"); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *jsonSchema) compile(sch any, where string) error {
	m, ok := sch.(map[string]any)
	if !ok {
		if _, isBool := sch.(bool); isBool {
			return nil
		}
		return fmt.Errorf("schema: %s is neither an object nor a boolean", where)
	}
	for k, v := range m {
		if !supportedKeywords[k] {
			return fmt.Errorf("schema: %s: the keyword %q is not supported", where, k)
		}
		switch k {
		case "pattern":
			p, _ := v.(string)
			re, err := regexp.Compile(p)
			if err != nil {
				return fmt.Errorf("schema: %s: pattern %q: %w", where, p, err)
			}
			s.regex[p] = re
		case "$ref":
			if _, err := s.resolve(v); err != nil {
				return fmt.Errorf("schema: %s: %w", where, err)
			}
		case "properties", "$defs":
			sub, _ := v.(map[string]any)
			for name, c := range sub {
				if err := s.compile(c, where+"/"+k+"/"+name); err != nil {
					return err
				}
			}
		case "items", "additionalProperties", "if", "then", "else":
			if err := s.compile(v, where+"/"+k); err != nil {
				return err
			}
		case "allOf":
			list, _ := v.([]any)
			for i, c := range list {
				if err := s.compile(c, fmt.Sprintf("%s/allOf/%d", where, i)); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (s *jsonSchema) resolve(ref any) (any, error) {
	r, _ := ref.(string)
	name, ok := strings.CutPrefix(r, "#/$defs/")
	if !ok {
		return nil, fmt.Errorf("$ref %q: only #/$defs/<name> is supported", r)
	}
	d, ok := s.defs[name]
	if !ok {
		return nil, fmt.Errorf("$ref %q names no definition", r)
	}
	return d, nil
}

// validate checks a document decoded by decodeJSON. The errors are sorted
// by path.
func (s *jsonSchema) validate(doc any) []schemaError {
	var out []schemaError
	s.check(s.root, doc, "", "", &out)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Msg < out[j].Msg
	})
	return out
}

func (s *jsonSchema) check(sch, v any, path, ctx string, out *[]schemaError) {
	add := func(p, format string, args ...any) {
		*out = append(*out, schemaError{Path: p, Msg: fmt.Sprintf(format, args...) + ctx})
	}
	m, ok := sch.(map[string]any)
	if !ok {
		if allowed, _ := sch.(bool); !allowed {
			add(path, "is not allowed here")
		}
		return
	}
	if ref, has := m["$ref"]; has {
		target, _ := s.resolve(ref)
		s.check(target, v, path, ctx, out)
	}
	if t, has := m["type"].(string); has && !typeIs(t, v) {
		add(path, "must be %s, not %s", article(t), jsonKind(v))
		return
	}
	if e, has := m["enum"].([]any); has && !inList(e, v) {
		add(path, "must be one of %s, not %s", listOf(e), show(v))
	}
	if c, has := m["const"]; has && !equalJSON(c, v) {
		add(path, "must be %s, not %s", show(c), show(v))
	}
	switch val := v.(type) {
	case string:
		if n, has := m["minLength"]; has && len([]rune(val)) < toInt(n) {
			add(path, "must not be empty")
		}
		if p, has := m["pattern"].(string); has && !s.regex[p].MatchString(val) {
			msg := fmt.Sprintf("%s does not match %s", show(val), strconv.Quote(p))
			if d, _ := m["description"].(string); d != "" {
				msg += ": " + d
			}
			add(path, "%s", msg)
		}
	case []any:
		if n, has := m["minItems"]; has && len(val) < toInt(n) {
			add(path, "needs at least %d item(s)", toInt(n))
		}
		if n, has := m["maxItems"]; has && len(val) > toInt(n) {
			add(path, "takes at most %d item(s)", toInt(n))
		}
		if u, _ := m["uniqueItems"].(bool); u {
			for i := range val {
				for j := 0; j < i; j++ {
					if reflect.DeepEqual(val[i], val[j]) {
						add(fmt.Sprintf("%s[%d]", path, i), "repeats item %d", j)
						break
					}
				}
			}
		}
		if items, has := m["items"]; has {
			for i, it := range val {
				s.check(items, it, fmt.Sprintf("%s[%d]", path, i), ctx, out)
			}
		}
	case map[string]any:
		if req, has := m["required"].([]any); has {
			for _, r := range req {
				if name, _ := r.(string); name != "" {
					if _, present := val[name]; !present {
						add(join(path, name), "is required")
					}
				}
			}
		}
		props, _ := m["properties"].(map[string]any)
		for _, name := range sortedKeys(val) {
			if sub, known := props[name]; known {
				s.check(sub, val[name], join(path, name), ctx, out)
			} else if ap, has := m["additionalProperties"]; has {
				if allowed, isBool := ap.(bool); isBool {
					if !allowed {
						add(join(path, name), "is not a key of this manifest")
					}
				} else {
					s.check(ap, val[name], join(path, name), ctx, out)
				}
			}
		}
	}
	if all, has := m["allOf"].([]any); has {
		for _, c := range all {
			s.check(c, v, path, ctx, out)
		}
	}
	if cond, has := m["if"]; has {
		var probe []schemaError
		s.check(cond, v, path, "", &probe)
		if len(probe) == 0 {
			if then, has := m["then"]; has {
				inner := ctx
				if c, _ := cond.(map[string]any); c != nil {
					if d, _ := c["description"].(string); d != "" {
						inner = " (" + d + ")" + ctx
					}
				}
				s.check(then, v, path, inner, out)
			}
		} else if other, has := m["else"]; has {
			s.check(other, v, path, ctx, out)
		}
	}
}

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func toInt(v any) int {
	switch n := v.(type) {
	case json.Number:
		i, _ := n.Int64()
		return int(i)
	case float64:
		return int(n)
	}
	return 0
}

func typeIs(t string, v any) bool {
	switch t {
	case "object":
		_, ok := v.(map[string]any)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "string":
		_, ok := v.(string)
		return ok
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, ok := v.(json.Number)
		return ok
	case "integer":
		n, ok := v.(json.Number)
		if !ok {
			return false
		}
		_, err := n.Int64()
		return err == nil
	}
	return false
}

func article(t string) string {
	if t == "object" || t == "array" || t == "integer" {
		return "an " + t
	}
	return "a " + t
}

func jsonKind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case map[string]any:
		return "an object"
	case []any:
		return "an array"
	case string:
		return "a string"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	}
	return "something else"
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

func listOf(list []any) string {
	parts := make([]string, len(list))
	for i, e := range list {
		parts[i] = show(e)
	}
	return strings.Join(parts, ", ")
}

func inList(list []any, v any) bool {
	for _, e := range list {
		if equalJSON(e, v) {
			return true
		}
	}
	return false
}

func equalJSON(a, b any) bool { return reflect.DeepEqual(a, b) }

// A duplicateKeyError is a key repeated in one object. The standard library
// keeps the last value silently, so a reader of the file and the program
// would not see the same manifest.
type duplicateKeyError struct {
	Key    string
	Offset int64
}

func (e *duplicateKeyError) Error() string {
	return fmt.Sprintf("the key %q is repeated in one object", e.Key)
}

// checkDuplicateKeys walks the tokens of a JSON text and reports the first
// key an object repeats. A text that is not valid JSON passes: decoding it
// reports the syntax error.
func checkDuplicateKeys(src []byte) error {
	type frame struct {
		keys map[string]bool // nil for an array
		n    int             // values and keys read so far; a key is at an even n
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	var stack []frame
	done := func() { // a value is complete: count it in its parent
		if len(stack) > 0 {
			stack[len(stack)-1].n++
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil
		}
		switch t := tok.(type) {
		case json.Delim:
			switch t {
			case '{':
				stack = append(stack, frame{keys: map[string]bool{}})
			case '[':
				stack = append(stack, frame{})
			default:
				stack = stack[:len(stack)-1]
				done()
			}
		case string:
			if top := len(stack) - 1; top >= 0 && stack[top].keys != nil && stack[top].n%2 == 0 {
				if stack[top].keys[t] {
					return &duplicateKeyError{Key: t, Offset: dec.InputOffset()}
				}
				stack[top].keys[t] = true
				stack[top].n++
				continue
			}
			done()
		default:
			done()
		}
	}
}

// DecodeJSON reads one JSON value as the readers of manifests do: a repeated
// key and text after the value are errors, and a number is a json.Number.
func DecodeJSON(src []byte, into any) error { return decodeJSON(src, into) }

// decodeJSON reads one JSON value with numbers kept as json.Number, so an
// integer is told from a number, and rejects text after the value.
func decodeJSON(src []byte, into any) error {
	if err := checkDuplicateKeys(src); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	if err := dec.Decode(into); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("text after the JSON value")
	}
	return nil
}
