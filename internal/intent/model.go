// Package intent reads Forma's sources, the intent map, target profiles and
// the atlas, from KDL version 2 files into a model that keeps the file,
// line and column of every element.
package intent

import (
	"fmt"
	"strings"
)

// Loc is a place in a source file. Line and Col start at 1.
type Loc struct {
	File string
	Line int
	Col  int
}

func (l Loc) String() string { return fmt.Sprintf("%s:%d:%d", l.File, l.Line, l.Col) }

// Severity says whether a problem fails validation.
type Severity string

const (
	Error   Severity = "error"
	Warning Severity = "warning"
)

// Problem is one finding about the sources.
type Problem struct {
	Loc      Loc      `json:"-"`
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	Msg      string   `json:"message"`
}

func (p Problem) String() string {
	return fmt.Sprintf("%s: %s: %s [%s]", p.Loc, p.Severity, p.Msg, p.Code)
}

// Ref is a name written in a source, with where it was written.
type Ref struct {
	Name string
	Loc  Loc
}

// Rule is an acceptance rule, an invariant, a quality requirement or a
// policy line: anything that carries an id.
type Rule struct {
	Kind     string // accept, invariant, quality, must, never
	Text     string
	ID       string
	IDLoc    Loc
	Priority string // must or should, for accept; "" means must
	At       string // the domain a rule of a feature belongs to
	Measure  string
	Limit    string
	Given    []string
	When     []string
	Then     []string
	Owner    string // the feature, domain or policy that holds the rule
	Loc      Loc
}

// Op is one operation of an interface.
type Op struct {
	Name  string
	Takes []Ref
	Gives []Ref
	Loc   Loc
}

// Interface is what a domain exposes.
type Interface struct {
	Name   string
	Domain string
	Ops    []Op
	Loc    Loc
}

// Domain is a hard-bounded part of a system.
type Domain struct {
	Name       string
	Parent     string // the enclosing domain, for a nested one
	Level      string
	LevelLoc   Loc
	Entry      string // serial (the default) or concurrent
	Owns       []string
	Invariants []Rule
	Quality    []Rule
	Interfaces []Interface
	Uses       []Ref
	Depends    []Ref
	Loc        Loc
}

// HasOp reports whether the domain exposes the operation.
func (d *Domain) HasOp(name string) bool {
	for _, it := range d.Interfaces {
		for _, op := range it.Ops {
			if op.Name == name {
				return true
			}
		}
	}
	return false
}

// Ops returns the domain's operations as domain.op, in source order.
func (d *Domain) Ops() []string {
	var out []string
	for _, it := range d.Interfaces {
		for _, op := range it.Ops {
			out = append(out, d.Name+"."+op.Name)
		}
	}
	return out
}

// UsesDomain reports whether the domain has a uses line for other.
func (d *Domain) UsesDomain(other string) bool {
	for _, u := range d.Uses {
		if u.Name == other {
			return true
		}
	}
	return false
}

// Actor is someone or something outside the system.
type Actor struct {
	Name   string
	Kind   string
	Enters Ref
	Loc    Loc
}

// Term is a shared word of the system.
type Term struct {
	Name  string
	Means string
	Loc   Loc
}

// Resource is something the system reaches but does not own.
type Resource struct {
	Name string
	Kind string
	Loc  Loc
}

// Policy holds rules that apply to several domains or all of them.
type Policy struct {
	Name    string
	Applies []Ref // a single "all" means every domain
	Rules   []Rule
	Loc     Loc
}

// AppliesTo reports whether the policy applies to the domain.
func (p *Policy) AppliesTo(domain string) bool {
	for _, a := range p.Applies {
		if a.Name == "all" || a.Name == domain {
			return true
		}
	}
	return false
}

// Export is an operation or a term the system shows other systems.
type Export struct {
	Kind string // op or term
	Name string // domain.op, or the term
	As   string
	Loc  Loc
}

// System is the boundary map of one system.
type System struct {
	Name      string
	Version   string
	Levels    []string
	LevelsLoc Loc
	Actors    []Actor
	Terms     []Term
	Resources []Resource
	Policies  []Policy
	Domains   []*Domain // in source order, nested ones after their parent
	Exports   []Export
	Loc       Loc
}

// Domain returns the named domain, or nil.
func (s *System) Domain(name string) *Domain {
	for _, d := range s.Domains {
		if d.Name == name {
			return d
		}
	}
	return nil
}

// Term returns the named term, or nil.
func (s *System) Term(name string) *Term {
	for i := range s.Terms {
		if s.Terms[i].Name == name {
			return &s.Terms[i]
		}
	}
	return nil
}

// Resource returns the named resource, or nil.
func (s *System) Resource(name string) *Resource {
	for i := range s.Resources {
		if s.Resources[i].Name == name {
			return &s.Resources[i]
		}
	}
	return nil
}

// LevelIndex returns the position of a level, lowest first, or -1.
func (s *System) LevelIndex(level string) int {
	for i, l := range s.Levels {
		if l == level {
			return i
		}
	}
	return -1
}

// Feature is one thing the system must do.
type Feature struct {
	Name    string
	In      Ref
	Touches []Ref
	Needs   []Ref
	Calls   []Ref
	// Implements names operations of the feature's own domain, written
	// without the domain: "place" for rules.place.
	Implements []Ref
	Intent     string
	Accepts    []Rule
	Quality    []Rule
	Frozen     []Ref
	Parked     bool   // commented out with a slashdash
	Target     string // the target that adds it, or "" for the map
	Loc        Loc
}

// ImplementedOps returns the operations the feature implements as
// domain.op, in the order written.
func (f *Feature) ImplementedOps() []string {
	var out []string
	for _, r := range f.Implements {
		out = append(out, f.In.Name+"."+r.Name)
	}
	return out
}

// Rules returns the feature's accept and quality rules.
func (f *Feature) Rules() []Rule {
	return append(append([]Rule{}, f.Accepts...), f.Quality...)
}

// Map is an intent map: one system and its features.
type Map struct {
	Dir      string
	Files    []string
	System   *System
	Features []*Feature // in source order, parked ones included
	Draft    *Loc       // where a draft marker is, if any
}

// Feature returns the named feature, parked or not, or nil.
func (m *Map) Feature(name string) *Feature {
	for _, f := range m.Features {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// Placement says where a domain lives in a target.
type Placement struct {
	Domain Ref
	Path   string
	Unit   string // the target unit, for a target of several units
}

// Require is a target's requirement on another system.
type Require struct {
	System  Ref
	Target  string
	Version string
	Public  bool
}

// Bind says what an outside resource is on a platform.
type Bind struct {
	Resource Ref
	To       string
}

// Crossing is a uses line that crosses target units.
type Crossing struct {
	From, To  Ref
	Transport string
	Loc       Loc
}

// TargetUnit is one part of a target with its own language.
type TargetUnit struct {
	Name     string
	Language string
	Runtime  string
	Loc      Loc
}

// Target is a target profile: the platform for one system.
type Target struct {
	Name          string
	File          string
	Language      string
	Standard      string
	Runtime       string
	Constraints   []string
	Placements    []Placement
	TermsPath     string
	BoundaryCheck string
	Features      []*Feature
	Requires      []Require
	Binds         []Bind
	Units         []TargetUnit
	Crossings     []Crossing
	Loc           Loc
}

// Path returns where a domain lives in the target, or "".
func (t *Target) Path(domain string) string {
	for _, p := range t.Placements {
		if p.Domain.Name == domain {
			return p.Path
		}
	}
	return ""
}

// AtlasSystem is one system an atlas lists.
type AtlasSystem struct {
	Name     string
	At       string
	Parent   string
	Requires []Ref
	Loc      Loc
}

// Atlas lists the systems of a project and which may require which.
type Atlas struct {
	Name    string
	File    string
	Systems []*AtlasSystem
	Loc     Loc
}

// System returns the named system of the atlas, or nil.
func (a *Atlas) System(name string) *AtlasSystem {
	for _, s := range a.Systems {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// SplitCall splits "domain.op" into its two halves.
func SplitCall(s string) (domain, op string, ok bool) {
	i := strings.LastIndexByte(s, '.')
	if i <= 0 || i == len(s)-1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}
