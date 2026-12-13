package diagram_test

import (
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/boundary"
	"github.com/locusipse/forma/internal/diagram"
	"github.com/locusipse/forma/internal/testutil"
)

func TestDomains(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	overlay := []boundary.Edge{{From: "rules", To: "board", Declared: true, Count: 2}, {From: "ui", To: "board", Count: 1}}
	m := diagram.Domains(s.Map, diagram.Mermaid, overlay)
	for _, want := range []string{"flowchart TB", `subgraph level_2["level edge"]`, "n_rules --> n_board", "n_ui --> n_rules",
		"n_rules -. 2 imports .-> n_board", "n_ui -- 1 undeclared --> n_board", "linkStyle 3 stroke:red"} {
		if !strings.Contains(m, want) {
			t.Errorf("mermaid lacks %q:\n%s", want, m)
		}
	}
	// the highest level comes first
	if strings.Index(m, "level edge") > strings.Index(m, "level core") {
		t.Errorf("levels out of order:\n%s", m)
	}
	d := diagram.Domains(s.Map, diagram.Dot, overlay)
	for _, want := range []string{`digraph "tic-tac-toe"`, "n_ui -> n_board [color=red", `label="2 imports"`} {
		if !strings.Contains(d, want) {
			t.Errorf("dot lacks %q:\n%s", want, d)
		}
	}
}

func TestFeatures(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	m := diagram.Features(s.Map, s.Target("terminal-c"), diagram.Mermaid)
	for _, want := range []string{"n_keyboard_pick --> n_play", `n_place_mark["place-mark (rules)"]`} {
		if !strings.Contains(m, want) {
			t.Errorf("mermaid lacks %q:\n%s", want, m)
		}
	}
	if strings.Contains(m, "click_pick") {
		t.Errorf("the web target's feature is drawn for terminal-c")
	}
}
