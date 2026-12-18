package store

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/diag"
)

// DeriveFolders reads the rows of the view from a graph of node folders that
// has no lint errors, as Derive does from KDL. hash is recorded as the hash
// of the files the graph was read from. A record's prose file is the text of
// its row. A node that is parked, by its own status or by a node it is under,
// has the status parked in its row and is a row like any other, so every
// query answers for it; the projections leave it out. The warnings in
// problems become the gap rows, and the shape rows are made from the rows.
//
// The evals of a node are, in this order, its invariants, its accept lines,
// and for each exposure its promise and its budget, then one contract for
// each node it requires and uses part of. An eval's ID is the node's ID, the
// kind and the count of that kind in the node.
func DeriveFolders(g *arch.FolderGraph, problems []diag.Problem, hash string) (Snapshot, error) {
	snap := Snapshot{Hash: hash}
	for ord, n := range g.Nodes {
		row, err := folderNodeRow(g, n, ord)
		if err != nil {
			return Snapshot{}, err
		}
		snap.Nodes = append(snap.Nodes, row)
		snap.Edges = append(snap.Edges, folderEdges(n)...)
		snap.Exposes = append(snap.Exposes, folderExposeRows(n)...)
		snap.Evals = append(snap.Evals, folderEvals(g, n)...)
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

func folderNodeRow(g *arch.FolderGraph, n *arch.FolderNode, ord int) (NodeRow, error) {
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
	if n.IsRecord() {
		text, err := n.Prose()
		if err != nil {
			return NodeRow{}, err
		}
		row.Text = text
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

func folderEdges(n *arch.FolderNode) []EdgeRow {
	var out []EdgeRow
	add := func(e EdgeRow) {
		e.Src, e.Ord = n.ID, len(out)
		out = append(out, e)
	}
	m := n.Manifest
	for _, r := range m.Requires {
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

// folderExposeRows reads the names a node exposes, one row for each name, in
// the order the manifest gives them.
func folderExposeRows(n *arch.FolderNode) []ExposeRow {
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

func folderEvals(g *arch.FolderGraph, n *arch.FolderNode) []EvalRow {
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
		to   *arch.FolderNode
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
			for _, x := range folderExposeRows(gr.to) {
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
