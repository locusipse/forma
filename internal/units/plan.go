package units

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// PlanVersion is the version of the plan file's form.
const PlanVersion = 1

// A Plan is the order the units are built in. Units in one wave have no
// path of requires lines between them and may be built at the same time; a
// unit's wave is after every wave of the units it waits on.
type Plan struct {
	Forma   string       `json:"forma"`
	Version int          `json:"version"`
	Graph   string       `json:"graph"` // the hash of the graph files it was made from
	Waves   [][]PlanUnit `json:"waves"`
}

// A PlanUnit is one unit of the plan.
type PlanUnit struct {
	Unit    string       `json:"unit"`
	ID      string       `json:"id"`
	Spec    string       `json:"spec"`
	Waits   []string     `json:"waits"`
	Changes []PlanChange `json:"changes"`
}

// A PlanChange is a feature's change to a unit.
type PlanChange struct {
	Feature string `json:"feature"`
	ID      string `json:"id"`
}

// A CycleError says which units require each other in a ring.
type CycleError struct {
	Units []string // the first unit is repeated at the end
}

func (e *CycleError) Error() string {
	return "the units require each other in a cycle: " + strings.Join(e.Units, " -> ")
}

// Plan orders the units along their requires lines: wave one holds the units
// that require no unit, and each later wave the units whose requirements are
// all in earlier waves. A wave is in the order of the units' names, so the
// plan is the same for the same graph. A cycle among the units refuses it.
func (s *Set) Plan(graphHash string) (Plan, error) {
	p := Plan{Forma: "plan", Version: PlanVersion, Graph: graphHash, Waves: [][]PlanUnit{}}
	wave := map[*Unit]int{}
	left := append([]*Unit(nil), s.Units...)
	for len(left) > 0 {
		var ready, rest []*Unit
		for _, u := range left {
			ok := true
			for _, w := range u.Waits {
				if _, done := wave[w]; !done {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, u)
			} else {
				rest = append(rest, u)
			}
		}
		if len(ready) == 0 {
			return Plan{}, s.cycle(rest)
		}
		var out []PlanUnit
		for _, u := range ready {
			wave[u] = len(p.Waves)
			out = append(out, planUnit(u))
		}
		p.Waves = append(p.Waves, out)
		left = rest
	}
	return p, nil
}

func planUnit(u *Unit) PlanUnit {
	pu := PlanUnit{Unit: u.Name, ID: u.Row.ID, Spec: SpecPath(u.Name), Waits: []string{}, Changes: []PlanChange{}}
	for _, w := range u.Waits {
		pu.Waits = append(pu.Waits, w.Name)
	}
	for _, f := range u.Features {
		pu.Changes = append(pu.Changes, PlanChange{Feature: f.Name, ID: f.Row.ID})
	}
	return pu
}

// cycle finds one ring among units that each wait on another unit left over,
// starting from the first by name and always following the first wait.
func (s *Set) cycle(left []*Unit) error {
	in := map[*Unit]bool{}
	for _, u := range left {
		in[u] = true
	}
	sort.Slice(left, func(i, j int) bool { return left[i].Name < left[j].Name })
	pos := map[*Unit]int{}
	var path []*Unit
	for u := left[0]; ; {
		if i, seen := pos[u]; seen {
			ring := path[i:]
			// start the ring at its first unit by name, so the report does
			// not depend on where the walk entered it
			first := 0
			for j, r := range ring {
				if r.Name < ring[first].Name {
					first = j
				}
			}
			names := make([]string, 0, len(ring)+1)
			for j := range ring {
				names = append(names, ring[(first+j)%len(ring)].Name)
			}
			return &CycleError{Units: append(names, names[0])}
		}
		pos[u] = len(path)
		path = append(path, u)
		var next *Unit
		for _, w := range u.Waits {
			if in[w] {
				next = w
				break
			}
		}
		if next == nil {
			return fmt.Errorf("internal error: %s waits on no unit left over", u.Name)
		}
		u = next
	}
}

// JSON is the plan as the file holds it: indented by two spaces, ending in a
// newline.
func (p Plan) JSON() []byte {
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		panic(err) // the plan holds only strings and numbers
	}
	return append(b, '\n')
}
