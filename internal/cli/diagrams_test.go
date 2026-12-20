package cli

import (
	"net/http"
	"strings"
	"testing"

	"github.com/locusipse/forma/internal/arch"
)

func TestAuthoredDiagrams(t *testing.T) {
	s, dir := lendingDesk(t)
	feature, loans, search := idOf(t, dir, "lending.borrow-a-book"), idOf(t, dir, "lending.loans"), idOf(t, dir, "catalog.search")
	var original graphView
	decode(t, ask(s, "GET", "/api/graph", ""), &original)
	messages := []arch.Message{
		{ID: "lend", Kind: "call", Operation: "lend", From: feature, To: loans},
		{ID: "search", Kind: "call", Operation: "find-book", From: loans, To: search},
		{ID: "books", Kind: "reply", ReplyTo: "search", From: search, To: loans},
		{ID: "due", Kind: "reply", ReplyTo: "lend", From: loans, To: feature},
	}
	editNode(t, dir, "lending.borrow-a-book", func(m map[string]any) {
		m["sequences"] = []arch.Scenario{{ID: "available", Title: "Borrow", Messages: messages}}
		m["activity"] = arch.Behavior{Initial: "borrow", Steps: []arch.Step{{ID: "borrow", Title: "Borrow"}}}
	})
	editNode(t, dir, "lending.loans", func(m map[string]any) {
		m["stateMachine"] = arch.Behavior{Initial: "free", Steps: []arch.Step{{ID: "free", Title: "Available"}}}
		m["deployments"] = []arch.Deployment{{Environment: "dev", Host: "test", Artifact: "loans"}}
	})
	var normal, expanded graphView
	decode(t, ask(s, "GET", "/api/graph", ""), &normal)
	w := ask(s, "GET", "/api/graph?diagrams=1", "")
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	decode(t, w, &expanded)
	if normal.Hash == original.Hash || expanded.Hash != normal.Hash || normal.Diagrams != nil {
		t.Fatal("revision or default response changed unexpectedly")
	}
	d := expanded.Diagrams[feature]
	if len(d.Sequences) != 1 || len(d.Sequences[0].Messages) != 4 || d.Sequences[0].Messages[2] != messages[2] || d.Activity == nil {
		t.Fatalf("bad scenario: %+v", d)
	}
	if expanded.Diagrams[loans].StateMachine == nil || len(expanded.Diagrams[loans].Deployments) != 1 || len(expanded.Diagrams[idOf(t, dir, "catalog.model")].Entities) != 2 {
		t.Fatal("missing UML facts")
	}
}

func TestInvalidDiagramRejected(t *testing.T) {
	for _, tc := range []struct {
		path   string
		change func(map[string]any)
		want   string
	}{
		{"lending.borrow-a-book", func(m map[string]any) { m["sequences"] = []any{} }, "sequences"},
		{"lending.borrow-a-book", func(m map[string]any) {
			m["activity"] = map[string]any{"initial": "a", "steps": []any{map[string]any{"id": "a", "title": "A", "next": []any{map[string]any{"event": "oops", "to": "missing"}}}}}
		}, "unknown transition target"},
		{"lending.loans", func(m map[string]any) {
			m["activity"] = arch.Behavior{Initial: "a", Steps: []arch.Step{{ID: "a", Title: "A"}}}
		}, "only a feature"},
		{"lending.borrow-a-book", func(m map[string]any) {
			m["deployments"] = []arch.Deployment{{Host: "h", Artifact: "a", Environment: "dev"}}
		}, "expected a system"},
	} {
		t.Run(tc.want, func(t *testing.T) {
			s, dir := lendingDesk(t)
			editNode(t, dir, tc.path, tc.change)
			w := ask(s, "GET", "/api/graph?diagrams=1", "")
			if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), tc.want) {
				t.Fatal(w.Code, w.Body.String())
			}
		})
	}
}

func TestLoopWithConditionalFanOut(t *testing.T) {
	s, dir := lendingDesk(t)
	feature, loans := idOf(t, dir, "lending.borrow-a-book"), idOf(t, dir, "lending.loans")
	pair := func(id string) []arch.Message {
		return []arch.Message{{ID: id, Kind: "call", Operation: "lend", From: feature, To: loans}, {ID: id + "-ok", Kind: "reply", ReplyTo: id, From: loans, To: feature}}
	}
	group := &arch.FanOut{Messages: append(pair("first"), pair("second")...)}
	choice := &arch.Choice{Cases: []arch.Alternative{
		{ID: "single", Guard: "One book", Messages: pair("only")},
		{ID: "both", Guard: "Two books", Messages: []arch.Message{{ID: "books", Kind: "parallel", FanOut: group}}},
	}}
	loop := &arch.Loop{Guard: "More requests", Min: 0, Max: 3, Messages: []arch.Message{{ID: "route", Kind: "alt", Choice: choice}}}
	write := func() {
		editNode(t, dir, "lending.borrow-a-book", func(m map[string]any) {
			m["sequences"] = []arch.Scenario{{ID: "loans", Title: "Lend books", Messages: []arch.Message{{ID: "requests", Kind: "loop", Loop: loop}}}}
		})
	}
	write()
	var graph graphView
	decode(t, ask(s, "GET", "/api/graph?diagrams=1", ""), &graph)
	got := graph.Diagrams[feature].Sequences[0].Messages[0].Loop.Messages[0].Choice.Cases[1].Messages[0].FanOut
	if len(got.Messages) != 4 || got.Messages[3].ReplyTo != "second" {
		t.Fatalf("unexpected nested branches: %+v", got)
	}
	group.Messages[3].ReplyTo = "only"
	write()
	if w := ask(s, "GET", "/api/graph?diagrams=1", ""); w.Code == 200 || !strings.Contains(w.Body.String(), "innermost") {
		t.Fatalf("accepted cross-case reply: %s", w.Body.String())
	}
}
