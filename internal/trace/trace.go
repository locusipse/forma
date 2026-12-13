// Package trace follows a rule id to the units that cover it, the spec
// files that carry it and the tests that name it.
package trace

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/partition"
)

// Hit is one line that names a rule.
type Hit struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Trace is what was found for one rule.
type Trace struct {
	Rule  intent.Rule         `json:"-"`
	ID    string              `json:"id"`
	Kind  string              `json:"kind"`
	Text  string              `json:"text"`
	Units map[string][]string `json:"units"` // target -> units covering it
	Specs []Hit               `json:"specs"`
	Tests []Hit               `json:"tests"`
}

// Rules lists every active rule with an id, in source order.
func Rules(m *intent.Map, targets []*intent.Target) []intent.Rule {
	var out []intent.Rule
	add := func(rs []intent.Rule) {
		for _, r := range rs {
			if r.ID != "" {
				out = append(out, r)
			}
		}
	}
	for _, p := range m.System.Policies {
		add(p.Rules)
	}
	for _, d := range m.System.Domains {
		add(d.Invariants)
		add(d.Quality)
	}
	feats := append([]*intent.Feature{}, m.Features...)
	for _, t := range targets {
		feats = append(feats, t.Features...)
	}
	for _, f := range feats {
		if !f.Parked {
			add(f.Rules())
		}
	}
	return out
}

// Names are the spellings of an id a test may use: as written, and with
// every run of other characters turned into an underscore, so that
// place-mark.2 is found in test_place_mark_2 and TestPlaceMark2 is not.
func Names(id string) []string {
	under := regexp.MustCompile(`[^A-Za-z0-9]+`).ReplaceAllString(id, "_")
	if under == id {
		return []string{id}
	}
	return []string{id, under}
}

// IsTest reports whether a file is a test by its name.
func IsTest(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	dir := strings.ToLower(filepath.ToSlash(filepath.Dir(path)))
	return strings.HasSuffix(base, "_test.go") || strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") ||
		strings.HasPrefix(base, "test_") || strings.HasSuffix(strings.TrimSuffix(base, filepath.Ext(base)), "_test") ||
		strings.Contains("/"+dir+"/", "/test/") || strings.Contains("/"+dir+"/", "/tests/")
}

// Index holds the lines of the files searched, by id.
type Index struct {
	specs, tests map[string][]Hit
}

var word = regexp.MustCompile(`[A-Za-z0-9_.\-]+`)

// NewIndex reads every file under specDir, and every test file under
// codeDir; either may be "".
func NewIndex(specDir, codeDir string, ids []string) (*Index, error) {
	want := map[string]string{}
	for _, id := range ids {
		for _, n := range Names(id) {
			want[n] = id
		}
	}
	ix := &Index{specs: map[string][]Hit{}, tests: map[string][]Hit{}}
	scan := func(root string, into map[string][]Hit, keep func(string) bool) error {
		if root == "" {
			return nil
		}
		return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if path != root && (d.Name() == "node_modules" || d.Name() == "vendor" || d.Name() == ".git" || d.Name() == ".forma") {
					return filepath.SkipDir
				}
				return nil
			}
			if !keep(path) || d.Name() == "forma.lock" {
				return nil
			}
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			sc := bufio.NewScanner(f)
			sc.Buffer(make([]byte, 1<<20), 1<<20)
			for line := 1; sc.Scan(); line++ {
				text := sc.Text()
				seen := map[string]bool{}
				for _, w := range word.FindAllString(text, -1) {
					for _, cand := range []string{w, strings.TrimRight(w, ".-")} {
						if id, ok := want[cand]; ok && !seen[id] {
							seen[id] = true
							into[id] = append(into[id], Hit{filepath.ToSlash(path), line, strings.TrimSpace(text)})
						}
					}
					// a test name such as test_place_mark_2_rejects: the
					// id's underscore form, whole, among the name's words
					for n, id := range want {
						if !seen[id] && strings.Contains(n, "_") && strings.Contains("_"+w+"_", "_"+n+"_") {
							seen[id] = true
							into[id] = append(into[id], Hit{filepath.ToSlash(path), line, strings.TrimSpace(text)})
						}
					}
				}
			}
			return sc.Err()
		})
	}
	if err := scan(specDir, ix.specs, func(string) bool { return true }); err != nil {
		return nil, err
	}
	if err := scan(codeDir, ix.tests, IsTest); err != nil {
		return nil, err
	}
	return ix, nil
}

// Follow traces one rule.
func Follow(r intent.Rule, parts map[string]*partition.Partition, ix *Index) Trace {
	tr := Trace{Rule: r, ID: r.ID, Kind: r.Kind, Text: r.Text, Units: map[string][]string{}, Specs: ix.specs[r.ID], Tests: ix.tests[r.ID]}
	var targets []string
	for t := range parts {
		targets = append(targets, t)
	}
	sort.Strings(targets)
	for _, t := range targets {
		for _, u := range parts[t].Units {
			for _, c := range append(append([]string{}, u.Covers...), u.Invariants...) {
				if c == r.ID {
					tr.Units[t] = append(tr.Units[t], u.Name)
				}
			}
		}
	}
	if tr.Specs == nil {
		tr.Specs = []Hit{}
	}
	if tr.Tests == nil {
		tr.Tests = []Hit{}
	}
	return tr
}
