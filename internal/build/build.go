// Package build is what forma build does without a model: which units of a
// graph to build and in what order, how their evals are settled, and the
// branch a unit that passes is committed to. A commit's trailers are the only
// record of what was built.
package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// A Unit is one unit of a graph as a build sees it.
type Unit struct {
	Unit       string   `json:"unit"`
	ID         string   `json:"id"`
	Key        string   `json:"key"`        // changes when the unit must be built again
	Repository string   `json:"repository"` // "" when the graph does not say
	Path       string   `json:"path"`
	Language   string   `json:"language"`
	Wave       int      `json:"-"`     // its wave in the plan, from 0
	Waits      []string `json:"waits"` // the units it requires: it is not built unless they are
	After      []string `json:"after"` // units it is built after and does not depend on
	Evals      []Eval   `json:"evals"`
	// The units whose code its evals are about, beside its own: all it requires,
	// and those a feature it judges lands on.
	Covers []string `json:"covers"`
	// Accept lines of a feature it lands on that are another unit's. A build of
	// this unit runs one when all else the feature lands on is built already.
	Shared []Eval `json:"shared"`
}

// Apart is why an accept line of a feature whose units are in more than one
// repository is not run.
const Apart = "it is about units in more than one repository, and no build has their code in one place"

// Within reports whether a file is at a placed path or under it. Letter case is
// not told apart, as some file systems do not.
func Within(file, path string) bool {
	return len(file) >= len(path) && strings.EqualFold(file[:len(path)], path) && (len(file) == len(path) || file[len(path)] == '/')
}

// Owns reports whether a file of u's repository is at or under the path of u,
// with no other unit placed closer above it. Units placed at the same path both
// own what is there. A unit placed at the repository's root owns nothing.
func Owns(all []*Unit, u *Unit, file string) bool {
	return u.Path != "" && Within(file, u.Path) && !slices.ContainsFunc(all, func(w *Unit) bool {
		return w.Repository == u.Repository && len(w.Path) > len(u.Path) && Within(file, w.Path)
	})
}

// Hidden reports of a file of u's repository whether it is the code of a unit
// that u requires or is judged with, and not u's own.
func Hidden(all []*Unit, u *Unit) func(file string) bool {
	return func(file string) bool {
		return !Owns(all, u, file) && slices.ContainsFunc(all, func(w *Unit) bool {
			return w.Repository == u.Repository && slices.Contains(u.Covers, w.Unit) && Owns(all, w, file)
		})
	}
}

// All reads every unit of a graph, in the order of the plan. places may be
// nil; with one repository, a unit that is not placed is in it.
//
// Each eval belongs to one unit. An accept line of a feature that lands on
// several belongs to the last of them in the plan, and can be run only when
// the others are built: see Eval.Needs. One whose units are in more than one
// repository is not run: see Apart.
func All(snap store.Snapshot, set *units.Set, places *arch.Placement, repositories []string) ([]*Unit, error) {
	plan, err := set.Plan(snap.Built)
	if err != nil {
		return nil, err
	}
	doc, err := store.NewEvalsDoc(snap)
	if err != nil {
		return nil, err
	}
	var all []*Unit
	byName, byID := map[string]*Unit{}, map[string]*Unit{}
	for wave, list := range plan.Waves {
		for _, p := range list {
			u := &Unit{Unit: p.Unit, ID: p.ID, Wave: wave, Waits: p.Waits, After: []string{}, Covers: []string{}, Evals: []Eval{}, Shared: []Eval{}}
			if len(repositories) == 1 {
				u.Repository = repositories[0]
			}
			if places != nil {
				for _, at := range places.Places {
					if at.Node.ID == u.ID {
						u.Path, u.Language = at.Dir(), at.Language
						if at.Repository != "" {
							u.Repository = at.Repository
						}
					}
				}
			}
			u.Key = key(set.Spec(set.Unit(u.Unit)), u, byName)
			all = append(all, u)
			byName[u.Unit], byID[u.ID] = u, u
		}
	}
	lands := map[string][]*Unit{} // by feature ID, in plan order
	for _, u := range all {
		for _, f := range set.Unit(u.Unit).Features {
			lands[f.Row.ID] = append(lands[f.Row.ID], u)
		}
	}
	for _, e := range doc.Evals {
		owner := byID[e.Node]
		if on := lands[e.Node]; owner == nil && e.Kind == "accept" && len(on) > 0 {
			owner = on[len(on)-1]
		}
		if owner != nil {
			own := classify(e)
			apart := e.Kind == "accept" && slices.ContainsFunc(lands[e.Node], func(u *Unit) bool { return u.Repository != owner.Repository })
			if apart {
				own.Method, own.Commands, own.Why = NotRun, [][]string{}, Apart
			}
			if e.Kind == "accept" {
				for _, u := range lands[e.Node] {
					each := own
					each.Needs = []string{}
					for _, other := range lands[e.Node] {
						if other != u && !apart {
							each.Needs = append(each.Needs, other.Unit)
						}
					}
					if u == owner {
						own.Needs = each.Needs
					} else {
						u.Shared = append(u.Shared, each)
					}
				}
			}
			owner.Evals = append(owner.Evals, own)
			if e.Kind == "accept" && !apart {
				for _, on := range lands[e.Node] {
					if on != owner && !slices.Contains(owner.Covers, on.Unit) {
						owner.Covers = append(owner.Covers, on.Unit)
					}
				}
			}
		}
	}
	for _, u := range all { // in plan order: what u requires is done
		for _, w := range u.Waits {
			for _, c := range append([]string{w}, byName[w].Covers...) {
				if c != u.Unit && !slices.Contains(u.Covers, c) {
					u.Covers = append(u.Covers, c)
				}
			}
		}
	}
	return all, nil
}

// key is made of what the builder of a unit is bound by: its spec without what
// is not decided, where it is placed, and the keys of the units it requires.
// waits holds them already.
func key(spec []byte, u *Unit, waits map[string]*Unit) string {
	text := string(spec)
	if at := strings.Index(text, "\n## Not decided\n"); at >= 0 {
		rest := text[at+1:]
		text = text[:at+1]
		if next := strings.Index(rest, "\n## Requires\n"); next >= 0 {
			text += rest[next+1:]
		}
	}
	parts := []string{text, u.Repository, u.Path, u.Language}
	for _, w := range u.Waits {
		parts = append(parts, w, waits[w].Key)
	}
	b, _ := json.Marshal(parts)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// Cluster is the units of a node and the nodes they are about: the node and all
// under it, and for a feature the units it lands on.
func Cluster(n *arch.Node, set *units.Set) (nodes []*arch.Node, names []string) {
	seen := map[*arch.Node]bool{}
	var walk func(*arch.Node)
	walk = func(c *arch.Node) {
		if seen[c] {
			return
		}
		seen[c] = true
		nodes = append(nodes, c)
		for _, k := range c.Children {
			walk(k)
		}
	}
	walk(n)
	for _, u := range set.Units {
		in := seen[u.Node]
		for _, f := range u.Features {
			in = in || seen[f.Node]
		}
		if in {
			names = append(names, u.Name)
			if !seen[u.Node] {
				seen[u.Node] = true
				nodes = append(nodes, u.Node)
			}
		}
	}
	return nodes, names
}

// Closure is the named units and all they require, in the order of all.
func Closure(all []*Unit, names []string) []*Unit {
	want := map[string]bool{}
	for _, n := range names {
		want[n] = true
	}
	var out []*Unit
	for i := len(all) - 1; i >= 0; i-- {
		if u := all[i]; want[u.Unit] {
			out = append(out, u)
			for _, w := range u.Waits {
				want[w] = true
			}
		}
	}
	slices.Reverse(out)
	return out
}

// Order sets what each unit to build is built after: the last of those a
// feature lands on comes after the others, so that their code is there when
// its accept lines run. todo is in the order of the plan.
func Order(todo []*Unit) {
	at := map[string]int{}
	for i, u := range todo {
		at[u.Unit] = i + 1
	}
	for i, u := range todo {
		for _, e := range slices.Concat(u.Evals, u.Shared) {
			if slices.ContainsFunc(e.Needs, func(n string) bool { return at[n] > i+1 }) {
				continue // another of them is built later
			}
			for _, n := range e.Needs {
				if at[n] > 0 && !slices.Contains(u.After, n) {
					u.After = append(u.After, n)
				}
			}
		}
	}
}

// Waves orders the units to build: each is in the first wave after those of
// the units among them that it waits on or is built after.
func Waves(todo []*Unit) [][]*Unit {
	level := map[string]int{}
	in := map[string]bool{}
	for _, u := range todo {
		in[u.Unit] = true
	}
	out := [][]*Unit{}
	for left := todo; len(left) > 0; {
		var ready, rest []*Unit
		for _, u := range left {
			ok := true
			for _, w := range slices.Concat(u.Waits, u.After) {
				if _, done := level[w]; in[w] && !done {
					ok = false
				}
			}
			if ok {
				ready = append(ready, u)
			} else {
				rest = append(rest, u)
			}
		}
		if len(ready) == 0 { // After only points from a later name to an earlier one of a wave
			panic(fmt.Sprintf("build: no unit of %d is ready", len(left)))
		}
		for _, u := range ready {
			level[u.Unit] = len(out)
		}
		out = append(out, ready)
		left = rest
	}
	return out
}
