package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// A Snapshot is the rows of the view: everything the named queries read,
// derived from a graph and from nothing else.
type Snapshot struct {
	// Diagrams travels with the graph hash for optional viewer projections.
	// It is derived from manifests and needs no persistent view tables.
	Diagrams map[string]DiagramRow
	Hash     string // of the graph folder it was derived from
	Built    string // of the same folder without its drops, proposals and questions: what results and plans are of
	Nodes    []NodeRow
	Records  []RecordRow
	Drops    []DropRow
	Edges    []EdgeRow
	Exposes  []ExposeRow
	Evals    []EvalRow
	Gaps     []GapRow
	Shape    []ShapeRow
}

type DiagramRow struct {
	arch.Diagrams
	Entities []arch.EntityDecl `json:"entities,omitempty"`
}

// A NodeRow is one node. Parent is the ID of the node it is under.
type NodeRow struct {
	ID, Short, Kind, Name string // Name is the dotted name that references use
	Parent                string // an ID, or ""
	System                string // the dotted name of the system it belongs to, or ""
	File                  string // relative to the graph folder, with slashes: the node's manifest
	Line, Col, Ord        int
	Intent, Text          string
	Audience, Class       string
	State                 string
	Flagged               bool
	Pattern, Version      string
	Status, Undo          string
	MintedMS              int64 // the time in the UUID, in milliseconds since the epoch
}

// A RecordRow is what a decision, proposal or question holds beside its
// NodeRow. Decisions are the IDs of the decisions that bind its answer. Hash is
// arch's RecordHash, so a reader can tell that the record, a node it is about or
// one of those decisions changed after it was read.
type RecordRow struct {
	ID        string
	Options   []string
	Recommend string
	Answer    string
	Decisions []string
	Hash      string
	Notes     string     // of a proposal that was sent back
	Change    *ChangeRow // of a proposal that holds a change set
}

// A ChangeRow is the change set a proposal holds: the files it changes, relative
// to the graph folder, whether it can still be applied to them and, if not, why,
// and the report that was made with it.
type ChangeRow struct {
	Files   []string        `json:"files"`
	Applies bool            `json:"applies"`
	Why     string          `json:"why,omitempty"`
	Report  json.RawMessage `json:"report"`
}

// A DropRow is what a drop has beside its node: the lines nothing was made from.
type DropRow struct {
	ID       string
	Unplaced []arch.Span
}

// An EdgeRow is one reference from a node to another. Rel is requires,
// about, supersedes, superseded-by or cites. Ord counts the node's edges.
type EdgeRow struct {
	Src, Dst, Rel string
	Ord           int
	Uses          []Use // of a requires edge
	Superseded    bool  // of a cites edge marked superseded
}

// A Use is a name a requires says it uses of what it requires.
type Use struct {
	Name   string `json:"name"`
	Access string `json:"access,omitempty"`
}

// An ExposeRow is one name a node exposes, with what its exposure says of it.
type ExposeRow struct {
	Node, Name          string
	Ord                 int
	Promises            []string
	Budgets             []Budget
	Takes, Gives, Fails []string
}

// A Budget is what is measured and the limit it must stay under, which is
// empty when the budget has none.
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

// Derive reads the rows of the view from a graph of node folders that
// has no lint errors. hash is recorded as the hash
// of the files the graph was read from. A record's prose file, and the product's (its background), is the text of
// its row, without the newlines that end the file. A node that is parked, by its own status or by a node it is under,
// has the status parked in its row and is a row like any other, so every
// query answers for it; the projections leave it out. The warnings in
// problems become the gap rows, and the shape rows are made from the rows.
//
// The evals of a node are, in this order, its invariants, its accept lines,
// and for each exposure its promise and its budget, then one contract for
// each node it requires and uses part of. An eval's ID is the node's ID, the
// kind and the count of that kind in the node.
func Derive(g *arch.Graph, problems []diag.Problem, hash string) (Snapshot, error) {
	snap := Snapshot{Hash: hash}
	built, err := arch.BuiltHash(g.Dir)
	if err != nil {
		return Snapshot{}, err
	}
	snap.Built = built
	hashes, err := g.RecordHashes()
	if err != nil {
		return Snapshot{}, err
	}
	for ord, n := range g.Nodes {
		row, err := nodeRow(g, n, ord)
		if err != nil {
			return Snapshot{}, err
		}
		snap.Nodes = append(snap.Nodes, row)
		if n.Kind == arch.DropKind {
			snap.Drops = append(snap.Drops, DropRow{n.ID, n.Manifest.Unplaced})
		}
		if n.IsRecord() && n.Kind != arch.DropKind {
			row := RecordRow{ID: n.ID, Options: n.Manifest.Options, Recommend: n.Manifest.Recommend, Answer: n.Manifest.Answer, Hash: hashes[n.ID], Notes: n.Manifest.Notes}
			if row.Change, err = changeRow(g, n); err != nil {
				return Snapshot{}, err
			}
			for _, d := range g.DecisionsFor(n) {
				row.Decisions = append(row.Decisions, d.ID)
			}
			snap.Records = append(snap.Records, row)
		}
		d := n.Manifest.Diagrams
		if len(d.Sequences)+len(d.Deployments)+len(n.Manifest.Entities) > 0 || d.Activity != nil || d.StateMachine != nil {
			if snap.Diagrams == nil {
				snap.Diagrams = map[string]DiagramRow{}
			}
			snap.Diagrams[n.ID] = DiagramRow{d, n.Manifest.Entities}
		}
		snap.Edges = append(snap.Edges, edgesOf(n)...)
		snap.Exposes = append(snap.Exposes, exposeRows(n)...)
		snap.Evals = append(snap.Evals, evalsOf(g, n)...)
	}
	gap := 0
	for _, p := range problems {
		if p.Severity != diag.Warning {
			continue
		}
		snap.Gaps = append(snap.Gaps, GapRow{File: relTo(g.Dir, p.Loc.File), Line: p.Loc.Line, Col: p.Loc.Col, Code: p.Code, Msg: p.Msg, Ord: gap})
		gap++
	}
	snap.Shape = shapeRows(snap)
	return snap, nil
}

func nodeRow(g *arch.Graph, n *arch.Node, ord int) (NodeRow, error) {
	m := n.Manifest
	row := NodeRow{
		ID: n.ID, Short: arch.Short(n.ID), Kind: n.Kind, Name: n.Path,
		File: relTo(g.Dir, n.File()), Line: 1, Col: 1, Ord: ord,
		Intent: m.Intent, Audience: m.Audience, Class: m.Class, State: m.State, Flagged: m.Flagged,
		Status: m.Status, Undo: m.Undo, MintedMS: mintedMS(n.ID),
	}
	if n.Parent != nil {
		row.Parent = n.Parent.ID
	}
	if !n.IsRecord() && n.Parked() {
		row.Status = arch.StatusParked
	}
	for c := n; c != nil; c = c.Parent {
		if c.Kind == "system" {
			row.System = c.Path
			break
		}
	}
	if m.Pattern != nil {
		row.Pattern, row.Version = m.Pattern.Name, m.Pattern.Version
	}
	if n.IsRecord() || n.Kind == arch.ProductKind {
		text, err := n.Prose()
		if err != nil {
			return NodeRow{}, err
		}
		row.Text = strings.TrimRight(text, "\n")
	}
	return row, nil
}

func relTo(dir, file string) string {
	r, err := filepath.Rel(dir, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(r)
}

func edgesOf(n *arch.Node) []EdgeRow {
	var out []EdgeRow
	add := func(e EdgeRow) {
		e.Src, e.Ord = n.ID, len(out)
		out = append(out, e)
	}
	m := n.Manifest
	for _, r := range m.Requires {
		if r.IsLink() {
			continue // an edge joins two nodes of this graph
		}
		e := EdgeRow{Dst: r.Node, Rel: "requires"}
		for _, u := range r.Uses {
			e.Uses = append(e.Uses, Use{Name: u.Name, Access: u.Access})
		}
		add(e)
	}
	for _, id := range m.About {
		add(EdgeRow{Dst: id, Rel: "about"})
	}
	if m.Supersedes != "" {
		add(EdgeRow{Dst: m.Supersedes, Rel: "supersedes"})
	}
	if m.SupersededBy != "" {
		add(EdgeRow{Dst: m.SupersededBy, Rel: "superseded-by"})
	}
	for _, c := range m.Cites {
		add(EdgeRow{Dst: c.Ref, Rel: "cites", Superseded: c.Superseded})
	}
	return out
}

// exposeRows reads the names a node exposes, one row for each name, in
// the order the manifest gives them.
func exposeRows(n *arch.Node) []ExposeRow {
	var rows []ExposeRow
	for _, ex := range n.Manifest.Exposes {
		var r ExposeRow
		if ex.Promise != "" {
			r.Promises = []string{ex.Promise}
		}
		if ex.Budget != nil {
			r.Budgets = []Budget{{Text: ex.Budget.Measure, Under: ex.Budget.Under}}
		}
		r.Takes, r.Fails = ex.Takes, ex.Fails
		if ex.Gives != "" {
			r.Gives = []string{ex.Gives}
		}
		for _, name := range ex.Names {
			row := r
			row.Node, row.Name, row.Ord = n.ID, name, len(rows)
			rows = append(rows, row)
		}
	}
	return rows
}

func evalsOf(g *arch.Graph, n *arch.Node) []EvalRow {
	var out []EvalRow
	count := map[string]int{}
	file := relTo(g.Dir, n.File())
	add := func(kind, text, subject, under, detail string) {
		count[kind]++
		out = append(out, EvalRow{
			ID: fmt.Sprintf("%s:%s:%d", n.ID, kind, count[kind]), Node: n.ID, Kind: kind, Text: text,
			Subject: subject, Under: under, Detail: detail, Ord: len(out),
			File: file, Line: 1, Col: 1, Status: StatusUnknown,
		})
	}
	m := n.Manifest
	for _, inv := range m.Invariants {
		add("invariant", inv, "", "", "")
	}
	for _, a := range m.Accept {
		b, _ := json.Marshal(struct {
			Given []string `json:"given"`
			When  []string `json:"when"`
			Then  []string `json:"then"`
		}{list(a.Given), list(a.When), list(a.Then)})
		add("accept", a.Name, "", "", string(b))
	}
	for _, ex := range m.Exposes {
		subject := strings.Join(ex.Names, ", ")
		if ex.Promise != "" {
			add("promise", ex.Promise, subject, "", "")
		}
		if ex.Budget != nil {
			add("budget", ex.Budget.Measure, subject, ex.Budget.Under, "")
		}
	}
	// one contract for each required node of which the node names a use
	type group struct {
		to   *arch.Node
		uses []Use
	}
	var order []*group
	byID := map[string]*group{}
	for _, r := range m.Requires {
		t := g.ByID(r.Node)
		if t == nil || len(r.Uses) == 0 {
			continue
		}
		gr := byID[t.ID]
		if gr == nil {
			gr = &group{to: t}
			byID[t.ID] = gr
			order = append(order, gr)
		}
		for _, u := range r.Uses {
			gr.uses = append(gr.uses, Use{Name: u.Name, Access: u.Access})
		}
	}
	for _, gr := range order {
		detail := ContractDetail{Provider: gr.to.ID, ProviderName: gr.to.Path, Uses: gr.uses, Exposes: []ContractExpose{}}
		var names []string
		for _, u := range gr.uses {
			names = append(names, u.Name)
			for _, x := range exposeRows(gr.to) {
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
		out = append(out, EvalRow{
			ID: n.ID + ":contract:" + gr.to.ID, Node: n.ID, Kind: "contract",
			Text:    fmt.Sprintf("%s uses %s of %s", n.Path, strings.Join(names, ", "), gr.to.Path),
			Subject: strings.Join(names, ", "), Detail: string(b), Ord: len(out),
			File: file, Line: 1, Col: 1, Status: StatusUnknown,
		})
	}
	return out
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

// GraphHash is the hash of the folder a graph is read from: the names of its
// files relative to dir and their bytes, every node's folder and the files
// beside them, and no name that starts with a dot. Two folders with the same
// files have the same hash wherever they are.
func GraphHash(dir string) (string, error) { return arch.HashTree(dir) }

// changeRow describes the change set of a proposal, or gives nil for a record
// that holds none.
func changeRow(g *arch.Graph, n *arch.Node) (*ChangeRow, error) {
	files, err := n.Change()
	if err != nil || len(files) == 0 {
		return nil, err
	}
	row := &ChangeRow{}
	for _, f := range files {
		row.Files = append(row.Files, f.Path)
	}
	if row.Report, err = n.ChangeReport(); err != nil {
		return nil, err
	}
	if err := arch.CanApply(g.Dir, files); err != nil {
		row.Why = err.Error()
	} else {
		row.Applies = true
	}
	return row, nil
}
