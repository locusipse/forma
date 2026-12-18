package units

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
)

// Spec writes the level four spec of a unit as Markdown. It is made from the
// graph alone and is the same bytes for the same graph. It holds the unit's
// own node, its pattern by reference, its evals, the records that bind or
// wait on it, and of each node it requires only what that node exposes.
func (s *Set) Spec(u *Unit) []byte {
	w := &writer{}
	r := u.Row

	w.f("# %s\n\n", u.Name)
	w.f("The level four spec of one unit, generated from the graph. Change the graph, not this file.\n\n")

	w.f("## Node\n\n")
	w.f("- Name: `%s`\n", u.Name)
	w.f("- ID: `%s`\n", r.ID)
	w.f("- Short ID: `%s`\n", r.Short)
	w.f("- Kind: %s\n", r.Kind)
	if r.System != "" {
		w.f("- System: `%s`\n", r.System)
	}
	if p := s.nestedIn(u); p != "" {
		w.f("- Nested in: `%s`\n", p)
	}
	if r.Class != "" {
		w.f("- Class: %s\n", r.Class)
	}
	if r.State != "" {
		w.f("- State: %s\n", r.State)
	}
	if r.Flagged {
		w.f("- Flagged: yes\n")
	}
	w.f("\n")

	w.f("## Intent\n\n")
	if r.Intent == "" {
		w.f("None written.\n\n")
	} else {
		w.f("%s\n\n", one(r.Intent))
	}

	w.f("## Pattern\n\n")
	if r.Pattern == "" {
		w.f("None.\n\n")
	} else {
		w.f("`%s`, version `%s`. Patterns are kept in another repository and this program does not read them yet.\n\n", r.Pattern, r.Version)
	}

	if owns := s.owns(u); len(owns) > 0 {
		w.f("## Owns\n\n")
		for _, o := range owns {
			w.f("- %s\n", o)
		}
		w.f("\n")
	}
	if inv := s.invariants(u); len(inv) > 0 {
		w.f("## Invariants\n\n")
		for _, l := range inv {
			w.f("- %s\n", one(l))
		}
		w.f("\n")
	}
	if ex := s.exposes[r.ID]; len(ex) > 0 {
		w.f("## Exposes\n\n")
		w.interfaces(ex, "###")
	}
	if r.Kind == "data-model" {
		if ents := s.entities(u); len(ents) > 0 {
			w.f("## Entities\n\n")
			for _, e := range ents {
				w.entity(e)
			}
			w.f("\n")
		}
	}

	w.f("## Evals\n\n")
	evals := false
	for _, e := range s.evals[r.ID] {
		w.eval(e, "")
		evals = true
	}
	for _, f := range u.Features {
		for _, e := range s.evals[f.Row.ID] {
			if e.Kind == "accept" {
				w.eval(e, f.Name)
				evals = true
			}
		}
	}
	if !evals {
		w.f("None.\n")
	}
	w.f("\n")

	w.f("## Features landing here\n\n")
	if len(u.Features) == 0 {
		w.f("None.\n")
	}
	for _, f := range u.Features {
		w.f("- `%s` (`%s`)", f.Name, f.Row.Short)
		if f.Row.Intent != "" {
			w.f(": %s", one(f.Row.Intent))
		}
		w.f("\n")
		if len(f.Uses) > 0 {
			w.f("  - Uses: %s\n", usesText(f.Uses))
		}
	}
	w.f("\n")

	s.recordSections(w, u)

	w.f("## Requires\n\n")
	reqs := s.requires(r.ID)
	if len(reqs) == 0 {
		w.f("Nothing.\n")
	} else {
		w.f("Only what each node exposes is given; nothing else about it belongs in this spec.\n\n")
	}
	for _, e := range reqs {
		t := s.rows[e.Dst]
		w.f("### `%s` (`%s`)\n\n", t.Name, t.Short)
		if len(e.Uses) > 0 {
			w.f("Uses: %s\n\n", usesText(e.Uses))
		} else {
			w.f("Names nothing it uses, so all it exposes is given.\n\n")
		}
		w.interfaces(s.interfaceUsed(e), "####")
	}
	return []byte(strings.TrimRight(w.b.String(), "\n") + "\n")
}

type writer struct{ b strings.Builder }

func (w *writer) f(format string, args ...any) { fmt.Fprintf(&w.b, format, args...) }

// one makes the text of a line one line: runs of white space are one space.
func one(s string) string { return strings.Join(strings.Fields(s), " ") }

// nestedIn is the full name of the component the unit is nested in, or ""
// when it is not nested in one.
func (s *Set) nestedIn(u *Unit) string {
	if s.folder != nil {
		if p := s.folder.ByID(u.Row.ID).Parent; p != nil && p.Kind != "system" && p.Kind != arch.ProductKind {
			return p.Path
		}
		return ""
	}
	if p := u.Node.Parent; p != nil {
		return p.Path
	}
	return ""
}

func (s *Set) owns(u *Unit) []string {
	var out []string
	if s.folder != nil {
		for _, o := range s.folder.ByID(u.Row.ID).Manifest.Owns {
			out = append(out, one(o))
		}
		return out
	}
	for _, l := range arch.Lines(u.Node.KDL, "owns") {
		for _, v := range l.Args() {
			out = append(out, one(v.Str()))
		}
	}
	return out
}

func (s *Set) invariants(u *Unit) []string {
	if s.folder != nil {
		return s.folder.ByID(u.Row.ID).Manifest.Invariants
	}
	var out []string
	for _, l := range arch.Lines(u.Node.KDL, "invariant") {
		out = append(out, arch.FirstArg(l))
	}
	return out
}

// An entityText is an entity of a data model as the spec shows it.
type entityText struct {
	Name      string
	Fields    []fieldText
	BelongsTo []string
}

type fieldText struct {
	Name, Type string
	Unique     bool
}

func (s *Set) entities(u *Unit) []entityText {
	var out []entityText
	if s.folder != nil {
		for _, e := range s.folder.ByID(u.Row.ID).Manifest.Entities {
			t := entityText{Name: e.Name, BelongsTo: e.BelongsTo}
			for _, f := range e.Fields {
				t.Fields = append(t.Fields, fieldText{f.Name, f.Type, f.Unique})
			}
			out = append(out, t)
		}
		return out
	}
	for _, e := range arch.Lines(u.Node.KDL, "entity") {
		t := entityText{Name: arch.FirstArg(e)}
		for _, f := range arch.Lines(e, "field") {
			unique := false
			if v, ok := f.Prop("unique"); ok && v.Kind == kdl.Bool && v.Bool() {
				unique = true
			}
			t.Fields = append(t.Fields, fieldText{arch.FirstArg(f), arch.Prop(f, "type"), unique})
		}
		for _, b := range arch.Lines(e, "belongs-to") {
			t.BelongsTo = append(t.BelongsTo, arch.FirstArg(b))
		}
		out = append(out, t)
	}
	return out
}

func usesText(uses []store.Use) string {
	parts := make([]string, len(uses))
	for i, u := range uses {
		parts[i] = "`" + u.Name + "`"
		if u.Access != "" {
			parts[i] += " (" + u.Access + ")"
		}
	}
	return strings.Join(parts, ", ")
}

// interfaceUsed is the exposes rows of a requires edge: the names it uses, in
// the order it uses them, or every exposes row when it uses none. A name the
// node does not expose is a gap lint reports; it is given as a row with only
// its name.
func (s *Set) interfaceUsed(e store.EdgeRow) []store.ExposeRow {
	all := s.exposes[e.Dst]
	if len(e.Uses) == 0 {
		return all
	}
	var out []store.ExposeRow
	seen := map[string]bool{}
	for _, u := range e.Uses {
		if seen[u.Name] {
			continue
		}
		seen[u.Name] = true
		row := store.ExposeRow{Node: e.Dst, Name: u.Name}
		for _, x := range all {
			if x.Name == u.Name {
				row = x
			}
		}
		out = append(out, row)
	}
	return out
}

// underText is what follows a budget's measure: its limit, or nothing when
// the budget has none.
func underText(under string) string {
	if under == "" {
		return ""
	}
	return ", under " + under
}

// requires lists the requires edges of a node, one for each node it requires,
// in the order of the first line that names it. Lines that require the same
// node are one edge: it uses the union of what they use, in the order first
// written, and all that the node exposes if any of the lines names no use.
func (s *Set) requires(id string) []store.EdgeRow {
	var out []store.EdgeRow
	at := map[string]int{}
	all := map[string]bool{} // a line of the node names nothing it uses
	for _, e := range s.edges[id] {
		if e.Rel != "requires" {
			continue
		}
		i, ok := at[e.Dst]
		if !ok {
			at[e.Dst] = len(out)
			e.Uses = append([]store.Use(nil), e.Uses...)
			all[e.Dst] = len(e.Uses) == 0
			out = append(out, e)
			continue
		}
		if len(e.Uses) == 0 {
			all[e.Dst] = true
		}
		for _, u := range e.Uses {
			if !containsUse(out[i].Uses, u) {
				out[i].Uses = append(out[i].Uses, u)
			}
		}
	}
	for i := range out {
		if all[out[i].Dst] {
			out[i].Uses = nil
		}
	}
	return out
}

func containsUse(uses []store.Use, u store.Use) bool {
	for _, x := range uses {
		if x == u {
			return true
		}
	}
	return false
}

// interfaces writes exposes rows, with consecutive rows that say the same
// (the names of one exposes line) as one entry.
func (w *writer) interfaces(rows []store.ExposeRow, heading string) {
	for i := 0; i < len(rows); {
		j := i + 1
		names := []string{"`" + rows[i].Name + "`"}
		for ; j < len(rows) && sameInterface(rows[i], rows[j]); j++ {
			names = append(names, "`"+rows[j].Name+"`")
		}
		x := rows[i]
		w.f("%s %s\n\n", heading, strings.Join(names, ", "))
		empty := true
		for _, p := range x.Promises {
			w.f("- Promise: %s\n", one(p))
			empty = false
		}
		for _, b := range x.Budgets {
			w.f("- Budget: %s%s\n", one(b.Text), underText(b.Under))
			empty = false
		}
		for _, l := range []struct {
			label string
			items []string
		}{{"Takes", x.Takes}, {"Gives", x.Gives}, {"Fails", x.Fails}} {
			if len(l.items) > 0 {
				w.f("- %s: %s\n", l.label, strings.Join(l.items, ", "))
				empty = false
			}
		}
		if empty {
			w.f("Nothing is said of it.\n")
		}
		w.f("\n")
		i = j
	}
}

func sameInterface(a, b store.ExposeRow) bool {
	a.Name, b.Name, a.Ord, b.Ord = "", "", 0, 0
	return reflect.DeepEqual(a, b)
}

func (w *writer) entity(e entityText) {
	w.f("- `%s`\n", e.Name)
	for _, f := range e.Fields {
		w.f("  - Field `%s`: %s", f.Name, f.Type)
		if f.Unique {
			w.f(", unique")
		}
		w.f("\n")
	}
	for _, b := range e.BelongsTo {
		w.f("  - Belongs to `%s`\n", b)
	}
}

// eval writes one eval row; from is the feature an accept line belongs to.
func (w *writer) eval(e store.EvalRow, from string) {
	w.f("- `%s` %s", e.ID, e.Kind)
	switch {
	case from != "":
		w.f(" (feature `%s`)", from)
	case e.Subject != "":
		w.f(" (exposes %s)", e.Subject)
	}
	w.f(": %s", one(e.Text))
	if e.Kind == "budget" {
		w.f("%s", underText(e.Under))
	}
	w.f("\n")
	if e.Kind == "accept" && e.Detail != "" {
		var steps struct{ Given, When, Then []string }
		if err := json.Unmarshal([]byte(e.Detail), &steps); err == nil {
			for _, st := range []struct {
				label string
				lines []string
			}{{"Given", steps.Given}, {"When", steps.When}, {"Then", steps.Then}} {
				if len(st.lines) > 0 {
					w.f("  - %s: %s\n", st.label, one(strings.Join(st.lines, "; ")))
				}
			}
		}
	}
}

// A recordText is a decision, question or proposal as the spec shows it.
type recordText struct {
	Label     string // Decision, Question or Proposal
	Name      string
	Short     string
	About     []string // the dotted names of the nodes it is about
	Undo      string
	Intent    string
	Options   []string
	Recommend []string
	Text      string // the prose, shown quoted
}

// recordSections writes the Decisions and Not decided sections of a unit's
// spec: the accepted decisions that bind it, with their prose, and the open
// questions and proposals that wait on it.
func (s *Set) recordSections(w *writer, u *Unit) {
	bound, open := s.recordsOf(u)
	w.f("## Decisions\n\n")
	if len(bound) == 0 {
		w.f("None. No accepted decision is about this unit, the nodes it is nested in, its system or the product.\n\n")
	} else {
		w.f("Accepted decisions about this unit, the nodes it is nested in, its system and the product. They bind how it is generated.\n\n")
		for _, d := range bound {
			writeRecord(w, d)
		}
	}

	w.f("## Not decided\n\n")
	if len(open) == 0 {
		w.f("None. No open question or open proposal is about this unit, the nodes it is nested in, its system or the product.\n\n")
	} else {
		w.f("Open questions and open proposals about this unit, the nodes it is nested in, its system and the product. None of them binds: build nothing on them.\n\n")
		for _, d := range open {
			writeRecord(w, d)
		}
	}
}

// recordsOf finds the decisions that bind a unit and the open questions and
// proposals that wait on it: those about the unit, the nodes it is nested
// in, its system and the product. A decision binds while it is accepted; a question is
// open until it is answered and a proposal until it is accepted or rejected.
func (s *Set) recordsOf(u *Unit) (bound, open []recordText) {
	if s.folder != nil {
		return s.folderRecords(u)
	}
	b, o := s.records(u)
	for _, r := range b {
		bound = append(bound, s.recordOf(r, "Decision"))
	}
	for _, r := range o {
		open = append(open, s.recordOf(r, strings.ToUpper(r.Kind[:1])+r.Kind[1:]))
	}
	return bound, open
}

func (s *Set) records(u *Unit) (bound, open []store.NodeRow) {
	scope := map[string]bool{}
	for id := u.Row.ID; id != ""; id = s.rows[id].Parent {
		if scope[id] {
			break
		}
		scope[id] = true
	}
	seen := map[string]bool{}
	for id := range scope {
		for _, rec := range s.about[id] {
			if seen[rec] {
				continue
			}
			seen[rec] = true
			r := s.rows[rec]
			switch {
			case r.Kind == "decision" && r.Status == "accepted":
				bound = append(bound, r)
			case (r.Kind == "question" || r.Kind == "proposal") && r.Status == "open":
				open = append(open, r)
			}
		}
	}
	byOrd := func(rs []store.NodeRow) {
		sort.Slice(rs, func(i, j int) bool { return rs[i].Ord < rs[j].Ord })
	}
	byOrd(bound)
	byOrd(open)
	return bound, open
}

// recordOf reads a record of the KDL graph from its row and its lines.
func (s *Set) recordOf(r store.NodeRow, label string) recordText {
	t := recordText{Label: label, Name: r.Name, Short: r.Short, Undo: r.Undo, Intent: r.Intent, Text: r.Text}
	for _, e := range s.edges[r.ID] {
		if e.Rel == "about" {
			t.About = append(t.About, s.rows[e.Dst].Name)
		}
	}
	if r.Kind == "question" {
		for _, o := range arch.Lines(s.nodes[r.ID].KDL, "option") {
			t.Options = append(t.Options, arch.FirstArg(o))
		}
		for _, o := range arch.Lines(s.nodes[r.ID].KDL, "recommend") {
			t.Recommend = append(t.Recommend, arch.FirstArg(o))
		}
	}
	return t
}

// writeRecord writes one decision, question or proposal about a unit.
func writeRecord(w *writer, r recordText) {
	w.f("### %s `%s` (`%s`)\n\n", r.Label, r.Name, r.Short)
	var about []string
	for _, name := range r.About {
		about = append(about, "`"+name+"`")
	}
	if len(about) > 0 {
		w.f("- About: %s\n", strings.Join(about, ", "))
	}
	if r.Undo != "" {
		w.f("- Undo: %s\n", r.Undo)
	}
	if r.Intent != "" {
		w.f("- Intent: %s\n", one(r.Intent))
	}
	for _, o := range r.Options {
		w.f("- Option: %s\n", one(o))
	}
	for _, o := range r.Recommend {
		w.f("- Recommended: %s\n", one(o))
	}
	w.f("\n")
	if r.Text != "" {
		for _, line := range strings.Split(strings.TrimSpace(r.Text), "\n") {
			if t := strings.TrimRight(line, " \t"); t == "" {
				w.f(">\n")
			} else {
				w.f("> %s\n", t)
			}
		}
		w.f("\n")
	}
}
