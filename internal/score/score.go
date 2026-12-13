// Package score computes the six measures that compare spec shapes on the
// same numbers: rules with a passing test, boundary violations, frozen
// interface changes, spec size, the build's tokens and time, and the spread
// of each across runs. Forma reads the results; running the build stays
// with the loop that consumes the spec.
package score

import (
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/trace"
)

// Outcome of one test case.
type Outcome int

const (
	Passed Outcome = iota
	Failed
	Skipped
)

// Case is one test case of a run.
type Case struct {
	Name    string
	Outcome Outcome
}

// ReadJUnit reads the test cases of a JUnit XML report, the format most
// test runners can write.
func ReadJUnit(r io.Reader) ([]Case, error) {
	type tc struct {
		Name      string    `xml:"name,attr"`
		Classname string    `xml:"classname,attr"`
		Failure   *struct{} `xml:"failure"`
		Error     *struct{} `xml:"error"`
		Skipped   *struct{} `xml:"skipped"`
	}
	type suite struct {
		Cases  []tc    `xml:"testcase"`
		Suites []suite `xml:"testsuite"`
	}
	var root struct {
		XMLName xml.Name
		suite
	}
	if err := xml.NewDecoder(r).Decode(&root); err != nil {
		return nil, fmt.Errorf("read JUnit XML: %w", err)
	}
	var out []Case
	var walk func(s suite)
	walk = func(s suite) {
		for _, c := range s.Cases {
			o := Passed
			switch {
			case c.Failure != nil || c.Error != nil:
				o = Failed
			case c.Skipped != nil:
				o = Skipped
			}
			name := c.Name
			if c.Classname != "" {
				name = c.Classname + "." + c.Name
			}
			out = append(out, Case{name, o})
		}
		for _, x := range s.Suites {
			walk(x)
		}
	}
	walk(root.suite)
	return out, nil
}

// Must reports whether a rule must hold: every rule but an accept marked
// should, and quality requirements, which have their own measure.
func Must(r intent.Rule) bool {
	switch r.Kind {
	case "quality":
		return false
	case "accept":
		return r.Priority == "" || r.Priority == "must"
	}
	return true
}

// Passing counts the must rules that a passing test names, and none
// failing. It returns the count and the ids with no passing test.
func Passing(rules []intent.Rule, cases []Case) (int, []string) {
	n := 0
	var missing []string
	for _, r := range rules {
		if !Must(r) {
			continue
		}
		pass, fail := false, false
		for _, c := range cases {
			if !names(c.Name, r.ID) {
				continue
			}
			switch c.Outcome {
			case Passed:
				pass = true
			case Failed:
				fail = true
			}
		}
		if pass && !fail {
			n++
		} else {
			missing = append(missing, r.ID)
		}
	}
	return n, missing
}

func names(test, id string) bool {
	for _, n := range trace.Names(id) {
		i := strings.Index(test, n)
		if i < 0 {
			continue
		}
		end := i + len(n)
		// the id must end there: place-mark.1 is not place-mark.12
		if end == len(test) || !isDigit(test[end]) {
			return true
		}
	}
	return false
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

// SpecLines counts the lines of the files a projection's lock lists.
func SpecLines(specDir string, files []string) (int, error) {
	n := 0
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(specDir, f))
		if err != nil {
			return 0, err
		}
		n += strings.Count(string(b), "\n")
		if len(b) > 0 && b[len(b)-1] != '\n' {
			n++
		}
	}
	return n, nil
}

// Run is the measures of one build.
type Run struct {
	Name       string   `json:"name"`
	MustRules  int      `json:"must_rules"`
	Passing    int      `json:"must_rules_passing"`
	Share      float64  `json:"must_share_passing"`
	Violations int      `json:"boundary_violations"`
	Frozen     int      `json:"frozen_changes"`
	SpecLines  int      `json:"spec_lines"`
	Tokens     int64    `json:"tokens"`  // -1 when not given
	Seconds    float64  `json:"seconds"` // -1 when not given
	Missing    []string `json:"must_rules_without_passing_test"`
}

// Spread is the minimum, maximum, mean and standard deviation of one
// measure across runs.
type Spread struct {
	Measure string  `json:"measure"`
	Min     float64 `json:"min"`
	Max     float64 `json:"max"`
	Mean    float64 `json:"mean"`
	StdDev  float64 `json:"stddev"`
}

// Spreads computes the spread of each measure across runs.
func Spreads(runs []Run) []Spread {
	measures := []struct {
		name string
		get  func(Run) float64
	}{
		{"must_share_passing", func(r Run) float64 { return r.Share }},
		{"boundary_violations", func(r Run) float64 { return float64(r.Violations) }},
		{"frozen_changes", func(r Run) float64 { return float64(r.Frozen) }},
		{"spec_lines", func(r Run) float64 { return float64(r.SpecLines) }},
		{"tokens", func(r Run) float64 { return float64(r.Tokens) }},
		{"seconds", func(r Run) float64 { return r.Seconds }},
	}
	var out []Spread
	for _, m := range measures {
		var xs []float64
		for _, r := range runs {
			if x := m.get(r); x >= 0 {
				xs = append(xs, x)
			}
		}
		if len(xs) == 0 {
			continue
		}
		s := Spread{Measure: m.name, Min: xs[0], Max: xs[0]}
		for _, x := range xs {
			s.Min, s.Max = math.Min(s.Min, x), math.Max(s.Max, x)
			s.Mean += x
		}
		s.Mean /= float64(len(xs))
		for _, x := range xs {
			s.StdDev += (x - s.Mean) * (x - s.Mean)
		}
		s.StdDev = math.Sqrt(s.StdDev / float64(len(xs)))
		out = append(out, s)
	}
	return out
}
