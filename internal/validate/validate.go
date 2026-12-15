// Package validate checks Forma's sources against the rules of the intent
// map: anything the map does not declare is forbidden.
package validate

import (
	"fmt"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/intent"
)

// Sources is what one validation run reads: one map, its targets, and the
// atlas with the maps of the systems it lists, when there is one.
type Sources struct {
	Map     *intent.Map
	Targets []*intent.Target
	Atlas   *intent.Atlas
	// Others holds the maps of other systems, by system name, for calls
	// and requires lines that reach into them.
	Others map[string]*intent.Map
}

type checker struct {
	src      Sources
	problems []intent.Problem
	reported map[string]bool // problems the implementer check made, by key
}

func (c *checker) add(loc intent.Loc, sev intent.Severity, code, format string, args ...any) {
	c.problems = append(c.problems, intent.Problem{Loc: loc, Severity: sev, Code: code, Msg: fmt.Sprintf(format, args...)})
}

// Check validates the sources and returns every problem found, sorted by
// file, line and column.
func Check(src Sources) []intent.Problem {
	c := &checker{src: src}
	if m := src.Map; m != nil && m.System != nil {
		c.system(m.System)
		c.ids()
		active := c.activeFeatures(nil)
		for _, f := range active {
			c.feature(f, nil)
		}
		c.featureGraph(nil)
		c.implementers(nil)
		c.resources()
		if m.Draft != nil {
			c.add(*m.Draft, intent.Warning, "draft", "the map is a draft: forma project refuses it until a person removes this line")
		}
		for _, t := range src.Targets {
			c.target(t)
		}
	}
	if src.Atlas != nil {
		c.atlas(src.Atlas)
	}
	Sort(c.problems)
	return c.problems
}

// Sort orders problems by file, line and column.
func Sort(ps []intent.Problem) {
	sort.SliceStable(ps, func(i, j int) bool {
		a, b := ps[i].Loc, ps[j].Loc
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
}

// HasErrors reports whether any problem is an error.
func HasErrors(ps []intent.Problem) bool {
	for _, p := range ps {
		if p.Severity == intent.Error {
			return true
		}
	}
	return false
}

func (c *checker) system(s *intent.System) {
	seen := map[string]intent.Loc{}
	unique := func(kind, name string, loc intent.Loc) {
		if name == "" {
			return
		}
		key := kind + ":" + name
		if first, ok := seen[key]; ok {
			c.add(loc, intent.Error, "duplicate-name", "%s %q is already declared at %s", kind, name, first)
			return
		}
		seen[key] = loc
	}
	for _, d := range s.Domains {
		unique("domain", d.Name, d.Loc)
	}
	for _, t := range s.Terms {
		unique("term", t.Name, t.Loc)
	}
	for _, r := range s.Resources {
		unique("resource", r.Name, r.Loc)
	}
	for _, p := range s.Policies {
		unique("policy", p.Name, p.Loc)
		if len(p.Applies) == 0 {
			c.add(p.Loc, intent.Error, "policy-applies", "policy %q needs applies=\"all\" or the domains it applies to", p.Name)
		}
		for _, a := range p.Applies {
			if a.Name != "all" && s.Domain(a.Name) == nil {
				c.add(a.Loc, intent.Error, "unknown-domain", "policy %q applies to %q, which is not a declared domain", p.Name, a.Name)
			}
		}
		for _, r := range p.Rules {
			if len(r.Given)+len(r.When)+len(r.Then) > 0 {
				c.add(r.Loc, intent.Error, "unknown-node", "a policy line takes no given, when or then")
			}
		}
	}
	for _, a := range s.Actors {
		if a.Enters.Name == "" {
			c.add(a.Loc, intent.Error, "actor-entry", "actor %q needs enters=, the one domain it comes in through", a.Name)
		} else if s.Domain(a.Enters.Name) == nil {
			c.add(a.Enters.Loc, intent.Error, "unknown-domain", "actor %q enters %q, which is not a declared domain", a.Name, a.Enters.Name)
		}
	}
	entries := map[string][]string{}
	for _, a := range s.Actors {
		entries[a.Enters.Name] = append(entries[a.Enters.Name], a.Name)
	}
	ifaces := map[string]intent.Loc{}
	for _, d := range s.Domains {
		switch {
		case len(s.Levels) == 0 && d.Level != "":
			c.add(d.LevelLoc, intent.Error, "unknown-level", "domain %q has level %q, but the system declares no levels", d.Name, d.Level)
		case len(s.Levels) > 0 && d.Level == "":
			c.add(d.Loc, intent.Error, "unknown-level", "domain %q needs a level, one of: %s", d.Name, strings.Join(s.Levels, ", "))
		case len(s.Levels) > 0 && s.LevelIndex(d.Level) < 0:
			c.add(d.LevelLoc, intent.Error, "unknown-level", "domain %q has level %q, which is not one of: %s", d.Name, d.Level, strings.Join(s.Levels, ", "))
		}
		switch d.Entry {
		case "", "serial":
			if names := entries[d.Name]; len(names) > 1 {
				c.add(d.Loc, intent.Warning, "serial-entry", "domain %q handles one request at a time, and %d actors enter it (%s): the target must say how requests queue", d.Name, len(names), strings.Join(names, ", "))
			}
		case "concurrent":
		default:
			c.add(d.Loc, intent.Error, "entry", "domain %q has entry=%q; it is serial or concurrent", d.Name, d.Entry)
		}
		for _, u := range d.Uses {
			used := s.Domain(u.Name)
			switch {
			case used == nil:
				c.add(u.Loc, intent.Error, "unknown-domain", "domain %q uses %q, which is not a declared domain", d.Name, u.Name)
			case used == d:
				c.add(u.Loc, intent.Error, "self-uses", "domain %q uses itself", d.Name)
			case s.LevelIndex(used.Level) > s.LevelIndex(d.Level) && s.LevelIndex(d.Level) >= 0:
				c.add(u.Loc, intent.Error, "upward-uses", "domain %q (level %s) uses %q (level %s): a lower level may never use a higher one", d.Name, d.Level, used.Name, used.Level)
			}
		}
		for _, it := range d.Interfaces {
			if first, ok := ifaces[it.Name]; ok {
				c.add(it.Loc, intent.Error, "duplicate-name", "interface %q is already declared at %s", it.Name, first)
			}
			ifaces[it.Name] = it.Loc
			ops := map[string]bool{}
			for _, op := range it.Ops {
				if ops[op.Name] {
					c.add(op.Loc, intent.Error, "duplicate-name", "operation %q is declared twice in %s", op.Name, it.Name)
				}
				ops[op.Name] = true
				for _, t := range append(append([]intent.Ref{}, op.Takes...), op.Gives...) {
					if s.Term(t.Name) == nil {
						c.add(t.Loc, intent.Error, "undeclared-term", "operation %s.%s mentions %q, which is not a declared term", d.Name, op.Name, t.Name)
					}
				}
			}
		}
		for _, r := range d.Quality {
			c.quality(r)
		}
	}
	c.domainCycles(s)
	for _, e := range s.Exports {
		switch e.Kind {
		case "op":
			dom, op, ok := intent.SplitCall(e.Name)
			if !ok || s.Domain(dom) == nil || !s.Domain(dom).HasOp(op) {
				c.add(e.Loc, intent.Error, "unknown-operation", "export %q is not an operation a domain exposes", e.Name)
			}
		case "term":
			if s.Term(e.Name) == nil {
				c.add(e.Loc, intent.Error, "undeclared-term", "export %q is not a term the system owns", e.Name)
			}
		}
	}
}

func (c *checker) quality(r intent.Rule) {
	if r.Measure == "" || r.Limit == "" {
		c.add(r.Loc, intent.Error, "quality-incomplete", "a quality requirement needs both measure= and limit=; one that cannot be measured is a policy")
	}
}

// ids checks that every rule carries an id and that no id is used twice,
// across the map and its targets. Parked features keep their ids.
func (c *checker) ids() {
	seen := map[string]intent.Loc{}
	check := func(r intent.Rule) {
		if r.ID == "" {
			c.add(r.Loc, intent.Error, "missing-id", "this %s rule has no id; forma fmt assigns one", r.Kind)
			return
		}
		if first, ok := seen[r.ID]; ok {
			c.add(r.IDLoc, intent.Error, "duplicate-id", "id %q is already used at %s", r.ID, first)
			return
		}
		seen[r.ID] = r.IDLoc
	}
	s := c.src.Map.System
	for _, d := range s.Domains {
		for _, r := range d.Invariants {
			check(r)
		}
		for _, r := range d.Quality {
			check(r)
		}
	}
	for _, p := range s.Policies {
		for _, r := range p.Rules {
			check(r)
		}
	}
	for _, f := range c.allFeatures() {
		for _, r := range f.Rules() {
			check(r)
		}
	}
}

// allFeatures returns the map's features and every target's, parked
// ones included.
func (c *checker) allFeatures() []*intent.Feature {
	out := append([]*intent.Feature{}, c.src.Map.Features...)
	for _, t := range c.src.Targets {
		out = append(out, t.Features...)
	}
	return out
}

// activeFeatures returns the map's active features, and the target's if
// one is given.
func (c *checker) activeFeatures(t *intent.Target) []*intent.Feature {
	var out []*intent.Feature
	for _, f := range c.src.Map.Features {
		if !f.Parked {
			out = append(out, f)
		}
	}
	if t != nil {
		for _, f := range t.Features {
			if !f.Parked {
				out = append(out, f)
			}
		}
	}
	return out
}

// lookupFeature finds a feature by name in the map and the target.
func (c *checker) lookupFeature(name string, t *intent.Target) *intent.Feature {
	if f := c.src.Map.Feature(name); f != nil {
		return f
	}
	if t != nil {
		for _, f := range t.Features {
			if f.Name == name {
				return f
			}
		}
	}
	return nil
}

func (c *checker) feature(f *intent.Feature, t *intent.Target) {
	s := c.src.Map.System
	owner := s.Domain(f.In.Name)
	if f.In.Name != "" && owner == nil {
		if t != nil {
			c.add(f.In.Loc, intent.Error, "target-adds-domain", "target %q puts feature %q in %q, which the map does not declare: a target may not add domains", t.Name, f.Name, f.In.Name)
		} else {
			c.add(f.In.Loc, intent.Error, "unknown-domain", "feature %q is in %q, which is not a declared domain", f.Name, f.In.Name)
		}
	}
	touched := map[string]bool{f.In.Name: true}
	for _, d := range f.Touches {
		touched[d.Name] = true
		switch {
		case s.Domain(d.Name) == nil:
			c.add(d.Loc, intent.Error, "unknown-domain", "feature %q touches %q, which is not a declared domain", f.Name, d.Name)
		case owner != nil && !reaches(s, owner.Name, d.Name):
			c.add(d.Loc, intent.Error, "undeclared-uses", "feature %q in %q touches %q, and no uses lines connect the two", f.Name, owner.Name, d.Name)
		}
	}
	for _, r := range f.Rules() {
		if r.At != "" && !touched[r.At] {
			c.add(r.Loc, intent.Error, "rule-at", "rule %s is at %q, which is neither the feature's domain nor one it touches", r.ID, r.At)
		}
		if r.Kind == "accept" && r.Priority != "" && r.Priority != "must" && r.Priority != "should" {
			c.add(r.Loc, intent.Error, "priority", "rule %s has priority %q; it is must or should", r.ID, r.Priority)
		}
		if r.Kind == "quality" {
			c.quality(r)
		}
	}
	for _, call := range f.Calls {
		c.call(f, owner, call, t)
	}
	for _, imp := range f.Implements {
		if owner != nil && !owner.HasOp(imp.Name) {
			c.add(imp.Loc, intent.Error, "unknown-operation", "feature %q implements %q, but its domain %q exposes no operation %q", f.Name, imp.Name, owner.Name, imp.Name)
		}
	}
	for _, fr := range f.Frozen {
		found := false
		for _, d := range s.Domains {
			for _, it := range d.Interfaces {
				found = found || it.Name == fr.Name
			}
		}
		if !found {
			c.add(fr.Loc, intent.Error, "unknown-interface", "feature %q freezes %q, which is not an interface a domain exposes", f.Name, fr.Name)
		}
	}
}

// implementers checks, for the map's features and one target's (none when t
// is nil), that each operation has at most one implementer, and warns about
// a call into a domain that has features, the caller's own included, when no
// feature implements the operation: the partition then makes a caller in
// another domain need every feature unit of that domain.
func (c *checker) implementers(t *intent.Target) {
	s := c.src.Map.System
	active := c.activeFeatures(t)
	hasFeature := map[string]bool{}
	by := map[string]*intent.Feature{} // domain.op -> its implementer
	report := func(loc intent.Loc, sev intent.Severity, code, format string, args ...any) {
		msg := fmt.Sprintf(format, args...)
		key := fmt.Sprintf("%s|%s|%s", loc, code, msg)
		if c.reported == nil {
			c.reported = map[string]bool{}
		}
		if c.reported[key] {
			return
		}
		c.reported[key] = true
		c.add(loc, sev, code, "%s", msg)
	}
	for _, f := range active {
		hasFeature[f.In.Name] = true
		owner := s.Domain(f.In.Name)
		if owner == nil {
			continue
		}
		for _, imp := range f.Implements {
			if !owner.HasOp(imp.Name) {
				continue // reported by feature
			}
			op := owner.Name + "." + imp.Name
			if first := by[op]; first != nil && first != f {
				report(imp.Loc, intent.Error, "duplicate-implementer", "feature %q implements %s, which feature %q already implements at %s", f.Name, op, first.Name, first.Loc)
				continue
			}
			by[op] = f
		}
	}
	for _, f := range active {
		for _, call := range f.Calls {
			dom, op, ok := intent.SplitCall(call.Name)
			d := s.Domain(dom)
			if !ok || d == nil || !d.HasOp(op) || !hasFeature[dom] {
				continue
			}
			if by[call.Name] == nil {
				report(call.Loc, intent.Warning, "unimplemented-operation", "feature %q calls %s, and no feature implements it: a unit that calls it needs every feature unit of %q until one says implements %q", f.Name, call.Name, dom, op)
			}
		}
	}
}

// reaches reports whether domain from reaches domain to through uses lines.
func reaches(s *intent.System, from, to string) bool {
	seen := map[string]bool{}
	var walk func(string) bool
	walk = func(name string) bool {
		if name == to {
			return true
		}
		if seen[name] {
			return false
		}
		seen[name] = true
		d := s.Domain(name)
		if d == nil {
			return false
		}
		for _, u := range d.Uses {
			if walk(u.Name) {
				return true
			}
		}
		return false
	}
	return walk(from)
}

func (c *checker) call(f *intent.Feature, owner *intent.Domain, call intent.Ref, t *intent.Target) {
	s := c.src.Map.System
	dom, op, ok := intent.SplitCall(call.Name)
	if !ok {
		c.add(call.Loc, intent.Error, "unknown-operation", "feature %q calls %q; a call is written domain.operation", f.Name, call.Name)
		return
	}
	d := s.Domain(dom)
	if d == nil {
		c.systemCall(f, call, dom, op, t)
		return
	}
	if !d.HasOp(op) {
		c.add(call.Loc, intent.Error, "unknown-operation", "feature %q calls %s, but %q exposes no operation %q", f.Name, call.Name, dom, op)
		return
	}
	if owner != nil && owner.Name != dom && !owner.UsesDomain(dom) {
		c.add(call.Loc, intent.Error, "undeclared-uses", "feature %q in %q calls %s, and %q has no uses line for %q", f.Name, owner.Name, call.Name, owner.Name, dom)
	}
}

// systemCall checks a call into another system, written system.name. It
// must be required by the target and exported by that system.
func (c *checker) systemCall(f *intent.Feature, call intent.Ref, system, op string, t *intent.Target) {
	var req *intent.Require
	if t != nil {
		for i := range t.Requires {
			if t.Requires[i].System.Name == system {
				req = &t.Requires[i]
			}
		}
	}
	if req == nil {
		c.add(call.Loc, intent.Error, "unknown-operation", "feature %q calls %s, but %q is neither a declared domain nor a system its target requires", f.Name, call.Name, system)
		return
	}
	other := c.src.Others[system]
	if other == nil || other.System == nil {
		c.add(call.Loc, intent.Warning, "unchecked-call", "feature %q calls %s in system %q, whose map was not given, so the call is not checked; validate with the atlas", f.Name, call.Name, system)
		return
	}
	for _, e := range other.System.Exports {
		if e.Kind != "op" {
			continue
		}
		name := e.As
		if name == "" {
			_, name, _ = intent.SplitCall(e.Name)
		}
		if name == op {
			return
		}
	}
	c.add(call.Loc, intent.Error, "not-exported", "feature %q calls %s, which system %q does not export", f.Name, call.Name, system)
}

// featureGraph checks needs lines: each points at an active feature, and
// they form no cycle.
func (c *checker) featureGraph(t *intent.Target) {
	active := c.activeFeatures(t)
	for _, f := range active {
		for _, n := range f.Needs {
			dep := c.lookupFeature(n.Name, t)
			switch {
			case dep == nil:
				c.add(n.Loc, intent.Error, "missing-feature", "feature %q needs %q, which is not a feature", f.Name, n.Name)
			case dep.Parked:
				c.add(n.Loc, intent.Error, "needs-parked", "feature %q needs %q, which is parked at %s", f.Name, n.Name, dep.Loc)
			}
		}
	}
	// Cycles, by depth-first search over active features.
	state := map[string]int{}
	byName := map[string]*intent.Feature{}
	for _, f := range active {
		byName[f.Name] = f
	}
	var visit func(f *intent.Feature, path []string)
	visit = func(f *intent.Feature, path []string) {
		state[f.Name] = 1
		for _, n := range f.Needs {
			dep := byName[n.Name]
			if dep == nil {
				continue
			}
			switch state[dep.Name] {
			case 0:
				visit(dep, append(path, dep.Name))
			case 1:
				c.add(n.Loc, intent.Error, "needs-cycle", "feature %q needs %q, which closes a cycle: %s", f.Name, n.Name, strings.Join(append(path, dep.Name), " -> "))
			}
		}
		state[f.Name] = 2
	}
	for _, f := range active {
		if state[f.Name] == 0 {
			visit(f, []string{f.Name})
		}
	}
}

func (c *checker) resources() {
	s := c.src.Map.System
	used := map[string]bool{}
	for _, d := range s.Domains {
		for _, r := range d.Depends {
			used[r.Name] = true
			if s.Resource(r.Name) == nil {
				c.add(r.Loc, intent.Error, "unknown-resource", "domain %q depends on %q, which is not a declared resource", d.Name, r.Name)
			}
		}
	}
	for _, r := range s.Resources {
		if !used[r.Name] {
			c.add(r.Loc, intent.Error, "unused-resource", "resource %q has no depends line in any domain", r.Name)
		}
	}
}

func (c *checker) target(t *intent.Target) {
	s := c.src.Map.System
	placed := map[string]intent.Loc{}
	for _, p := range t.Placements {
		if s.Domain(p.Domain.Name) == nil {
			c.add(p.Domain.Loc, intent.Error, "target-adds-domain", "target %q places %q, which the map does not declare: a target may not add domains", t.Name, p.Domain.Name)
			continue
		}
		if first, ok := placed[p.Domain.Name]; ok {
			c.add(p.Domain.Loc, intent.Error, "duplicate-name", "target %q places %q twice; first at %s", t.Name, p.Domain.Name, first)
		}
		placed[p.Domain.Name] = p.Domain.Loc
		if p.Path == "" {
			c.add(p.Domain.Loc, intent.Error, "missing-path", "target %q places %q with no path=", t.Name, p.Domain.Name)
		}
	}
	for _, d := range s.Domains {
		if _, ok := placed[d.Name]; !ok && d.Parent == "" {
			c.add(t.Loc, intent.Error, "unplaced-domain", "target %q does not say where domain %q lives", t.Name, d.Name)
		}
	}
	if t.Language == "" && len(t.Units) == 0 {
		c.add(t.Loc, intent.Error, "missing-language", "target %q names no language", t.Name)
	}
	for _, f := range t.Features {
		if c.src.Map.Feature(f.Name) != nil {
			c.add(f.Loc, intent.Error, "duplicate-name", "target %q declares feature %q, which the map already declares", t.Name, f.Name)
		}
		if !f.Parked {
			c.feature(f, t)
		}
	}
	c.implementers(t)
	// needs lines inside the target, which may point at map features.
	before := len(c.problems)
	c.featureGraph(t)
	// The map's own needs were checked already; keep only target findings.
	kept := c.problems[:before]
	for _, p := range c.problems[before:] {
		if p.Loc.File == t.File {
			kept = append(kept, p)
		}
	}
	c.problems = kept
	for _, b := range t.Binds {
		if s.Resource(b.Resource.Name) == nil {
			c.add(b.Resource.Loc, intent.Error, "unknown-resource", "target %q binds %q, which is not a declared resource", t.Name, b.Resource.Name)
		}
	}
	for _, x := range t.Crossings {
		for _, r := range []intent.Ref{x.From, x.To} {
			if s.Domain(r.Name) == nil {
				c.add(r.Loc, intent.Error, "target-adds-domain", "target %q has a crossing at %q, which the map does not declare", t.Name, r.Name)
			}
		}
		if from := s.Domain(x.From.Name); from != nil && !from.UsesDomain(x.To.Name) {
			c.add(x.Loc, intent.Error, "undeclared-uses", "target %q has a crossing from %q to %q, and the map has no such uses line: a target may not add interactions", t.Name, x.From.Name, x.To.Name)
		}
	}
	for _, r := range t.Requires {
		c.requires(t, r)
	}
}

func (c *checker) requires(t *intent.Target, r intent.Require) {
	a := c.src.Atlas
	if a == nil {
		c.add(r.System.Loc, intent.Warning, "unchecked-requires", "target %q requires system %q, and no atlas was given to declare it", t.Name, r.System.Name)
		return
	}
	self := a.System(c.src.Map.System.Name)
	if a.System(r.System.Name) == nil {
		c.add(r.System.Loc, intent.Error, "undeclared-requires", "target %q requires %q, which the atlas does not list", t.Name, r.System.Name)
		return
	}
	if self == nil {
		c.add(r.System.Loc, intent.Error, "undeclared-requires", "the atlas does not list system %q", c.src.Map.System.Name)
		return
	}
	for _, req := range self.Requires {
		if req.Name == r.System.Name {
			return
		}
	}
	c.add(r.System.Loc, intent.Error, "undeclared-requires", "target %q requires %q, and the atlas has no requires line for it in %q", t.Name, r.System.Name, self.Name)
}

func (c *checker) atlas(a *intent.Atlas) {
	seen := map[string]intent.Loc{}
	for _, s := range a.Systems {
		if first, ok := seen[s.Name]; ok {
			c.add(s.Loc, intent.Error, "duplicate-name", "system %q is already listed at %s", s.Name, first)
		}
		seen[s.Name] = s.Loc
		if s.At == "" {
			c.add(s.Loc, intent.Error, "missing-path", "system %q needs at=, the folder it lives in", s.Name)
		}
	}
	for _, s := range a.Systems {
		for _, r := range s.Requires {
			if a.System(r.Name) == nil {
				c.add(r.Loc, intent.Error, "unknown-system", "system %q requires %q, which the atlas does not list", s.Name, r.Name)
			}
			if r.Name == s.Name {
				c.add(r.Loc, intent.Error, "self-uses", "system %q requires itself", s.Name)
			}
		}
	}
}

// domainCycles reports uses lines that close a cycle between domains. A
// cycle across levels is already an upward use; this finds the rest.
func (c *checker) domainCycles(s *intent.System) {
	state := map[string]int{}
	var visit func(d *intent.Domain, path []string)
	visit = func(d *intent.Domain, path []string) {
		state[d.Name] = 1
		for _, u := range d.Uses {
			next := s.Domain(u.Name)
			if next == nil || next == d {
				continue
			}
			switch state[next.Name] {
			case 0:
				visit(next, append(path, next.Name))
			case 1:
				if sameLevel(s, path, next.Name) {
					c.add(u.Loc, intent.Error, "uses-cycle", "domain %q uses %q, which closes a cycle: %s", d.Name, u.Name, strings.Join(append(path, next.Name), " -> "))
				}
			}
		}
		state[d.Name] = 2
	}
	for _, d := range s.Domains {
		if state[d.Name] == 0 {
			visit(d, []string{d.Name})
		}
	}
}

// sameLevel reports whether every domain of the cycle that starts at
// start in path is on one level. A cycle that is not has an upward use,
// which is reported as such.
func sameLevel(s *intent.System, path []string, start string) bool {
	level, in := "", false
	for _, name := range path {
		in = in || name == start
		if !in {
			continue
		}
		d := s.Domain(name)
		if level == "" {
			level = d.Level
		} else if d.Level != level {
			return false
		}
	}
	return true
}
