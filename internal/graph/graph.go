// Package graph writes a project as one JSON document: its systems, their
// domains, features and targets, each target's units and how current they
// are, and the problems validation found. The viewer reads only this.
package graph

import (
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
)

// FormatVersion is the version of the JSON document. A change that removes
// or renames a field raises it.
const FormatVersion = 1

// Doc is the whole document.
type Doc struct {
	Forma    string    `json:"forma"` // always "graph"
	Version  int       `json:"version"`
	Systems  []System  `json:"systems"`
	Problems []Problem `json:"problems"`
}

// Loc is a place in a source file.
type Loc struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"column"`
}

func loc(l intent.Loc) Loc { return Loc{l.File, l.Line, l.Col} }

// Problem is one validation problem.
type Problem struct {
	Loc      Loc    `json:"loc"`
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// System is one system.
type System struct {
	Name     string    `json:"name"`
	Version  string    `json:"version,omitempty"`
	Levels   []string  `json:"levels"`
	Draft    bool      `json:"draft"`
	Domains  []Domain  `json:"domains"`
	Policies []Policy  `json:"policies"`
	Features []Feature `json:"features"`
	Targets  []Target  `json:"targets"`
	Loc      Loc       `json:"loc"`
}

// Domain is one domain. Uses are the names of the domains it uses.
type Domain struct {
	Name       string      `json:"name"`
	Parent     string      `json:"parent,omitempty"`
	Level      string      `json:"level"`
	Entry      string      `json:"entry,omitempty"`
	Uses       []string    `json:"uses"`
	Interfaces []Interface `json:"interfaces"`
	Rules      []Rule      `json:"rules"`
	Loc        Loc         `json:"loc"`
}

// Policy is a set of rules for several domains; Applies is the domains,
// or "all".
type Policy struct {
	Name    string   `json:"name"`
	Applies []string `json:"applies"`
	Rules   []Rule   `json:"rules"`
	Loc     Loc      `json:"loc"`
}

// Interface is a named list of operations.
type Interface struct {
	Name   string   `json:"name"`
	Ops    []string `json:"ops"`
	Frozen bool     `json:"frozen"`
}

// Rule is one rule with an id.
type Rule struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Text string `json:"text"`
	Loc  Loc    `json:"loc"`
}

// Feature is one feature, parked or not.
type Feature struct {
	Name    string   `json:"name"`
	In      string   `json:"in"`
	Touches []string `json:"touches"`
	Needs   []string `json:"needs"`
	Calls   []string `json:"calls"`
	Target  string   `json:"target,omitempty"` // the target that adds it
	Parked  bool     `json:"parked"`
	Rules   []Rule   `json:"rules"`
	Loc     Loc      `json:"loc"`
}

// Target is one target and its units in build order.
type Target struct {
	Name     string            `json:"name"`
	Language string            `json:"language"`
	Paths    map[string]string `json:"paths"` // domain -> folder
	Units    []Unit            `json:"units"`
}

// Unit is one partition unit. Status is current, stale or new: new when
// no partition is written yet, stale when the sources or its cases
// changed since.
type Unit struct {
	Name    string   `json:"name"`
	Feature string   `json:"feature,omitempty"`
	Domain  string   `json:"domain"`
	Needs   []string `json:"needs"`
	Covers  []string `json:"covers"`
	Status  string   `json:"status"`
}

func rules(rs []intent.Rule) []Rule {
	out := []Rule{}
	for _, r := range rs {
		out = append(out, Rule{r.ID, r.Kind, r.Text, loc(r.Loc)})
	}
	return out
}

func names(refs []intent.Ref) []string {
	out := []string{}
	for _, r := range refs {
		out = append(out, r.Name)
	}
	return out
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// Build makes the document. status maps target to unit to its status, as
// forma status works it out; a unit it does not name is "new".
func Build(maps []*intent.Map, targets [][]*intent.Target, status []map[string]map[string]string, problems []intent.Problem) (*Doc, error) {
	d := &Doc{Forma: "graph", Version: FormatVersion, Systems: []System{}, Problems: []Problem{}}
	for _, p := range problems {
		d.Problems = append(d.Problems, Problem{loc(p.Loc), string(p.Severity), p.Code, p.Msg})
	}
	for i, m := range maps {
		s := m.System
		frozen := map[string]bool{}
		all := append([]*intent.Feature{}, m.Features...)
		for _, t := range targets[i] {
			all = append(all, t.Features...)
		}
		for _, f := range all {
			if !f.Parked {
				for _, fr := range f.Frozen {
					frozen[fr.Name] = true
				}
			}
		}
		sys := System{Name: s.Name, Version: s.Version, Levels: orEmpty(s.Levels), Draft: m.Draft != nil, Loc: loc(s.Loc),
			Domains: []Domain{}, Policies: []Policy{}, Features: []Feature{}, Targets: []Target{}}
		for _, p := range s.Policies {
			sys.Policies = append(sys.Policies, Policy{p.Name, names(p.Applies), rules(p.Rules), loc(p.Loc)})
		}
		for _, dm := range s.Domains {
			dd := Domain{Name: dm.Name, Parent: dm.Parent, Level: dm.Level, Entry: dm.Entry, Uses: names(dm.Uses),
				Interfaces: []Interface{}, Rules: rules(append(append([]intent.Rule{}, dm.Invariants...), dm.Quality...)), Loc: loc(dm.Loc)}
			for _, it := range dm.Interfaces {
				var ops []string
				for _, o := range it.Ops {
					ops = append(ops, o.Name)
				}
				dd.Interfaces = append(dd.Interfaces, Interface{it.Name, orEmpty(ops), frozen[it.Name]})
			}
			sys.Domains = append(sys.Domains, dd)
		}
		for _, f := range all {
			sys.Features = append(sys.Features, Feature{Name: f.Name, In: f.In.Name, Touches: names(f.Touches), Needs: names(f.Needs),
				Calls: names(f.Calls), Target: f.Target, Parked: f.Parked, Rules: rules(f.Rules()), Loc: loc(f.Loc)})
		}
		for _, t := range targets[i] {
			tt := Target{Name: t.Name, Language: t.Language, Paths: map[string]string{}, Units: []Unit{}}
			for _, p := range t.Placements {
				tt.Paths[p.Domain.Name] = p.Path
			}
			p, err := partition.Build(m, t)
			if err != nil {
				return nil, err
			}
			var st map[string]string
			if i < len(status) {
				st = status[i][t.Name]
			}
			for _, u := range p.Units {
				state := st[u.Name]
				if state == "" {
					state = "new"
				}
				tt.Units = append(tt.Units, Unit{u.Name, u.Feature, u.Domain, orEmpty(u.Needs), orEmpty(u.Covers), state})
			}
			sys.Targets = append(sys.Targets, tt)
		}
		d.Systems = append(d.Systems, sys)
	}
	return d, nil
}
