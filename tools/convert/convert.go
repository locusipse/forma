package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	kdl "github.com/locusipse/kdl-go"
)

// The manifests are written with a fixed order of keys, the order of the
// schema, so a converted graph reads the same wherever it was made.

type manifest struct {
	Forma        string        `json:"forma"`
	Version      int           `json:"version"`
	ID           string        `json:"id"`
	Kind         string        `json:"kind"`
	Name         string        `json:"name"`
	Parent       string        `json:"parent,omitempty"`
	Status       string        `json:"status,omitempty"`
	Intent       string        `json:"intent,omitempty"`
	From         string        `json:"from,omitempty"`
	Pattern      *patternRef   `json:"pattern,omitempty"`
	Requires     []requirement `json:"requires,omitempty"`
	Exposes      []exposure    `json:"exposes,omitempty"`
	Owns         []string      `json:"owns,omitempty"`
	Invariants   []string      `json:"invariants,omitempty"`
	Accept       []acceptance  `json:"accept,omitempty"`
	Entities     []entity      `json:"entities,omitempty"`
	Audience     string        `json:"audience,omitempty"`
	Class        string        `json:"class,omitempty"`
	State        string        `json:"state,omitempty"`
	Flagged      bool          `json:"flagged,omitempty"`
	About        []string      `json:"about,omitempty"`
	Supersedes   string        `json:"supersedes,omitempty"`
	SupersededBy string        `json:"supersededBy,omitempty"`
	Cites        []cite        `json:"cites,omitempty"`
	Options      []string      `json:"options,omitempty"`
	Recommend    string        `json:"recommend,omitempty"`
	Undo         string        `json:"undo,omitempty"`
	Files        []file        `json:"files"`
}

type patternRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type requirement struct {
	Node string `json:"node"`
	Uses []use  `json:"uses,omitempty"`
}

type use struct {
	Name   string `json:"name"`
	Access string `json:"access,omitempty"`
}

type exposure struct {
	Names   []string `json:"names"`
	Promise string   `json:"promise,omitempty"`
	Budget  *budget  `json:"budget,omitempty"`
	Takes   []string `json:"takes,omitempty"`
	Gives   string   `json:"gives,omitempty"`
	Fails   []string `json:"fails,omitempty"`
}

type budget struct {
	Measure string `json:"measure"`
	Under   string `json:"under"`
}

type acceptance struct {
	Name  string   `json:"name"`
	Given []string `json:"given,omitempty"`
	When  []string `json:"when,omitempty"`
	Then  []string `json:"then,omitempty"`
}

type entity struct {
	Name      string   `json:"name"`
	Fields    []field  `json:"fields,omitempty"`
	BelongsTo []string `json:"belongsTo,omitempty"`
}

type field struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Unique bool   `json:"unique,omitempty"`
}

type cite struct {
	Ref        string `json:"ref"`
	Superseded bool   `json:"superseded,omitempty"`
}

type file struct {
	Path string `json:"path"`
	Type string `json:"type"`
}

type patternManifest struct {
	Forma          string   `json:"forma"`
	Version        int      `json:"version"`
	Name           string   `json:"name"`
	PatternVersion string   `json:"patternVersion"`
	Kind           string   `json:"kind"`
	Skeleton       string   `json:"skeleton"`
	Rules          []string `json:"rules"`
	Class          string   `json:"class,omitempty"`
	Flagged        bool     `json:"flagged,omitempty"`
	From           string   `json:"from,omitempty"`
	Purpose        string   `json:"purpose"`
	Good           string   `json:"good"`
	Bad            string   `json:"bad"`
	Files          []file   `json:"files"`
}

type placementDoc struct {
	Forma   string  `json:"forma"`
	Version int     `json:"version"`
	Places  []place `json:"places"`
}

type place struct {
	Node     string `json:"node"`
	Path     string `json:"path"`
	Language string `json:"language"`
}

// A knode is one `node` block of the KDL files, with the place it takes in
// the converted graph.
type knode struct {
	kn     *kdl.Node
	file   string // the file it was written in
	name   string
	kind   string
	id     string
	path   string // the full dotted name the KDL gave it
	nested *knode // the node whose block it is written in
	system string // the system whose file it is at the top of, or ""
	parent *knode // the node that is its parent in the converted graph
	parked bool
}

// Options are what a conversion cannot read from the files.
type Options struct {
	// Product is the name of the product node. When empty it is the name of
	// the folder that holds the graph folder.
	Product string
	// ProductID is the ID of the product node. When empty it is made from
	// the IDs of the nodes, the same for the same graph. Two graphs that are
	// two versions of one (a base and a changed one) are given the same ID
	// so that the product is not a difference between them.
	ProductID string
}

// A Result is the files of a converted graph, by path relative to the graph
// folder, and the KDL files they replace.
type Result struct {
	Files  map[string][]byte
	Source []string // the .kdl files read, by path relative to the graph folder
}

type converter struct {
	dir    string
	opt    Options
	errs   []string
	nodes  []*knode
	byPath map[string]*knode
	byID   map[string]*knode
	out    map[string][]byte
	prod   *knode // the product node
	// background is the comment that opens atlas.kdl, which becomes the
	// prose of the product node, or "".
	background string
}

func (c *converter) failf(format string, args ...any) {
	c.errs = append(c.errs, fmt.Sprintf(format, args...))
}

// ConvertGraph reads the KDL files of a graph folder and returns the node
// folders and the placement file that replace them. It reads nothing else
// and writes nothing: it fails with every problem it found, and none of the
// files, for a graph it cannot convert whole.
func ConvertGraph(dir string, opt Options) (*Result, error) {
	c := &converter{dir: dir, opt: opt, byPath: map[string]*knode{}, byID: map[string]*knode{}, out: map[string][]byte{}}
	res := &Result{Files: c.out}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	type parsed struct {
		name string
		doc  *kdl.Document
	}
	var docs []parsed
	var placementSrc []byte
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".kdl") {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		res.Source = append(res.Source, e.Name())
		if e.Name() == "placement.kdl" {
			placementSrc = src
			continue
		}
		if e.Name() == "atlas.kdl" {
			bg, err := leadingComment(src)
			if err != nil {
				c.failf("atlas.kdl: %v", err)
			}
			c.background = bg
		}
		doc, err := kdl.ParseVersion(src, kdl.V2)
		if err != nil {
			c.failf("%s: %v", e.Name(), err)
			continue
		}
		docs = append(docs, parsed{e.Name(), doc})
	}
	if len(res.Source) == 0 {
		return nil, fmt.Errorf("%s holds no .kdl file", dir)
	}

	systems := map[string]bool{}
	for _, d := range docs {
		for _, n := range d.doc.Nodes {
			if n.Name == "node" && !n.CommentedOut && prop(n, "kind") == "system" && firstArg(n) != "" {
				systems[firstArg(n)] = true
			}
		}
	}
	for _, d := range docs {
		stem := strings.TrimSuffix(d.name, ".kdl")
		prefix := ""
		if d.name != "atlas.kdl" && systems[stem] {
			prefix = stem
		}
		for _, n := range d.doc.Nodes {
			if n.Name != "node" {
				if !n.CommentedOut {
					c.failf("%s: a graph file holds only node lines, not %q", d.name, n.Name)
				}
				continue
			}
			p := prefix
			if prefix != "" && prop(n, "kind") == "system" && firstArg(n) == prefix {
				p = ""
			}
			c.collect(d.name, n, nil, p, n.CommentedOut, false, d.name == "atlas.kdl")
		}
	}
	c.product()
	c.link()
	for _, n := range c.nodes {
		c.emit(n)
	}
	c.emitProduct()
	if placementSrc != nil {
		c.placement(placementSrc)
	}
	if len(c.errs) > 0 {
		return nil, errors.New(strings.Join(c.errs, "\n"))
	}
	return res, nil
}

func firstArg(n *kdl.Node) string {
	for _, e := range n.Entries {
		if !e.IsProp && !e.CommentedOut {
			return e.Value.Str()
		}
	}
	return ""
}

func prop(n *kdl.Node, key string) string {
	if v, ok := n.Prop(key); ok {
		return v.Str()
	}
	return ""
}

// collect reads one node block and the blocks nested in it. prefix is the
// system a file at the top of a system's file puts before every name.
//
// parked says the node's own block is commented out, and under that a block
// it is written in is: only the first is written as the node's status, since
// a node folder parks everything nested under a parked node on its own.
func (c *converter) collect(fileName string, kn *kdl.Node, nested *knode, prefix string, parked, under, atlas bool) {
	n := &knode{kn: kn, file: fileName, name: firstArg(kn), kind: prop(kn, "kind"), id: prop(kn, "id"), nested: nested, parked: parked}
	where := fmt.Sprintf("%s:%s", fileName, kn.Pos)
	if n.name == "" || n.kind == "" {
		c.failf("%s: a node needs its name and a kind", where)
		return
	}
	if strings.Contains(n.name, ".") {
		c.failf("%s: the name %q has a dot", where, n.name)
	}
	if (parked || under) && isRecord(n.kind) {
		// The old reader ignored a record that was commented out, or written
		// in a commented-out node. A record is never parked in a node
		// folder, so it would come out active and bind what it bound
		// nothing before.
		c.failf("%s: the %s %q is commented out; delete it or remove the comment before converting", where, n.kind, n.name)
	}
	if n.id == "" {
		c.failf("%s: %q has no id; run forma fmt on the KDL graph first", where, n.name)
	}
	n.path = n.name
	switch {
	case nested != nil:
		n.path = nested.path + "." + n.name
	case prefix != "":
		n.path = prefix + "." + n.name
	}
	if other := c.byPath[n.path]; other != nil {
		c.failf("%s: the name %q is already used at %s", where, n.path, other.file)
	}
	if other := c.byID[n.id]; other != nil && n.id != "" {
		c.failf("%s: the id %s is already the id of %q", where, n.id, other.path)
	}
	c.byPath[n.path] = n
	c.byID[n.id] = n
	c.nodes = append(c.nodes, n)
	if nested == nil && !atlas && !(n.kind == "system" && prefix == "") {
		n.system = strings.SplitN(prefix, ".", 2)[0]
	}
	for _, ch := range kn.ChildNodes() {
		if ch.Name == "node" {
			c.collect(fileName, ch, n, prefix, ch.CommentedOut, under || parked, atlas)
		}
	}
}

// isRecord says whether a kind is one of the three kinds of record.
func isRecord(kind string) bool {
	return kind == "decision" || kind == "proposal" || kind == "question"
}

// link gives every node its parent: the node whose block it is written in,
// else the system whose file it is at the top of, else the product.
func (c *converter) link() {
	for _, n := range c.nodes {
		switch {
		case n.nested != nil:
			n.parent = n.nested
		case n.system != "":
			if n.parent = c.byPath[n.system]; n.parent == nil {
				c.failf("%s: the file is named for %q, which is no system of the graph", n.file, n.system)
			}
		default:
			n.parent = c.prod
		}
	}
}

func (c *converter) productName() string {
	name := c.opt.Product
	if name == "" {
		abs, err := filepath.Abs(c.dir)
		if err != nil {
			abs = c.dir
		}
		name = filepath.Base(abs)
		if name == "graph" {
			name = filepath.Base(filepath.Dir(abs))
		}
	}
	name = strings.NewReplacer(".", "-", " ", "-").Replace(name)
	for _, n := range c.nodes {
		if n.nested == nil && n.system == "" && n.name == name {
			return name + "-product"
		}
	}
	return name
}

var uuidPattern = regexp.MustCompile(`^[A-Z]+-([0-9a-f]{8})-([0-9a-f]{4})-`)

// product makes the ID of the product node. It is the same for the same
// graph: a version 7 UUID that is a millisecond older than the oldest node,
// with the rest taken from a hash of the IDs.
func (c *converter) product() {
	var ids []string
	var oldest int64 = -1
	for _, n := range c.nodes {
		ids = append(ids, n.id)
		if m := uuidPattern.FindStringSubmatch(n.id); m != nil {
			ms, err := strconv.ParseInt(m[1]+m[2], 16, 64)
			if err == nil && (oldest < 0 || ms < oldest) {
				oldest = ms
			}
		}
	}
	if oldest <= 0 {
		oldest = 1
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	ts := fmt.Sprintf("%012x", oldest-1)
	id := fmt.Sprintf("PROD-%s-%s-7%s-8%s-%s", ts[:8], ts[8:], hex.EncodeToString(sum[:2])[:3], hex.EncodeToString(sum[2:4])[:3], hex.EncodeToString(sum[4:10]))
	if c.opt.ProductID != "" {
		id = c.opt.ProductID
	}
	c.prod = &knode{id: id, kind: "product", name: c.productName()}
}

// resolve finds the node a reference names in the KDL: a full name, or any
// unique ending of an ID, as the program read it.
func (c *converter) resolve(from *knode, ref string) string {
	if n, ok := c.byPath[ref]; ok {
		return n.id
	}
	var found []*knode
	for _, n := range c.nodes {
		if endsID(n.id, ref) {
			found = append(found, n)
		}
	}
	switch len(found) {
	case 1:
		return found[0].id
	case 0:
		c.failf("%s:%s: %q names no node (in %q)", from.file, from.kn.Pos, ref, from.path)
	default:
		c.failf("%s:%s: %q ends more than one ID (in %q)", from.file, from.kn.Pos, ref, from.path)
	}
	return ""
}

// endsID reports whether the ending, in any case and with or without the
// prefix, names the end of the ID.
func endsID(id, ending string) bool {
	prefix, uuid, ok := strings.Cut(id, "-")
	if !ok || ending == "" {
		return false
	}
	e := strings.ToLower(ending)
	if i := strings.IndexByte(e, '-'); i > 0 && strings.EqualFold(e[:i], prefix) {
		return e[i+1:] != "" && strings.HasSuffix(uuid, e[i+1:])
	}
	return strings.HasSuffix(uuid, e)
}

func args(n *kdl.Node) []string {
	var out []string
	for _, v := range n.Args() {
		out = append(out, v.Str())
	}
	return out
}

func lines(n *kdl.Node, name string) []*kdl.Node {
	var out []*kdl.Node
	for _, ch := range kdl.Active(n.ChildNodes()) {
		if ch.Name == name {
			out = append(out, ch)
		}
	}
	return out
}

func boolProp(n *kdl.Node, key string) bool {
	v, ok := n.Prop(key)
	return ok && v.Bool()
}

// emit writes the folder of one node.
func (c *converter) emit(n *knode) {
	kn := n.kn
	m := manifest{Forma: "node", Version: 1, ID: n.id, Kind: n.kind, Name: n.name, Parent: n.parent.id, Files: []file{}}
	if n.parked {
		m.Status = "parked"
	}
	if s := prop(kn, "status"); s != "" {
		m.Status = s
	}
	m.Audience, m.Class, m.State, m.Undo = prop(kn, "audience"), prop(kn, "class"), prop(kn, "state"), prop(kn, "undo")
	m.Flagged = boolProp(kn, "flagged")
	where := func(ch *kdl.Node) string { return fmt.Sprintf("%s:%s", n.file, ch.Pos) }
	one := func(name string) string {
		l := lines(kn, name)
		if len(l) > 1 {
			c.failf("%s: %q has more than one %s line", where(l[1]), n.path, name)
		}
		if len(l) == 0 {
			return ""
		}
		return firstArg(l[0])
	}
	m.Intent, m.From = one("intent"), one("from")
	m.Recommend = one("recommend")
	for _, l := range lines(kn, "pattern") {
		m.Pattern = &patternRef{Name: firstArg(l), Version: prop(l, "version")}
	}
	for _, l := range lines(kn, "owns") {
		m.Owns = append(m.Owns, args(l)...)
	}
	for _, l := range lines(kn, "invariant") {
		m.Invariants = append(m.Invariants, firstArg(l))
	}
	for _, l := range lines(kn, "option") {
		m.Options = append(m.Options, firstArg(l))
	}
	for _, l := range lines(kn, "requires") {
		r := requirement{Node: c.resolve(n, firstArg(l))}
		for _, u := range lines(l, "uses") {
			r.Uses = append(r.Uses, use{Name: firstArg(u), Access: prop(u, "access")})
		}
		m.Requires = append(m.Requires, r)
	}
	for _, l := range lines(kn, "exposes") {
		m.Exposes = append(m.Exposes, c.exposure(n, l))
	}
	for _, l := range lines(kn, "accept") {
		a := acceptance{Name: firstArg(l)}
		for _, s := range lines(l, "given") {
			a.Given = append(a.Given, args(s)...)
		}
		for _, s := range lines(l, "when") {
			a.When = append(a.When, args(s)...)
		}
		for _, s := range lines(l, "then") {
			a.Then = append(a.Then, args(s)...)
		}
		m.Accept = append(m.Accept, a)
	}
	for _, l := range lines(kn, "entity") {
		e := entity{Name: firstArg(l)}
		for _, f := range lines(l, "field") {
			e.Fields = append(e.Fields, field{Name: firstArg(f), Type: prop(f, "type"), Unique: boolProp(f, "unique")})
		}
		for _, b := range lines(l, "belongs-to") {
			e.BelongsTo = append(e.BelongsTo, firstArg(b))
		}
		m.Entities = append(m.Entities, e)
	}
	for _, l := range lines(kn, "about") {
		for _, ref := range args(l) {
			m.About = append(m.About, c.resolve(n, ref))
		}
	}
	for _, l := range lines(kn, "supersedes") {
		m.Supersedes = c.resolve(n, firstArg(l))
	}
	for _, l := range lines(kn, "superseded-by") {
		m.SupersededBy = c.resolve(n, firstArg(l))
	}
	for _, l := range lines(kn, "cites") {
		m.Cites = append(m.Cites, cite{Ref: c.resolve(n, firstArg(l)), Superseded: boolProp(l, "superseded")})
	}
	if l := lines(kn, "text"); len(l) > 0 {
		m.Files = append(m.Files, file{Path: "text.md", Type: "prose"})
		c.out[n.id+"/text.md"] = []byte(firstArg(l[0]) + "\n")
	}
	c.out[n.id+"/node.json"] = marshal(m)
}

// exposure reads an exposes line. One line is one exposure: it lists its
// terms, and the contract they share has at most one promise and one budget.
func (c *converter) exposure(n *knode, l *kdl.Node) exposure {
	e := exposure{Names: args(l)}
	where := fmt.Sprintf("%s:%s", n.file, l.Pos)
	if p := lines(l, "promise"); len(p) > 1 {
		c.failf("%s: %q: an exposure has one promise, and %v has %d", where, n.path, e.Names, len(p))
	} else if len(p) == 1 {
		e.Promise = firstArg(p[0])
	}
	if b := lines(l, "budget"); len(b) > 1 {
		c.failf("%s: %q: an exposure has one budget, and %v has %d", where, n.path, e.Names, len(b))
	} else if len(b) == 1 {
		e.Budget = &budget{Measure: firstArg(b[0]), Under: prop(b[0], "under")}
		if e.Budget.Under == "" {
			c.failf("%s: %q: the budget %q of %v has no under, and a budget is a measure and its limit", where, n.path, e.Budget.Measure, e.Names)
		}
	}
	for _, t := range lines(l, "takes") {
		e.Takes = append(e.Takes, args(t)...)
	}
	var gives []string
	for _, g := range lines(l, "gives") {
		gives = append(gives, args(g)...)
	}
	if len(gives) > 1 {
		c.failf("%s: %q: an exposure gives one result, and %v gives %d", where, n.path, e.Names, len(gives))
	} else if len(gives) == 1 {
		e.Gives = gives[0]
	}
	for _, f := range lines(l, "fails") {
		e.Fails = append(e.Fails, args(f)...)
	}
	return e
}

func (c *converter) emitProduct() {
	p := c.prod
	m := manifest{Forma: "node", Version: 1, ID: p.id, Kind: "product", Name: p.name, Files: []file{}}
	if c.background != "" {
		m.Files = append(m.Files, file{Path: "background.md", Type: "prose"})
		c.out[p.id+"/background.md"] = []byte(c.background + "\n")
	}
	c.out[p.id+"/node.json"] = marshal(m)
}

// leadingComment returns the comment that opens a KDL file, before its first
// node, as plain text: the lines without their slashes, a blank line kept
// between paragraphs. A file that opens with a node has none.
func leadingComment(src []byte) (string, error) {
	var out []string
	for _, line := range strings.Split(string(src), "\n") {
		t := strings.TrimSpace(line)
		switch {
		case t == "":
			if len(out) > 0 && out[len(out)-1] != "" {
				out = append(out, "")
			}
		case strings.HasPrefix(t, "//"):
			out = append(out, strings.TrimSpace(strings.TrimPrefix(t, "//")))
		case strings.HasPrefix(t, "/*"):
			return "", errors.New("the file opens with a block comment, and the converter reads only // lines there")
		default:
			return strings.TrimSpace(strings.Join(out, "\n")), nil
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n")), nil
}

// placement converts the place lines.
func (c *converter) placement(src []byte) {
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		c.failf("placement.kdl: %v", err)
		return
	}
	pl := placementDoc{Forma: "placement", Version: 1, Places: []place{}}
	for _, n := range kdl.Active(doc.Nodes) {
		a := args(n)
		if n.Name != "place" || len(a) != 2 {
			c.failf("placement.kdl:%s: a place line takes a node and a path", n.Pos)
			continue
		}
		from := &knode{file: "placement.kdl", kn: n, path: "placement"}
		pl.Places = append(pl.Places, place{Node: c.resolve(from, a[0]), Path: a[1], Language: prop(n, "language")})
	}
	c.out["placement.json"] = marshal(pl)
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		panic(err)
	}
	return b.Bytes()
}

// A PatternResult is the files of a converted pattern, by path relative to the
// folder of the pattern.
type PatternResult struct {
	Name  string
	Files map[string][]byte
}

// ConvertPattern reads a pattern file of KDL and returns the pattern.json and
// the purpose file that replace it. The examples it names stay where they
// are and are listed.
func ConvertPattern(src []byte) (*PatternResult, error) {
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return nil, err
	}
	var pat *kdl.Node
	for _, n := range kdl.Active(doc.Nodes) {
		if n.Name != "pattern" || pat != nil {
			return nil, fmt.Errorf("a pattern file holds one pattern line")
		}
		pat = n
	}
	if pat == nil {
		return nil, errors.New("the file has no pattern line")
	}
	one := func(name string) string {
		l := lines(pat, name)
		if len(l) == 0 {
			return ""
		}
		return firstArg(l[0])
	}
	m := patternManifest{Forma: "pattern", Version: 1, Name: firstArg(pat), PatternVersion: prop(pat, "version"),
		Kind: one("kind"), Skeleton: one("skeleton"), Class: one("class"), From: one("from"),
		Purpose: "purpose.md", Good: one("good"), Bad: one("bad"), Rules: []string{}}
	if m.Name == "" {
		return nil, errors.New("the pattern line has no name")
	}
	for _, name := range []string{"purpose", "kind", "skeleton", "good", "bad"} {
		if n := len(lines(pat, name)); n != 1 {
			return nil, fmt.Errorf("pattern %q has %d %s lines, want one", m.Name, n, name)
		}
	}
	for _, l := range lines(pat, "flagged") {
		a := l.Args()
		if len(a) != 1 || a[0].Kind != kdl.Bool {
			return nil, fmt.Errorf("pattern %q: flagged is #true or #false", m.Name)
		}
		m.Flagged = a[0].Bool()
	}
	for _, l := range lines(pat, "rule") {
		m.Rules = append(m.Rules, firstArg(l))
	}
	m.Files = []file{{Path: "purpose.md", Type: "prose"}, {Path: path.Clean(m.Good), Type: "example"}, {Path: path.Clean(m.Bad), Type: "example"}}
	return &PatternResult{Name: m.Name, Files: map[string][]byte{
		"pattern.json": marshal(m),
		"purpose.md":   []byte(one("purpose") + "\n"),
	}}, nil
}
