// Package diff compares two versions of an intent map node by node, says
// how each change moves the system's version, and which units it touches.
package diff

import (
	"fmt"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
)

// Bump is how much a change moves the system's version.
type Bump int

const (
	Patch Bump = iota
	Minor
	Major
)

func (b Bump) String() string { return [...]string{"patch", "minor", "major"}[b] }

// MarshalText writes the bump by name.
func (b Bump) MarshalText() ([]byte, error) { return []byte(b.String()), nil }

// Change is one node that changed.
type Change struct {
	Kind   string `json:"kind"` // added, removed, changed, parked, unparked
	Node   string `json:"node"` // domain, interface, op, feature, rule, term, policy, export, actor, resource, levels
	Name   string `json:"name"`
	Detail string `json:"detail,omitempty"`
	Bump   Bump   `json:"bump"`
	// Domains and Features name what a unit must be about for the change
	// to touch it; Rules names rule ids.
	Domains  []string `json:"-"`
	Features []string `json:"-"`
	Rules    []string `json:"-"`
}

// Result is the whole comparison.
type Result struct {
	Changes []Change            `json:"changes"`
	Bump    Bump                `json:"bump"`
	Units   map[string][]string `json:"units"` // target -> units touched
}

type differ struct {
	out      []Change
	exported map[string]bool // domain.op and terms exported by the new or old map
}

func (d *differ) add(c Change) {
	d.out = append(d.out, c)
}

func refs(rs []intent.Ref) string {
	var out []string
	for _, r := range rs {
		out = append(out, r.Name)
	}
	return strings.Join(out, " ")
}

func ruleMap(rs []intent.Rule) map[string]intent.Rule {
	m := map[string]intent.Rule{}
	for _, r := range rs {
		if r.ID != "" {
			m[r.ID] = r
		}
	}
	return m
}

func ruleKey(r intent.Rule) string {
	return strings.Join([]string{r.Kind, r.Text, r.Priority, r.At, r.Measure, r.Limit,
		strings.Join(r.Given, "\x01"), strings.Join(r.When, "\x01"), strings.Join(r.Then, "\x01")}, "\x00")
}

func (d *differ) rules(owner string, a, b []intent.Rule, domain, feature string) {
	am, bm := ruleMap(a), ruleMap(b)
	for _, id := range sortedKeys(am, bm) {
		ra, ina := am[id]
		rb, inb := bm[id]
		c := Change{Node: "rule", Name: id, Rules: []string{id}}
		if domain != "" {
			c.Domains = []string{domain}
		}
		if feature != "" {
			c.Features = []string{feature}
		}
		switch {
		case !ina:
			c.Kind, c.Detail = "added", fmt.Sprintf("%s %q in %s", rb.Kind, rb.Text, owner)
		case !inb:
			c.Kind, c.Detail = "removed", fmt.Sprintf("%s %q in %s", ra.Kind, ra.Text, owner)
		case ruleKey(ra) != ruleKey(rb):
			c.Kind, c.Detail = "changed", fmt.Sprintf("%q -> %q", ra.Text, rb.Text)
			if ra.Text == rb.Text {
				c.Detail = "its priority, place, measure, limit or steps"
			}
		default:
			continue
		}
		d.add(c)
	}
}

func sortedKeys[V any](ms ...map[string]V) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range ms {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

func opKey(o intent.Op) string { return refs(o.Takes) + " -> " + refs(o.Gives) }

// Compare compares the old map a with the new map b. Either may be nil for
// the empty map.
func Compare(a, b *intent.Map) *Result {
	if a == nil {
		a = &intent.Map{System: &intent.System{}}
	}
	if b == nil {
		b = &intent.Map{System: &intent.System{}}
	}
	sa, sb := a.System, b.System
	d := &differ{exported: map[string]bool{}}
	for _, s := range []*intent.System{sa, sb} {
		for _, e := range s.Exports {
			d.exported[e.Name] = true
		}
	}
	if strings.Join(sa.Levels, " ") != strings.Join(sb.Levels, " ") {
		d.add(Change{Kind: "changed", Node: "levels", Name: sb.Name, Detail: fmt.Sprintf("%q -> %q", strings.Join(sa.Levels, " "), strings.Join(sb.Levels, " "))})
	}
	// domains
	da, db := map[string]*intent.Domain{}, map[string]*intent.Domain{}
	for _, x := range sa.Domains {
		da[x.Name] = x
	}
	for _, x := range sb.Domains {
		db[x.Name] = x
	}
	for _, name := range sortedKeys(da, db) {
		x, y := da[name], db[name]
		dom := []string{name}
		switch {
		case x == nil:
			d.add(Change{Kind: "added", Node: "domain", Name: name, Detail: "level " + y.Level, Domains: dom})
			d.rules("domain "+name, nil, append(append([]intent.Rule{}, y.Invariants...), y.Quality...), name, "")
			continue
		case y == nil:
			d.add(Change{Kind: "removed", Node: "domain", Name: name, Domains: dom})
			continue
		}
		if x.Level != y.Level || x.Entry != y.Entry || x.Parent != y.Parent {
			d.add(Change{Kind: "changed", Node: "domain", Name: name, Detail: fmt.Sprintf("level %s entry %s -> level %s entry %s", x.Level, or(x.Entry, "serial"), y.Level, or(y.Entry, "serial")), Domains: dom})
		}
		if refs(x.Uses) != refs(y.Uses) || refs(x.Depends) != refs(y.Depends) || strings.Join(x.Owns, " ") != strings.Join(y.Owns, " ") {
			d.add(Change{Kind: "changed", Node: "domain", Name: name, Detail: fmt.Sprintf("uses %q -> %q", refs(x.Uses), refs(y.Uses)), Domains: dom})
		}
		d.rules("domain "+name, append(append([]intent.Rule{}, x.Invariants...), x.Quality...), append(append([]intent.Rule{}, y.Invariants...), y.Quality...), name, "")
		ia, ib := map[string]intent.Interface{}, map[string]intent.Interface{}
		for _, it := range x.Interfaces {
			ia[it.Name] = it
		}
		for _, it := range y.Interfaces {
			ib[it.Name] = it
		}
		for _, iname := range sortedKeys(ia, ib) {
			ix, inA := ia[iname]
			iy, inB := ib[iname]
			if !inA {
				d.add(Change{Kind: "added", Node: "interface", Name: iname, Domains: dom})
			}
			if !inB {
				d.add(Change{Kind: "removed", Node: "interface", Name: iname, Domains: dom})
			}
			oa, ob := map[string]intent.Op{}, map[string]intent.Op{}
			for _, o := range ix.Ops {
				oa[o.Name] = o
			}
			for _, o := range iy.Ops {
				ob[o.Name] = o
			}
			for _, op := range sortedKeys(oa, ob) {
				p, q := oa[op], ob[op]
				full := name + "." + op
				c := Change{Node: "op", Name: full, Domains: dom}
				switch {
				case p.Name == "":
					c.Kind, c.Detail = "added", opKey(q)
				case q.Name == "":
					c.Kind = "removed"
				case opKey(p) != opKey(q):
					c.Kind, c.Detail = "changed", opKey(p)+"  =>  "+opKey(q)
				default:
					continue
				}
				d.add(c)
			}
		}
	}
	// features
	fa, fb := map[string]*intent.Feature{}, map[string]*intent.Feature{}
	for _, f := range a.Features {
		fa[f.Name] = f
	}
	for _, f := range b.Features {
		fb[f.Name] = f
	}
	for _, name := range sortedKeys(fa, fb) {
		x, y := fa[name], fb[name]
		feat := []string{name}
		switch {
		case x == nil || (x.Parked && y != nil && !y.Parked):
			kind := "added"
			if x != nil {
				kind = "unparked"
			}
			d.add(Change{Kind: kind, Node: "feature", Name: name, Detail: "in " + y.In.Name, Features: feat})
			if !y.Parked {
				d.rules("feature "+name, nil, y.Rules(), "", name)
			}
			continue
		case y == nil:
			d.add(Change{Kind: "removed", Node: "feature", Name: name, Features: feat})
			continue
		case y.Parked && !x.Parked:
			d.add(Change{Kind: "parked", Node: "feature", Name: name, Features: feat})
			continue
		case x.Parked && y.Parked:
			continue
		}
		if x.In.Name != y.In.Name || refs(x.Touches) != refs(y.Touches) || refs(x.Needs) != refs(y.Needs) || refs(x.Calls) != refs(y.Calls) || refs(x.Implements) != refs(y.Implements) || refs(x.Frozen) != refs(y.Frozen) || x.Intent != y.Intent {
			d.add(Change{Kind: "changed", Node: "feature", Name: name, Detail: featureDetail(x, y), Features: feat})
		}
		d.rules("feature "+name, x.Rules(), y.Rules(), "", name)
	}
	// terms, policies, exports, actors, resources
	ta, tb := map[string]string{}, map[string]string{}
	for _, t := range sa.Terms {
		ta[t.Name] = t.Means
	}
	for _, t := range sb.Terms {
		tb[t.Name] = t.Means
	}
	simple(d, "term", ta, tb, nil)
	pa, pb := map[string]intent.Policy{}, map[string]intent.Policy{}
	for _, p := range sa.Policies {
		pa[p.Name] = p
	}
	for _, p := range sb.Policies {
		pb[p.Name] = p
	}
	for _, name := range sortedKeys(pa, pb) {
		x, inA := pa[name]
		y, inB := pb[name]
		applies := refs(y.Applies)
		if !inB {
			applies = refs(x.Applies)
		}
		var doms []string
		if applies == "all" {
			for _, dm := range sb.Domains {
				doms = append(doms, dm.Name)
			}
		} else {
			doms = strings.Fields(applies)
		}
		switch {
		case !inA:
			d.add(Change{Kind: "added", Node: "policy", Name: name, Domains: doms})
		case !inB:
			d.add(Change{Kind: "removed", Node: "policy", Name: name, Domains: doms})
		case refs(x.Applies) != refs(y.Applies):
			d.add(Change{Kind: "changed", Node: "policy", Name: name, Detail: fmt.Sprintf("applies %q -> %q", refs(x.Applies), refs(y.Applies)), Domains: doms})
		}
		d.rules("policy "+name, x.Rules, y.Rules, "", "")
		for i := range d.out {
			if d.out[i].Node == "rule" && len(d.out[i].Domains) == 0 && len(d.out[i].Features) == 0 {
				d.out[i].Domains = doms
			}
		}
	}
	ea, eb := map[string]string{}, map[string]string{}
	for _, e := range sa.Exports {
		ea[e.Kind+" "+e.Name] = e.As
	}
	for _, e := range sb.Exports {
		eb[e.Kind+" "+e.Name] = e.As
	}
	simple(d, "export", ea, eb, nil)
	aa, ab := map[string]string{}, map[string]string{}
	for _, x := range sa.Actors {
		aa[x.Name] = x.Kind + " enters " + x.Enters.Name
	}
	for _, x := range sb.Actors {
		ab[x.Name] = x.Kind + " enters " + x.Enters.Name
	}
	simple(d, "actor", aa, ab, nil)
	ra, rb := map[string]string{}, map[string]string{}
	for _, x := range sa.Resources {
		ra[x.Name] = x.Kind
	}
	for _, x := range sb.Resources {
		rb[x.Name] = x.Kind
	}
	simple(d, "resource", ra, rb, nil)

	res := &Result{Changes: d.out, Units: map[string][]string{}}
	for i := range res.Changes {
		res.Changes[i].Bump = d.bump(res.Changes[i])
		if res.Changes[i].Bump > res.Bump {
			res.Bump = res.Changes[i].Bump
		}
	}
	if res.Changes == nil {
		res.Changes = []Change{}
	}
	return res
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func featureDetail(x, y *intent.Feature) string {
	var parts []string
	if x.In.Name != y.In.Name {
		parts = append(parts, fmt.Sprintf("in %s -> %s", x.In.Name, y.In.Name))
	}
	for _, f := range []struct {
		name string
		a, b []intent.Ref
	}{{"touches", x.Touches, y.Touches}, {"needs", x.Needs, y.Needs}, {"calls", x.Calls, y.Calls}, {"implements", x.Implements, y.Implements}, {"frozen", x.Frozen, y.Frozen}} {
		if refs(f.a) != refs(f.b) {
			parts = append(parts, fmt.Sprintf("%s %q -> %q", f.name, refs(f.a), refs(f.b)))
		}
	}
	if x.Intent != y.Intent {
		parts = append(parts, "intent")
	}
	return strings.Join(parts, "; ")
}

func simple(d *differ, node string, a, b map[string]string, doms []string) {
	for _, k := range sortedKeys(a, b) {
		x, inA := a[k]
		y, inB := b[k]
		switch {
		case !inA:
			d.add(Change{Kind: "added", Node: node, Name: k, Domains: doms})
		case !inB:
			d.add(Change{Kind: "removed", Node: node, Name: k, Domains: doms})
		case x != y:
			d.add(Change{Kind: "changed", Node: node, Name: k, Detail: fmt.Sprintf("%q -> %q", x, y), Domains: doms})
		}
	}
}

// bump classifies a change by what the system exports: removing or
// changing an exported operation or term is major, adding an export is
// minor, and anything else is a patch.
func (d *differ) bump(c Change) Bump {
	switch c.Node {
	case "export":
		if c.Kind == "added" {
			return Minor
		}
		return Major
	case "op", "term":
		if d.exported[c.Name] && c.Kind != "added" {
			return Major
		}
	}
	return Patch
}

// Impact names, for each target, the units a change touches: a unit whose
// feature or domain changed, or that covers a changed rule.
func (r *Result) Impact(parts []*partition.Partition) {
	for _, p := range parts {
		var touched []string
		for _, u := range p.Units {
			if r.touches(u) {
				touched = append(touched, u.Name)
			}
		}
		if touched == nil {
			touched = []string{}
		}
		r.Units[p.Target] = touched
	}
}

func (r *Result) touches(u *partition.Unit) bool {
	covers := map[string]bool{}
	for _, id := range append(append([]string{}, u.Covers...), u.Invariants...) {
		covers[id] = true
	}
	for _, c := range r.Changes {
		for _, f := range c.Features {
			if f == u.Feature {
				return true
			}
		}
		for _, dm := range c.Domains {
			if dm == u.Domain && (c.Node != "rule" || u.Feature == "" || len(c.Features) == 0) {
				if c.Node != "rule" || covers[c.Name] {
					return true
				}
			}
		}
		for _, id := range c.Rules {
			if covers[id] {
				return true
			}
		}
	}
	return false
}
