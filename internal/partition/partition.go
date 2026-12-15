// Package partition cuts one target of a system into units of work, orders
// them, and writes the partition map in KDL version 2.
//
// The program writes every unit, its scope, interfaces, rules and
// invariants. The concrete cases for each rule are written by a model, the
// case writer, into one cases file per unit; partition hands it a prompt
// bundle and merges the cases it wrote, as long as the rules they were
// written for have not changed.
package partition

import (
	"fmt"
	"os"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/digest"
	"github.com/locusipse/forma/internal/intent"
)

// Unit is one unit of work: one feature in one domain, or the interface of
// a domain that has no feature.
type Unit struct {
	Name       string
	Feature    string // "" for an interface unit
	Domain     string
	Path       string
	Needs      []string
	Implements []string
	Calls      []string
	Covers     []string // rule and policy ids
	Invariants []string // ids of the domain's invariants
	Quality    []string // ids of quality requirements, also in Covers
	Cases      []*kdl.Node
	// Inputs is the hash of what the unit's cases are written from: its
	// rules and invariants, word for word.
	Inputs string
	// CaseStatus is "none" when the unit has no rule to write cases for,
	// "merged" when its cases are in, "missing" or "stale" otherwise.
	CaseStatus string
}

// Partition is the partition map of one system for one target.
type Partition struct {
	System string
	Target string
	// Inputs is the hash of the map and the target, comments and layout
	// aside. A partition whose inputs no longer match is stale.
	Inputs string
	Units  []*Unit
	// Rules holds every rule a unit covers or inherits, by id.
	Rules map[string]intent.Rule
}

// Unit returns the named unit, or nil.
func (p *Partition) Unit(name string) *Unit {
	for _, u := range p.Units {
		if u.Name == name {
			return u
		}
	}
	return nil
}

// Inputs hashes the sources of a partition: each map file and the target
// file in KDL's canonical form, so that a comment or a change of layout
// does not make a partition stale, and parking a feature does.
func Inputs(m *intent.Map, t *intent.Target) (string, error) {
	h := digest.New()
	for _, f := range m.Files {
		canon, err := canonical(f)
		if err != nil {
			return "", err
		}
		h.Add("map", canon)
	}
	canon, err := canonical(t.File)
	if err != nil {
		return "", err
	}
	h.Add("target", canon)
	return h.Sum(), nil
}

func canonical(path string) ([]byte, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	doc, err := kdl.ParseVersion(src, kdl.V2)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	return doc.Format(), nil
}

// Build cuts the target into units. The map and the target must have
// passed validation.
func Build(m *intent.Map, t *intent.Target) (*Partition, error) {
	inputs, err := Inputs(m, t)
	if err != nil {
		return nil, err
	}
	s := m.System
	p := &Partition{System: s.Name, Target: t.Name, Inputs: inputs, Rules: map[string]intent.Rule{}}
	for _, d := range s.Domains {
		for _, r := range append(append([]intent.Rule{}, d.Invariants...), d.Quality...) {
			p.Rules[r.ID] = r
		}
	}
	for _, pol := range s.Policies {
		for _, r := range pol.Rules {
			p.Rules[r.ID] = r
		}
	}

	var features []*intent.Feature
	for _, f := range m.Features {
		if !f.Parked {
			features = append(features, f)
		}
	}
	for _, f := range t.Features {
		if !f.Parked {
			features = append(features, f)
		}
	}
	for _, f := range features {
		for _, r := range f.Rules() {
			p.Rules[r.ID] = r
		}
	}

	// A domain with an interface and no feature in it gets an interface
	// unit, which implements its operations. A feature that only touches
	// the domain does not implement them.
	hasFeature := map[string]bool{}
	for _, f := range features {
		hasFeature[f.In.Name] = true
	}
	ifaceUnit := map[string]*Unit{} // by domain
	// The unit of each feature that implements an operation, by
	// domain.op, and every feature unit of a domain, in source order.
	implementer := map[string]*Unit{}
	domainUnits := map[string][]*Unit{}
	unitsByFeature := map[string][]*Unit{}
	var units []*Unit
	for _, d := range s.Domains {
		if hasFeature[d.Name] || len(d.Interfaces) == 0 {
			continue
		}
		u := &Unit{Name: d.Name, Domain: d.Name, Path: t.Path(d.Name), Implements: d.Ops(), Invariants: ids(d.Invariants)}
		u.Covers = append(ids(d.Quality), policyIDs(s, d.Name)...)
		u.Quality = ids(d.Quality)
		units = append(units, u)
		ifaceUnit[d.Name] = u
	}
	for _, f := range features {
		domains := []string{f.In.Name}
		for _, d := range f.Touches {
			domains = append(domains, d.Name)
		}
		for i, dn := range domains {
			d := s.Domain(dn)
			name := f.Name
			if i > 0 {
				name = f.Name + "/" + dn
			}
			u := &Unit{Name: name, Feature: f.Name, Domain: dn, Path: t.Path(dn), Invariants: ids(d.Invariants)}
			for _, r := range f.Rules() {
				at := r.At
				if at == "" {
					at = f.In.Name
				}
				if at == dn {
					u.Covers = append(u.Covers, r.ID)
					if r.Kind == "quality" {
						u.Quality = append(u.Quality, r.ID)
					}
				}
			}
			u.Covers = append(u.Covers, ids(d.Quality)...)
			u.Quality = append(u.Quality, ids(d.Quality)...)
			u.Covers = append(u.Covers, policyIDs(s, dn)...)
			if i == 0 {
				u.Calls = strs(f.Calls)
				u.Implements = f.ImplementedOps()
			}
			units = append(units, u)
			unitsByFeature[f.Name] = append(unitsByFeature[f.Name], u)
			if i == 0 {
				for _, op := range u.Implements {
					implementer[op] = u
				}
				domainUnits[dn] = append(domainUnits[dn], u)
			}
		}
	}

	// needs: the units of each feature the feature needs; for each
	// operation it calls in another domain, that domain's interface unit,
	// or in a domain with features the unit of the feature that implements
	// the operation, or every feature unit of the domain when none does;
	// and, for a touched domain's unit, the owner's unit and the touched
	// domain's interface unit.
	for _, f := range features {
		fu := unitsByFeature[f.Name]
		for i, u := range fu {
			var needs []string
			for _, n := range f.Needs {
				for _, dep := range unitsByFeature[n.Name] {
					needs = append(needs, dep.Name)
				}
			}
			for _, c := range f.Calls {
				dom, _, _ := intent.SplitCall(c.Name)
				if dom == u.Domain {
					continue
				}
				if iu := ifaceUnit[dom]; iu != nil {
					needs = append(needs, iu.Name)
				} else if iu := implementer[c.Name]; iu != nil {
					needs = append(needs, iu.Name)
				} else {
					for _, du := range domainUnits[dom] {
						needs = append(needs, du.Name)
					}
				}
			}
			if i > 0 {
				first := []string{fu[0].Name}
				if iu := ifaceUnit[u.Domain]; iu != nil {
					first = append(first, iu.Name)
				}
				needs = append(first, needs...)
			}
			u.Needs = unique(needs)
		}
	}
	for _, u := range units {
		if u.Feature != "" {
			continue
		}
		var needs []string
		for _, used := range s.Domain(u.Domain).Uses {
			if iu := ifaceUnit[used.Name]; iu != nil {
				needs = append(needs, iu.Name)
			}
		}
		u.Needs = unique(needs)
	}
	ordered, err := order(units)
	if err != nil {
		return nil, err
	}
	p.Units = ordered
	for _, u := range p.Units {
		u.Inputs = p.unitInputs(u)
		u.CaseStatus = "missing"
		if len(p.casedRules(u)) == 0 {
			u.CaseStatus = "none"
		}
	}
	return p, nil
}

func ids(rules []intent.Rule) []string {
	var out []string
	for _, r := range rules {
		out = append(out, r.ID)
	}
	return out
}

func strs(refs []intent.Ref) []string {
	var out []string
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func policyIDs(s *intent.System, domain string) []string {
	var out []string
	for _, p := range s.Policies {
		if p.AppliesTo(domain) {
			out = append(out, ids(p.Rules)...)
		}
	}
	return out
}

func unique(list []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// order sorts units so that each comes after the units it needs, keeping
// source order among units that are ready together.
func order(units []*Unit) ([]*Unit, error) {
	index := map[string]int{}
	for i, u := range units {
		index[u.Name] = i
	}
	done := map[string]bool{}
	var out []*Unit
	for len(out) < len(units) {
		progressed := false
		for _, u := range units {
			if done[u.Name] {
				continue
			}
			ready := true
			for _, n := range u.Needs {
				if !done[n] {
					ready = false
					break
				}
			}
			if ready {
				done[u.Name] = true
				out = append(out, u)
				progressed = true
				break // restart, so the earliest ready unit always comes next
			}
		}
		if !progressed {
			var left []string
			for _, u := range units {
				if !done[u.Name] {
					left = append(left, u.Name)
				}
			}
			return nil, fmt.Errorf("the units' needs form a cycle among: %s", strings.Join(left, ", "))
		}
	}
	return out, nil
}

// casedRules returns the rules of a unit that get cases: its accept rules
// and policy lines. Invariants hold around every case and quality limits
// become benchmarks, so neither gets cases of its own.
func (p *Partition) casedRules(u *Unit) []intent.Rule {
	var out []intent.Rule
	for _, id := range u.Covers {
		r, ok := p.Rules[id]
		if !ok || r.Kind == "quality" {
			continue
		}
		out = append(out, r)
	}
	return out
}

// unitInputs hashes what the unit's cases are written from.
func (p *Partition) unitInputs(u *Unit) string {
	h := digest.New()
	h.AddString("unit", u.Name+"\x00"+u.Domain)
	// A feature unit's implements line is part of what its cases are
	// written from. An interface unit's is its domain's whole interface,
	// which the rules do not change, and is left out as before.
	if u.Feature != "" && len(u.Implements) > 0 {
		h.AddString("implements", strings.Join(u.Implements, "\x00"))
	}
	for _, r := range p.casedRules(u) {
		h.AddString("rule", ruleText(r))
	}
	for _, id := range u.Invariants {
		h.AddString("invariant", ruleText(p.Rules[id]))
	}
	return h.Sum()
}

func ruleText(r intent.Rule) string {
	return strings.Join([]string{r.ID, r.Kind, r.Text, r.Priority, r.At,
		strings.Join(r.Given, "\x01"), strings.Join(r.When, "\x01"), strings.Join(r.Then, "\x01")}, "\x00")
}

// SortedIDs returns ids sorted, for stable output in tests.
func SortedIDs(m map[string]intent.Rule) []string {
	var out []string
	for id := range m {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Digest hashes everything a unit's spec is made from: its place, its
// interfaces, its rules and invariants word for word, and its cases. Two
// projections of a unit with the same digest have the same binary parts.
func (p *Partition) Digest(u *Unit) string {
	h := digest.New()
	h.AddString("unit", strings.Join([]string{u.Name, u.Feature, u.Domain, u.Path}, "\x00"))
	h.AddString("needs", strings.Join(u.Needs, "\x00"))
	h.AddString("implements", strings.Join(u.Implements, "\x00"))
	h.AddString("calls", strings.Join(u.Calls, "\x00"))
	h.AddString("rules", u.Inputs)
	for _, id := range u.Covers {
		h.AddString("covers", ruleText(p.Rules[id]))
	}
	doc := &kdl.Document{Version: kdl.V2}
	for _, c := range u.Cases {
		doc.Nodes = append(doc.Nodes, clone(c))
	}
	h.Add("cases", doc.Format())
	return h.Sum()
}
