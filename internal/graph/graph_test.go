package graph_test

import (
	"encoding/json"
	"testing"

	"github.com/locusipse/forma/internal/graph"
	"github.com/locusipse/forma/internal/intent"
	"github.com/locusipse/forma/internal/testutil"
)

func TestGraph(t *testing.T) {
	s := testutil.System(t, testutil.Example)
	st := map[string]map[string]string{"terminal-c": {"board": "current", "place-mark": "stale"}}
	d, err := graph.Build([]*intent.Map{s.Map}, [][]*intent.Target{s.Targets}, []map[string]map[string]string{st}, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	// read it back as the viewer would, with no Go types
	var v struct {
		Forma   string `json:"forma"`
		Version int    `json:"version"`
		Systems []struct {
			Name    string `json:"name"`
			Domains []struct {
				Name       string   `json:"name"`
				Level      string   `json:"level"`
				Uses       []string `json:"uses"`
				Interfaces []struct {
					Name   string `json:"name"`
					Frozen bool   `json:"frozen"`
				} `json:"interfaces"`
			} `json:"domains"`
			Features []struct {
				Name   string `json:"name"`
				Target string `json:"target"`
			} `json:"features"`
			Targets []struct {
				Name  string `json:"name"`
				Units []struct {
					Name   string   `json:"name"`
					Needs  []string `json:"needs"`
					Status string   `json:"status"`
				} `json:"units"`
			} `json:"targets"`
		} `json:"systems"`
		Problems []any `json:"problems"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if v.Forma != "graph" || v.Version != graph.FormatVersion || len(v.Systems) != 1 || v.Problems == nil {
		t.Fatalf("header: %+v", v)
	}
	sys := v.Systems[0]
	if len(sys.Domains) != 3 || sys.Domains[1].Name != "rules" || sys.Domains[1].Uses[0] != "board" || !sys.Domains[1].Interfaces[0].Frozen {
		t.Errorf("domains: %+v", sys.Domains)
	}
	if len(d.Systems[0].Policies) != 1 || d.Systems[0].Policies[0].Applies[0] != "all" || d.Systems[0].Policies[0].Rules[0].ID != "rejections.1" {
		t.Errorf("policies: %+v", d.Systems[0].Policies)
	}
	if len(sys.Targets) != 2 || len(sys.Targets[0].Units) != 6 {
		t.Fatalf("targets: %+v", sys.Targets)
	}
	status := map[string]string{}
	for _, u := range sys.Targets[0].Units {
		status[u.Name] = u.Status
		if u.Needs == nil {
			t.Errorf("unit %s: needs is null, want a list", u.Name)
		}
	}
	if status["board"] != "current" || status["place-mark"] != "stale" || status["play"] != "new" {
		t.Errorf("status: %v", status)
	}
	targetOnly := 0
	for _, f := range sys.Features {
		if f.Target != "" {
			targetOnly++
		}
	}
	if targetOnly != 3 {
		t.Errorf("target features: %d, want 3 (keyboard-pick, click-pick, share-link)", targetOnly)
	}
}
