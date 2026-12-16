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
	n := u.Node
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
	if n.Parent != nil {
		w.f("- Nested in: `%s`\n", n.Parent.Path)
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

	if owns := ownedNames(n.KDL); len(owns) > 0 {
		w.f("## Owns\n\n")
		for _, o := range owns {
			w.f("- %s\n", o)
		}
		w.f("\n")
	}
	if inv := arch.Lines(n.KDL, "invariant"); len(inv) > 0 {
		w.f("## Invariants\n\n")
		for _, l := range inv {
			w.f("- %s\n", one(arch.FirstArg(l)))
		}
		w.f("\n")
	}
	if ex := s.exposes[r.ID]; len(ex) > 0 {
		w.f("## Exposes\n\n")
		w.interfaces(ex, "###")
	}
	if r.Kind == "data-model" {
		if ents := arch.Lines(n.KDL, "entity"); len(ents) > 0 {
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

	bound, open := s.records(u)
	w.f("## Decisions\n\n")
	if len(bound) == 0 {
		w.f("None. No accepted decision is about this unit, the nodes it is nested in or its system.\n\n")
	} else {
		w.f("Accepted decisions about this unit, the nodes it is nested in and its system. They bind how it is generated.\n\n")
		for _, d := range bound {
			s.record(w, d, "Decision")
		}
	}

	w.f("## Not decided\n\n")
	if len(open) == 0 {
		w.f("None. No open question or open proposal is about this unit, the nodes it is nested in or its system.\n\n")
	} else {
		w.f("Open questions and open proposals about this unit, the nodes it is nested in and its system. None of them binds: build nothing on them.\n\n")
		for _, d := range open {
			s.record(w, d, strings.ToUpper(d.Kind[:1])+d.Kind[1:])
		}
	}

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

func ownedNames(kn *kdl.Node) []string {
	var out []string
	for _, l := range arch.Lines(kn, "owns") {
		for _, v := range l.Args() {
			out = append(out, one(v.Str()))
		}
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

func (w *writer) entity(e *kdl.Node) {
	w.f("- `%s`\n", arch.FirstArg(e))
	for _, f := range arch.Lines(e, "field") {
		w.f("  - Field `%s`: %s", arch.FirstArg(f), arch.Prop(f, "type"))
		if v, ok := f.Prop("unique"); ok && v.Kind == kdl.Bool && v.Bool() {
			w.f(", unique")
		}
		w.f("\n")
	}
	for _, b := range arch.Lines(e, "belongs-to") {
		w.f("  - Belongs to `%s`\n", arch.FirstArg(b))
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

// records finds the decisions that bind a unit and the open questions and
// proposals that wait on it: those about the unit, the nodes it is nested
// in and its system. A decision binds while it is accepted; a question is
// open until it is answered and a proposal until it is accepted or rejected.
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

// record writes one decision, question or proposal about a unit.
func (s *Set) record(w *writer, r store.NodeRow, label string) {
	w.f("### %s `%s` (`%s`)\n\n", label, r.Name, r.Short)
	var about []string
	for _, e := range s.edges[r.ID] {
		if e.Rel == "about" {
			about = append(about, "`"+s.rows[e.Dst].Name+"`")
		}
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
	if r.Kind == "question" {
		for _, o := range arch.Lines(s.nodes[r.ID].KDL, "option") {
			w.f("- Option: %s\n", one(arch.FirstArg(o)))
		}
		for _, o := range arch.Lines(s.nodes[r.ID].KDL, "recommend") {
			w.f("- Recommended: %s\n", one(arch.FirstArg(o)))
		}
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
