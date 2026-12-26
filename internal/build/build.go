// Package build is what Forma tells a builder of a graph's units, and reads of
// what one built. A builder commits each unit it built to a branch; the
// commit's trailers are the only record of what was built.
package build

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"

	"github.com/locusipse/forma/internal/arch"
	"github.com/locusipse/forma/internal/store"
	"github.com/locusipse/forma/internal/units"
)

// A Unit is one unit of a graph as a builder sees it.
type Unit struct {
	Unit       string   `json:"unit"`
	ID         string   `json:"id"`
	Key        string   `json:"key"`        // changes when the unit must be built again
	Repository string   `json:"repository"` // "" when the graph does not say
	Path       string   `json:"path"`
	Language   string   `json:"language"`
	Waits      []string `json:"waits"` // the units it requires: it is not built unless they are
	// The units whose code its evals are about, beside its own: all it requires,
	// and those a feature it judges lands on.
	Covers []string `json:"covers"`
	Evals  []Eval   `json:"evals"`
	// Accept lines of a feature it lands on that are another unit's. A build of
	// this unit runs one when all else the feature lands on is built already.
	Shared []Eval `json:"shared"`
}

// Why an accept line of a feature whose units are in more than one repository
// is not run.
const apartWhy = "it is about units in more than one repository, and no build has their code in one place"

// All reads every unit of a graph, in the order of the plan. places may be
// nil; with one repository, a unit that is not placed is in it.
//
// Each eval belongs to one unit. An accept line of a feature that lands on
// several belongs to the last of them in the plan, and can be run only when
// the others are built: see Eval.Needs. One whose units are in more than one
// repository is not run, and its eval says why.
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
	for _, list := range plan.Waves {
		for _, p := range list {
			u := &Unit{Unit: p.Unit, ID: p.ID, Waits: p.Waits, Covers: []string{}, Evals: []Eval{}, Shared: []Eval{}}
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
				own.Method, own.Commands, own.Why = NotRun, [][]string{}, apartWhy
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
