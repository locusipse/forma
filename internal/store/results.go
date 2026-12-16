package store

import (
	"encoding/json"
	"fmt"
	"strings"
)

// The statuses a runner reports for an eval. An eval nobody has reported on
// is StatusUnknown.
const (
	StatusPass = "pass"
	StatusFail = "fail"
	StatusSkip = "skip"
)

// The two data files that meet a workflow runner. Both are JSON, both name
// their kind and their version, and both name the graph they belong to.
const (
	EvalsKind     = "evals"
	ResultsKind   = "results"
	FormatVersion = 1
	ResultsFile   = "results.json"         // in Folder: the last results file loaded
	EvalsPath     = "generated/evals.json" // in the project folder
)

// Results is a results file: what a runner reports after it ran the evals of
// the eval data file. A runner may add fields of its own; they are ignored.
type Results struct {
	Forma   string   `json:"forma"`   // "results"
	Version int      `json:"version"` // FormatVersion
	Graph   string   `json:"graph"`   // the graph hash of the eval data file the runner ran
	Runner  string   `json:"runner"`  // free text: who ran them
	Results []Result `json:"results"`
}

// A Result is the outcome of one eval.
type Result struct {
	ID       string `json:"id"`
	Status   string `json:"status"`             // pass, fail or skip
	Detail   string `json:"detail,omitempty"`   // free text, such as why it failed
	Measured string `json:"measured,omitempty"` // of a budget: what was measured, such as 14ms
}

// ParseResults reads a results file and checks it. It returns every problem
// it finds, one line each, and no results when there is one.
func ParseResults(data []byte) (*Results, []string) {
	var r Results
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, []string{"not a results file: " + err.Error()}
	}
	var bad []string
	if r.Forma != ResultsKind {
		bad = append(bad, fmt.Sprintf(`"forma" is %q, want "results"`, r.Forma))
	}
	if r.Version != FormatVersion {
		bad = append(bad, fmt.Sprintf(`"version" is %d, this program reads version %d`, r.Version, FormatVersion))
	}
	if r.Graph == "" {
		bad = append(bad, `"graph" is missing: it is the graph hash of the eval data file the runner ran`)
	}
	seen := map[string]bool{}
	for i, x := range r.Results {
		switch {
		case x.ID == "":
			bad = append(bad, fmt.Sprintf("result %d has no id", i+1))
		case seen[x.ID]:
			bad = append(bad, fmt.Sprintf("result %d: the id %s is reported twice", i+1, x.ID))
		}
		seen[x.ID] = true
		if x.Status != StatusPass && x.Status != StatusFail && x.Status != StatusSkip {
			bad = append(bad, fmt.Sprintf("result %d (%s): status %q is not one of pass, fail, skip", i+1, shortID(x.ID), x.Status))
		}
	}
	if len(bad) > 0 {
		return nil, bad
	}
	if r.Results == nil {
		r.Results = []Result{}
	}
	return &r, nil
}

func shortID(id string) string {
	if len(id) > 40 {
		return id[:40] + "..."
	}
	return strings.TrimSpace(id)
}

// Encode writes the results as the program keeps them: indented JSON ending
// in a newline.
func (r *Results) Encode() ([]byte, error) { return EncodeJSON(r) }

// Unknown lists the ids of the results that name no eval of the snapshot.
func (r *Results) Unknown(s Snapshot) []string {
	known := map[string]bool{}
	for _, e := range s.Evals {
		known[e.ID] = true
	}
	var out []string
	for _, x := range r.Results {
		if !known[x.ID] {
			out = append(out, x.ID)
		}
	}
	return out
}
