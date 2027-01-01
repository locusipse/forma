package arch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

// Edits are changes to a graph as a model gives them, with no tool of its own:
// the program writes the files, mints the IDs and marks what the drop says and
// what was made up.

// What is done to a node.
const (
	OpAdd    = "add"
	OpChange = "change"
	OpRemove = "remove"
)

// The marks of an item.
const (
	Stated   = "stated"
	Inferred = "inferred"
)

// WholeNode is the part that says a node is there at all.
const WholeNode = "node"

const textPart = "text"

// An Edit is what is done to one node. Node is the ID of one that is there, or
// for a new one a label that starts with @, which stands for its ID wherever a
// string of any edit is that label. Manifest holds the keys to write; in a
// change the others stay, and null takes a key away. Text is the node's prose.
type Edit struct {
	Op       string          `json:"op"`
	Node     string          `json:"node"`
	Manifest json.RawMessage `json:"manifest,omitempty"`
	Text     *string         `json:"text,omitempty"`
}

// A Statement says which words of the drop a part of a node comes from. Part is
// a key of its manifest, one entry of a list such as invariants[0], text, or
// node for the node itself. A key covers all of its entries.
type Statement struct {
	Node  string `json:"node"`
	Part  string `json:"part"`
	First int    `json:"first"` // line, from 1
	Last  int    `json:"last"`
	Words string `json:"words"`
}

// An Item is one part of a node that a change adds, edits or takes away.
type Item struct {
	Node  string `json:"node"` // the ID
	Name  string `json:"name"` // the dotted name
	Part  string `json:"part"`
	Does  string `json:"does"` // one of the Ops
	Value string `json:"value"`
	Mark  string `json:"mark"`
	First int    `json:"first,omitempty"`
	Last  int    `json:"last,omitempty"`
	Words string `json:"words,omitempty"`
	// Check is set on a part that a build can be held to: an accept line, an
	// invariant, or what is exposed with a promise or a budget.
	Check bool `json:"check,omitempty"`
}

// A Span is some lines of a drop, from 1.
type Span struct {
	First int `json:"first"`
	Last  int `json:"last"`
}

// ownKeys are the keys of a manifest that the program writes itself.
var ownKeys = []string{"forma", "version", "id", "files", "status", "sha256", "notes", "unplaced", "answer", "supersededBy"}

// Labels are the IDs that were minted for the labels of new nodes.
type Labels map[string]string

// Name puts the labels back in a text that names the IDs.
func (l Labels) Name(text string) string {
	for label, id := range l {
		text = strings.ReplaceAll(text, id, label)
	}
	return text
}

// ApplyEdits writes edits to the graph folder of g, which is a copy to be
// compared with the graph it was made from. An error that is ErrChange is one
// the author of the edits can mend.
func (g *Graph) ApplyEdits(edits []Edit, write func(file string, data []byte) error) (Labels, error) {
	bad := func(at int, format string, args ...any) error {
		return fmt.Errorf("edit %d: %s: %w", at+1, fmt.Sprintf(format, args...), ErrChange)
	}
	if len(edits) == 0 {
		return nil, fmt.Errorf("there is no edit: %w", ErrChange)
	}
	labels, seen := Labels{}, map[string]bool{}
	fields := make([][]field, len(edits))
	for i, e := range edits {
		if seen[e.Node] {
			return nil, bad(i, "%s has an edit already: give one for each node", e.Node)
		}
		seen[e.Node] = true
		if len(e.Manifest) > 0 {
			var err error
			if fields[i], err = fieldsOf(e.Manifest); err != nil {
				return nil, bad(i, "manifest: %v", err)
			}
		}
		for _, f := range fields[i] {
			if slices.Contains(ownKeys, f.key) {
				return nil, bad(i, "the program writes %q itself: leave it out", f.key)
			}
		}
		if e.Text != nil && !utf8.ValidString(*e.Text) {
			return nil, bad(i, "the text is not UTF-8")
		}
		if e.Op == OpAdd {
			kind := textOf(fields[i], "kind")
			fam, ok := FamilyOf(kind)
			switch {
			case len(e.Node) < 2 || e.Node[0] != '@':
				return nil, bad(i, "a new node is named by a label that starts with @, and %q does not", e.Node)
			case !ok || fam == FamilyProduct || kind == DropKind || kind == "proposal":
				return nil, bad(i, "a node of kind %q cannot be added", kind)
			}
			labels[e.Node], _ = Mint(kind)
			continue
		}
		n := g.byID[e.Node]
		switch {
		case e.Op != OpChange && e.Op != OpRemove:
			return nil, bad(i, "op is %q, not add, change or remove", e.Op)
		case n == nil:
			return nil, bad(i, "%q is not the ID of a node of the graph", e.Node)
		case n.Kind == DropKind || n.Kind == "proposal":
			return nil, bad(i, "%s is a %s, which is not edited", n.Path, n.Kind)
		case e.Op == OpRemove && (len(fields[i]) > 0 || e.Text != nil):
			return nil, bad(i, "a node that is removed has no manifest and no text")
		case e.Op == OpRemove && n.Kind == ProductKind:
			return nil, bad(i, "the product node stays")
		case e.Op == OpChange && len(fields[i]) == 0 && e.Text == nil:
			return nil, bad(i, "it changes nothing")
		}
	}
	for i, e := range edits {
		for j, f := range fields[i] {
			v, err := resolveLabels(f.value, labels)
			if err != nil {
				return nil, bad(i, "%s: %v", f.key, err)
			}
			fields[i][j].value = v
		}
		var dir string
		var manifest []byte
		var err error
		for j, f := range fields[i] {
			if f.key != "exposes" {
				continue
			}
			var had []Exposure
			if e.Op == OpChange {
				had = g.byID[e.Node].Manifest.Exposes
			}
			if fields[i][j].value, err = g.keepItemIDs(had, f.value); err != nil {
				return nil, bad(i, "%v", err)
			}
		}
		switch e.Op {
		case OpAdd:
			dir = filepath.Join(g.Dir, labels[e.Node])
			manifest, err = newManifest(labels[e.Node], fields[i], e.Text != nil)
		case OpChange:
			n := g.byID[e.Node]
			dir = n.Manifest.Dir
			if manifest, err = os.ReadFile(n.File()); err != nil {
				return nil, err
			}
			manifest, err = changeManifest(manifest, fields[i], e.Text != nil && n.fileOf("prose") == "")
		case OpRemove:
			if err := os.RemoveAll(g.byID[e.Node].Manifest.Dir); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, bad(i, "%v", err)
		}
		if err := write(filepath.Join(dir, NodeManifestFile), manifest); err != nil {
			return nil, err
		}
		if e.Text != nil {
			file := filepath.Join(dir, textFile)
			if e.Op == OpChange {
				if f := g.byID[e.Node].fileOf("prose"); f != "" {
					file = f
				}
			}
			if err := write(file, []byte(strings.TrimRight(*e.Text, "\n")+"\n")); err != nil {
				return nil, err
			}
		}
	}
	return labels, nil
}

// keepItemIDs is a new value of exposes with the item IDs kept: an ID must be
// one the graph has, and an ID the node had that the value no longer holds goes
// to the entry without one that shares a name with its old entry. A value that
// is not a list of exposures is left for lint.
func (g *Graph) keepItemIDs(had []Exposure, value json.RawMessage) (json.RawMessage, error) {
	var next []Exposure
	var entries []json.RawMessage
	if json.Unmarshal(value, &next) != nil || json.Unmarshal(value, &entries) != nil {
		return value, nil
	}
	known, used := map[string]bool{}, map[string]bool{}
	for _, n := range g.Nodes {
		for _, ex := range n.Manifest.Exposes {
			known[ex.ID] = true
		}
	}
	for _, ex := range next {
		if ex.ID != "" && !known[ex.ID] {
			return nil, fmt.Errorf("the program mints the ID of an exposed item: leave %q out", ex.ID)
		}
		used[ex.ID] = true
	}
	changed := false
	for _, old := range had {
		if old.ID == "" || used[old.ID] {
			continue
		}
		for i, ex := range next {
			if ex.ID != "" || !slices.ContainsFunc(ex.Names, func(n string) bool { return slices.Contains(old.Names, n) }) {
				continue
			}
			entry, ok := insertID(entries[i], old.ID)
			if !ok {
				continue
			}
			entries[i], next[i].ID, changed = entry, old.ID, true
			break
		}
	}
	if !changed {
		return value, nil
	}
	var out bytes.Buffer
	out.WriteByte('[')
	for i, e := range entries {
		if i > 0 {
			out.WriteByte(',')
		}
		out.Write(e)
	}
	out.WriteByte(']')
	return out.Bytes(), nil
}

type field struct {
	key   string
	value json.RawMessage
}

// fieldsOf lists the keys of an object in its order.
func fieldsOf(raw []byte) ([]field, error) {
	var check any
	if err := decodeJSON(raw, &check); err != nil {
		return nil, err
	}
	list, _, err := members(raw)
	if err != nil {
		return nil, errors.New("it is not an object")
	}
	var out []field
	for _, m := range list {
		out = append(out, field{m.key, raw[m.start:m.end]})
	}
	return out, nil
}

func textOf(fields []field, key string) string {
	var s string
	for _, f := range fields {
		if f.key == key {
			_ = json.Unmarshal(f.value, &s)
		}
	}
	return s
}

// resolveLabels puts the ID of a new node wherever a string is its label. A
// string that looks like a label and is none is left, and lint names it where
// an ID was wanted.
func resolveLabels(raw json.RawMessage, labels Labels) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	var out bytes.Buffer
	last := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		s, ok := tok.(string)
		if !ok || labels[s] == "" {
			continue
		}
		end := int(dec.InputOffset())
		text, _ := json.Marshal(labels[s])
		start := bytes.LastIndexByte(raw[:end-1], '"')
		if string(raw[start+1:end-1]) != s {
			return nil, fmt.Errorf("write the label %s without escapes", s)
		}
		out.Write(raw[last:start])
		out.Write(text)
		last = end
	}
	out.Write(raw[last:])
	return out.Bytes(), nil
}

// newManifest writes the manifest of a new node. A question is open and a
// decision accepted, their first statuses.
func newManifest(id string, fields []field, text bool) ([]byte, error) {
	var b bytes.Buffer
	put := func(key string, value []byte) {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:%s", key, value)
	}
	quote := func(s string) []byte { v, _ := json.Marshal(s); return v }
	put("forma", quote("node"))
	put("version", []byte("1"))
	put("id", quote(id))
	written := map[string]bool{}
	for _, key := range []string{"kind", "name", "parent"} {
		for _, f := range fields {
			if f.key == key {
				put(key, f.value)
				written[key] = true
			}
		}
	}
	switch textOf(fields, "kind") {
	case "question":
		put("status", quote(StatusOpen))
	case "decision":
		put("status", quote(StatusAccepted))
	}
	for _, f := range fields {
		if !written[f.key] && string(f.value) != "null" {
			put(f.key, f.value)
		}
	}
	files := []ManifestFile{}
	if text {
		files = append(files, ManifestFile{Path: textFile, Type: "prose"})
	}
	v, _ := json.Marshal(files)
	put("files", v)
	var out bytes.Buffer
	if err := json.Indent(&out, []byte("{"+b.String()+"}"), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// changeManifest rewrites the keys that are given and leaves every other byte.
func changeManifest(raw []byte, fields []field, addText bool) ([]byte, error) {
	var err error
	for _, f := range fields {
		if string(f.value) == "null" {
			if raw, err = dropMember(raw, f.key); err != nil {
				return nil, err
			}
			continue
		}
		var v bytes.Buffer
		if err := json.Indent(&v, f.value, "  ", "  "); err != nil {
			return nil, err
		}
		list, _, err := members(raw)
		if err != nil {
			return nil, err
		}
		after := []string{}
		for i := len(list) - 1; i >= 0; i-- { // the last key before files
			if list[i].key != "files" {
				after = append(after, list[i].key)
			}
		}
		if raw, err = setRaw(raw, f.key, v.Bytes(), after...); err != nil {
			return nil, err
		}
	}
	if addText {
		var m struct {
			Files []ManifestFile `json:"files"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, err
		}
		v, _ := json.MarshalIndent(append(m.Files, ManifestFile{Path: textFile, Type: "prose"}), "  ", "  ")
		return setRaw(raw, "files", v)
	}
	return raw, nil
}

// dropMember takes a key out of an object, with the comma before it. A key that
// is not there is no error.
func dropMember(raw []byte, key string) ([]byte, error) {
	list, _, err := members(raw)
	if err != nil {
		return nil, err
	}
	for i, m := range list {
		if m.key != key {
			continue
		}
		if i == 0 {
			return nil, fmt.Errorf("%q cannot be taken away", key)
		}
		return append(append([]byte{}, raw[:list[i-1].end]...), raw[m.end:]...), nil
	}
	return raw, nil
}

// MarkItems lists every part that differs between base and changed and marks
// each: stated when a statement names the words of the drop it comes from,
// inferred otherwise. It also gives the lines of the drop that no statement
// names. A statement whose words are not in its lines, or that is about a part
// the change does not touch, is an error.
func MarkItems(base, changed *Graph, labels Labels, said []Statement, text string) ([]Item, []Span, error) {
	lines := DropLines(text)
	type place struct{ node, part string }
	by := map[place]Statement{}
	hit := map[place]bool{}
	for i, s := range said {
		bad := func(format string, args ...any) error {
			return fmt.Errorf("statement %d, of %s %s: %s: %w", i+1, s.Node, s.Part, fmt.Sprintf(format, args...), ErrChange)
		}
		if s.First < 1 || s.Last < s.First || s.Last > len(lines) {
			return nil, nil, bad("the drop has lines 1 to %d, not %d to %d", len(lines), s.First, s.Last)
		}
		words := strings.Join(strings.Fields(s.Words), " ")
		if words == "" || !strings.Contains(strings.Join(strings.Fields(strings.Join(lines[s.First-1:s.Last], " ")), " "), words) {
			return nil, nil, bad("the words %q are not in lines %d to %d of the drop: copy them as they are", s.Words, s.First, s.Last)
		}
		id := s.Node
		if labels[id] != "" {
			id = labels[id]
		}
		p := place{id, s.Part}
		if _, twice := by[p]; twice {
			return nil, nil, bad("it is stated twice: give the one passage that says most")
		}
		by[p] = s
	}
	items, err := itemsOf(base, changed)
	if err != nil {
		return nil, nil, err
	}
	// How many parts the change makes of each key. The part of a removed check
	// names the key alone.
	ofKey := map[place]int{}
	for _, it := range items {
		key, _, _ := strings.Cut(it.Part, "[")
		ofKey[place{it.Node, key}]++
	}
	for i := range items {
		it := &items[i]
		it.Mark = Inferred
		key, _, _ := strings.Cut(it.Part, "[")
		for _, part := range []string{it.Part, key} {
			if s, ok := by[place{it.Node, part}]; ok {
				hit[place{it.Node, part}] = true
				// A check is what a build is judged by, and only a statement on
				// that entry states it: one on a whole key would call stated
				// whatever the model put under it. A removal has no entry to name,
				// and its key states it only where it is all that happens there:
				// else the words may be of what comes in its place.
				if it.Check && (part != it.Part || it.Does == OpRemove && ofKey[place{it.Node, part}] > 1) {
					continue
				}
				it.Mark, it.First, it.Last, it.Words = Stated, s.First, s.Last, s.Words
				break
			}
		}
	}
	for i, s := range said {
		id := s.Node
		if labels[id] != "" {
			id = labels[id]
		}
		if !hit[place{id, s.Part}] {
			return nil, nil, fmt.Errorf("statement %d: the edits do not change %q of %s: %w", i+1, s.Part, s.Node, ErrChange)
		}
	}
	return items, Unplaced(text, items), nil
}

// Unplaced lists the lines of a drop that no stated item names.
func Unplaced(text string, items []Item) []Span {
	lines := DropLines(text)
	used := make([]bool, len(lines))
	for _, it := range items {
		for l := it.First; l >= 1 && l <= it.Last && l <= len(lines); l++ {
			used[l-1] = true
		}
	}
	return unplacedLines(lines, used)
}

// unplacedLines groups the lines that are not used, leaving out blank ones at
// either end of a group.
func unplacedLines(lines []string, used []bool) []Span {
	var out []Span
	open := false
	for i, l := range lines {
		switch {
		case used[i]:
			open = false
		case strings.TrimSpace(l) == "":
		case open:
			out[len(out)-1].Last = i + 1
		default:
			out = append(out, Span{i + 1, i + 1})
			open = true
		}
	}
	return out
}

// DropLines cuts a drop into the lines that statements count.
func DropLines(text string) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// itemsOf lists the parts that differ, by node in the order of the graph and by
// part in the order of the manifest. In a list an entry is compared by its
// content, so one that only moved is no difference.
func itemsOf(base, changed *Graph) ([]Item, error) {
	var out []Item
	for _, n := range changed.Nodes {
		was := base.byID[n.ID]
		now, err := partsOf(n)
		if err != nil {
			return nil, err
		}
		if was == nil {
			out = append(out, Item{Node: n.ID, Name: n.Path, Part: WholeNode, Does: OpAdd, Value: n.Kind + " " + n.Name})
			for _, f := range now {
				switch f.key {
				case "kind", "name", "parent", "status", "about":
				default:
					out = append(out, compareParts(changed, n, f.key, nil, f.value)...)
				}
			}
			continue
		}
		before, err := partsOf(was)
		if err != nil {
			return nil, err
		}
		for _, f := range now {
			out = append(out, compareParts(changed, n, f.key, valueOf(before, f.key), f.value)...)
		}
		for _, f := range before {
			if valueOf(now, f.key) == nil {
				out = append(out, compareParts(base, n, f.key, f.value, nil)...)
			}
		}
	}
	for _, n := range base.Nodes {
		if changed.byID[n.ID] == nil {
			out = append(out, Item{Node: n.ID, Name: n.Path, Part: WholeNode, Does: OpRemove, Value: n.Kind + " " + n.Name})
		}
	}
	return out, nil
}

func valueOf(fields []field, key string) json.RawMessage {
	for _, f := range fields {
		if f.key == key {
			return f.value
		}
	}
	return nil
}

// partsOf lists the keys of a node's manifest that say something about it, and
// its text.
func partsOf(n *Node) ([]field, error) {
	raw, err := os.ReadFile(n.File())
	if err != nil {
		return nil, err
	}
	all, err := fieldsOf(raw)
	if err != nil {
		return nil, err
	}
	var out []field
	for _, f := range all {
		switch f.key {
		case "forma", "version", "id", "files":
		default:
			out = append(out, f)
		}
	}
	text, err := n.Prose()
	if err != nil {
		return nil, err
	}
	if text != "" {
		v, _ := json.Marshal(text)
		out = append(out, field{textPart, v})
	}
	return out, nil
}

// compareParts lists what differs in one key. Entries of a list are parts of
// their own.
func compareParts(g *Graph, n *Node, key string, was, now json.RawMessage) []Item {
	item := func(part, does string, v json.RawMessage) Item {
		return Item{Node: n.ID, Name: n.Path, Part: part, Does: does, Value: g.say(key, v),
			Check: isCheck(key, v)}
	}
	var before, after []json.RawMessage
	_ = json.Unmarshal(was, &before)
	_ = json.Unmarshal(now, &after)
	if (before == nil && was != nil) || (after == nil && now != nil) || (was == nil && now == nil) {
		switch {
		case was == nil:
			return []Item{item(key, OpAdd, now)}
		case now == nil:
			return []Item{item(key, OpRemove, was)}
		case plain(was) != plain(now):
			return []Item{item(key, OpChange, now)}
		}
		return nil
	}
	left := map[string]int{}
	for _, v := range before {
		left[plain(v)]++
	}
	var out []Item
	for i, v := range after {
		if left[plain(v)] > 0 {
			left[plain(v)]--
			continue
		}
		out = append(out, item(fmt.Sprintf("%s[%d]", key, i), OpAdd, v))
	}
	for _, v := range before {
		if left[plain(v)] > 0 {
			left[plain(v)]--
			out = append(out, item(key, OpRemove, v))
		}
	}
	return out
}

// isCheck reports whether an entry of a key is something to hold a build to.
func isCheck(key string, raw json.RawMessage) bool {
	switch key {
	case "accept", "invariants":
		return true
	case "exposes":
		var x Exposure
		return json.Unmarshal(raw, &x) == nil && (x.Promise != "" || x.Budget != nil)
	}
	return false
}

// plain is a value in one spelling, whatever its spacing and the order of its
// keys.
func plain(raw json.RawMessage) string {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// say puts a value in a few words for a person.
func (g *Graph) say(key string, raw json.RawMessage) string {
	name := func(id string) string {
		if n := g.byID[id]; n != nil {
			return n.Path
		}
		return id
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return name(strings.TrimSpace(s))
	}
	switch key {
	case "requires":
		var r Requirement
		if json.Unmarshal(raw, &r) == nil {
			if r.IsLink() {
				return "link to " + r.Item + " of " + r.Project + " (" + r.Follow + ")"
			}
			var uses []string
			for _, u := range r.Uses {
				uses = append(uses, u.Name)
			}
			if len(uses) > 0 {
				return name(r.Node) + " (" + strings.Join(uses, ", ") + ")"
			}
			return name(r.Node)
		}
	case "exposes":
		var x Exposure
		if json.Unmarshal(raw, &x) == nil {
			say := strings.Join(x.Names, ", ")
			if x.Promise != "" {
				say += ": " + x.Promise
			}
			if x.Budget != nil {
				say += " (" + strings.TrimSpace(x.Budget.Measure+" "+x.Budget.Under) + ")"
			}
			return say
		}
	case "accept":
		var a Acceptance
		if json.Unmarshal(raw, &a) == nil {
			say := "given " + strings.Join(a.Given, " and ") + ", when " + strings.Join(a.When, " and ") + ", then " + strings.Join(a.Then, " and ")
			if a.Name != "" {
				say = a.Name + ": " + say
			}
			return say
		}
	}
	return plain(raw)
}

// A GraphNode is one node as a model reads it: its manifest as the text of a
// JSON object, without what the program writes itself, and its prose.
type GraphNode struct {
	ID       string `json:"id"`
	Name     string `json:"name"` // the dotted name
	Status   string `json:"status,omitempty"`
	Manifest string `json:"manifest"` // JSON, as text
	Text     string `json:"text,omitempty"`
}

// Design lists every node a change set may edit.
func (g *Graph) Design() ([]GraphNode, error) {
	out := []GraphNode{}
	for _, n := range g.Nodes {
		if n.Kind == DropKind || n.Kind == "proposal" {
			continue
		}
		raw, err := os.ReadFile(n.File())
		if err != nil {
			return nil, err
		}
		fields, err := fieldsOf(raw)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", n.File(), err)
		}
		var b bytes.Buffer
		for _, f := range fields {
			if slices.Contains(ownKeys, f.key) && f.key != "answer" && f.key != "supersededBy" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte(',')
			}
			fmt.Fprintf(&b, "%q:", f.key)
			if err := json.Compact(&b, f.value); err != nil {
				return nil, err
			}
		}
		text, err := n.Prose()
		if err != nil {
			return nil, err
		}
		out = append(out, GraphNode{ID: n.ID, Name: n.Path, Status: n.Manifest.Status, Manifest: "{" + b.String() + "}", Text: text})
	}
	return out, nil
}

// SentBack lists the proposals made from a drop that were rejected, oldest
// first.
func (g *Graph) SentBack(drop *Node) []*Node {
	var out []*Node
	for _, n := range g.Nodes {
		if n.Kind == "proposal" && n.Manifest.From == drop.ID && n.Manifest.Status == StatusRejected {
			out = append(out, n)
		}
	}
	byMinted(out)
	return out
}

// FreeName gives the name, or the first of name-2, name-3 and so on that no node
// under the product has.
func (g *Graph) FreeName(name string) string {
	free := name
	for i := 2; name != "" && g.byPath[free] != nil; i++ {
		free = fmt.Sprintf("%s-%d", name, i)
	}
	return free
}

// OpenChange finds the open proposal made from a drop, or nil.
func (g *Graph) OpenChange(drop *Node) *Node {
	for _, n := range g.Nodes {
		if n.Kind == "proposal" && n.Manifest.From == drop.ID && n.Manifest.Status == StatusOpen && n.HasChange() {
			return n
		}
	}
	return nil
}

// Settle moves, in the folder of changed, the records that its new decisions
// settle: an open question that one cites is answered, and an accepted decision
// that one supersedes is superseded by it, with every cite of it saying so. It
// returns the names of both. Base is the graph that changed was made from, and a
// record that is not in it stays as the change gives it: a question the change
// adds is one it leaves open.
func (changed *Graph) Settle(base *Graph, write func(file string, data []byte) error) (answers, replaces []string, err error) {
	files := map[string][]byte{}
	edit := func(n *Node, change func([]byte) ([]byte, error)) error {
		raw, ok := files[n.File()]
		if !ok {
			if raw, err = os.ReadFile(n.File()); err != nil {
				return err
			}
		}
		next, err := change(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", n.File(), err)
		}
		files[n.File()] = next
		return nil
	}
	moved := map[string]bool{}
	for _, n := range changed.Nodes {
		if n.Kind != "decision" || base.byID[n.ID] != nil {
			continue
		}
		for _, c := range n.Manifest.Cites {
			q := changed.byID[c.Ref]
			if q == nil || base.byID[q.ID] == nil || q.Kind != "question" || q.Manifest.Status != StatusOpen || moved[q.ID] {
				continue
			}
			moved[q.ID] = true
			answers = append(answers, q.Path)
			if err := edit(q, func(raw []byte) ([]byte, error) { return SetStatus(raw, StatusAnswered, "", "", "") }); err != nil {
				return nil, nil, err
			}
		}
		old := changed.byID[n.Manifest.Supersedes]
		if old == nil || base.byID[old.ID] == nil || old.Kind != "decision" || old.Manifest.Status != StatusAccepted || moved[old.ID] {
			continue
		}
		moved[old.ID] = true
		replaces = append(replaces, old.Path)
		if err := edit(old, func(raw []byte) ([]byte, error) { return SetStatus(raw, StatusSuperseded, n.ID, "", "") }); err != nil {
			return nil, nil, err
		}
		for _, by := range changed.Nodes {
			if !slices.ContainsFunc(by.Manifest.Cites, func(c Cite) bool { return c.Ref == old.ID && !c.Superseded }) {
				continue
			}
			if by.Kind == "proposal" {
				return nil, nil, fmt.Errorf("the proposal %s cites %s, which the change replaces: write \"superseded\": true on that cite first: %w", by.Path, old.Path, ErrChange)
			}
			if err := edit(by, func(raw []byte) ([]byte, error) { return citeSuperseded(raw, old.ID) }); err != nil {
				return nil, nil, err
			}
		}
	}
	for file, raw := range files {
		if err := write(file, raw); err != nil {
			return nil, nil, err
		}
	}
	sort.Strings(answers)
	sort.Strings(replaces)
	return answers, replaces, nil
}

// SetDropStatus returns a drop's manifest with another status. A processed drop
// lists the lines that were not used; a new one lists none.
func SetDropStatus(raw []byte, status string, unplaced []Span) ([]byte, error) {
	out, err := SetStatus(raw, status, "", "", "")
	if err != nil {
		return nil, err
	}
	if len(unplaced) == 0 {
		return dropMember(out, "unplaced")
	}
	v, _ := json.MarshalIndent(unplaced, "  ", "  ")
	return setRaw(out, "unplaced", v, "sha256", "status")
}
