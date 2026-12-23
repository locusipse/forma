package arch

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// SetStatus returns the manifest with its status set to status. A decision
// moved to superseded also gains supersededBy, naming successor, right after
// its about list; successor is "" for any other move. A question gains
// answer, unless it is "", after its recommendation, and a proposal notes, unless
// they are "", after its status. Every other byte of
// the manifest stays: the same keys in the same order, with the layout the
// file has.
func SetStatus(raw []byte, status, successor, answer, notes string) ([]byte, error) {
	out, err := setMember(raw, "status", status, "version", "kind", "name")
	if err != nil {
		return nil, err
	}
	if successor != "" {
		if out, err = setMember(out, "supersededBy", successor, "about", "supersedes", "status"); err != nil {
			return nil, err
		}
	}
	if answer != "" {
		if out, err = setMember(out, "answer", answer, "recommend", "options"); err != nil {
			return nil, err
		}
	}
	if notes != "" {
		if out, err = setMember(out, "notes", notes, "status"); err != nil {
			return nil, err
		}
	}
	if bytes.Equal(out, raw) {
		return nil, fmt.Errorf("the manifest would not change")
	}
	return out, nil
}

// citeSuperseded returns the manifest with "superseded": true on each of its
// cites of the record id. Every other byte stays.
func citeSuperseded(raw []byte, id string) ([]byte, error) {
	list, _, err := members(raw)
	if err != nil {
		return nil, err
	}
	for _, m := range list {
		if m.key != "cites" {
			continue
		}
		dec := json.NewDecoder(bytes.NewReader(raw[m.start:m.end]))
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		var out []byte
		done := m.start
		for dec.More() {
			var cite json.RawMessage
			if err := dec.Decode(&cite); err != nil {
				return nil, err
			}
			end := m.start + int(dec.InputOffset())
			var c Cite
			if err := json.Unmarshal(cite, &c); err != nil {
				return nil, err
			}
			next := []byte(cite)
			if c.Ref == id {
				if next, err = setRaw(next, "superseded", []byte("true"), "ref"); err != nil {
					return nil, err
				}
			}
			out = append(append(out, raw[done:end-len(cite)]...), next...)
			done = end
		}
		return append(append(append([]byte{}, raw[:m.start]...), out...), raw[done:]...), nil
	}
	return raw, nil
}

// A member is one key of the top-level object of a manifest, with where its
// value stands in the bytes.
type member struct {
	key        string
	keyEnd     int // just after the key's closing quote
	start, end int // of the value, quotes and brackets included
}

// members lists the keys of the top-level object of raw, in order, and the
// offset just after its opening brace.
func members(raw []byte) (list []member, open int, err error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, 0, fmt.Errorf("the manifest is not a JSON object")
	}
	open = int(dec.InputOffset())
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, 0, err
		}
		key, _ := tok.(string)
		keyEnd := int(dec.InputOffset())
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, 0, err
		}
		end := int(dec.InputOffset())
		list = append(list, member{key: key, keyEnd: keyEnd, start: end - len(skip), end: end})
	}
	return list, open, nil
}

// setMember sets the string value of a key of the top-level object: it
// replaces the value where the key stands, or writes the key after the first
// of the keys in after, taken in that order, that the object has, with the
// separator the object's first key has before it, or before its first key
// when none of them is there.
func setMember(raw []byte, key, value string, after ...string) ([]byte, error) {
	text, _ := json.Marshal(value)
	return setRaw(raw, key, text, after...)
}

// setRaw is setMember for a value that is written as JSON already.
func setRaw(raw []byte, key string, text []byte, after ...string) ([]byte, error) {
	list, open, err := members(raw)
	if err != nil {
		return nil, err
	}
	for _, m := range list {
		if m.key == key {
			return append(append(append([]byte{}, raw[:m.start]...), text...), raw[m.end:]...), nil
		}
	}
	first := open
	for first < len(raw) && isJSONSpace(raw[first]) {
		first++
	}
	if len(list) == 0 || first >= len(raw) || raw[first] != '"' {
		return nil, fmt.Errorf("the manifest has no key to put %q beside", key)
	}
	sep := raw[open:first]
	at := -1
	for _, name := range after {
		for _, m := range list {
			if m.key == name {
				at = m.end
			}
		}
		if at >= 0 {
			break
		}
	}
	colon := raw[list[0].keyEnd:list[0].start] // the first key's own way of writing the colon
	member := append(append([]byte(fmt.Sprintf(`%q`, key)), colon...), text...)
	var out []byte
	if at >= 0 {
		out = append(out, raw[:at]...)
		out = append(out, ',')
		out = append(out, sep...)
		out = append(out, member...)
		out = append(out, raw[at:]...)
	} else {
		out = append(out, raw[:open]...)
		out = append(out, sep...)
		out = append(out, member...)
		out = append(out, ',')
		out = append(out, raw[open:]...)
	}
	return out, nil
}
