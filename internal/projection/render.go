package projection

import (
	"fmt"
	"sort"
	"strings"

	kdl "github.com/locusipse/kdl-go"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
)

// renderer turns one source of a binary slot into Markdown for one unit.
type renderer struct {
	m      *intent.Map
	others map[string]*intent.Map
	t      *intent.Target
	p      *partition.Partition
}

// source renders one from= token. In a checks slot, cases and invariants
// are written as the list of tests that end the work.
func (r *renderer) source(token string, u *partition.Unit, checks bool) string {
	switch token {
	case "unit.path":
		return r.path(u)
	case "unit.needs":
		return r.needs(u)
	case "unit.implements":
		return r.ops("Implements", "the operations this unit provides", u.Implements, u)
	case "unit.calls":
		return r.ops("Calls", "the operations this unit relies on, each built before it, by an earlier unit or by a system this target requires", u.Calls, u)
	case "unit.covers":
		return r.covers(u)
	case "unit.cases":
		if checks {
			return r.caseChecks(u)
		}
		return r.cases(u)
	case "unit.requirements":
		return r.requirements(u)
	case "unit.invariants":
		if checks {
			return r.invariantChecks(u)
		}
		return r.invariants(u)
	case "unit.quality":
		return r.quality(u)
	case "target":
		return r.target()
	case "system.terms":
		return r.terms()
	case "system.policies":
		return r.policies()
	}
	return ""
}

func (r *renderer) path(u *partition.Unit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "- **Path:** `%s` is the only folder this unit may change.\n", u.Path)
	fmt.Fprintf(&b, "- **Domain:** %s", u.Domain)
	if u.Feature != "" {
		fmt.Fprintf(&b, ", for feature %s", u.Feature)
	}
	b.WriteString(".\n")
	if r.t.TermsPath != "" {
		fmt.Fprintf(&b, "- **Shared terms** live in `%s`; use them, and define no copy of your own.\n", r.t.TermsPath)
	}
	if d := r.m.System.Domain(u.Domain); d != nil {
		var uses []string
		for _, x := range d.Uses {
			uses = append(uses, x.Name)
		}
		if len(uses) > 0 {
			fmt.Fprintf(&b, "- **May use** only the domains %s, through their interfaces.\n", strings.Join(uses, ", "))
		} else {
			b.WriteString("- **May use** no other domain.\n")
		}
		var deps []string
		for _, x := range d.Depends {
			deps = append(deps, x.Name)
		}
		if len(deps) > 0 {
			fmt.Fprintf(&b, "- **May touch** only the resources %s.\n", strings.Join(deps, ", "))
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) needs(u *partition.Unit) string {
	if len(u.Needs) == 0 {
		return "- **Built after:** nothing; this unit can be built first."
	}
	return "- **Built after:** " + strings.Join(u.Needs, ", ") + "."
}

func (r *renderer) ops(label, what string, ops []string, u *partition.Unit) string {
	if len(ops) == 0 {
		if label == "Implements" && u.Feature != "" {
			return "- **Implements:** not stated: the map does not yet say which feature provides which operation."
		}
		return fmt.Sprintf("- **%s:** none.", label)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "**%s**, %s:\n\n", label, what)
	for _, call := range ops {
		dom, name, _ := intent.SplitCall(call)
		fmt.Fprintf(&b, "- `%s`", call)
		m := r.m
		if r.m.System.Domain(dom) == nil {
			// a call into another system, by the name it exports
			if other := r.others[dom]; other != nil && other.System != nil {
				for _, e := range other.System.Exports {
					if e.Kind == "op" && exportName(e) == name {
						fmt.Fprintf(&b, ", system %s's %s", dom, e.Name)
						m = other
						dom, name, _ = intent.SplitCall(e.Name)
						break
					}
				}
			}
		}
		if d := m.System.Domain(dom); d != nil {
			for _, it := range d.Interfaces {
				for _, op := range it.Ops {
					if op.Name != name {
						continue
					}
					var parts []string
					if len(op.Takes) > 0 {
						parts = append(parts, "takes "+refs(op.Takes))
					}
					if len(op.Gives) > 0 {
						parts = append(parts, "gives "+refs(op.Gives))
					}
					if len(parts) > 0 {
						fmt.Fprintf(&b, ": %s", strings.Join(parts, "; "))
					}
					if m == r.m && r.frozen(it.Name) {
						fmt.Fprintf(&b, " (interface %s is frozen)", it.Name)
					}
				}
			}
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// exportName is the name another system calls an export by.
func exportName(e intent.Export) string {
	if e.As != "" {
		return e.As
	}
	_, op, _ := intent.SplitCall(e.Name)
	return op
}

func (r *renderer) frozen(iface string) bool {
	all := append([]*intent.Feature{}, r.m.Features...)
	all = append(all, r.t.Features...)
	for _, f := range all {
		if f.Parked {
			continue
		}
		for _, fr := range f.Frozen {
			if fr.Name == iface {
				return true
			}
		}
	}
	return false
}

func refs(rs []intent.Ref) string {
	var out []string
	for _, x := range rs {
		out = append(out, x.Name)
	}
	return strings.Join(out, ", ")
}

func (r *renderer) rule(id string) (intent.Rule, bool) {
	rule, ok := r.p.Rules[id]
	return rule, ok
}

func (r *renderer) covers(u *partition.Unit) string {
	if len(u.Covers) == 0 {
		return "No rule of its own: this unit provides an interface that later units rely on."
	}
	var b strings.Builder
	for _, id := range u.Covers {
		rule, ok := r.rule(id)
		if !ok {
			continue
		}
		switch rule.Kind {
		case "accept":
			pr := rule.Priority
			if pr == "" {
				pr = "must"
			}
			fmt.Fprintf(&b, "- **%s** (%s): %s\n", id, pr, rule.Text)
		case "must", "never":
			fmt.Fprintf(&b, "- **%s** (policy %s, %s): %s\n", id, rule.Owner, rule.Kind, rule.Text)
		case "quality":
			fmt.Fprintf(&b, "- **%s** (quality): %s; measure %s, limit %s\n", id, rule.Text, rule.Measure, rule.Limit)
		}
		for _, g := range rule.Given {
			fmt.Fprintf(&b, "  - given %s\n", g)
		}
		for _, w := range rule.When {
			fmt.Fprintf(&b, "  - when %s\n", w)
		}
		for _, t := range rule.Then {
			fmt.Fprintf(&b, "  - then %s\n", t)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// caseText reads a case node: its name, rule, given, when, then and
// variants.
type caseText struct {
	Name, Rule        string
	Given, When, Then []string
	Variants          []string
}

func readCase(c *kdl.Node) caseText {
	ct := caseText{}
	if a := c.Args(); len(a) > 0 {
		ct.Name = a[0].Str()
	}
	v, _ := c.Prop("rule")
	ct.Rule = v.Str()
	for _, k := range kdl.Active(c.ChildNodes()) {
		text := ""
		if a := k.Args(); len(a) > 0 {
			text = a[0].Str()
		}
		switch k.Name {
		case "given":
			ct.Given = append(ct.Given, text)
		case "when":
			ct.When = append(ct.When, text)
		case "then":
			ct.Then = append(ct.Then, text)
		case "variant":
			var props []string
			for _, e := range k.Entries {
				if e.IsProp && !e.CommentedOut {
					props = append(props, e.Key+"="+valueText(e.Value))
				}
			}
			ct.Variants = append(ct.Variants, strings.TrimSpace(text+" "+strings.Join(props, " ")))
		}
	}
	return ct
}

func valueText(v kdl.Value) string {
	switch v.Kind {
	case kdl.String:
		return fmt.Sprintf("%q", v.Str())
	case kdl.Integer, kdl.Float:
		return v.NumberText()
	case kdl.Bool:
		return fmt.Sprint(v.Bool())
	}
	return "null"
}

func (r *renderer) cases(u *partition.Unit) string {
	if len(u.Cases) == 0 {
		if u.CaseStatus == "none" {
			return ""
		}
		return "_No cases yet: the case writer has not written this unit's cases. Run forma partition after it does._"
	}
	var b strings.Builder
	b.WriteString("**Cases**, each a test named for its rule id:\n\n")
	for _, c := range u.Cases {
		ct := readCase(c)
		fmt.Fprintf(&b, "- **%s**, %s\n", ct.Rule, ct.Name)
		for _, g := range ct.Given {
			fmt.Fprintf(&b, "  - given %s\n", g)
		}
		for _, w := range ct.When {
			fmt.Fprintf(&b, "  - when %s\n", w)
		}
		for _, t := range ct.Then {
			fmt.Fprintf(&b, "  - then %s\n", t)
		}
		for _, v := range ct.Variants {
			fmt.Fprintf(&b, "  - variant %s\n", v)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// requirements renders each rule as a requirement with its cases as
// scenarios, the form OpenSpec's spec deltas take.
func (r *renderer) requirements(u *partition.Unit) string {
	byRule := map[string][]caseText{}
	for _, c := range u.Cases {
		ct := readCase(c)
		byRule[ct.Rule] = append(byRule[ct.Rule], ct)
	}
	var b strings.Builder
	for _, id := range u.Covers {
		rule, ok := r.rule(id)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "### Requirement: %s\n\n", id)
		switch rule.Kind {
		case "quality":
			fmt.Fprintf(&b, "%s: %s stays within %s.\n\n", rule.Text, rule.Measure, rule.Limit)
			continue
		case "must", "never":
			fmt.Fprintf(&b, "Policy %s (%s): %s.\n\n", rule.Owner, rule.Kind, rule.Text)
		default:
			pr := rule.Priority
			if pr == "" {
				pr = "must"
			}
			fmt.Fprintf(&b, "%s (%s).\n\n", rule.Text, pr)
		}
		cases := byRule[id]
		if len(cases) == 0 {
			b.WriteString("#### Scenario: not written yet\n\n_The case writer has not written this rule's cases._\n\n")
		}
		for _, ct := range cases {
			fmt.Fprintf(&b, "#### Scenario: %s\n\n", ct.Name)
			for _, g := range ct.Given {
				fmt.Fprintf(&b, "- **GIVEN** %s\n", g)
			}
			for _, w := range ct.When {
				fmt.Fprintf(&b, "- **WHEN** %s\n", w)
			}
			for _, t := range ct.Then {
				fmt.Fprintf(&b, "- **THEN** %s\n", t)
			}
			for _, v := range ct.Variants {
				fmt.Fprintf(&b, "- **VARIANT** %s\n", v)
			}
			b.WriteString("\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) invariants(u *partition.Unit) string {
	if len(u.Invariants) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("**Invariants**, which hold before and after every case:\n\n")
	for _, id := range u.Invariants {
		rule, _ := r.rule(id)
		fmt.Fprintf(&b, "- **%s**: %s\n", id, rule.Text)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) caseChecks(u *partition.Unit) string {
	var b strings.Builder
	if len(u.Cases) == 0 {
		for _, id := range u.Covers {
			if rule, ok := r.rule(id); ok && rule.Kind != "quality" {
				fmt.Fprintf(&b, "- [ ] `%s`: a test named for this id passes (cases not written yet)\n", id)
			}
		}
		return strings.TrimRight(b.String(), "\n")
	}
	for _, c := range u.Cases {
		ct := readCase(c)
		if len(ct.Variants) == 0 {
			fmt.Fprintf(&b, "- [ ] `%s` %s\n", ct.Rule, ct.Name)
		}
		for _, v := range ct.Variants {
			fmt.Fprintf(&b, "- [ ] `%s` %s, %s\n", ct.Rule, ct.Name, v)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) invariantChecks(u *partition.Unit) string {
	var b strings.Builder
	for _, id := range u.Invariants {
		fmt.Fprintf(&b, "- [ ] `%s` holds before and after every case above\n", id)
	}
	for _, id := range u.Covers {
		if rule, ok := r.rule(id); ok && rule.Kind == "quality" {
			fmt.Fprintf(&b, "- [ ] `%s`: %s stays within %s\n", id, rule.Measure, rule.Limit)
		}
	}
	if u.Path != "" {
		fmt.Fprintf(&b, "- [ ] No file in `%s` reaches a domain or resource the map does not let %s use (forma check)\n", u.Path, u.Domain)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) quality(u *partition.Unit) string {
	var b strings.Builder
	for _, id := range u.Covers {
		if rule, ok := r.rule(id); ok && rule.Kind == "quality" {
			fmt.Fprintf(&b, "- **%s**: %s; measure %s, limit %s\n", id, rule.Text, rule.Measure, rule.Limit)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) target() string {
	t := r.t
	var b strings.Builder
	fmt.Fprintf(&b, "- **Target:** %s\n", t.Name)
	if t.Language != "" {
		fmt.Fprintf(&b, "- **Language:** %s", t.Language)
		if t.Standard != "" {
			fmt.Fprintf(&b, " (%s)", t.Standard)
		}
		b.WriteString("\n")
	}
	if t.Runtime != "" {
		fmt.Fprintf(&b, "- **Runtime:** %s\n", t.Runtime)
	}
	for _, c := range t.Constraints {
		fmt.Fprintf(&b, "- **Constraint:** %s\n", c)
	}
	if t.BoundaryCheck != "" {
		fmt.Fprintf(&b, "- **Boundary check:** %s\n", t.BoundaryCheck)
	}
	for _, bd := range t.Binds {
		fmt.Fprintf(&b, "- **Resource %s** is %s\n", bd.Resource.Name, bd.To)
	}
	for _, u := range t.Units {
		fmt.Fprintf(&b, "- **Part %s:** %s, %s\n", u.Name, u.Language, u.Runtime)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) terms() string {
	var b strings.Builder
	for _, t := range r.m.System.Terms {
		fmt.Fprintf(&b, "- **%s**: %s\n", t.Name, t.Means)
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *renderer) policies() string {
	var b strings.Builder
	for _, p := range r.m.System.Policies {
		var applies []string
		for _, a := range p.Applies {
			applies = append(applies, a.Name)
		}
		fmt.Fprintf(&b, "- **%s**, applies to %s:\n", p.Name, strings.Join(applies, ", "))
		for _, rule := range p.Rules {
			fmt.Fprintf(&b, "  - **%s** (%s): %s\n", rule.ID, rule.Kind, rule.Text)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// overflow renders what a unit carries that no slot of the shape draws
// from.
func (r *renderer) overflow(u *partition.Unit, drawn map[string]bool) string {
	var parts []string
	if !drawn["unit.needs"] {
		parts = append(parts, r.needs(u))
	}
	if !drawn["unit.quality"] && !drawn["unit.covers"] {
		if q := r.quality(u); q != "" {
			parts = append(parts, q)
		}
	}
	return strings.Join(parts, "\n")
}

func sortedKeys(m map[string]string) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
