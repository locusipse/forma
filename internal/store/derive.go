package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// A Snapshot is the rows of the view: everything the named queries read,
// derived from a graph and from nothing else.
type Snapshot struct {
	Hash    string // of the graph files it was derived from
	Nodes   []NodeRow
	Edges   []EdgeRow
	Exposes []ExposeRow
	Evals   []EvalRow
	Gaps    []GapRow
	Shape   []ShapeRow
}

// A NodeRow is one node. Parent is the node it sits in: the node it is
// nested in, or for a node at the top of a system's file, the system.
type NodeRow struct {
	ID, Short, Kind, Name string // Name is the dotted name that references use
	Parent                string // an ID, or ""
	System                string // the dotted name of the system it belongs to, or ""
	File                  string // relative to the graph folder, with slashes
	Line, Col, Ord        int
	Intent, Text          string
	Audience, Class       string
	State                 string
	Flagged               bool
	Pattern, Version      string
	Status, Undo          string
	MintedMS              int64 // the time in the UUID, in milliseconds since the epoch
}

// An EdgeRow is one reference from a node to another. Rel is requires,
// about, supersedes, superseded-by or cites. Ord counts the node's edges.
type EdgeRow struct {
	Src, Dst, Rel string
	Ord           int
	Uses          []Use // of a requires edge
	Superseded    bool  // of a cites edge written with superseded=#true
}

// A Use is a name a requires line says it uses of what it requires.
type Use struct {
	Name   string `json:"name"`
	Access string `json:"access,omitempty"`
}

// An ExposeRow is one name a node exposes, with what the line says of it.
type ExposeRow struct {
	Node, Name          string
	Ord                 int
	Promises            []string
	Budgets             []Budget
	Takes, Gives, Fails []string
}

// A Budget is a budget line: what is measured and the limit it must stay under.
type Budget struct {
	Text  string `json:"text"`
	Under string `json:"under"`
}

// An EvalRow is one check the output must pass. Its ID is the node's ID, the
// kind and the count of that kind in the node, in file order, such as
// FEAT-...:accept:1. It is stable while the node's lines are. A contract's ID
// ends in the ID of the node it requires instead of a count.
type EvalRow struct {
	ID, Node, Kind, Text string
	Subject              string // the names an exposes line exposes, for a promise or a budget; the names used, for a contract
	Under                string // of a budget
	Detail               string // JSON of an accept's given, when and then, or of a ContractDetail; "" for the others
	Ord                  int
	File                 string
	Line, Col            int
	Status               string
}

// StatusUnknown is the status of an eval no results file has been loaded for.
const StatusUnknown = "unknown"

// A GapRow is one warning of lint.
type GapRow struct {
	File      string
	Line, Col int
	Code, Msg string
	Ord       int
}

// GraphHash is the hash of the files a graph is read from: their names
// relative to dir and their bytes. Two folders with the same files have the
// same hash wherever they are.
func GraphHash(dir string) (string, error) {
	files, err := diag.KDLFiles(dir)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read %s: %w", path, err)
		}
		rel, _ := filepath.Rel(dir, path)
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Derive reads the rows of the view from a graph that has no lint errors.
// The warnings in problems become the gaps; hash is recorded as the hash of
// the files the graph was read from.
func Derive(g *arch.Graph, problems []diag.Problem, hash string) Snapshot {
	d := &deriver{g: g, ids: map[*arch.Node]string{}, snap: Snapshot{Hash: hash}}
	systems := map[string]*arch.Node{}
	for _, n := range g.Nodes {
		if n.ID != "" && n.Kind == "system" && n.Parent == nil {
			systems[n.Path] = n
		}
	}
	d.systems = systems
	ord := 0
	for _, n := range g.Nodes {
		if n.ID == "" {
			continue
		}
		d.node(n, ord)
		ord++
	}
	gap := 0
	for _, p := range problems {
		if p.Severity != diag.Warning {
			continue
		}
		d.snap.Gaps = append(d.snap.Gaps, GapRow{File: d.rel(p.Loc.File), Line: p.Loc.Line, Col: p.Loc.Col, Code: p.Code, Msg: p.Msg, Ord: gap})
		gap++
	}
	d.snap.Shape = shapeRows(d.snap)
	return d.snap
}

type deriver struct {
	g       *arch.Graph
	ids     map[*arch.Node]string
	systems map[string]*arch.Node
	snap    Snapshot
}

func (d *deriver) rel(file string) string {
	r, err := filepath.Rel(d.g.Dir, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(r)
}

func (d *deriver) node(n *arch.Node, ord int) {
	kn := n.KDL
	row := NodeRow{
		ID: n.ID, Short: arch.Short(n.ID), Kind: n.Kind, Name: n.Path,
		File: d.rel(n.Loc.File), Line: n.Loc.Line, Col: n.Loc.Col, Ord: ord,
		Audience: arch.Prop(kn, "audience"), Class: arch.Prop(kn, "class"), State: arch.Prop(kn, "state"),
		Status: arch.Prop(kn, "status"), Undo: arch.Prop(kn, "undo"),
		MintedMS: mintedMS(n.ID),
	}
	if v, ok := kn.Prop("flagged"); ok && v.Kind == kdl.Bool {
		row.Flagged = v.Bool()
	}
	if first, _, _ := strings.Cut(n.Path, "."); d.systems[first] != nil {
		row.System = first
	}
	switch {
	case n.Parent != nil:
		row.Parent = n.Parent.ID
	case row.System != "" && d.systems[row.System] != n:
		row.Parent = d.systems[row.System].ID
	}
	if l := arch.Lines(kn, "intent"); len(l) > 0 {
		row.Intent = arch.FirstArg(l[0])
	}
	if l := arch.Lines(kn, "text"); len(l) > 0 {
		row.Text = arch.FirstArg(l[0])
	}
	if l := arch.Lines(kn, "pattern"); len(l) > 0 {
		row.Pattern, row.Version = arch.FirstArg(l[0]), arch.Prop(l[0], "version")
	}
	d.snap.Nodes = append(d.snap.Nodes, row)
	d.edges(n)
	d.exposes(n)
	d.contracts(n, d.evals(n))
}

// mintedMS reads the time out of a version 7 UUID: its first 48 bits.
func mintedMS(id string) int64 {
	_, uuid, ok := arch.ParseID(id)
	if !ok {
		return 0
	}
	ms, err := strconv.ParseInt(uuid[0:8]+uuid[9:13], 16, 64)
	if err != nil {
		return 0
	}
	return ms
}

func (d *deriver) edges(n *arch.Node) {
	ord := 0
	add := func(e EdgeRow) {
		e.Src, e.Ord = n.ID, ord
		ord++
		d.snap.Edges = append(d.snap.Edges, e)
	}
	for _, req := range arch.Lines(n.KDL, "requires") {
		t := d.target(arch.FirstArg(req))
		if t == nil {
			continue
		}
		e := EdgeRow{Dst: t.ID, Rel: "requires"}
		for _, u := range arch.Lines(req, "uses") {
			e.Uses = append(e.Uses, Use{Name: arch.FirstArg(u), Access: arch.Prop(u, "access")})
		}
		add(e)
	}
	for _, rel := range []string{"about", "supersedes", "superseded-by", "cites"} {
		for _, line := range arch.Lines(n.KDL, rel) {
			for _, v := range line.Args() {
				t := d.target(v.Str())
				if t == nil {
					continue
				}
				e := EdgeRow{Dst: t.ID, Rel: rel}
				if sv, ok := line.Prop("superseded"); ok && rel == "cites" && sv.Kind == kdl.Bool {
					e.Superseded = sv.Bool()
				}
				add(e)
			}
		}
	}
}

func (d *deriver) target(ref string) *arch.Node {
	t, err := d.g.Resolve(ref)
	if err != nil || t.ID == "" {
		return nil
	}
	return t
}

func strs(line *kdl.Node) []string {
	var out []string
	for _, v := range line.Args() {
		out = append(out, v.Str())
	}
	return out
}

func (d *deriver) exposes(n *arch.Node) {
	d.snap.Exposes = append(d.snap.Exposes, exposeRows(n)...)
}

// exposeRows reads the names a node exposes, in the order its lines give them.
func exposeRows(n *arch.Node) []ExposeRow {
	var rows []ExposeRow
	ord := 0
	for _, ex := range arch.Lines(n.KDL, "exposes") {
		var r ExposeRow
		for _, l := range arch.Lines(ex, "promise") {
			r.Promises = append(r.Promises, arch.FirstArg(l))
		}
		for _, l := range arch.Lines(ex, "budget") {
			r.Budgets = append(r.Budgets, Budget{Text: arch.FirstArg(l), Under: arch.Prop(l, "under")})
		}
		for _, l := range arch.Lines(ex, "takes") {
			r.Takes = append(r.Takes, strs(l)...)
		}
		for _, l := range arch.Lines(ex, "gives") {
			r.Gives = append(r.Gives, strs(l)...)
		}
		for _, l := range arch.Lines(ex, "fails") {
			r.Fails = append(r.Fails, strs(l)...)
		}
		for _, name := range strs(ex) {
			row := r
			row.Node, row.Name, row.Ord = n.ID, name, ord
			ord++
			rows = append(rows, row)
		}
	}
	return rows
}

// evals lists the checks of a node in the order the lines are written: an
// accept or an invariant where it stands, and the promises and budgets of an
// exposes line where that stands. It returns the order the next eval of the
// node takes.
func (d *deriver) evals(n *arch.Node) int {
	count := map[string]int{}
	ord := 0
	add := func(kind string, line *kdl.Node, text, subject, under, detail string) {
		count[kind]++
		d.snap.Evals = append(d.snap.Evals, EvalRow{
			ID: fmt.Sprintf("%s:%s:%d", n.ID, kind, count[kind]), Node: n.ID, Kind: kind, Text: text,
			Subject: subject, Under: under, Detail: detail, Ord: ord,
			File: d.rel(n.Loc.File), Line: line.Pos.Line, Col: line.Pos.Column, Status: StatusUnknown,
		})
		ord++
	}
	for _, line := range kdl.Active(n.KDL.ChildNodes()) {
		switch line.Name {
		case "invariant":
			add("invariant", line, arch.FirstArg(line), "", "", "")
		case "accept":
			steps := map[string][]string{}
			for _, name := range []string{"given", "when", "then"} {
				steps[name] = []string{}
				for _, s := range arch.Lines(line, name) {
					steps[name] = append(steps[name], strs(s)...)
				}
			}
			b, _ := json.Marshal(struct {
				Given []string `json:"given"`
				When  []string `json:"when"`
				Then  []string `json:"then"`
			}{steps["given"], steps["when"], steps["then"]})
			add("accept", line, arch.FirstArg(line), "", "", string(b))
		case "exposes":
			subject := strings.Join(strs(line), ", ")
			for _, ch := range kdl.Active(line.ChildNodes()) {
				switch ch.Name {
				case "promise":
					add("promise", ch, arch.FirstArg(ch), subject, "", "")
				case "budget":
					add("budget", ch, arch.FirstArg(ch), subject, arch.Prop(ch, "under"), "")
				}
			}
		}
	}
	return ord
}

// A ContractExpose is what a provider says of one name a consumer uses: what
// a runner needs to check that the consumer touches only what it declared.
type ContractExpose struct {
	Name     string   `json:"name"`
	Takes    []string `json:"takes"`
	Gives    []string `json:"gives"`
	Fails    []string `json:"fails"`
	Promises []string `json:"promises"`
	Budgets  []Budget `json:"budgets"`
}

// A ContractDetail is the Detail of a contract eval.
type ContractDetail struct {
	Provider     string           `json:"provider"`      // the full ID of the required node
	ProviderName string           `json:"provider_name"` // its dotted name
	Uses         []Use            `json:"uses"`
	Exposes      []ContractExpose `json:"exposes"` // the used names the provider exposes
}

// contracts adds one eval of kind contract for each node n requires with at
// least one use, after the node's own evals. Its ID is the ID of n, the word
// contract and the ID of the required node, so two requires lines of the
// same node share one contract. It hangs off the edge: the node that
// requires carries it.
func (d *deriver) contracts(n *arch.Node, ord int) {
	type group struct {
		to   *arch.Node
		line *kdl.Node
		uses []Use
	}
	var order []*group
	byID := map[string]*group{}
	for _, req := range arch.Lines(n.KDL, "requires") {
		t := d.target(arch.FirstArg(req))
		if t == nil {
			continue
		}
		var uses []Use
		for _, u := range arch.Lines(req, "uses") {
			uses = append(uses, Use{Name: arch.FirstArg(u), Access: arch.Prop(u, "access")})
		}
		if len(uses) == 0 {
			continue
		}
		g := byID[t.ID]
		if g == nil {
			g = &group{to: t, line: req}
			byID[t.ID] = g
			order = append(order, g)
		}
		g.uses = append(g.uses, uses...)
	}
	for _, g := range order {
		detail := ContractDetail{Provider: g.to.ID, ProviderName: g.to.Path, Uses: g.uses, Exposes: []ContractExpose{}}
		var names []string
		for _, u := range g.uses {
			names = append(names, u.Name)
			for _, x := range exposeRows(g.to) {
				if x.Name != u.Name {
					continue
				}
				budgets := x.Budgets
				if budgets == nil {
					budgets = []Budget{}
				}
				detail.Exposes = append(detail.Exposes, ContractExpose{x.Name, list(x.Takes), list(x.Gives), list(x.Fails), list(x.Promises), budgets})
			}
		}
		b, _ := json.Marshal(detail)
		d.snap.Evals = append(d.snap.Evals, EvalRow{
			ID: n.ID + ":contract:" + g.to.ID, Node: n.ID, Kind: "contract",
			Text:    fmt.Sprintf("%s uses %s of %s", n.Path, strings.Join(names, ", "), g.to.Path),
			Subject: strings.Join(names, ", "), Detail: string(b), Ord: ord,
			File: d.rel(n.Loc.File), Line: g.line.Pos.Line, Col: g.line.Pos.Column, Status: StatusUnknown,
		})
		ord++
	}
}
