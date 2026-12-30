package arch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

// A link record as it is written: the second form of a requires entry.
type linkEntry struct {
	Project string   `json:"project"`
	Item    string   `json:"item"`
	Follow  string   `json:"follow"`
	Checked *Checked `json:"checked"`
}

// AddLink returns the manifest with the link at the end of its requires, laid
// out as the file is. Every other byte stays.
func AddLink(raw []byte, link Requirement) ([]byte, error) {
	list, open, err := members(raw)
	if err != nil {
		return nil, err
	}
	// The indent of one level is what stands before the first key, on its line.
	first := open
	for first < len(raw) && isJSONSpace(raw[first]) {
		first++
	}
	unit := ""
	if i := bytes.LastIndexByte(raw[open:first], '\n'); i >= 0 {
		unit = string(raw[open+i+1 : first])
	}
	// write lays out a value that starts at the depth of prefix.
	write := func(v any, prefix string) ([]byte, error) {
		if unit == "" {
			return json.Marshal(v)
		}
		text, err := json.MarshalIndent(v, prefix, unit)
		// JSON escapes a newline in a value, so these are all layout.
		if bytes.Contains(raw, []byte("\r\n")) {
			text = bytes.ReplaceAll(text, []byte("\n"), []byte("\r\n"))
		}
		return text, err
	}
	line, inner, outer := "", "", ""
	if unit != "" {
		line, outer, inner = "\n", unit, unit+unit
		if bytes.Contains(raw, []byte("\r\n")) {
			line = "\r\n"
		}
	}
	entry := linkEntry{link.Project, link.Item, link.Follow, link.Checked}
	for _, m := range list {
		if m.key != "requires" {
			continue
		}
		text, err := write(entry, inner)
		if err != nil {
			return nil, err
		}
		last := m.end - 1 // the closing bracket
		for last > m.start && isJSONSpace(raw[last-1]) {
			last--
		}
		if raw[last-1] != '[' {
			text = append([]byte(","+line+inner), text...)
		} else {
			text = append([]byte(line+inner), text...)
		}
		tail := []byte(line + outer + "]")
		return splice(raw, last, m.end, append(text, tail...)), nil
	}
	text, err := write([]linkEntry{entry}, outer)
	if err != nil {
		return nil, err
	}
	return setRaw(raw, "requires", text, "exposes", "pattern", "intent", "name")
}

// SetChecked returns the manifest with the record of its link to the item of
// the project set to checked. Every other byte stays.
func SetChecked(raw []byte, project, item string, checked Checked) ([]byte, error) {
	for at := 0; ; at++ {
		start, end, err := element(raw, "requires", at)
		if err != nil {
			return nil, fmt.Errorf("no link to %s of %s: %w", item, project, err)
		}
		var r Requirement
		if err := json.Unmarshal(raw[start:end], &r); err != nil {
			return nil, err
		}
		if r.Project != project || r.Item != item || r.Checked == nil {
			continue
		}
		entry := raw[start:end]
		list, _, err := members(entry)
		if err != nil {
			return nil, err
		}
		for _, m := range list {
			if m.key != "checked" {
				continue
			}
			next, err := setChecked(entry[m.start:m.end], *r.Checked, checked)
			if err != nil {
				return nil, err
			}
			return splice(raw, start+m.start, start+m.end, next), nil
		}
		return nil, errors.New("the link has no record")
	}
}

// setChecked rewrites the two values of a record where they stand.
func setChecked(raw []byte, was, now Checked) ([]byte, error) {
	if now.Version == "" && was.Version != "" { // a key goes: write it anew
		return json.Marshal(now)
	}
	out, err := setMember(raw, "commit", now.Commit)
	if err != nil || now.Version == "" {
		return out, err
	}
	return setMember(out, "version", now.Version)
}

// element finds entry at of the list that the manifest has under key.
func element(raw []byte, key string, at int) (start, end int, err error) {
	list, _, err := members(raw)
	if err != nil {
		return 0, 0, err
	}
	for _, m := range list {
		if m.key != key {
			continue
		}
		var entries []json.RawMessage
		if err := json.Unmarshal(raw[m.start:m.end], &entries); err != nil {
			return 0, 0, err
		}
		if at >= len(entries) {
			break
		}
		// The entries are found in order, each after the one before.
		start = m.start
		for i := 0; i <= at; i++ {
			j := bytes.Index(raw[start:m.end], entries[i])
			if j < 0 {
				return 0, 0, fmt.Errorf("%s cannot be edited", key)
			}
			start += j
			if i < at {
				start += len(entries[i])
			}
		}
		return start, start + len(entries[at]), nil
	}
	return 0, 0, fmt.Errorf("the manifest has no %s entry %d", key, at)
}

// splice is raw with the bytes from start to end replaced.
func splice(raw []byte, start, end int, with []byte) []byte {
	return append(append(append([]byte{}, raw[:start]...), with...), raw[end:]...)
}

// RemoveLink returns the manifest without its link to the item of the project.
// With no requires entry left the key goes.
func RemoveLink(raw []byte, project, item string) ([]byte, error) {
	var m struct {
		Requires []json.RawMessage `json:"requires"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	kept := []json.RawMessage{}
	for _, entry := range m.Requires {
		var r Requirement
		if err := json.Unmarshal(entry, &r); err != nil {
			return nil, err
		}
		if !r.IsLink() || r.Project != project || r.Item != item {
			kept = append(kept, entry)
		}
	}
	if len(kept) == len(m.Requires) {
		return nil, fmt.Errorf("no link to %s of %s", item, project)
	}
	value := []byte("null")
	if len(kept) > 0 {
		var err error
		if value, err = json.Marshal(kept); err != nil {
			return nil, err
		}
	}
	fields, err := fieldsOf(json.RawMessage(`{"requires":` + string(value) + `}`))
	if err != nil {
		return nil, err
	}
	return changeManifest(raw, fields, false)
}
