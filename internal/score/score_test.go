package score_test

import (
	"math"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/score"
)

const junit = `<?xml version="1.0"?>
<testsuites>
  <testsuite name="rules">
    <testcase classname="rules" name="test_place_mark_1_places"/>
    <testcase classname="rules" name="test_place_mark_2"><failure message="x"/></testcase>
    <testcase classname="rules" name="place-mark.12 skipped"><skipped/></testcase>
    <testsuite name="nested">
      <testcase name="detect-outcome.1 wins"/>
      <testcase name="detect-outcome.3"/>
    </testsuite>
  </testsuite>
</testsuites>`

func TestPassing(t *testing.T) {
	cases, err := score.ReadJUnit(strings.NewReader(junit))
	if err != nil || len(cases) != 5 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	rules := []intent.Rule{
		{Kind: "accept", ID: "place-mark.1"},
		{Kind: "accept", ID: "place-mark.2"},                         // failing
		{Kind: "accept", ID: "place-mark.12"},                        // skipped
		{Kind: "accept", ID: "detect-outcome.1"},                     // passing
		{Kind: "accept", ID: "detect-outcome.2", Priority: "should"}, // not a must
		{Kind: "quality", ID: "detect-outcome.q1"},                   // not a must
		{Kind: "invariant", ID: "board.inv1"},                        // no test
	}
	n, missing := score.Passing(rules, cases)
	if n != 2 || strings.Join(missing, " ") != "place-mark.2 place-mark.12 board.inv1" {
		t.Errorf("passing %d, missing %v", n, missing)
	}
}

func TestSpreads(t *testing.T) {
	runs := []score.Run{{Share: 0.5, SpecLines: 100, Tokens: -1, Seconds: 10}, {Share: 1, SpecLines: 100, Tokens: -1, Seconds: 20}}
	got := map[string]score.Spread{}
	for _, s := range score.Spreads(runs) {
		got[s.Measure] = s
	}
	if _, ok := got["tokens"]; ok {
		t.Errorf("tokens were not given, but have a spread")
	}
	s := got["must_share_passing"]
	if s.Min != 0.5 || s.Max != 1 || s.Mean != 0.75 || math.Abs(s.StdDev-0.25) > 1e-9 {
		t.Errorf("share: %+v", s)
	}
	if got["spec_lines"].StdDev != 0 {
		t.Errorf("spec lines: %+v", got["spec_lines"])
	}
}
