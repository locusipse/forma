package store

import (
	"encoding/json"
	"strings"

	"github.com/locusipse/forma/internal/arch"
)

// An EvalsDoc is the eval data file: every eval of the graph, for a workflow
// runner to load and run. Forma writes it and never runs it.
type EvalsDoc struct {
	Forma   string      `json:"forma"`   // "evals"
	Version int         `json:"version"` // FormatVersion
	Graph   string      `json:"graph"`   // the graph hash; a results file repeats it
	Evals   []EvalEntry `json:"evals"`
}

// An EvalEntry is one eval. Which fields are set depends on Kind.
type EvalEntry struct {
	ID      string   `json:"id"`
	Node    string   `json:"node"` // the full ID of the node it hangs off
	Name    string   `json:"name"` // that node's dotted name
	Kind    string   `json:"kind"` // accept, invariant, promise, budget or contract
	Text    string   `json:"text"`
	Given   []string `json:"given,omitempty"` // accept
	When    []string `json:"when,omitempty"`
	Then    []string `json:"then,omitempty"`
	Lands   []string `json:"lands,omitempty"`   // accept of a feature: the full IDs of the nodes it requires
	Subject []string `json:"subject,omitempty"` // promise or budget: the names its exposes line exposes
	Under   string   `json:"under,omitempty"`   // budget
	// A contract: what the requiring node uses of the required one, and what
	// the required one says of those names.
	Provider     string           `json:"provider,omitempty"`
	ProviderName string           `json:"provider_name,omitempty"`
	Uses         []Use            `json:"uses,omitempty"`
	Exposes      []ContractExpose `json:"exposes,omitempty"`
}

// EvalsFile is the eval data file of a snapshot as bytes: indented JSON
// ending in a newline, in the order of the snapshot's evals: the nodes in file
// order, then each node's evals in the order it states them, its contracts
// last. The same snapshot gives the same bytes.
func EvalsFile(s Snapshot) ([]byte, error) {
	doc, err := NewEvalsDoc(s)
	if err != nil {
		return nil, err
	}
	return EncodeJSON(doc)
}

// NewEvalsDoc is the content of the eval data file of a snapshot. The evals
// of a parked node, by its own status or by a node it is under, are left out:
// the view still answers for them, but a runner is not asked to run them.
func NewEvalsDoc(s Snapshot) (EvalsDoc, error) {
	names := map[string]string{}
	kinds := map[string]string{}
	parked := map[string]bool{}
	for _, n := range s.Nodes {
		names[n.ID], kinds[n.ID] = n.Name, n.Kind
		parked[n.ID] = n.Status == arch.StatusParked
	}
	lands := map[string][]string{}
	for _, e := range s.Edges {
		if e.Rel == "requires" {
			lands[e.Src] = append(lands[e.Src], e.Dst)
		}
	}
	doc := EvalsDoc{Forma: EvalsKind, Version: FormatVersion, Graph: s.Built, Evals: []EvalEntry{}}
	for _, r := range s.Evals {
		if parked[r.Node] {
			continue
		}
		e := EvalEntry{ID: r.ID, Node: r.Node, Name: names[r.Node], Kind: r.Kind, Text: r.Text, Under: r.Under}
		switch r.Kind {
		case "accept":
			var steps struct{ Given, When, Then []string }
			if err := json.Unmarshal([]byte(r.Detail), &steps); err != nil {
				return EvalsDoc{}, err
			}
			e.Given, e.When, e.Then = steps.Given, steps.When, steps.Then
			if kinds[r.Node] == "feature" {
				e.Lands = lands[r.Node]
			}
		case "promise", "budget":
			e.Subject = strings.Split(r.Subject, ", ")
		case "contract":
			var c ContractDetail
			if err := json.Unmarshal([]byte(r.Detail), &c); err != nil {
				return EvalsDoc{}, err
			}
			e.Provider, e.ProviderName, e.Uses, e.Exposes = c.Provider, c.ProviderName, c.Uses, c.Exposes
		}
		doc.Evals = append(doc.Evals, e)
	}
	return doc, nil
}
